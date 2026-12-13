package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"sort"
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
	now   func() time.Time
	// mu serialises writes that depend on a bolão's state.
	mu sync.Mutex

	regLimit   *limiter
	loginLimit *limiter
}

func newServer(cfg Config, store Store, a *auth) *server {
	return &server{
		cfg: cfg, store: store, auth: a, now: time.Now,
		regLimit:   newLimiter(cfg.Limits.RegistrationsPerHour, time.Hour),
		loginLimit: newLimiter(cfg.Limits.LoginFailures, time.Duration(cfg.Limits.LoginBlockMinutes)*time.Minute),
	}
}

func (s *server) ip(r *http.Request) string { return clientIP(r, s.cfg.ClientIPHeader) }

func (s *server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", health)

	mux.HandleFunc("GET /api/estado", s.getState)
	mux.HandleFunc("GET /api/boloes", s.listBoloes)
	mux.HandleFunc("GET /api/boloes/{bolao}", s.getBolao)
	mux.HandleFunc("GET /api/boloes/{bolao}/apostadores", s.listPlayers)
	mux.HandleFunc("POST /api/boloes/{bolao}/apostadores", s.register)
	mux.HandleFunc("GET /api/boloes/{bolao}/resumo", s.getPlan)
	mux.HandleFunc("GET /api/minha-aposta/{token}", s.myBet)
	mux.HandleFunc("PUT /api/minha-aposta/{token}", s.editMyBet)
	mux.HandleFunc("GET /api/minha-aposta/{token}/qrcode.png", s.myQR)

	mux.HandleFunc("POST /api/admin/login", s.login)
	mux.HandleFunc("POST /api/admin/logout", s.logout)
	mux.HandleFunc("POST /api/admin/boloes", s.auth.require(s.createBolao))
	mux.HandleFunc("GET /api/admin/boloes/{bolao}", s.auth.require(s.adminGetBolao))
	mux.HandleFunc("PUT /api/admin/boloes/{bolao}", s.auth.require(s.updateBolao))
	mux.HandleFunc("POST /api/admin/boloes/{bolao}/sortear", s.auth.require(s.draw))
	mux.HandleFunc("POST /api/admin/boloes/{bolao}/reabrir", s.auth.require(s.reopen))
	mux.HandleFunc("PATCH /api/admin/apostadores/{id}", s.auth.require(s.setStatus))
	mux.HandleFunc("DELETE /api/admin/apostadores/{id}", s.auth.require(s.deletePlayer))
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

// ---------- bolões ----------

// closeIfDue closes and draws a bolão whose end date has passed.
func (s *server) closeIfDue(ctx context.Context, b *Bolao) error {
	if !b.Due(s.now()) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.store.GetBolao(ctx, b.ID)
	if err != nil {
		return err
	}
	if !cur.Due(s.now()) {
		*b = cur
		return nil
	}
	at := *cur.EndAt
	if err := s.store.Draw(ctx, b.ID, at); err != nil {
		return err
	}
	log.Printf("bolão %s encerrado e sorteado automaticamente (fim %s)", b.ID, at.Format(time.RFC3339))
	cur.Closed, cur.DrawnAt = true, &at
	*b = cur
	return nil
}

// closeDue runs closeIfDue on every bolão. main calls it periodically.
func (s *server) closeDue(ctx context.Context) {
	list, err := s.store.ListBoloes(ctx)
	if err != nil {
		log.Printf("verificando bolões: %v", err)
		return
	}
	for i := range list {
		if err := s.closeIfDue(ctx, &list[i]); err != nil {
			log.Printf("encerrando bolão %s: %v", list[i].ID, err)
		}
	}
}

// bolao loads the bolão named in the URL, closing it first if it is due.
func (s *server) bolao(w http.ResponseWriter, r *http.Request) (Bolao, bool) {
	b, err := s.store.GetBolao(r.Context(), r.PathValue("bolao"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "bolão não encontrado")
		return b, false
	} else if err != nil {
		internal(w, err)
		return b, false
	}
	if err := s.closeIfDue(r.Context(), &b); err != nil {
		internal(w, err)
		return b, false
	}
	return b, true
}

type bolaoView struct {
	Bolao
	Phase string `json:"fase"`
	// PixAdmin is only filled for admins (the edit form).
	PixAdmin *Pix `json:"pix,omitempty"`
}

func (s *server) viewBolao(b Bolao, admin bool) bolaoView {
	v := bolaoView{Bolao: b, Phase: b.Phase(s.now())}
	if admin {
		p := b.Pix
		v.PixAdmin = &p
	}
	return v
}

func (s *server) getState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"admin": s.auth.user(r)})
}

