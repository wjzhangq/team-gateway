package server

import (
	"net/http"
	"strconv"

	"team-gateway/internal/store"
)

// adminDecideRequest performs single-level approval of an access request. The
// approver MUST be an admin of the request's service (spec access-request-
// approval). Approval writes an access_binding (with role_id/resource_id);
// rejection records approver + decided_at.
func (s *Server) adminDecideRequest(w http.ResponseWriter, r *http.Request, sess *store.Session) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	ctx := r.Context()
	reqID, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	decision := r.FormValue("decision") // approve | reject

	ar, err := s.db.GetRequest(ctx, reqID)
	if err != nil {
		http.Error(w, "no such request", http.StatusNotFound)
		return
	}

	// Authority: platform admin or admin of THIS service.
	authorized := sess.PlatformAdmin
	if !authorized {
		ok, aerr := s.db.IsServiceAdmin(ctx, ar.ServiceID, sess.Sub)
		authorized = aerr == nil && ok
	}
	if !authorized {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not an admin of this service"})
		return
	}

	switch decision {
	case "approve":
		if err := s.db.DecideRequest(ctx, reqID, store.StatusApproved, sess.Sub); err != nil {
			http.Error(w, "decide failed", http.StatusConflict)
			return
		}
		b := &store.AccessBinding{
			ServiceID:  ar.ServiceID,
			UserSub:    ar.UserSub,
			ResourceID: ar.ResourceID,
			GrantedBy:  sess.Sub,
		}
		// RBAC: attach an explicit role if provided, else the service default.
		if rid, _ := strconv.ParseInt(r.FormValue("role_id"), 10, 64); rid != 0 {
			b.RoleID = &rid
		}
		if _, err := s.db.CreateBinding(ctx, b); err != nil {
			http.Error(w, "grant failed", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "approved"})
	case "reject":
		if err := s.db.DecideRequest(ctx, reqID, store.StatusRejected, sess.Sub); err != nil {
			http.Error(w, "decide failed", http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "rejected"})
	default:
		http.Error(w, "decision must be approve or reject", http.StatusBadRequest)
	}
}
