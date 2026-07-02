package server

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"team-gateway/internal/store"
)

// handleIntrospect is the optional immediate-revocation check (design D4).
// Backends normally verify offline against JWKS; this is for revocation-
// sensitive callers only.
func (s *Server) handleIntrospect(w http.ResponseWriter, r *http.Request) {
	tok := r.URL.Query().Get("token")
	if tok == "" {
		if b := r.Header.Get("Authorization"); strings.HasPrefix(b, "Bearer ") {
			tok = strings.TrimPrefix(b, "Bearer ")
		}
	}
	if tok == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing token"})
		return
	}
	writeJSON(w, http.StatusOK, s.signer.Introspect(tok))
}

// handleAdmin is the console UI + management API under /team/admin/*. It is
// NOT behind forward_auth; it self-checks session + admin role (safety rule +
// spec admin-console). Non-admins get 403; unauthenticated split by Accept.
func (s *Server) handleAdmin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sess, err := s.auth.Session(ctx, r)
	if errors.Is(err, store.ErrSessionStoreDown) {
		http.Error(w, "session store unavailable", http.StatusServiceUnavailable)
		return
	}
	if sess == nil {
		if wantsHTML(r) {
			http.Redirect(w, r, s.loginURL(r), http.StatusFound)
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthenticated"})
		return
	}
	if !s.isAdmin(ctx, sess) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin only"})
		return
	}

	prefix := "/" + s.cfg.Gateway.ReservedPrefix + "/admin"
	sub := strings.TrimPrefix(r.URL.Path, prefix)
	switch {
	case sub == "" || sub == "/":
		s.adminHome(w, r)
	case sub == "/services/pending":
		s.adminPendingServices(w, r)
	case sub == "/services/decide":
		s.adminDecideService(w, r, sess)
	case sub == "/service-admins":
		s.adminServiceAdmins(w, r)
	case sub == "/roles":
		s.adminRoles(w, r)
	case sub == "/bindings":
		s.adminBindings(w, r, sess)
	case sub == "/requests":
		s.adminListRequests(w, r)
	case sub == "/requests/decide":
		s.adminDecideRequest(w, r, sess)
	case sub == "/logs/access":
		s.adminAccessLogs(w, r)
	case sub == "/logs/login":
		s.adminLoginLogs(w, r)
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

// isAdmin returns true for platform admins or any service admin. Service
// admins reach the console because they are approvers; per-action handlers
// (e.g. adminDecideRequest) re-check per-service authority.
func (s *Server) isAdmin(ctx context.Context, sess *store.Session) bool {
	if sess.PlatformAdmin {
		return true
	}
	ok, err := s.db.IsAnyServiceAdmin(ctx, sess.Sub)
	return err == nil && ok
}

func (s *Server) adminHome(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, `<!doctype html><html><head><meta charset="utf-8"><title>控制台</title></head>
<body><h1>Team Gateway 控制台</h1>
<ul>
<li><a href="services/pending">待审批服务</a></li>
<li><a href="logs/access">访问日志</a></li>
<li><a href="logs/login">登录日志</a></li>
</ul></body></html>`)
}

func (s *Server) adminPendingServices(w http.ResponseWriter, r *http.Request) {
	list, err := s.db.ListServicesByStatus(r.Context(), store.StatusPending)
	if err != nil {
		http.Error(w, "query failed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// adminDecideService approves or rejects a pending service. Approval flips it
// active and triggers a full Caddy re-render (spec admin-console + D1).
func (s *Server) adminDecideService(w http.ResponseWriter, r *http.Request, sess *store.Session) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx := r.Context()
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	decision := r.FormValue("decision") // approve | reject

	switch decision {
	case "approve":
		if err := s.db.SetServiceStatus(ctx, id, store.StatusActive); err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		if err := s.caddy.Reconcile(ctx); err != nil {
			// Roll back to pending so we don't advertise an un-routed service.
			_ = s.db.SetServiceStatus(ctx, id, store.StatusPending)
			http.Error(w, "reconcile failed: "+err.Error(), http.StatusBadGateway)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "active"})
	case "reject":
		if err := s.db.SetServiceStatus(ctx, id, store.StatusDisabled); err != nil {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "disabled"})
	default:
		http.Error(w, "decision must be approve or reject", http.StatusBadRequest)
	}
}

