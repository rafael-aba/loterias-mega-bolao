package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"strings"
)

// staticHandler serves the embedded site. index.html is never cached and
// points at app.js/style.css with a content hash, so browsers and proxies
// like Cloudflare always pick up a new version after a deploy.
func staticHandler(site fs.FS) (http.Handler, error) {
	h := sha256.New()
	for _, name := range []string{"app.js", "style.css"} {
		b, err := fs.ReadFile(site, name)
		if err != nil {
			return nil, err
		}
		h.Write(b)
	}
	version := hex.EncodeToString(h.Sum(nil))[:12]

	raw, err := fs.ReadFile(site, "index.html")
	if err != nil {
		return nil, err
	}
	index := strings.NewReplacer(
		`src="/app.js"`, `src="/app.js?v=`+version+`"`,
		`href="/style.css"`, `href="/style.css?v=`+version+`"`,
	).Replace(string(raw))

	files := http.FileServerFS(site)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/" || r.URL.Path == "/index.html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Write([]byte(index))
		case r.URL.Query().Get("v") == version:
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			files.ServeHTTP(w, r)
		default:
			w.Header().Set("Cache-Control", "no-cache")
			files.ServeHTTP(w, r)
		}
	}), nil
}