func (s *server) listBoloes(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListBoloes(r.Context())
	if err != nil {
		internal(w, err)
		return
	}
	for i := range list {
		if err := s.closeIfDue(r.Context(), &list[i]); err != nil {
			internal(w, err)
			return
		}
	}
	order := map[string]int{"aberto": 0, "em_breve": 1, "encerrado": 2}
	now := s.now()
	sort.SliceStable(list, func(i, j int) bool {
		pi, pj := order[list[i].Phase(now)], order[list[j].Phase(now)]
		if pi != pj {
			return pi < pj
		}
		return list[i].StartAt.After(list[j].StartAt)
	})
	out := make([]bolaoView, 0, len(list))
	for _, b := range list {
		out = append(out, s.viewBolao(b, false))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) getBolao(w http.ResponseWriter, r *http.Request) {
	b, ok := s.bolao(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.viewBolao(b, false))
}

func (s *server) adminGetBolao(w http.ResponseWriter, r *http.Request) {
	b, ok := s.bolao(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, s.viewBolao(b, true))
}

type bolaoInput struct {
	Nome             string  `json:"nome"`
	NumerosPorPessoa int     `json:"numerosPorPessoa"`
	Contribuicao     float64 `json:"contribuicao"`
	ApostaSimples    float64 `json:"apostaSimples"`
	MaxNumeros       int     `json:"maxNumeros"`
	Pix              Pix     `json:"pix"`
	Inicio           string  `json:"inicio"`
	Fim              string  `json:"fim"`
}

// apply validates the input and copies it into b.
func (in bolaoInput) apply(b *Bolao) error {
	name := strings.Join(strings.Fields(in.Nome), " ")
	if n := utf8.RuneCountInString(name); n < 3 || n > 80 {
		return errors.New("o nome do bolão deve ter entre 3 e 80 letras")
	}
	if in.NumerosPorPessoa < 1 || in.NumerosPorPessoa > 6 {
		return errors.New("números por pessoa deve ser de 1 a 6")
	}
	if in.Contribuicao <= 0 || in.ApostaSimples <= 0 {
		return errors.New("os valores devem ser maiores que zero")
	}
	if in.MaxNumeros == 0 {
		in.MaxNumeros = 20
	}
	if in.MaxNumeros < 6 || in.MaxNumeros > 20 {
		return errors.New("o maior jogo deve ter de 6 a 20 números")
	}
	pix := Pix{Key: strings.TrimSpace(in.Pix.Key), Name: strings.TrimSpace(in.Pix.Name), City: strings.TrimSpace(in.Pix.City)}
	if pix.Key == "" || pix.Name == "" || pix.City == "" {
		return errors.New("preencha a chave, o nome e a cidade do PIX")
	}
	start, err := time.Parse(time.RFC3339, in.Inicio)
	if err != nil {
		return errors.New("data de início inválida")
	}
	var end *time.Time
	if strings.TrimSpace(in.Fim) != "" {
		e, err := time.Parse(time.RFC3339, in.Fim)
		if err != nil {
			return errors.New("data de término inválida")
		}
		if !e.After(start) {
			return errors.New("o término deve ser depois do início")
		}
		end = &e
	}
	b.Name, b.NumbersPerPerson = name, in.NumerosPorPessoa
	b.Contribution, b.BetPrice, b.MaxNumbers = toCents(in.Contribuicao), toCents(in.ApostaSimples), in.MaxNumeros
	b.Pix, b.StartAt, b.EndAt = pix, start, end
	return nil
}

func (s *server) createBolao(w http.ResponseWriter, r *http.Request) {
	var in bolaoInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "dados inválidos")
		return
	}
	b := Bolao{CreatedAt: s.now()}
	if err := in.apply(&b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	base := slugify(b.Name)
	b.ID = base
	for i := 2; ; i++ {
		_, err := s.store.GetBolao(r.Context(), b.ID)
		if errors.Is(err, ErrNotFound) {
			break
		} else if err != nil {
			internal(w, err)
			return
		}
		b.ID = fmt.Sprintf("%s-%d", base, i)
	}
	if err := s.store.SaveBolao(r.Context(), b); err != nil {
		internal(w, err)
		return
	}
	log.Printf("admin %s criou o bolão %s", s.auth.user(r), b.ID)
	writeJSON(w, http.StatusCreated, s.viewBolao(b, true))
}

