package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

// MembershipSummary matches TenantMembershipSummary in the Phase 2 OpenAPI contract.
type MembershipSummary struct {
	TenantID   uuid.UUID `json:"tenant_id"`
	TenantName string    `json:"tenant_name"`
	Role       string    `json:"role"`
	Status     string    `json:"status"`
}

// Repository defines read operations for user memberships and tenant authorization.
type Repository interface {
	ListUserMemberships(ctx context.Context, userID string) ([]MembershipSummary, error)
	GetTenantMembership(ctx context.Context, tenantID uuid.UUID, userID string) (tenancy.TenantContext, error)
}

// PostgresRepository queries memberships, tenants, and roles using parameterized SQL.
type PostgresRepository struct {
	pool *pgxpool.Pool
}

// NewPostgresRepository constructs a PostgreSQL-backed identity repository.
func NewPostgresRepository(pool *pgxpool.Pool) *PostgresRepository {
	return &PostgresRepository{pool: pool}
}

// ListUserMemberships returns all memberships for userID ordered by tenant name.
func (r *PostgresRepository) ListUserMemberships(ctx context.Context, userID string) ([]MembershipSummary, error) {
	const q = `
		SELECT m.tenant_id, t.name, ro.name, m.status
		FROM memberships m
		INNER JOIN tenants t ON t.id = m.tenant_id
		INNER JOIN roles ro ON ro.id = m.role_id
		WHERE m.user_id = $1
		ORDER BY t.name ASC
	`
	rows, err := r.pool.Query(ctx, q, userID)
	if err != nil {
		return nil, fmt.Errorf("querying user memberships: %w", err)
	}
	defer rows.Close()

	memberships := make([]MembershipSummary, 0)
	for rows.Next() {
		var m MembershipSummary
		if err := rows.Scan(&m.TenantID, &m.TenantName, &m.Role, &m.Status); err != nil {
			return nil, fmt.Errorf("scanning membership row: %w", err)
		}
		memberships = append(memberships, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterating user memberships: %w", err)
	}
	return memberships, nil
}

// GetTenantMembership resolves membership, tenant metadata, and role permissions scoped to (tenant_id, user_id).
func (r *PostgresRepository) GetTenantMembership(ctx context.Context, tenantID uuid.UUID, userID string) (tenancy.TenantContext, error) {
	const q = `
		SELECT t.id, t.name, t.status, t.timezone, t.currency_code, m.status, ro.name, ro.permissions
		FROM memberships m
		INNER JOIN tenants t ON t.id = m.tenant_id
		INNER JOIN roles ro ON ro.id = m.role_id
		WHERE m.tenant_id = $1 AND m.user_id = $2
	`
	var (
		tc       tenancy.TenantContext
		permsRaw []byte
	)
	err := r.pool.QueryRow(ctx, q, tenantID, userID).Scan(
		&tc.TenantID,
		&tc.TenantName,
		&tc.TenantStatus,
		&tc.Timezone,
		&tc.Currency,
		&tc.MembershipStatus,
		&tc.Role,
		&permsRaw,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return tenancy.TenantContext{}, tenancy.ErrMembershipNotFound
		}
		return tenancy.TenantContext{}, fmt.Errorf("querying tenant membership: %w", err)
	}

	var perms []string
	if len(permsRaw) > 0 {
		if err := json.Unmarshal(permsRaw, &perms); err != nil {
			return tenancy.TenantContext{}, fmt.Errorf("decoding role permissions: %w", err)
		}
	}
	if perms == nil {
		perms = []string{}
	}
	tc.Permissions = perms
	return tc, nil
}
