package store

import (
	"context"
	"fmt"

	"team-gateway/migrations"
)

// Migrate applies all embedded SQL migrations in order. Each migration is
// idempotent, so this runs safely on every startup (D1: startup == reconcile).
func (d *DB) Migrate(ctx context.Context) error {
	files, err := migrations.All()
	if err != nil {
		return fmt.Errorf("load migrations: %w", err)
	}
	for _, f := range files {
		if _, err := d.pool.Exec(ctx, f.SQL); err != nil {
			return fmt.Errorf("apply %s: %w", f.Name, err)
		}
	}
	return nil
}