func (s *server) updateBolao(w http.ResponseWriter, r *http.Request) {
	var in bolaoInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "dados inválidos")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b, err := s.store.GetBolao(r.Context(), r.PathValue("bolao"))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "bolão não encontrado")
		return
	} else if err != nil {
		internal(w, err)
		return
	}
	if err := in.apply(&b); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.store.SaveBolao(r.Context(), b); err != nil {
		internal(w, err)
		return
	}
	log.Printf("admin %s editou o bolão %s", s.auth.user(r), b.ID)
	writeJSON(w, http.StatusOK, s.viewBolao(b, true))
}

func (s *server) draw(w http.ResponseWriter, r *http.Request) {
	b, ok := s.bolao(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	err := s.store.Draw(r.Context(), b.ID, s.now())
	s.mu.Unlock()
	if err != nil {
		internal(w, err)
		return
	}
	log.Printf("admin %s: bolão %s sorteado e encerrado", s.auth.user(r), b.ID)
	s.getPlan(w, r)
}

func (s *server) reopen(w http.ResponseWriter, r *http.Request) {
	b, ok := s.bolao(w, r)
	if !ok {
		return
	}
	if b.EndAt != nil && !s.now().Before(*b.EndAt) {
		writeErr(w, http.StatusConflict, "a data de término já passou. Edite o bolão e mude o término antes de reabrir.")
		return
	}
	s.mu.Lock()
	err := s.store.Reopen(r.Context(), b.ID)
	s.mu.Unlock()
	if err != nil {
		internal(w, err)
		return
	}
	log.Printf("admin %s: bolão %s reaberto", s.auth.user(r), b.ID)
	w.WriteHeader(http.StatusNoContent)
}

// ---------- apostadores ----------

const msgPhone = "informe seu WhatsApp com DDD, por exemplo (11) 91234-5678"

// normPhone keeps only the digits of a WhatsApp number and adds Brazil's
// country code (55) when it is missing. A number typed with "+" keeps its
// own country code.
func normPhone(s string) (string, bool) {
	s = strings.TrimSpace(s)
	intl := strings.HasPrefix(s, "+")
	var d strings.Builder
	for _, c := range s {
		if c >= '0' && c <= '9' {
			d.WriteRune(c)
		}
	}
	n := d.String()
	switch {
	case intl && len(n) >= 10 && len(n) <= 15:
		return n, true
	case len(n) == 10 || len(n) == 11:
		return "55" + n, true
	case (len(n) == 12 || len(n) == 13) && strings.HasPrefix(n, "55"):
		return n, true
	}
	return "", false
}

// checkBet normalizes and validates a bet's name and numbers for bolão b.
// It returns an error message for the user, or "" when the bet is valid.
func checkBet(b Bolao, nome string, numeros []int) (string, []int, string) {
	nome = strings.Join(strings.Fields(nome), " ")
	if n := utf8.RuneCountInString(nome); n < 2 || n > 80 {
		return "", nil, "informe um nome entre 2 e 80 letras"
	}
	if len(strings.Fields(nome)) < 2 {
		return "", nil, "informe seu nome completo (nome e sobrenome)"
	}
	want := b.NumbersPerPerson
	bad := len(numeros) != want
	seen := map[int]bool{}
	for _, n := range numeros {
		if n < 1 || n > 60 || seen[n] {
			bad = true
		}
		seen[n] = true
	}
	if bad {
		return "", nil, fmt.Sprintf("escolha %d números diferentes de 1 a 60", want)
	}
	numeros = slices.Clone(numeros)
	slices.Sort(numeros)
	return nome, numeros, ""
}

// betInput is what a player sends when betting or editing a bet.
type betInput struct {
	Nome     string `json:"nome"`
	Telefone string `json:"telefone"`
	Numeros  []int  `json:"numeros"`
}

func (s *server) register(w http.ResponseWriter, r *http.Request) {
	var in betInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "dados inválidos")
		return
	}
	b, ok := s.bolao(w, r)
	if !ok {
		return
	}
	nome, nums, msg := checkBet(b, in.Nome, in.Numeros)
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	in.Nome, in.Numeros = nome, nums
	tel, ok := normPhone(in.Telefone)
	if !ok {
		writeErr(w, http.StatusBadRequest, msgPhone)
		return
	}

	switch b.Phase(s.now()) {
	case "em_breve":
		writeErr(w, http.StatusConflict, "as apostas deste bolão ainda não começaram")
		return
	case "encerrado":
		writeErr(w, http.StatusConflict, "as apostas deste bolão já foram encerradas")
		return
	}

	if !s.regLimit.Allow(s.ip(r)) {
		log.Printf("limite de registros atingido para %s", s.ip(r))
		writeErr(w, http.StatusTooManyRequests, "muitos registros deste endereço. Tente de novo mais tarde.")
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.store.GetBolao(r.Context(), b.ID)
	if err != nil {
		internal(w, err)
		return
	}
	if cur.Closed {
		writeErr(w, http.StatusConflict, "as apostas deste bolão já foram encerradas")
		return
	}
	now := s.now()
	p := Player{
		ID: randomHex(8), BolaoID: b.ID, Name: in.Nome, Phone: tel, Numbers: in.Numeros, Status: StatusPendente,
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
	// Phone is shown only to admins and to the bet's owner.
	Phone string `json:"telefone,omitempty"`
}

func validPicks(b Bolao, p Player) bool { return len(p.Numbers) == b.NumbersPerPerson }

func viewPlayer(b Bolao, p Player, txid string) playerView {
	if p.Numbers == nil {
		p.Numbers = []int{}
	}
	return playerView{Player: p, TxID: txid, Invalid: !validPicks(b, p)}
}

func (s *server) listPlayers(w http.ResponseWriter, r *http.Request) {
	b, ok := s.bolao(w, r)
	if !ok {
		return
	}
	players, err := s.store.ListPlayers(r.Context(), b.ID)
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
		v := viewPlayer(b, p, "")
		if admin {
			v.TxID = p.TxID
			v.AdminToken = p.Token
			v.Phone = p.Phone
		}
		out = append(out, v)
	}
	writeJSON(w, http.StatusOK, out)
}

