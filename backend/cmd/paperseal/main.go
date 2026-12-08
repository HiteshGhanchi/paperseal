// Command paperseal runs the PaperSeal backend API.
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/paperseal/backend/internal/api"
	"github.com/paperseal/backend/internal/blob"
	"github.com/paperseal/backend/internal/config"
	"github.com/paperseal/backend/internal/ledger"
	"github.com/paperseal/backend/internal/ledger/dev"
	"github.com/paperseal/backend/internal/ledger/fabric"
	"github.com/paperseal/backend/internal/seed"
	"github.com/paperseal/backend/internal/service"
	"github.com/paperseal/backend/internal/store"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	db, err := store.OpenURL(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("postgres: %v (is `make dev-up` running?)", err)
	}
	defer db.Close()
	if err := seed.EnsureUsers(ctx, db); err != nil {
		log.Fatalf("seed users: %v", err)
	}
	bs, err := blob.NewMinio(ctx, cfg.MinioEndpoint, cfg.MinioAccessKey, cfg.MinioSecretKey, cfg.MinioBucket, cfg.MinioSSL)
	if err != nil {
		log.Fatalf("minio: %v", err)
	}

	var l ledger.Ledger
	switch cfg.Mode {
	case "dev":
		l, err = dev.New(ctx, db)
	case "fabric":
		l, err = fabric.New(cfg.FabricIDDir, cfg.FabricChannel, cfg.FabricCC)
	}
	if err != nil {
		log.Fatalf("ledger (%s): %v", cfg.Mode, err)
	}
	defer l.Close()

	svc := &service.Service{DB: db, Blob: bs, Ledger: l, MasterKey: cfg.MasterKey}
	app := api.New(&api.Server{Svc: svc, JWTSecret: cfg.JWTSecret}, api.Options{FrontendDir: cfg.FrontendDir, SampleDir: cfg.SampleDir})

	go func() {
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
		<-sig
		_ = app.ShutdownWithTimeout(5 * time.Second)
	}()
	log.Printf("PaperSeal backend (%s ledger) listening on %s", l.Mode(), cfg.HTTPAddr)
	if err := app.Listen(cfg.HTTPAddr); err != nil {
		log.Fatal(err)
	}
}
