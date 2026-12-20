//go:build integration

package database

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TestWithTenantTx_PostgreSQLRLSEnforcesIsolationWithoutWhereClause proves that even when a query
// omits WHERE tenant_id = ..., PostgreSQL RLS enforces tenant isolation using app.current_tenant_id.
func TestWithTenantTx_PostgreSQLRLSEnforcesIsolationWithoutWhereClause(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres RLS integration test")
	}

	ctx := context.Background()
	pool, err := NewPool(ctx, dbURL)
	if err != nil {
		t.Fatalf("connecting to postgres: %v", err)
	}
	defer pool.Close()

	tenantA := uuid.New()
	tenantB := uuid.New()
	prodA := uuid.New()
	prodB := uuid.New()
	roleName := "cuanih_rls_verify_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")

	if _, err := pool.Exec(ctx, "INSERT INTO tenants (id, name) VALUES ($1, 'RLS Toko A'), ($2, 'RLS Toko B')", tenantA, tenantB); err != nil {
		t.Fatalf("seeding tenants: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO products (id, tenant_id, name, kind, unit_of_measure, default_price, status)
		 VALUES ($1, $2, 'Tenant A Coffee', 'product', 'pcs', 25000.0000, 'active'),
		        ($3, $4, 'Tenant B Tea', 'product', 'pcs', 15000.0000, 'active')`,
		prodA, tenantA, prodB, tenantB,
	); err != nil {
		t.Fatalf("seeding products: %v", err)
	}
	if _, err := pool.Exec(ctx, "CREATE ROLE "+roleName+" NOLOGIN NOBYPASSRLS"); err != nil {
		t.Fatalf("creating non-bypass role: %v", err)
	}
	if _, err := pool.Exec(ctx, "GRANT SELECT, INSERT, UPDATE, DELETE ON products TO "+roleName); err != nil {
		t.Fatalf("granting permissions to test role: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, "REVOKE ALL ON products FROM "+roleName)
		_, _ = pool.Exec(ctx, "DROP ROLE IF EXISTS "+roleName)
		_, _ = pool.Exec(ctx, "DELETE FROM products WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id IN ($1, $2)", tenantA, tenantB)
	}()

	// 1. Scoped to Tenant A: SELECT without WHERE tenant_id MUST ONLY return Tenant A's product.
	var seenA []uuid.UUID
	err = WithTenantTx(ctx, pool, tenantA, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+roleName); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT id FROM products")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			seenA = append(seenA, id)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("Tenant A RLS query failed: %v", err)
	}
	if len(seenA) != 1 || seenA[0] != prodA {
		t.Fatalf("expected only Tenant A product %s under RLS without WHERE, got %v", prodA, seenA)
	}

	// 2. Scoped to Tenant B: SELECT without WHERE tenant_id MUST ONLY return Tenant B's product.
	var seenB []uuid.UUID
	err = WithTenantTx(ctx, pool, tenantB, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+roleName); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT id FROM products")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			seenB = append(seenB, id)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("Tenant B RLS query failed: %v", err)
	}
	if len(seenB) != 1 || seenB[0] != prodB {
		t.Fatalf("expected only Tenant B product %s under RLS without WHERE, got %v", prodB, seenB)
	}

	// 3. Cross-tenant INSERT while scoped to Tenant A MUST be rejected by RLS WITH CHECK policy.
	err = WithTenantTx(ctx, pool, tenantA, func(ctx context.Context, tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE "+roleName); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO products (id, tenant_id, name, kind, unit_of_measure, default_price, status)
			 VALUES ($1, $2, 'Cross-Tenant Injection', 'product', 'pcs', 1000.0000, 'active')`,
			uuid.New(), tenantB,
		)
		return err
	})
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "row-level security") {
		t.Fatalf("expected PostgreSQL RLS violation on cross-tenant INSERT, got %v", err)
	}
}