func pixFor(b Bolao, p Player) string {
	return pixPayload(b.Pix.Key, b.Pix.Name, b.Pix.City, p.TxID, b.Contribution)
}

// playerAndBolao loads the player for the token in the URL and its bolão.
func (s *server) playerAndBolao(r *http.Request) (Player, Bolao, error) {
	p, err := s.store.PlayerByToken(r.Context(), r.PathValue("token"))
	if err != nil {
		return p, Bolao{}, err
	}
	b, err := s.store.GetBolao(r.Context(), p.BolaoID)
	if err != nil {
		return p, b, err
	}
	if err := s.closeIfDue(r.Context(), &b); err != nil {
		return p, b, err
	}
	if b.Closed {
		// The draw may have just changed this player's status.
		if p2, err := s.store.PlayerByToken(r.Context(), p.Token); err == nil {
			p = p2
		}
	}
	return p, b, nil
}

func (s *server) myBet(w http.ResponseWriter, r *http.Request) {
	p, b, err := s.playerAndBolao(r)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "aposta não encontrada")
		return
	} else if err != nil {
		internal(w, err)
		return
	}
	v := viewPlayer(b, p, p.TxID)
	v.Phone = p.Phone
	out := map[string]any{"apostador": v, "bolao": s.viewBolao(b, false)}
	if p.Status == StatusAguardando {
		out["pix"] = map[string]any{
			"copiaECola":    pixFor(b, p),
			"chave":         b.Pix.Key,
			"favorecido":    b.Pix.Name,
			"valorCentavos": b.Contribution,
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// editMyBet lets the owner of a bet (whoever has its private code) change
// the name and numbers while the bolão is still open. The status is kept.
func (s *server) editMyBet(w http.ResponseWriter, r *http.Request) {
	var in betInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "dados inválidos")
		return
	}
	p, b, err := s.playerAndBolao(r)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "aposta não encontrada")
		return
	} else if err != nil {
		internal(w, err)
		return
	}
	if b.Phase(s.now()) != "aberto" {
		writeErr(w, http.StatusConflict, "as apostas deste bolão já foram encerradas; não dá mais para editar")
		return
	}
	nome, nums, msg := checkBet(b, in.Nome, in.Numeros)
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	tel, ok := normPhone(in.Telefone)
	if !ok {
		writeErr(w, http.StatusBadRequest, msgPhone)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.store.GetBolao(r.Context(), b.ID)
	if err != nil {
		internal(w, err)
		return
	}
	if cur.Closed {
		writeErr(w, http.StatusConflict, "as apostas deste bolão já foram encerradas; não dá mais para editar")
		return
	}
	p, err = s.store.UpdateBet(r.Context(), p.ID, nome, tel, nums)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "aposta não encontrada")
		return
	} else if err != nil {
		internal(w, err)
		return
	}
	v := viewPlayer(cur, p, p.TxID)
	v.Phone = p.Phone
	writeJSON(w, http.StatusOK, map[string]any{"apostador": v})
}

