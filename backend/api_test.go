package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func testServer(t *testing.T) (*httptest.Server, *memStore) {
	cfg := defaultConfig()
	cfg.Admins = []Admin{{Username: "bats", Password: "segredo"}}
	st := newMemStore()
	st.SaveBolao(context.Background(), testBolao("teste", time.Now().Add(-time.Hour), nil))
	s := newServer(cfg, st, newAuth([]byte("0123456789abcdef0123"), cfg.Admins, false))
	mux := http.NewServeMux()
	s.routes(mux)
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	return ts, st
}

func testBolao(id string, start time.Time, end *time.Time) Bolao {
	return Bolao{
		ID: id, Name: "Bolão " + id, NumbersPerPerson: 2, Contribution: 1200, BetPrice: 600, MaxNumbers: 20,
		Pix: Pix{Key: "24556947634", Name: "Bolao", City: "Cidade"}, StartAt: start, EndAt: end,
	}
}

func call(t *testing.T, c *http.Client, method, url string, body any, out any) int {
	t.Helper()
	return callFull(t, c, method, url, nil, body, out)
}

func callH(t *testing.T, c *http.Client, method, url string, headers map[string]string, body any) int {
	t.Helper()
	return callFull(t, c, method, url, headers, body, nil)
}

func callFull(t *testing.T, c *http.Client, method, url string, headers map[string]string, body any, out any) int {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, url, &buf)
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if out != nil {
		json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode
}

func TestOneNumberRegistrationDoesNotCount(t *testing.T) {
	ts, st := testServer(t)
	ctx := context.Background()
	st.CreatePlayer(ctx, Player{ID: "old", BolaoID: "teste", Name: "Antigo", Numbers: []int{7}, Status: StatusCompleto, Token: "t1"})
	st.CreatePlayer(ctx, Player{ID: "new", BolaoID: "teste", Name: "Novo", Numbers: []int{8, 9}, Status: StatusCompleto, Token: "t2"})
	var plan struct {
		Total     int64 `json:"totalCentavos"`
		Completos int   `json:"completos"`
		Count     []int `json:"contagem"`
	}
	call(t, ts.Client(), "GET", ts.URL+"/api/boloes/teste/resumo", nil, &plan)
	if plan.Total != 1200 || plan.Completos != 1 || plan.Count[6] != 0 || plan.Count[7] != 1 {
		t.Errorf("plan = %+v", plan)
	}
	var list []map[string]any
	call(t, ts.Client(), "GET", ts.URL+"/api/boloes/teste/apostadores", nil, &list)
	if list[0]["invalido"] != true || list[1]["invalido"] != nil {
		t.Errorf("list = %v", list)
	}
}

