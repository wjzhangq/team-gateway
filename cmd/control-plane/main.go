// Command control-plane is the team-gateway control plane: the single source
// of truth for routing and access. It serves all /team/* endpoints, renders
// the Caddy config from the registry, and pushes it to the Admin API.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"team-gateway/internal/auth"
	"team-gateway/internal/caddy"
	"team-gateway/internal/config"
	"team-gateway/internal/secret"
	"team-gateway/internal/server"
	"team-gateway/internal/store"
	"team-gateway/internal/token"
)

func main() {
	defer secret.RecoverAndExit()

	log.SetFlags(log.LstdFlags | log.LUTC)

	cfg, err := config.Load()
	if err != nil {
		// Fail fast on any missing/invalid configuration (decision D10).
		log.Fatalf("config: %v", err)
	}

	ctx := context.Background()

	// --- fail-fast dependency checks (D10) ---
	db, err := store.OpenDB(ctx, cfg.PG)
	if err != nil {
		log.Fatalf("startup: %v", err)
	}
	defer db.Close()

	if err := db.Migrate(ctx); err != nil {
		log.Fatalf("migrate: %v", err)
	}

	sessions, err := store.OpenSessions(ctx, cfg.Redis, cfg.Session.TTL)
	if err != nil {
		log.Fatalf("startup: %v", err)
	}
	defer sessions.Close()

	signer, err := token.NewSigner([]byte(cfg.JWT.SigningKeyPEM), cfg.JWT.Exp, cfg.KC.Issuer)
	if err != nil {
		log.Fatalf("jwt: %v", err)
	}

	authn, err := auth.New(ctx, cfg.KC, cfg.Gateway, sessions)
	if err != nil {
		log.Fatalf("startup (keycloak): %v", err)
	}

	renderer := caddy.NewRenderer(db, cfg.Gateway)

	// --- startup reconcile: render once, load once (D1) ---
	// A Caddy that isn't up yet shouldn't block the control plane from serving
	// /team/* (Caddy will pull config on its own restart via our next reconcile
	// trigger), so a failure here is logged, not fatal.
	if err := renderer.Reconcile(ctx); err != nil {
		log.Printf("warning: initial caddy reconcile failed (will retry on next change): %v", err)
	}

	srv := server.New(cfg, db, sessions, authn, signer, renderer)

	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":8000"
	}
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("control-plane listening on %s (kid=%s)", addr, signer.KID())
	if err := httpSrv.ListenAndServe(); err != nil {
		log.Fatalf("http server: %v", err)
	}
}