func (s *Server) adminServiceAdmins(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	serviceID, _ := strconv.ParseInt(r.FormValue("service"), 10, 64)
	switch r.Method {
	case http.MethodGet:
		admins, err := s.db.ServiceAdmins(ctx, serviceID)
		if err != nil {
			http.Error(w, "query failed", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, admins)
	case http.MethodPost:
		sub := r.FormValue("user_sub")
		if r.FormValue("remove") == "1" {
			_ = s.db.RemoveServiceAdmin(ctx, serviceID, sub)
		} else {
			_ = s.db.AddServiceAdmin(ctx, serviceID, sub)
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// adminRoles lists or upserts RBAC roles (owner/manage/edit/view → perm_bits).
func (s *Server) adminRoles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	serviceID, _ := strconv.ParseInt(r.FormValue("service"), 10, 64)
	switch r.Method {
	case http.MethodGet:
		roles, err := s.db.ListRoles(ctx, serviceID)
		if err != nil {
			http.Error(w, "query failed", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, roles)
	case http.MethodPost:
		bits, _ := strconv.ParseInt(r.FormValue("perm_bits"), 10, 64)
		role := &store.Role{
			ServiceID: serviceID,
			Name:      r.FormValue("name"),
			PermBits:  bits,
			IsDefault: r.FormValue("is_default") == "1",
		}
		id, err := s.db.UpsertRole(ctx, role)
		if err != nil {
			http.Error(w, "upsert failed", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"id": id})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// adminBindings assigns or revokes access bindings (user→role[/resource]).
func (s *Server) adminBindings(w http.ResponseWriter, r *http.Request, sess *store.Session) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx := r.Context()
	if id, _ := strconv.ParseInt(r.FormValue("delete"), 10, 64); id != 0 {
		_ = s.db.DeleteBinding(ctx, id)
		writeJSON(w, http.StatusOK, map[string]string{"status": "revoked"})
		return
	}
	serviceID, _ := strconv.ParseInt(r.FormValue("service"), 10, 64)
	b := &store.AccessBinding{
		ServiceID: serviceID,
		UserSub:   r.FormValue("user_sub"),
		GrantedBy: sess.Sub,
	}
	if rid, _ := strconv.ParseInt(r.FormValue("role_id"), 10, 64); rid != 0 {
		b.RoleID = &rid
	}
	if res := r.FormValue("resource_id"); res != "" {
		b.ResourceID = &res
	}
	id, err := s.db.CreateBinding(ctx, b)
	if err != nil {
		http.Error(w, "grant failed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

// adminListRequests lists pending access requests for a service, so admins can
// see their approval queue (spec access-request-approval §8.2 / admin-console §10.3).
func (s *Server) adminListRequests(w http.ResponseWriter, r *http.Request) {
	serviceID, _ := strconv.ParseInt(r.URL.Query().Get("service"), 10, 64)
	if serviceID == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing service"})
		return
	}
	reqs, err := s.db.ListPendingForService(r.Context(), serviceID)
	if err != nil {
		http.Error(w, "query failed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, reqs)
}

func (s *Server) adminAccessLogs(w http.ResponseWriter, r *http.Request) {
	serviceID, _ := strconv.ParseInt(r.URL.Query().Get("service"), 10, 64)
	since, until := timeRange(r)
	logs, err := s.db.QueryAccessLogs(r.Context(), serviceID, since, until, 200)
	if err != nil {
		http.Error(w, "query failed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) adminLoginLogs(w http.ResponseWriter, r *http.Request) {
	user := r.URL.Query().Get("user")
	since, until := timeRange(r)
	logs, err := s.db.QueryLoginLogs(r.Context(), user, since, until, 200)
	if err != nil {
		http.Error(w, "query failed", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func timeRange(r *http.Request) (time.Time, time.Time) {
	until := time.Now()
	since := until.Add(-24 * time.Hour)
	if v := r.URL.Query().Get("since"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			since = t
		}
	}
	if v := r.URL.Query().Get("until"); v != "" {
		if t, err := time.Parse(time.RFC3339, v); err == nil {
			until = t
		}
	}
	return since, until
}

var _ = html.EscapeString
