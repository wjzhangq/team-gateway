package server

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"strconv"

	"team-gateway/internal/store"
)

// handleRequestAccess serves the access request page (GET) and submission
// (POST). Login is required; a duplicate pending request is rejected (spec
// access-request-approval). This endpoint is never behind forward_auth.
func (s *Server) handleRequestAccess(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sess, err := s.auth.Session(ctx, r)
	if errors.Is(err, store.ErrSessionStoreDown) {
		http.Error(w, "session store unavailable", http.StatusServiceUnavailable)
		return
	}
	if sess == nil {
		http.Redirect(w, r, s.loginURL(r), http.StatusFound)
		return
	}

	serviceID, _ := strconv.ParseInt(r.FormValue("service"), 10, 64)
	if serviceID == 0 {
		http.Error(w, "missing service", http.StatusBadRequest)
		return
	}
	svc, err := s.db.GetService(ctx, serviceID)
	if err != nil {
		http.Error(w, "no such service", http.StatusNotFound)
		return
	}

	switch r.Method {
	case http.MethodGet:
		s.renderRequestForm(w, svc)
	case http.MethodPost:
		s.submitRequest(w, r, sess, svc)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) renderRequestForm(w http.ResponseWriter, svc *store.Service) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"><title>申请访问</title></head>
<body>
<h1>申请访问：%s</h1>
<form method="POST" action="/%s/request-access">
  <input type="hidden" name="service" value="%d">
  <p><label>资源 ID（二级服务可填）：<input name="resource_id"></label></p>
  <p><label>理由：<br><textarea name="reason" rows="4" cols="50"></textarea></label></p>
  <p><button type="submit">提交申请</button></p>
</form>
</body></html>`, html.EscapeString(svc.Name), s.cfg.Gateway.ReservedPrefix, svc.ID)
}

func (s *Server) submitRequest(w http.ResponseWriter, r *http.Request, sess *store.Session, svc *store.Service) {
	ctx := r.Context()
	var resourceID *string
	if rid := r.FormValue("resource_id"); rid != "" {
		resourceID = &rid
	}
	req := &store.AccessRequest{
		ServiceID:  svc.ID,
		UserSub:    sess.Sub,
		ResourceID: resourceID,
		Reason:     r.FormValue("reason"),
	}
	_, err := s.db.CreateRequest(ctx, req)
	if errors.Is(err, store.ErrDuplicatePending) {
		s.msgPage(w, http.StatusConflict, "你已有一条待审批的申请，请耐心等待。")
		return
	}
	if err != nil {
		http.Error(w, "submit failed", http.StatusInternalServerError)
		return
	}
	// Routed to the service admins for single-level approval (spec).
	s.msgPage(w, http.StatusOK, "申请已提交，已转交服务管理员审批。")
}

func (s *Server) msgPage(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><html><head><meta charset="utf-8"></head><body><p>%s</p></body></html>`, html.EscapeString(msg))
}
