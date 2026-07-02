package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ErrDuplicatePending is returned when a pending request already exists for
// the same (service, user, resource).
var ErrDuplicatePending = errors.New("duplicate pending request")

const requestCols = `id, service_id, user_sub, resource_id, coalesce(reason,''),
	status, approver_sub, decided_at, created_at`

func scanRequest(row pgx.Row) (*AccessRequest, error) {
	var r AccessRequest
	err := row.Scan(&r.ID, &r.ServiceID, &r.UserSub, &r.ResourceID, &r.Reason,
		&r.Status, &r.ApproverSub, &r.DecidedAt, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &r, err
}

// CreateRequest inserts a pending access request. The partial unique index
// uq_request_pending enforces one pending row per (service,user,resource);
// a violation surfaces as ErrDuplicatePending.
func (d *DB) CreateRequest(ctx context.Context, r *AccessRequest) (int64, error) {
	var id int64
	err := d.pool.QueryRow(ctx, `
		INSERT INTO access_request (service_id, user_sub, resource_id, reason, status)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		r.ServiceID, r.UserSub, r.ResourceID, r.Reason, StatusPending,
	).Scan(&id)
	if err != nil && isUniqueViolation(err) {
		return 0, ErrDuplicatePending
	}
	return id, err
}

// GetRequest loads one request by id.
func (d *DB) GetRequest(ctx context.Context, id int64) (*AccessRequest, error) {
	return scanRequest(d.pool.QueryRow(ctx,
		`SELECT `+requestCols+` FROM access_request WHERE id=$1`, id))
}

// ListPendingForService lists pending requests for a service (admin queue).
func (d *DB) ListPendingForService(ctx context.Context, serviceID int64) ([]AccessRequest, error) {
	rows, err := d.pool.Query(ctx,
		`SELECT `+requestCols+` FROM access_request
		 WHERE service_id=$1 AND status=$2 ORDER BY created_at`, serviceID, StatusPending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccessRequest
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// DecideRequest sets a terminal status with approver + timestamp. It only
// transitions rows still pending, so double-decisions are no-ops.
func (d *DB) DecideRequest(ctx context.Context, id int64, status, approver string) error {
	ct, err := d.pool.Exec(ctx, `
		UPDATE access_request
		SET status=$1, approver_sub=$2, decided_at=now()
		WHERE id=$3 AND status=$4`,
		status, approver, id, StatusPending)
	if err != nil {
		return err
	}
	if ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func isUniqueViolation(err error) bool {
	// pgx surfaces SQLSTATE 23505 for unique violations.
	return err != nil && (containsCode(err, "23505"))
}

func containsCode(err error, code string) bool {
	type sqlStater interface{ SQLState() string }
	var s sqlStater
	if errors.As(err, &s) {
		return s.SQLState() == code
	}
	return false
}
