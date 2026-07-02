package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"team-gateway/internal/store"
)

// handleAuthz is the forward_auth decision endpoint. It resolves the target
// service, checks the session, consults access_binding, and either allows
// (injecting headers + JWT) or splits by Accept. It is NEVER behind
// forward_auth itself (would loop). Non-2xx is passed through by Caddy.
//
// Decision chain (design D7):
//
//	resolve service → 404 if none
//	session → not logged in: html 302 login / api 401
//	binding → none: html request-access / api 403
//	allow  → 200 + Authorization + X-Auth-User/Admin/Request-Id (+ X-Svc-Roles rbac)
func (s *Server) handleAuthz(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	start := time.Now()

	svc, err := s.resolveService(ctx, r)
	if errors.Is(err, store.ErrNotFound) {
		http.Error(w, "no such service", http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, "resolve error", http.StatusServiceUnavailable)
		return
	}

	// Session check. Distinguish store-down (503, fail-closed) from
	// not-logged-in (401 / login redirect) per decision D10.
	sess, err := s.auth.Session(ctx, r)
	if errors.Is(err, store.ErrSessionStoreDown) {
		http.Error(w, "session store unavailable", http.StatusServiceUnavailable)
		return
	}
	if errors.Is(err, store.ErrSessionNotFound) || sess == nil {
		if wantsHTML(r) {
			http.Redirect(w, r, s.loginURL(r), http.StatusFound)
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}

	// Resource id (level-2 services carry it in the query).
	var resourceID *string
	if svc.ScopeLevel == 2 {
		if rid := originalQueryParam(r, "resource_id"); rid != "" {
			resourceID = &rid
		}
	}

	binding, err := s.db.EffectiveBinding(ctx, svc.ID, sess.Sub, resourceID)
	if errors.Is(err, store.ErrNotFound) {
		s.denyNoAccess(w, r, svc.ID)
		return
	}
	if err != nil {
		http.Error(w, "authz error", http.StatusServiceUnavailable)
		return
	}

	// Allowed. Compute admin flag + roles, sign JWT, inject headers.
	isAdmin := sess.PlatformAdmin
	if !isAdmin {
		if ok, aerr := s.db.IsServiceAdmin(ctx, svc.ID, sess.Sub); aerr == nil && ok {
			isAdmin = true
		}
	}

	roles := ""
	if svc.PermMode == store.PermModeRBAC && binding.RoleID != nil {
		if role, rerr := s.db.GetRole(ctx, *binding.RoleID); rerr == nil {
			roles = fmt.Sprintf("%s:%d", role.Name, role.PermBits)
		}
	}

	requestID := r.Header.Get("X-Request-Id")
	if requestID == "" {
		requestID = newRequestID()
	}

	jwtStr, _, err := s.signer.Sign(sess.Sub, strconv.FormatInt(svc.ID, 10), roles, requestID)
	if err != nil {
		http.Error(w, "sign error", http.StatusInternalServerError)
		return
	}

	h := w.Header()
	h.Set("Authorization", "Bearer "+jwtStr)
	h.Set("X-Auth-User", sess.Sub)
	h.Set("X-Auth-Admin", strconv.FormatBool(isAdmin))
	h.Set("X-Request-Id", requestID)
	// Delegate mode injects identity only, no fine-grained roles (spec).
	if svc.PermMode == store.PermModeRBAC {
		h.Set("X-Svc-Roles", roles)
	}
	w.WriteHeader(http.StatusOK)

	// Access log for the gateway-traversing request (spec audit-logging §9.1).
	// forward_auth only sees the request, never the upstream status/latency, so
	// we record what the decision path knows: who/what/when + the authz latency.
	// Written asynchronously off a background context so it neither adds latency
	// to the hot path nor gets cancelled when this response returns.
	s.logAccess(sess.Sub, svc.ID, r, requestID, time.Since(start))
}

// logAccess writes one access_log row without blocking the caller.
func (s *Server) logAccess(sub string, serviceID int64, r *http.Request, requestID string, latency time.Duration) {
	method := r.Header.Get("X-Forwarded-Method")
	if method == "" {
		method = r.Method
	}
	path := r.Header.Get("X-Forwarded-Uri")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.db.InsertAccessLog(ctx, &store.AccessLog{
			UserSub:   sub,
			ServiceID: serviceID,
			Method:    method,
			Path:      path,
			Status:    http.StatusOK,
			LatencyMS: int(latency.Milliseconds()),
			RequestID: requestID,
		})
	}()
}

