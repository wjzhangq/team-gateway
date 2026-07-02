package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"team-gateway/internal/store"
)

var slugRe = regexp.MustCompile(`^[a-z][a-z0-9-]{1,30}$`)

// reservedWords cannot be used as slugs (the reserved prefix is added dynamically).
var reservedWords = map[string]struct{}{
	"api": {}, "static": {}, "admin": {},
}

// registerReq is the service registration payload.
type registerReq struct {
	Name         string `json:"name"`
	Mode         string `json:"mode"`      // path | domain
	MatchKey     string `json:"match_key"` // slug | subdomain
	UpstreamURL  string `json:"upstream_url"`
	PermMode     string `json:"perm_mode"`   // rbac | delegate
	ScopeLevel   int16  `json:"scope_level"` // 1 | 2
	AdminPageURL string `json:"admin_page_url"`
	BackendKind  string `json:"backend_kind"`
	OwnerSub     string `json:"owner_sub"`
}

// handleRegister accepts a registration and stores it as pending (spec
// service-registry). Business containers do not self-attach; the control
// plane is the source of truth.
func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req registerReq
	if err := decodeJSON(r, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
		return
	}

	// Required fields.
	var missing []string
	if req.Name == "" {
		missing = append(missing, "name")
	}
	if req.Mode == "" {
		missing = append(missing, "mode")
	}
	if req.MatchKey == "" {
		missing = append(missing, "match_key")
	}
	if req.UpstreamURL == "" {
		missing = append(missing, "upstream_url")
	}
	if req.PermMode == "" {
		missing = append(missing, "perm_mode")
	}
	if len(missing) > 0 {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "missing fields", "fields": missing})
		return
	}

	if req.Mode != store.ModePath && req.Mode != store.ModeDomain {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "mode must be path or domain"})
		return
	}
	if req.PermMode != store.PermModeRBAC && req.PermMode != store.PermModeDelegate {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "perm_mode must be rbac or delegate"})
		return
	}
	if req.ScopeLevel == 0 {
		req.ScopeLevel = 1
	}
	if req.BackendKind == "" {
		req.BackendKind = "http"
	}

	ctx := r.Context()
	if err := s.validateMatchKey(ctx, req.Mode, req.MatchKey); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}

	svc := &store.Service{
		Name:         req.Name,
		Mode:         req.Mode,
		MatchKey:     req.MatchKey,
		UpstreamURL:  req.UpstreamURL,
		BackendKind:  req.BackendKind,
		PermMode:     req.PermMode,
		ScopeLevel:   req.ScopeLevel,
		AdminPageURL: req.AdminPageURL,
		OwnerSub:     req.OwnerSub,
	}
	id, err := s.db.CreateService(ctx, svc)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "create failed"})
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id, "status": store.StatusPending})
}

// validateMatchKey enforces slug rules (path) or subdomain rules (domain), and
// active-uniqueness for both (spec service-registry).
func (s *Server) validateMatchKey(ctx context.Context, mode, key string) error {
	switch mode {
	case store.ModePath:
		if key == s.cfg.Gateway.ReservedPrefix {
			return fmt.Errorf("slug %q is reserved", key)
		}
		if _, bad := reservedWords[key]; bad {
			return fmt.Errorf("slug %q is a reserved word", key)
		}
		if !slugRe.MatchString(key) {
			return fmt.Errorf("slug must match ^[a-z][a-z0-9-]{1,30}$")
		}
	case store.ModeDomain:
		if !isSubdomainOf(key, s.cfg.Gateway.BaseDomain) {
			return fmt.Errorf("subdomain must be under %s", s.cfg.Gateway.BaseDomain)
		}
	}
	taken, err := s.db.KeyTaken(ctx, mode, key)
	if err != nil {
		return fmt.Errorf("uniqueness check failed")
	}
	if taken {
		return fmt.Errorf("%q already in use by an active service", key)
	}
	return nil
}

func decodeJSON(r *http.Request, v any) error {
	if ct := r.Header.Get("Content-Type"); ct != "" && !strings.HasPrefix(ct, "application/json") {
		return fmt.Errorf("expected application/json")
	}
	return jsonDecode(r, v)
}

func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var _ = context.Background
