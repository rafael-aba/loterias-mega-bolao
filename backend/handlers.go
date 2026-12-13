package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	qrcode "github.com/skip2/go-qrcode"
)

type server struct {
	cfg   Config
	store Store
	auth  *auth
	// mu serialises writes that depend on the round state.
	mu sync.Mutex

	regLimit   *limiter
	loginLimit *limiter
}

func newServer(cfg Config, store Store, a *auth) *server {
	return &server{
		cfg: cfg, store: store, auth: a,
		regLimit:   newLimiter(cfg.Limits.RegistrationsPerHour, time.Hour),
		loginLimit: newLimiter(cfg.Limits.LoginFailures, time.Duration(cfg.Limits.LoginBlockMinutes)*time.Minute),
	}
}

func (s *server) ip(r *http.Request) string { return clientIP(r, s.cfg.ClientIPHeader) }

func (s *server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", health)

	mux.HandleFunc("GET /api/estado", s.getState)
	mux.HandleFunc("POST /api/apostadores", s.register)
	mux.HandleFunc("GET /api/apostadores", s.listPlayers)
	mux.HandleFunc("GET /api/minha-aposta/{token}", s.myBet)
	mux.HandleFunc("GET /api/minha-aposta/{token}/qrcode.png", s.myQR)
	mux.HandleFunc("GET /api/aposta", s.getPlan)

	mux.HandleFunc("POST /api/admin/login", s.login)
	mux.HandleFunc("POST /api/admin/logout", s.logout)
	mux.HandleFunc("PATCH /api/admin/apostadores/{id}", s.auth.require(s.setStatus))
	mux.HandleFunc("DELETE /api/admin/apostadores/{id}", s.auth.require(s.deletePlayer))
	mux.HandleFunc("POST /api/admin/sortear", s.auth.require(s.draw))
	mux.HandleFunc("POST /api/admin/reabrir", s.auth.require(s.reopen))
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"erro": msg})
}

func internal(w http.ResponseWriter, err error) {
	log.Printf("erro: %v", err)
	writeErr(w, http.StatusInternalServerError, "erro interno, tente novamente")
}

func readJSON(r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(nil, r.Body, 1<<14)
	return json.NewDecoder(r.Body).Decode(v)
}

func (s *server) getState(w http.ResponseWriter, r *http.Request) {
	round, err := s.store.Round(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"titulo":                s.cfg.Bolao.Title,
		"contribuicaoCentavos":  toCents(s.cfg.Bolao.Contribution),
		"apostaSimplesCentavos": toCents(s.cfg.Bolao.BetPrice),
		"encerrado":             round.Closed,
		"sorteadoEm":            round.DrawnAt,
		"admin":                 s.auth.user(r),
		"numerosPorPessoa":      s.cfg.Bolao.NumbersPerPerson,
	})
}

