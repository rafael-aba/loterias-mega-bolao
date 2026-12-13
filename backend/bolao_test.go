package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func newTestServer(t *testing.T, st *memStore) (*server, *httptest.Server, *http.Client) {
	cfg := defaultConfig()
	cfg.Admins = []Admin{{Username: "bats", Password: "segredo"}}
	s := newServer(cfg, st, newAuth([]byte("0123456789abcdef0123"), cfg.Admins, false))
	mux := http.NewServeMux()
	s.routes(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	admin := &http.Client{Jar: newJar()}
	if code := call(t, admin, "POST", ts.URL+"/api/admin/login", map[string]string{"usuario": "bats", "senha": "segredo"}, nil); code != 200 {
		t.Fatalf("login = %d", code)
	}
	return s, ts, admin
}

func TestSlugify(t *testing.T) {
	cases := map[string]string{
		"Bolão da Mega da Virada": "bolao-da-mega-da-virada",
		"  São João 2027!! ":      "sao-joao-2027",
		"???":                     "bolao",
	}
	for in, want := range cases {
		if got := slugify(in); got != want {
			t.Errorf("slugify(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCreateAndEditBolao(t *testing.T) {
	st := newMemStore()
	_, ts, admin := newTestServer(t, st)
	body := map[string]any{
		"nome": "Bolão de Teste", "numerosPorPessoa": 3, "contribuicao": 20, "apostaSimples": 6,
		"pix":    map[string]string{"chave": "123", "nome": "Fulano", "cidade": "Rio"},
		"inicio": "2026-12-01T10:00:00-03:00", "fim": "2026-12-31T14:00:00-03:00",
	}
	if code := call(t, ts.Client(), "POST", ts.URL+"/api/admin/boloes", body, nil); code != 401 {
		t.Errorf("anon create = %d", code)
	}
	var b1, b2 map[string]any
	if code := call(t, admin, "POST", ts.URL+"/api/admin/boloes", body, &b1); code != 201 {
		t.Fatalf("create = %d %v", code, b1)
	}
	call(t, admin, "POST", ts.URL+"/api/admin/boloes", body, &b2)
	if b1["id"] != "bolao-de-teste" || b2["id"] != "bolao-de-teste-2" {
		t.Errorf("ids = %v, %v", b1["id"], b2["id"])
	}
	if b1["contribuicaoCentavos"].(float64) != 2000 || b1["numerosPorPessoa"].(float64) != 3 {
		t.Errorf("bolão = %v", b1)
	}

	// PIX is only shown to admins.
	var pub map[string]any
	call(t, ts.Client(), "GET", ts.URL+"/api/boloes/bolao-de-teste", nil, &pub)
	if _, ok := pub["pix"]; ok {
		t.Error("pix leaked to the public view")
	}
	var adm map[string]any
	call(t, admin, "GET", ts.URL+"/api/admin/boloes/bolao-de-teste", nil, &adm)
	if adm["pix"] == nil {
		t.Error("admin should see pix")
	}

	bad := map[string]any{}
	for k, v := range body {
		bad[k] = v
	}
	bad["fim"] = "2026-11-01T10:00:00-03:00"
	if code := call(t, admin, "PUT", ts.URL+"/api/admin/boloes/bolao-de-teste", bad, nil); code != 400 {
		t.Errorf("end before start = %d", code)
	}
	body["nome"] = "Bolão Renomeado"
	body["fim"] = ""
	var edited map[string]any
	if code := call(t, admin, "PUT", ts.URL+"/api/admin/boloes/bolao-de-teste", body, &edited); code != 200 {
		t.Fatalf("edit = %d", code)
	}
	if edited["id"] != "bolao-de-teste" || edited["nome"] != "Bolão Renomeado" || edited["fim"] != nil {
		t.Errorf("edited = %v", edited)
	}
}

func TestBolaoDatesAndAutoClose(t *testing.T) {
	st := newMemStore()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	start := now.Add(time.Hour)
	end := now.Add(2 * time.Hour)
	st.SaveBolao(context.Background(), testBolao("b", start, &end))
	s, ts, admin := newTestServer(t, st)
	s.now = func() time.Time { return now }
	anon := ts.Client()
	reg := map[string]any{"nome": "Ana Souza", "telefone": "(11) 91234-5678", "numeros": []int{1, 2}}

	if code := call(t, anon, "POST", ts.URL+"/api/boloes/b/apostadores", reg, nil); code != 409 {
		t.Errorf("before start = %d, want 409", code)
	}
	now = start
	var r struct{ ID, Token string }
	if code := call(t, anon, "POST", ts.URL+"/api/boloes/b/apostadores", reg, &r); code != 201 {
		t.Fatalf("after start = %d", code)
	}

	// After the end date the bolão closes by itself and pending bets are denied.
	now = end.Add(time.Second)
	s.closeDue(context.Background())
	b, _ := st.GetBolao(context.Background(), "b")
	if !b.Closed || b.DrawnAt == nil || !b.DrawnAt.Equal(end) {
		t.Errorf("bolão after end = %+v", b)
	}
	p, _ := st.PlayerByToken(context.Background(), r.Token)
	if p.Status != StatusNegado {
		t.Errorf("pending player = %s, want negado", p.Status)
	}
	if code := call(t, anon, "POST", ts.URL+"/api/boloes/b/apostadores", reg, nil); code != 409 {
		t.Errorf("after end = %d, want 409", code)
	}
	if code := call(t, admin, "POST", ts.URL+"/api/admin/boloes/b/reabrir", nil, nil); code != 409 {
		t.Errorf("reopen with past end = %d, want 409", code)
	}
}

func TestBoloesAreSeparate(t *testing.T) {
	st := newMemStore()
	past := time.Now().Add(-time.Hour)
	st.SaveBolao(context.Background(), testBolao("a", past, nil))
	st.SaveBolao(context.Background(), testBolao("b", past, nil))
	_, ts, admin := newTestServer(t, st)
	var ra struct{ ID, Token string }
	call(t, ts.Client(), "POST", ts.URL+"/api/boloes/a/apostadores", map[string]any{"nome": "Ana Souza", "telefone": "(11) 91234-5678", "numeros": []int{1, 2}}, &ra)
	call(t, admin, "PATCH", ts.URL+"/api/admin/apostadores/"+ra.ID, map[string]string{"status": "completo"}, nil)
	var la, lb []map[string]any
	call(t, ts.Client(), "GET", ts.URL+"/api/boloes/a/apostadores", nil, &la)
	call(t, ts.Client(), "GET", ts.URL+"/api/boloes/b/apostadores", nil, &lb)
	if len(la) != 1 || len(lb) != 0 {
		t.Errorf("a=%d b=%d", len(la), len(lb))
	}
	call(t, admin, "POST", ts.URL+"/api/admin/boloes/b/sortear", nil, nil)
	var a, b map[string]any
	call(t, ts.Client(), "GET", ts.URL+"/api/boloes/a", nil, &a)
	call(t, ts.Client(), "GET", ts.URL+"/api/boloes/b", nil, &b)
	if a["fase"] != "aberto" || b["fase"] != "encerrado" {
		t.Errorf("phases a=%v b=%v", a["fase"], b["fase"])
	}
	var me map[string]any
	call(t, ts.Client(), "GET", ts.URL+"/api/minha-aposta/"+ra.Token, nil, &me)
	if me["bolao"].(map[string]any)["id"] != "a" {
		t.Errorf("my bet bolão = %v", me["bolao"])
	}
}

func TestMigrateLegacy(t *testing.T) {
	st := newMemStore()
	st.CreatePlayer(context.Background(), Player{ID: "x", Name: "Antigo Jogador", Numbers: []int{1, 2}, Token: "tok"})
	cfg := defaultConfig()
	cfg.Pix.Key, cfg.Pix.Name, cfg.Pix.City = "123", "Fulano", "Rio"
	def, ok := cfg.legacyBolao(time.Now())
	if !ok || def.ID != "bolao-da-mega-da-virada" || def.Contribution != 1200 {
		t.Fatalf("legacy bolão = %+v", def)
	}
	if created, err := st.Migrate(context.Background(), def); !created || err != nil {
		t.Fatalf("migrate = %v %v", created, err)
	}
	p, _ := st.PlayerByToken(context.Background(), "tok")
	if p.BolaoID != def.ID {
		t.Errorf("player bolão = %q", p.BolaoID)
	}
	if created, _ := st.Migrate(context.Background(), def); created {
		t.Error("second migrate should do nothing")
	}
}

func TestEditMyBet(t *testing.T) {
	st := newMemStore()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	end := now.Add(time.Hour)
	st.SaveBolao(context.Background(), testBolao("b", now.Add(-time.Hour), &end))
	s, ts, admin := newTestServer(t, st)
	s.now = func() time.Time { return now }
	anon := ts.Client()
	var r struct{ ID, Token string }
	call(t, anon, "POST", ts.URL+"/api/boloes/b/apostadores", map[string]any{"nome": "Ana Souza", "telefone": "(11) 91234-5678", "numeros": []int{1, 2}}, &r)
	call(t, admin, "PATCH", ts.URL+"/api/admin/apostadores/"+r.ID, map[string]string{"status": "completo"}, nil)
	url := ts.URL + "/api/minha-aposta/" + r.Token

	if code := call(t, anon, "PUT", url, map[string]any{"nome": "Ana Souza", "telefone": "(11) 91234-5678", "numeros": []int{3, 3}}, nil); code != 400 {
		t.Errorf("repeated numbers = %d, want 400", code)
	}
	if code := call(t, anon, "PUT", ts.URL+"/api/minha-aposta/nao-existe", map[string]any{"nome": "Ana Souza", "telefone": "(11) 91234-5678", "numeros": []int{3, 4}}, nil); code != 404 {
		t.Errorf("unknown token = %d, want 404", code)
	}
	if code := call(t, anon, "PUT", url, map[string]any{"nome": "  Ana  Maria Souza ", "telefone": "(11) 91234-5678", "numeros": []int{40, 7}}, nil); code != 200 {
		t.Fatalf("edit = %d", code)
	}
	p, _ := st.PlayerByToken(context.Background(), r.Token)
	if p.Name != "Ana Maria Souza" || !slices.Equal(p.Numbers, []int{7, 40}) || p.Status != StatusCompleto {
		t.Errorf("after edit = %+v", p)
	}

	// Once the bolão ends, the bet can no longer be edited.
	now = end.Add(time.Second)
	if code := call(t, anon, "PUT", url, map[string]any{"nome": "Ana Souza", "telefone": "(11) 91234-5678", "numeros": []int{1, 2}}, nil); code != 409 {
		t.Errorf("after end = %d, want 409", code)
	}
	p, _ = st.PlayerByToken(context.Background(), r.Token)
	if !slices.Equal(p.Numbers, []int{7, 40}) {
		t.Errorf("numbers changed after end: %v", p.Numbers)
	}
}

func TestNormPhone(t *testing.T) {
	for in, want := range map[string]string{
		"(11) 91234-5678":   "5511912345678",
		"11 3456-7890":      "551134567890",
		"+55 11 91234-5678": "5511912345678",
		"5511912345678":     "5511912345678",
		"+351 912 345 678":  "351912345678",
		"91234-5678":        "",
		"":                  "",
		"abc":               "",
	} {
		got, ok := normPhone(in)
		if got != want || ok != (want != "") {
			t.Errorf("normPhone(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}

func TestPhoneOnlyForAdminsAndOwner(t *testing.T) {
	st := newMemStore()
	st.SaveBolao(context.Background(), testBolao("b", time.Now().Add(-time.Hour), nil))
	_, ts, admin := newTestServer(t, st)
	anon := ts.Client()
	if code := call(t, anon, "POST", ts.URL+"/api/boloes/b/apostadores", map[string]any{"nome": "Ana Souza", "numeros": []int{1, 2}}, nil); code != 400 {
		t.Errorf("without phone = %d, want 400", code)
	}
	var r struct{ ID, Token string }
	call(t, anon, "POST", ts.URL+"/api/boloes/b/apostadores", map[string]any{"nome": "Ana Souza", "telefone": "(21) 99876-5432", "numeros": []int{1, 2}}, &r)
	var pub, adm []map[string]any
	call(t, anon, "GET", ts.URL+"/api/boloes/b/apostadores", nil, &pub)
	call(t, admin, "GET", ts.URL+"/api/boloes/b/apostadores", nil, &adm)
	if _, ok := pub[0]["telefone"]; ok {
		t.Errorf("public list shows phone: %v", pub[0])
	}
	if adm[0]["telefone"] != "5521998765432" {
		t.Errorf("admin phone = %v", adm[0]["telefone"])
	}
	var mine struct{ Apostador map[string]any }
	call(t, anon, "GET", ts.URL+"/api/minha-aposta/"+r.Token, nil, &mine)
	if mine.Apostador["telefone"] != "5521998765432" {
		t.Errorf("owner phone = %v", mine.Apostador["telefone"])
	}
}
