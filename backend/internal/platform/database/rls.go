package database

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrInvalidTenantScope signals that a zero/empty tenant UUID was supplied for RLS scoping.
var ErrInvalidTenantScope = errors.New("tenant scope requires a non-nil tenant UUID")

// SetTenantScope binds app.current_tenant_id for the lifetime of tx using PostgreSQL set_config(..., true).
// Parameterized set_config is the safe, SQL-injection-proof equivalent of SET LOCAL app.current_tenant_id.
func SetTenantScope(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID) error {
	if tenantID == uuid.Nil {
		return ErrInvalidTenantScope
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.current_tenant_id', $1, true)", tenantID.String()); err != nil {
		return fmt.Errorf("setting RLS tenant scope: %w", err)
	}
	return nil
}

// WithTenantTx starts a transaction, binds app.current_tenant_id via SetTenantScope, executes fn,
// and commits on success or rolls back on error.
func WithTenantTx(ctx context.Context, pool *pgxpool.Pool, tenantID uuid.UUID, fn func(ctx context.Context, tx pgx.Tx) error) error {
	if tenantID == uuid.Nil {
		return ErrInvalidTenantScope
	}
	if pool == nil {
		return errors.New("postgres pool is nil")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("starting tenant-scoped transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := SetTenantScope(ctx, tx, tenantID); err != nil {
		return err
	}
	if err := fn(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("committing tenant-scoped transaction: %w", err)
	}
	return nil
}