func TestFlow(t *testing.T) {
	ts, _ := testServer(t)
	anon := ts.Client()

	var reg struct{ ID, Token string }
	if code := call(t, anon, "POST", ts.URL+"/api/boloes/teste/apostadores", map[string]any{"nome": "Ana Souza", "telefone": "(11) 91234-5678", "numeros": []int{10, 11}}, &reg); code != 201 {
		t.Fatalf("register = %d", code)
	}
	var other struct{ ID, Token string }
	call(t, anon, "POST", ts.URL+"/api/boloes/teste/apostadores", map[string]any{"nome": "Beto Lima", "telefone": "(11) 91234-5678", "numeros": []int{20, 21}}, &other)

	if code := call(t, anon, "POST", ts.URL+"/api/boloes/teste/apostadores", map[string]any{"nome": "Ana", "telefone": "(11) 91234-5678", "numeros": []int{1, 2}}, nil); code != 400 {
		t.Errorf("first name only = %d", code)
	}
	if code := call(t, anon, "POST", ts.URL+"/api/boloes/teste/apostadores", map[string]any{"nome": "X Y", "telefone": "(11) 91234-5678", "numeros": []int{1, 61}}, nil); code != 400 {
		t.Errorf("invalid register = %d", code)
	}

	for _, bad := range [][]int{{5}, {5, 5}, {1, 2, 3}} {
		if code := call(t, anon, "POST", ts.URL+"/api/boloes/teste/apostadores", map[string]any{"nome": "Zé Silva", "telefone": "(11) 91234-5678", "numeros": bad}, nil); code != 400 {
			t.Errorf("register %v = %d", bad, code)
		}
	}

	// No PIX while pending.
	var me map[string]any
	call(t, anon, "GET", ts.URL+"/api/minha-aposta/"+reg.Token, nil, &me)
	if _, ok := me["pix"]; ok {
		t.Error("pix shown while pendente")
	}

	// Admin endpoints need login.
	if code := call(t, anon, "PATCH", ts.URL+"/api/admin/apostadores/"+reg.ID, map[string]string{"status": "completo"}, nil); code != 401 {
		t.Errorf("anon patch = %d", code)
	}
	if code := call(t, anon, "POST", ts.URL+"/api/admin/login", map[string]string{"usuario": "bats", "senha": "errada"}, nil); code != 401 {
		t.Errorf("bad login = %d", code)
	}

	jar := newJar()
	admin := &http.Client{Jar: jar}
	if code := call(t, admin, "POST", ts.URL+"/api/admin/login", map[string]string{"usuario": "bats", "senha": "segredo"}, nil); code != 200 {
		t.Fatalf("login = %d", code)
	}
	if code := call(t, admin, "PATCH", ts.URL+"/api/admin/apostadores/"+reg.ID, map[string]string{"status": "aguardando_pagamento"}, nil); code != 200 {
		t.Fatalf("approve = %d", code)
	}
	me = nil
	call(t, anon, "GET", ts.URL+"/api/minha-aposta/"+reg.Token, nil, &me)
	if _, ok := me["pix"]; !ok {
		t.Fatal("pix missing after approval")
	}
	res, _ := anon.Get(ts.URL + "/api/minha-aposta/" + reg.Token + "/qrcode.png")
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" {
		t.Errorf("qr = %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	res.Body.Close()

	call(t, admin, "PATCH", ts.URL+"/api/admin/apostadores/"+reg.ID, map[string]string{"status": "completo"}, nil)

	var plan struct {
		Total   int64 `json:"totalCentavos"`
		Apostas []Bet `json:"apostas"`
		Count   []int `json:"contagem"`
	}
	call(t, anon, "GET", ts.URL+"/api/boloes/teste/resumo", nil, &plan)
	if plan.Total != 1200 || len(plan.Apostas) != 2 || plan.Count[9] != 1 || plan.Count[10] != 1 {
		t.Fatalf("plan = %+v", plan)
	}

	// Draw: Beto (pendente) becomes negado and registrations close.
	if code := call(t, admin, "POST", ts.URL+"/api/admin/boloes/teste/sortear", nil, nil); code != 200 {
		t.Fatalf("draw = %d", code)
	}
	var list []map[string]any
	call(t, anon, "GET", ts.URL+"/api/boloes/teste/apostadores", nil, &list)
	if len(list) != 1 {
		t.Errorf("default list should hide negados, got %d", len(list))
	}
	call(t, anon, "GET", ts.URL+"/api/boloes/teste/apostadores?negados=1", nil, &list)
	if len(list) != 2 || list[1]["status"] != "negado" {
		t.Errorf("list with negados = %v", list)
	}
	if _, ok := list[0]["referencia"]; ok {
		t.Error("reference leaked to anonymous list")
	}
	if _, ok := list[0]["token"]; ok {
		t.Error("private token leaked to anonymous list")
	}
	var adminList []map[string]any
	call(t, admin, "GET", ts.URL+"/api/boloes/teste/apostadores", nil, &adminList)
	if adminList[0]["token"] != reg.Token {
		t.Errorf("admin should see the token, got %v", adminList[0]["token"])
	}
	if code := call(t, anon, "POST", ts.URL+"/api/boloes/teste/apostadores", map[string]any{"nome": "Caio Reis", "telefone": "(11) 91234-5678", "numeros": []int{3, 4}}, nil); code != 409 {
		t.Errorf("register after draw = %d", code)
	}

	// Admin can still change status after the draw; the plan recalculates.
	call(t, admin, "PATCH", ts.URL+"/api/admin/apostadores/"+other.ID, map[string]string{"status": "completo"}, nil)
	call(t, anon, "GET", ts.URL+"/api/boloes/teste/resumo", nil, &plan)
	if plan.Total != 2400 || plan.Count[19] != 1 {
		t.Errorf("plan after change = %+v", plan)
	}

	// Delete: admin only, and the plan recalculates.
	if code := call(t, anon, "DELETE", ts.URL+"/api/admin/apostadores/"+other.ID, nil, nil); code != 401 {
		t.Errorf("anon delete = %d", code)
	}
	if code := call(t, admin, "DELETE", ts.URL+"/api/admin/apostadores/"+other.ID, nil, nil); code != 204 {
		t.Fatalf("delete = %d", code)
	}
	if code := call(t, admin, "DELETE", ts.URL+"/api/admin/apostadores/"+other.ID, nil, nil); code != 404 {
		t.Errorf("second delete = %d", code)
	}
	call(t, anon, "GET", ts.URL+"/api/boloes/teste/resumo", nil, &plan)
	if plan.Total != 1200 {
		t.Errorf("plan after delete = %+v", plan)
	}
}
