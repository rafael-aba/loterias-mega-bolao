package main

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
)

func TestStaticCacheBusting(t *testing.T) {
	site, _ := fs.Sub(webFS, "web")
	h, err := staticHandler(site)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("index cache-control = %q", rec.Header().Get("Cache-Control"))
	}
	m := regexp.MustCompile(`/app\.js\?v=([0-9a-f]{12})`).FindStringSubmatch(rec.Body.String())
	if m == nil {
		t.Fatal("index.html does not reference a versioned app.js")
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/app.js?v="+m[1], nil))
	if rec.Code != 200 || rec.Header().Get("Cache-Control") == "no-cache" {
		t.Errorf("versioned app.js: %d %q", rec.Code, rec.Header().Get("Cache-Control"))
	}
}