func (s *server) register(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Nome    string `json:"nome"`
		Numeros []int  `json:"numeros"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "dados inválidos")
		return
	}
	in.Nome = strings.Join(strings.Fields(in.Nome), " ")
	if n := utf8.RuneCountInString(in.Nome); n < 2 || n > 80 {
		writeErr(w, http.StatusBadRequest, "informe um nome entre 2 e 80 letras")
		return
	}
	if len(strings.Fields(in.Nome)) < 2 {
		writeErr(w, http.StatusBadRequest, "informe seu nome completo (nome e sobrenome)")
		return
	}
	want := s.cfg.Bolao.NumbersPerPerson
	if len(in.Numeros) != want {
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("escolha %d números diferentes de 1 a 60", want))
		return
	}
	seen := map[int]bool{}
	for _, n := range in.Numeros {
		if n < 1 || n > 60 || seen[n] {
			writeErr(w, http.StatusBadRequest, fmt.Sprintf("escolha %d números diferentes de 1 a 60", want))
			return
		}
		seen[n] = true
	}
	slices.Sort(in.Numeros)

	if !s.regLimit.Allow(s.ip(r)) {
		log.Printf("limite de registros atingido para %s", s.ip(r))
		writeErr(w, http.StatusTooManyRequests, "muitos registros deste endereço. Tente de novo mais tarde.")
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	round, err := s.store.Round(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	if round.Closed {
		writeErr(w, http.StatusConflict, "as apostas já foram encerradas")
		return
	}
	now := time.Now()
	p := Player{
		ID: randomHex(8), Name: in.Nome, Numbers: in.Numeros, Status: StatusPendente,
		Token: randomHex(16), TxID: newTxID(), CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.CreatePlayer(r.Context(), p); err != nil {
		internal(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"id": p.ID, "token": p.Token})
}

type playerView struct {
	Player
	TxID    string `json:"referencia,omitempty"`
	Invalid bool   `json:"invalido,omitempty"`
	// AdminToken is shown only to admins, so they can resend a player's link.
	AdminToken string `json:"token,omitempty"`
}

func (s *server) validPicks(p Player) bool {
	return len(p.Numbers) == s.cfg.Bolao.NumbersPerPerson
}

func (s *server) view(p Player, txid string) playerView {
	if p.Numbers == nil {
		p.Numbers = []int{}
	}
	return playerView{Player: p, TxID: txid, Invalid: !s.validPicks(p)}
}

func (s *server) listPlayers(w http.ResponseWriter, r *http.Request) {
	players, err := s.store.ListPlayers(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	showDenied := r.URL.Query().Get("negados") == "1"
	admin := s.auth.user(r) != ""
	out := []playerView{}
	for _, p := range players {
		if p.Status == StatusNegado && !showDenied {
			continue
		}
		v := s.view(p, "")
		if admin {
			v.TxID = p.TxID
			v.AdminToken = p.Token
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) pixFor(p Player) string {
	return pixPayload(s.cfg.Pix.Key, s.cfg.Pix.Name, s.cfg.Pix.City, p.TxID, toCents(s.cfg.Bolao.Contribution))
}

func (s *server) myBet(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.PlayerByToken(r.Context(), r.PathValue("token"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "aposta não encontrada")
		return
	} else if err != nil {
		internal(w, err)
		return
	}
	out := map[string]any{"apostador": s.view(p, p.TxID)}
	if p.Status == StatusAguardando {
		out["pix"] = map[string]any{
			"copiaECola":    s.pixFor(p),
			"chave":         s.cfg.Pix.Key,
			"favorecido":    s.cfg.Pix.Name,
			"valorCentavos": toCents(s.cfg.Bolao.Contribution),
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) myQR(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.PlayerByToken(r.Context(), r.PathValue("token"))
	if err != nil || p.Status != StatusAguardando {
		http.NotFound(w, r)
		return
	}
	png, err := qrcode.Encode(s.pixFor(p), qrcode.Medium, 320)
	if err != nil {
		internal(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(png)
}

func (s *server) getPlan(w http.ResponseWriter, r *http.Request) {
	players, err := s.store.ListPlayers(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	round, err := s.store.Round(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	var nums []int
	people := 0
	for _, p := range players {
		// Only complete registrations with the right amount of numbers count.
		if p.Status == StatusCompleto && s.validPicks(p) {
			nums = append(nums, p.Numbers...)
			people++
		}
	}
	plan := planBets(nums, people, toCents(s.cfg.Bolao.Contribution), toCents(s.cfg.Bolao.BetPrice), s.cfg.Bolao.MaxNumbers)
	counts := make([]int, 60)
	copy(counts, plan.Counts[1:])
	writeJSON(w, http.StatusOK, map[string]any{
		"contagem":      counts,
		"completos":     people,
		"totalCentavos": plan.Total,
		"apostas":       plan.Bets,
		"saldoCentavos": plan.Remainder,
		"sobras":        plan.Leftover,
		"encerrado":     round.Closed,
		"sorteadoEm":    round.DrawnAt,
	})
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Usuario string `json:"usuario"`
		Senha   string `json:"senha"`
	}
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "dados inválidos")
		return
	}
	ip := s.ip(r)
	if s.loginLimit.Blocked(ip) {
		writeErr(w, http.StatusTooManyRequests, fmt.Sprintf("muitas tentativas. Tente de novo em %d minutos.", s.cfg.Limits.LoginBlockMinutes))
		return
	}
	if !s.auth.check(in.Usuario, in.Senha) {
		s.loginLimit.Allow(ip)
		log.Printf("login falhou para %q de %s", in.Usuario, ip)
		time.Sleep(500 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "usuário ou senha incorretos")
		return
	}
	s.loginLimit.Reset(ip)
	s.auth.issue(w, in.Usuario)
	writeJSON(w, http.StatusOK, map[string]string{"admin": in.Usuario})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	s.auth.clear(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) setStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status Status `json:"status"`
	}
	if err := readJSON(r, &in); err != nil || !in.Status.Valid() {
		writeErr(w, http.StatusBadRequest, "status inválido")
		return
	}
	p, err := s.store.SetStatus(r.Context(), r.PathValue("id"), in.Status)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "apostador não encontrado")
		return
	} else if err != nil {
		internal(w, err)
		return
	}
	log.Printf("admin %s: %s (%s) -> %s", s.auth.user(r), p.Name, p.ID, p.Status)
	writeJSON(w, http.StatusOK, s.view(p, p.TxID))
}

func (s *server) deletePlayer(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.DeletePlayer(r.Context(), r.PathValue("id"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "apostador não encontrado")
		return
	} else if err != nil {
		internal(w, err)
		return
	}
	log.Printf("admin %s: excluiu %s (%s, números %v, %s)", s.auth.user(r), p.Name, p.ID, p.Numbers, p.Status)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) draw(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.Draw(r.Context(), time.Now()); err != nil {
		internal(w, err)
		return
	}
	log.Printf("admin %s: apostas sorteadas e encerradas", s.auth.user(r))
	s.getPlan(w, r)
}

func (s *server) reopen(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.Reopen(r.Context()); err != nil {
		internal(w, err)
		return
	}
	log.Printf("admin %s: apostas reabertas", s.auth.user(r))
	w.WriteHeader(http.StatusNoContent)
}
