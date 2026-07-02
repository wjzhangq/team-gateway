package store

import (
	"time"
)

// Perm bit constants for RBAC roles (design D5).
const (
	PermView   int64 = 0b0001 // 1
	PermEdit   int64 = 0b0011 // 3  (implies view)
	PermManage int64 = 0b0111 // 7  (implies edit)
	PermOwner  int64 = 0b1111 // 15 (all)
)

// Service modes and permission modes.
const (
	ModePath   = "path"
	ModeDomain = "domain"

	PermModeRBAC     = "rbac"
	PermModeDelegate = "delegate"

	StatusPending  = "pending"
	StatusActive   = "active"
	StatusDisabled = "disabled"

	// access_request states.
	StatusApproved = "approved"
	StatusRejected = "rejected"
)

// Service is a registered upstream — the single source of truth for routing
// and access (design D6).
type Service struct {
	ID           int64
	Name         string
	Mode         string // path | domain
	MatchKey     string // slug or subdomain
	UpstreamURL  string
	BackendKind  string
	PermMode     string // rbac | delegate
	ScopeLevel   int16  // 1 = service-level, 2 = resource-level
	AdminPageURL string // delegate deep-link
	Status       string // pending | active | disabled
	OwnerSub     string
	CreatedAt    time.Time
}

// Role is a named permission set within an rbac service (design D5/D6).
type Role struct {
	ID        int64
	ServiceID int64
	Name      string
	PermBits  int64
	IsDefault bool
}

// AccessBinding grants a user access to a service (and optional resource).
// Both permission modes consult this table (design D7).
type AccessBinding struct {
	ID         int64
	ServiceID  int64
	UserSub    string
	RoleID     *int64
	ResourceID *string
	GrantedBy  string
	GrantedAt  time.Time
	ExpiresAt  *time.Time
}

// AccessRequest is a single-level approval request routed to a service admin.
type AccessRequest struct {
	ID          int64
	ServiceID   int64
	UserSub     string
	ResourceID  *string
	Reason      string
	Status      string // pending | approved | rejected
	ApproverSub *string
	DecidedAt   *time.Time
	CreatedAt   time.Time
}

// LoginLog records every authentication attempt (audit-logging).
type LoginLog struct {
	ID      int64
	UserSub string
	TS      time.Time
	IP      string
	UA      string
	IDP     string
	Result  string // success | failure
}

// AccessLog records a request that traversed the gateway (audit-logging).
type AccessLog struct {
	ID        int64
	TS        time.Time
	UserSub   string
	ServiceID int64
	Method    string
	Path      string
	Status    int
	LatencyMS int
	RequestID string
}
