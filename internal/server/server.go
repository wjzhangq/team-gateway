// Package server hosts all /team/* endpoints and the Caddy Admin client glue.
package server

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"team-gateway/internal/auth"
	"team-gateway/internal/caddy"
	"team-gateway/internal/config"
	"team-gateway/internal/store"
	"team-gateway/internal/token"
)

// Server wires dependencies for the control-plane HTTP handlers.
type Server struct {
	cfg    *config.Config
	db     *store.DB
	sess   *store.Sessions
	auth   *auth.Authenticator
	signer *token.Signer
	caddy  *caddy.Renderer
}

// New constructs the server.
func New(cfg *config.Config, db *store.DB, sess *store.Sessions, a *auth.Authenticator, signer *token.Signer, renderer *caddy.Renderer) *Server {
	return &Server{cfg: cfg, db: db, sess: sess, auth: a, signer: signer, caddy: renderer}
}

// Routes builds the /team/* mux. Reserved endpoints never sit behind
// forward_auth (safety rule): the gateway proxies /team/* straight here.
func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()

	// Auth endpoints (no forward_auth).
	mux.HandleFunc("/team/login", s.handleLogin)
	mux.HandleFunc("/team/callback", s.handleCallback)
	mux.HandleFunc("/team/logout", s.handleLogout)

	// Backend verification.
	mux.HandleFunc("/team/jwks", s.handleJWKS)
	mux.HandleFunc("/team/introspect", s.handleIntrospect)

	// Data-plane control endpoints.
	mux.HandleFunc("/team/authz", s.handleAuthz)
	mux.HandleFunc("/team/tls-check", s.handleTLSCheck)

	// User-facing access request.
	mux.HandleFunc("/team/request-access", s.handleRequestAccess)

	// Registration (service self-registration API).
	mux.HandleFunc("/team/register", s.handleRegister)

	// Admin console + API (self-checks session + admin).
	mux.HandleFunc("/team/admin/", s.handleAdmin)

	// Health.
	mux.HandleFunc("/team/healthz", s.handleHealthz)

	return mux
}

// --- helpers ---

// wantsHTML reports whether the client prefers HTML (browser) vs API.
// This drives the Accept-based split across authz / request-access (spec).
func wantsHTML(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/html")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// jsonDecode decodes a request body into v, rejecting unknown fields.
func jsonDecode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.IndexByte(xff, ','); i >= 0 {
			return strings.TrimSpace(xff[:i])
		}
		return strings.TrimSpace(xff)
	}
	host := r.RemoteAddr
	if i := strings.LastIndexByte(host, ':'); i >= 0 {
		host = host[:i]
	}
	return host
}

// handleHealthz probes Postgres + Redis; either down => unhealthy (spec
// runtime-config), so orchestration can pull it from rotation.
func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2e9)
	defer cancel()
	if err := s.db.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unhealthy", "component": "postgres"})
		return
	}
	if err := s.sess.Ping(ctx); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unhealthy", "component": "redis"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	s.auth.StartLogin(w, r, r.URL.Query().Get("return"))
}

func (s *Server) handleCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sess, returnTo, err := s.auth.Complete(ctx, r)
	if err != nil {
		_ = s.db.InsertLoginLog(ctx, &store.LoginLog{
			IP: clientIP(r), UA: r.UserAgent(), Result: "failure",
		})
		http.Error(w, "login failed", http.StatusUnauthorized)
		return
	}
	if err := s.auth.Persist(ctx, w, sess); err != nil {
		// Redis down during login → fail closed with 503.
		http.Error(w, "session store unavailable", http.StatusServiceUnavailable)
		return
	}
	_ = s.db.InsertLoginLog(ctx, &store.LoginLog{
		UserSub: sess.Sub, IP: clientIP(r), UA: r.UserAgent(), IDP: sess.IDP, Result: "success",
	})
	if returnTo == "" {
		returnTo = "/"
	}
	http.Redirect(w, r, returnTo, http.StatusFound)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.auth.Logout(r.Context(), w, r)
	redirect := r.URL.Query().Get("return")
	if redirect == "" {
		redirect = "/"
	}
	http.Redirect(w, r, s.auth.LogoutURL(redirect), http.StatusFound)
}

func (s *Server) handleJWKS(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.signer.JWKS())
}

var _ = log.Println
