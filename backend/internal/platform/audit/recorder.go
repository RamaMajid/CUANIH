package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	OutcomeAllowed = "allowed"
	OutcomeDenied  = "denied"
	OutcomeError   = "error"
)

// Event represents a security-sensitive or consequential audit record.
type Event struct {
	TenantID     *uuid.UUID
	ActorUserID  string
	Action       string
	ResourceType string
	ResourceID   string
	Outcome      string
	RequestID    string
	Metadata     map[string]any
}

// Writer persists audit events.
type Writer interface {
	Record(ctx context.Context, event Event) error
}

// PostgresWriter stores audit events in the audit_events table.
type PostgresWriter struct {
	pool *pgxpool.Pool
}

// NewPostgresWriter creates a PostgreSQL-backed audit event writer.
func NewPostgresWriter(pool *pgxpool.Pool) *PostgresWriter {
	return &PostgresWriter{pool: pool}
}

// Record inserts a single audit_events row using parameterized SQL.
func (w *PostgresWriter) Record(ctx context.Context, event Event) error {
	meta := event.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	metaJSON, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("marshaling audit metadata: %w", err)
	}

	const q = `
		INSERT INTO audit_events (
			id, tenant_id, actor_user_id, action, resource_type, resource_id, outcome, request_id, metadata
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::jsonb)
	`
	if _, err := w.pool.Exec(ctx, q,
		uuid.New(),
		event.TenantID,
		event.ActorUserID,
		event.Action,
		event.ResourceType,
		event.ResourceID,
		event.Outcome,
		event.RequestID,
		metaJSON,
	); err != nil {
		return fmt.Errorf("inserting audit event: %w", err)
	}
	return nil
}
