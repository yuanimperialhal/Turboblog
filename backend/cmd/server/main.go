package main

import (
	"log"
	"net/http"
	"time"

	"turboblog/internal/blog"
)

func main() {
	cfg, err := blog.LoadConfig()
	if err != nil {
		log.Fatal(err)
	}
	app, err := blog.New(cfg)
	if err != nil {
		if cfg.DatabaseURL != "" {
			log.Fatal("PostgreSQL startup failed; check DATABASE_URL, database availability, schema permissions and pgvector settings")
		}
		log.Fatal("SQLite startup failed; check SQLITE_FILE, schema compatibility and SEED_DATA_FILE")
	}
	defer app.Close()
	srv := &http.Server{Addr: cfg.Address, Handler: app, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: time.Minute, WriteTimeout: cfg.AITimeout + cfg.RAG.Timeout + 30*time.Second}
	log.Printf("Turbo Blog listening on %s", cfg.Address)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
