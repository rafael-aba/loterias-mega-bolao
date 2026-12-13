package main

import (
	"net/http"
	"testing"
	"time"
)

func TestLimiterWindow(t *testing.T) {
	now := time.Unix(1000, 0)
	l := newLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	if !l.Allow("a") || !l.Allow("a") || l.Allow("a") {
		t.Fatal("expected 2 allowed then blocked")
	}
	if !l.Allow("b") {
		t.Error("other key should be allowed")
	}
	now = now.Add(time.Minute)
	if !l.Allow("a") {
		t.Error("should be allowed after the window")
	}
}

func TestRegistrationLimit(t *testing.T) {
	ts, _ := testServer(t)
	c := ts.Client()
	for i := 0; i < 10; i++ {
		if code := callIP(t, c, "POST", ts.URL+"/api/boloes/teste/apostadores", "1.2.3.4", map[string]any{"nome": "Pessoa Teste", "telefone": "(11) 91234-5678", "numeros": []int{1, 2}}); code != 201 {
			t.Fatalf("register %d = %d", i, code)
		}
	}
	if code := callIP(t, c, "POST", ts.URL+"/api/boloes/teste/apostadores", "1.2.3.4", map[string]any{"nome": "Pessoa Teste", "telefone": "(11) 91234-5678", "numeros": []int{1, 2}}); code != 429 {
		t.Errorf("11th register = %d, want 429", code)
	}
	if code := callIP(t, c, "POST", ts.URL+"/api/boloes/teste/apostadores", "5.6.7.8", map[string]any{"nome": "Outra Pessoa", "telefone": "(11) 91234-5678", "numeros": []int{1, 2}}); code != 201 {
		t.Errorf("other IP = %d", code)
	}
}

func TestLoginLockout(t *testing.T) {
	ts, _ := testServer(t)
	c := ts.Client()
	for i := 0; i < 5; i++ {
		if code := callIP(t, c, "POST", ts.URL+"/api/admin/login", "9.9.9.9", map[string]string{"usuario": "bats", "senha": "errada"}); code != 401 {
			t.Fatalf("attempt %d = %d", i, code)
		}
	}
	// Even the right password is refused while blocked.
	if code := callIP(t, c, "POST", ts.URL+"/api/admin/login", "9.9.9.9", map[string]string{"usuario": "bats", "senha": "segredo"}); code != 429 {
		t.Errorf("blocked login = %d, want 429", code)
	}
	if code := callIP(t, c, "POST", ts.URL+"/api/admin/login", "8.8.8.8", map[string]string{"usuario": "bats", "senha": "segredo"}); code != 200 {
		t.Errorf("other IP login = %d", code)
	}
}

func callIP(t *testing.T, c *http.Client, method, url, ip string, body any) int {
	t.Helper()
	return callH(t, c, method, url, map[string]string{"CF-Connecting-IP": ip}, body)
}
