package main

import (
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"time"
)

//go:embed web
var webFS embed.FS

func main() {
	hash := flag.String("hash-password", "", "imprime o hash bcrypt de uma senha para usar em password_hash")
	memory := flag.Bool("memory", false, "usa armazenamento em memória (apenas para testes locais)")
	flag.Parse()
	if *hash != "" {
		h, err := hashPassword(*hash)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(h)
		return
	}

	path := os.Getenv("CONFIG_PATH")
	if path == "" {
		path = "/config/config.yaml"
	}
	cfg, err := loadConfig(path)
	if err != nil {
		log.Fatal(err)
	}

	secret := []byte(cfg.SessionSecret)
	if len(secret) < 16 {
		log.Print("aviso: session_secret ausente ou curto; usando um aleatório (logins expiram ao reiniciar)")
		secret = []byte(randomHex(32))
	}

	var store Store
	if *memory {
		store = newMemStore()
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		store, err = newMongoStore(ctx, cfg.Mongo.URI, cfg.Mongo.Database)
		cancel()
		if err != nil {
			log.Fatalf("conectando ao MongoDB: %v", err)
		}
	}

	if def, ok := cfg.legacyBolao(time.Now()); ok {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		created, err := store.Migrate(ctx, def)
		cancel()
		if err != nil {
			log.Fatalf("migrando o bolão antigo: %v", err)
		}
		if created {
			log.Printf("bolão %q criado a partir da configuração antiga (pix/bolao); edite-o pelo site", def.ID)
		}
	}

	s := newServer(cfg, store, newAuth(secret, cfg.Admins, os.Getenv("COOKIE_SECURE") == "1"))

	// Close and draw bolões whose end date passed, even if nobody visits.
	go func() {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			s.closeDue(ctx)
			cancel()
			time.Sleep(20 * time.Second)
		}
	}()
	mux := http.NewServeMux()
	s.routes(mux)
	site, _ := fs.Sub(webFS, "web")
	static, err := staticHandler(site)
	if err != nil {
		log.Fatal(err)
	}
	mux.Handle("GET /", static)

	srv := &http.Server{Addr: cfg.Listen, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Printf("ouvindo em %s", cfg.Listen)
	log.Fatal(srv.ListenAndServe())
}
