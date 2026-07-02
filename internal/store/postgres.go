package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"team-gateway/internal/config"
)

// ErrNotFound is returned when a lookup matches no row.
var ErrNotFound = errors.New("not found")

// DB wraps the Postgres connection pool.
type DB struct {
	pool *pgxpool.Pool
}

// OpenDB dials Postgres and verifies connectivity (fail-fast, D10).
func OpenDB(ctx context.Context, cfg config.Postgres) (*DB, error) {
	pcfg, err := pgxpool.ParseConfig(cfg.DSN())
	if err != nil {
		return nil, fmt.Errorf("parse pg config: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("open pg pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, cfg.ConnectTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres unreachable at %s:%d: %w", cfg.Host, cfg.Port, err)
	}
	return &DB{pool: pool}, nil
}

// Ping checks liveness for health checks.
func (d *DB) Ping(ctx context.Context) error { return d.pool.Ping(ctx) }

// Close releases the pool.
func (d *DB) Close() { d.pool.Close() }

// Pool exposes the raw pool for packages that need ad-hoc queries.
func (d *DB) Pool() *pgxpool.Pool { return d.pool }

// --- service ---

const serviceCols = `id, name, mode, match_key, upstream_url, backend_kind,
	perm_mode, scope_level, coalesce(admin_page_url,''), status, owner_sub, created_at`

func scanService(row pgx.Row) (*Service, error) {
	var s Service
	err := row.Scan(&s.ID, &s.Name, &s.Mode, &s.MatchKey, &s.UpstreamURL, &s.BackendKind,
		&s.PermMode, &s.ScopeLevel, &s.AdminPageURL, &s.Status, &s.OwnerSub, &s.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &s, err
}

// CreateService inserts a pending service and returns its id.
func (d *DB) CreateService(ctx context.Context, s *Service) (int64, error) {
	var id int64
	err := d.pool.QueryRow(ctx, `
		INSERT INTO service (name, mode, match_key, upstream_url, backend_kind,
			perm_mode, scope_level, admin_page_url, status, owner_sub)
		VALUES ($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''),$9,$10)
		RETURNING id`,
		s.Name, s.Mode, s.MatchKey, s.UpstreamURL, s.BackendKind,
		s.PermMode, s.ScopeLevel, s.AdminPageURL, StatusPending, s.OwnerSub,
	).Scan(&id)
	return id, err
}

// GetService loads one service by id.
func (d *DB) GetService(ctx context.Context, id int64) (*Service, error) {
	return scanService(d.pool.QueryRow(ctx,
		`SELECT `+serviceCols+` FROM service WHERE id=$1`, id))
}

// ActiveServiceByKey resolves an active service by mode + match_key. This is
// the hot lookup for /team/authz and /team/tls-check.
func (d *DB) ActiveServiceByKey(ctx context.Context, mode, key string) (*Service, error) {
	return scanService(d.pool.QueryRow(ctx,
		`SELECT `+serviceCols+` FROM service
		 WHERE mode=$1 AND match_key=$2 AND status=$3`, mode, key, StatusActive))
}

// ListActiveServices returns all active services for config rendering.
func (d *DB) ListActiveServices(ctx context.Context) ([]Service, error) {
	rows, err := d.pool.Query(ctx,
		`SELECT `+serviceCols+` FROM service WHERE status=$1 ORDER BY match_key`, StatusActive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Service
	for rows.Next() {
		s, err := scanService(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

// ListServicesByStatus returns services in a given status (e.g. pending).
func (d *DB) ListServicesByStatus(ctx context.Context, status string) ([]Service, error) {
	rows, err := d.pool.Query(ctx,
		`SELECT `+serviceCols+` FROM service WHERE status=$1 ORDER BY created_at`, status)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Service
	for rows.Next() {
		s, err := scanService(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

// SetServiceStatus transitions a service lifecycle state.
func (d *DB) SetServiceStatus(ctx context.Context, id int64, status string) error {
	ct, err := d.pool.Exec(ctx, `UPDATE service SET status=$1 WHERE id=$2`, status, id)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// KeyTaken reports whether an active service already owns mode+key.
func (d *DB) KeyTaken(ctx context.Context, mode, key string) (bool, error) {
	var n int
	err := d.pool.QueryRow(ctx,
		`SELECT count(1) FROM service WHERE mode=$1 AND match_key=$2 AND status=$3`,
		mode, key, StatusActive).Scan(&n)
	return n > 0, err
}

// --- service_admin ---

// IsServiceAdmin reports whether user_sub administers the given service.
func (d *DB) IsServiceAdmin(ctx context.Context, serviceID int64, sub string) (bool, error) {
	var n int
	err := d.pool.QueryRow(ctx,
		`SELECT count(1) FROM service_admin WHERE service_id=$1 AND user_sub=$2`,
		serviceID, sub).Scan(&n)
	return n > 0, err
}

// IsAnyServiceAdmin reports whether user_sub administers at least one service.
// Used to admit service admins into the console (per-action checks still apply).
func (d *DB) IsAnyServiceAdmin(ctx context.Context, sub string) (bool, error) {
	var n int
	err := d.pool.QueryRow(ctx,
		`SELECT count(1) FROM service_admin WHERE user_sub=$1`, sub).Scan(&n)
	return n > 0, err
}

// AddServiceAdmin grants admin of a service to a user.
func (d *DB) AddServiceAdmin(ctx context.Context, serviceID int64, sub string) error {
	_, err := d.pool.Exec(ctx,
		`INSERT INTO service_admin (service_id, user_sub) VALUES ($1,$2)
		 ON CONFLICT DO NOTHING`, serviceID, sub)
	return err
}

// RemoveServiceAdmin revokes admin.
func (d *DB) RemoveServiceAdmin(ctx context.Context, serviceID int64, sub string) error {
	_, err := d.pool.Exec(ctx,
		`DELETE FROM service_admin WHERE service_id=$1 AND user_sub=$2`, serviceID, sub)
	return err
}

// ServiceAdmins lists admin subs for a service.
func (d *DB) ServiceAdmins(ctx context.Context, serviceID int64) ([]string, error) {
	rows, err := d.pool.Query(ctx,
		`SELECT user_sub FROM service_admin WHERE service_id=$1`, serviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// --- access_binding ---

// EffectiveBinding returns the binding for (service,user,resource) if present
// and not expired. resourceID is matched exactly (nil for service-level).
// It is the single gate both permission modes consult (design D7).
func (d *DB) EffectiveBinding(ctx context.Context, serviceID int64, sub string, resourceID *string) (*AccessBinding, error) {
	var b AccessBinding
	err := d.pool.QueryRow(ctx, `
		SELECT id, service_id, user_sub, role_id, resource_id, granted_by, granted_at, expires_at
		FROM access_binding
		WHERE service_id=$1 AND user_sub=$2
		  AND resource_id IS NOT DISTINCT FROM $3
		  AND (expires_at IS NULL OR expires_at > now())
		ORDER BY granted_at DESC LIMIT 1`,
		serviceID, sub, resourceID,
	).Scan(&b.ID, &b.ServiceID, &b.UserSub, &b.RoleID, &b.ResourceID, &b.GrantedBy, &b.GrantedAt, &b.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &b, err
}

// CreateBinding writes an access grant.
func (d *DB) CreateBinding(ctx context.Context, b *AccessBinding) (int64, error) {
	var id int64
	err := d.pool.QueryRow(ctx, `
		INSERT INTO access_binding (service_id, user_sub, role_id, resource_id, granted_by, expires_at)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		b.ServiceID, b.UserSub, b.RoleID, b.ResourceID, b.GrantedBy, b.ExpiresAt,
	).Scan(&id)
	return id, err
}

// DeleteBinding revokes a grant.
func (d *DB) DeleteBinding(ctx context.Context, id int64) error {
	_, err := d.pool.Exec(ctx, `DELETE FROM access_binding WHERE id=$1`, id)
	return err
}

// --- role ---

// GetRole loads a role by id.
func (d *DB) GetRole(ctx context.Context, id int64) (*Role, error) {
	var r Role
	err := d.pool.QueryRow(ctx,
		`SELECT id, service_id, name, perm_bits, is_default FROM role WHERE id=$1`, id).
		Scan(&r.ID, &r.ServiceID, &r.Name, &r.PermBits, &r.IsDefault)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &r, err
}

// UpsertRole creates or updates a role by (service_id, name).
func (d *DB) UpsertRole(ctx context.Context, r *Role) (int64, error) {
	var id int64
	err := d.pool.QueryRow(ctx, `
		INSERT INTO role (service_id, name, perm_bits, is_default)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (service_id, name)
		DO UPDATE SET perm_bits=EXCLUDED.perm_bits, is_default=EXCLUDED.is_default
		RETURNING id`,
		r.ServiceID, r.Name, r.PermBits, r.IsDefault,
	).Scan(&id)
	return id, err
}

// ListRoles returns a service's roles.
func (d *DB) ListRoles(ctx context.Context, serviceID int64) ([]Role, error) {
	rows, err := d.pool.Query(ctx,
		`SELECT id, service_id, name, perm_bits, is_default FROM role WHERE service_id=$1 ORDER BY name`, serviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Role
	for rows.Next() {
		var r Role
		if err := rows.Scan(&r.ID, &r.ServiceID, &r.Name, &r.PermBits, &r.IsDefault); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- audit ---

// InsertLoginLog records an auth attempt. IP is stored as inet; empty => null.
func (d *DB) InsertLoginLog(ctx context.Context, l *LoginLog) error {
	_, err := d.pool.Exec(ctx, `
		INSERT INTO login_log (user_sub, ip, ua, idp, result)
		VALUES (NULLIF($1,''), NULLIF($2,'')::inet, $3, $4, $5)`,
		l.UserSub, l.IP, l.UA, l.IDP, l.Result)
	return err
}

// InsertAccessLog records a gateway-traversing request.
func (d *DB) InsertAccessLog(ctx context.Context, l *AccessLog) error {
	_, err := d.pool.Exec(ctx, `
		INSERT INTO access_log (user_sub, service_id, method, path, status, latency_ms, request_id)
		VALUES (NULLIF($1,''), NULLIF($2,0), $3, $4, $5, $6, $7)`,
		l.UserSub, l.ServiceID, l.Method, l.Path, l.Status, l.LatencyMS, l.RequestID)
	return err
}

// QueryAccessLogs filters access logs by optional service and time range.
func (d *DB) QueryAccessLogs(ctx context.Context, serviceID int64, since, until time.Time, limit int) ([]AccessLog, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := d.pool.Query(ctx, `
		SELECT id, ts, coalesce(user_sub,''), coalesce(service_id,0), coalesce(method,''),
			coalesce(path,''), coalesce(status,0), coalesce(latency_ms,0), coalesce(request_id,'')
		FROM access_log
		WHERE ($1=0 OR service_id=$1) AND ts >= $2 AND ts < $3
		ORDER BY ts DESC LIMIT $4`,
		serviceID, since, until, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccessLog
	for rows.Next() {
		var l AccessLog
		if err := rows.Scan(&l.ID, &l.TS, &l.UserSub, &l.ServiceID, &l.Method,
			&l.Path, &l.Status, &l.LatencyMS, &l.RequestID); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// QueryLoginLogs filters login logs by optional user and time range.
func (d *DB) QueryLoginLogs(ctx context.Context, userSub string, since, until time.Time, limit int) ([]LoginLog, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := d.pool.Query(ctx, `
		SELECT id, coalesce(user_sub,''), ts, coalesce(host(ip),''), coalesce(ua,''), coalesce(idp,''), result
		FROM login_log
		WHERE ($1='' OR user_sub=$1) AND ts >= $2 AND ts < $3
		ORDER BY ts DESC LIMIT $4`,
		userSub, since, until, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LoginLog
	for rows.Next() {
		var l LoginLog
		if err := rows.Scan(&l.ID, &l.UserSub, &l.TS, &l.IP, &l.UA, &l.IDP, &l.Result); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