// denyNoAccess splits logged-in-but-unauthorized by Accept.
func (s *Server) denyNoAccess(w http.ResponseWriter, r *http.Request, serviceID int64) {
	if wantsHTML(r) {
		u := fmt.Sprintf("/%s/request-access?service=%d", s.cfg.Gateway.ReservedPrefix, serviceID)
		http.Redirect(w, r, u, http.StatusFound)
		return
	}
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
}

// resolveService parses the target service from forward_auth headers:
// domain mode reads X-Forwarded-Host; path mode reads X-Forwarded-Uri prefix.
func (s *Server) resolveService(ctx context.Context, r *http.Request) (*store.Service, error) {
	host := r.Header.Get("X-Forwarded-Host")
	if host != "" && isSubdomainOf(host, s.cfg.Gateway.BaseDomain) {
		return s.db.ActiveServiceByKey(ctx, store.ModeDomain, host)
	}
	uri := r.Header.Get("X-Forwarded-Uri")
	if uri == "" {
		uri = r.Header.Get("X-Forwarded-URI")
	}
	slug := firstPathSegment(uri)
	if slug == "" || slug == s.cfg.Gateway.ReservedPrefix {
		return nil, store.ErrNotFound
	}
	return s.db.ActiveServiceByKey(ctx, store.ModePath, slug)
}

func (s *Server) loginURL(r *http.Request) string {
	orig := r.Header.Get("X-Forwarded-Uri")
	return fmt.Sprintf("/%s/login?return=%s", s.cfg.Gateway.ReservedPrefix, orig)
}

// originalQueryParam extracts a query param from the ORIGINAL request URI
// (X-Forwarded-Uri), since forward_auth calls /team/authz without the query.
func originalQueryParam(r *http.Request, name string) string {
	uri := r.Header.Get("X-Forwarded-Uri")
	q := ""
	if i := strings.IndexByte(uri, '?'); i >= 0 {
		q = uri[i+1:]
	}
	for _, kv := range strings.Split(q, "&") {
		if kv == "" {
			continue
		}
		k, v, _ := strings.Cut(kv, "=")
		if k == name {
			return v
		}
	}
	return ""
}

func firstPathSegment(uri string) string {
	if i := strings.IndexByte(uri, '?'); i >= 0 {
		uri = uri[:i]
	}
	uri = strings.TrimPrefix(uri, "/")
	if i := strings.IndexByte(uri, '/'); i >= 0 {
		return uri[:i]
	}
	return uri
}

func isSubdomainOf(host, base string) bool {
	return host != base && strings.HasSuffix(host, "."+base)
}

// handleTLSCheck is the on-demand TLS ask gate. Active domain services get 2xx
// (allow cert), everything else 4xx (refuse). Constant-time-ish DB lookup, no
// DNS/network calls (spec caddy-config-sync).
func (s *Server) handleTLSCheck(w http.ResponseWriter, r *http.Request) {
	domain := r.URL.Query().Get("domain")
	if domain == "" || !isSubdomainOf(domain, s.cfg.Gateway.BaseDomain) {
		http.Error(w, "not allowed", http.StatusForbidden)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2e9)
	defer cancel()
	_, err := s.db.ActiveServiceByKey(ctx, store.ModeDomain, domain)
	if err != nil {
		http.Error(w, "not registered", http.StatusForbidden)
		return
	}
	w.WriteHeader(http.StatusOK)
}