func (s *server) myQR(w http.ResponseWriter, r *http.Request) {
	p, b, err := s.playerAndBolao(r)
	if err != nil || p.Status != StatusAguardando {
		http.NotFound(w, r)
		return
	}
	png, err := qrcode.Encode(pixFor(b, p), qrcode.Medium, 320)
	if err != nil {
		internal(w, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(png)
}

func (s *server) getPlan(w http.ResponseWriter, r *http.Request) {
	b, ok := s.bolao(w, r)
	if !ok {
		return
	}
	players, err := s.store.ListPlayers(r.Context(), b.ID)
	if err != nil {
		internal(w, err)
		return
	}
	var nums []int
	people := 0
	for _, p := range players {
		// Only complete registrations with the right amount of numbers count.
		if p.Status == StatusCompleto && validPicks(b, p) {
			nums = append(nums, p.Numbers...)
			people++
		}
	}
	plan := planBets(nums, people, b.Contribution, b.BetPrice, b.MaxNumbers)
	counts := make([]int, 60)
	copy(counts, plan.Counts[1:])
	writeJSON(w, http.StatusOK, map[string]any{
		"contagem":      counts,
		"completos":     people,
		"totalCentavos": plan.Total,
		"apostas":       plan.Bets,
		"saldoCentavos": plan.Remainder,
		"sobras":        plan.Leftover,
		"encerrado":     b.Closed,
		"sorteadoEm":    b.DrawnAt,
	})
}

// ---------- admin ----------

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
	log.Printf("admin %s: %s (%s, bolão %s) -> %s", s.auth.user(r), p.Name, p.ID, p.BolaoID, p.Status)
	writeJSON(w, http.StatusOK, map[string]any{"id": p.ID, "status": p.Status})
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
	log.Printf("admin %s: excluiu %s (%s, bolão %s, números %v, %s)", s.auth.user(r), p.Name, p.ID, p.BolaoID, p.Numbers, p.Status)
	w.WriteHeader(http.StatusNoContent)
}
