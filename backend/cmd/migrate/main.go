package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"

	"turboblog/internal/blog"
)

func main() {
	source := flag.String("sqlite", "", "Existing SQLite file to import into an empty DATABASE_URL destination")
	flag.Parse()
	if *source == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	cfg, err := blog.LoadConfig()
	if err != nil {
		log.Fatal("invalid backend configuration; check .env")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	imported, err := blog.MigrateSQLite(ctx, *source, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	if !imported {
		log.Print("Identical SQLite snapshot already imported; destination unchanged.")
		return
	}
	log.Print("Imported site settings, users, posts and comments. Log in again to start a new session.")
}
