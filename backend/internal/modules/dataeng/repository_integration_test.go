//go:build integration

package dataeng

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
)

func TestPostgresRepository_IdempotentImportsAndTenantIsolation(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("DATABASE_URL not set; skipping Postgres integration test")
	}

	ctx := context.Background()
	pool, err := database.NewPool(ctx, dbURL)
	if err != nil {
		t.Fatalf("connecting to postgres: %v", err)
	}
	defer pool.Close()

	tenantA := uuid.New()
	tenantB := uuid.New()
	if _, err := pool.Exec(ctx, "INSERT INTO tenants (id, name) VALUES ($1, 'Data Toko A'), ($2, 'Data Toko B')", tenantA, tenantB); err != nil {
		t.Fatalf("seeding tenants: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, "DELETE FROM datasets WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM data_imports WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id IN ($1, $2)", tenantA, tenantB)
	}()

	svc := NewService(NewPostgresRepository(pool), nil, nil)
	csvBody := "occurred_at,direction,amount,currency_code,external_id\n" +
		"2026-12-01,income,100000,IDR,tx-1\n" +
		"2026-12-02,expense,-500,IDR,tx-2\n" +
		"2026-12-02,income,25000,IDR,tx-1\n"

	imp, errs, replayed, err := svc.ImportCSV(ctx, tenantA, "usr-a", "req-1", "imp-idem-1", ImportCSVInput{
		EntityType: "financial_transactions",
		SourceName: "bank_dec.csv",
		SourceType: "import",
		CSVContent: csvBody,
	})
	if err != nil || replayed || imp.Status != "completed_with_errors" || imp.ValidRows != 1 || imp.ErrorRows != 2 {
		t.Fatalf("unexpected first import: imp=%+v errs=%d replayed=%v err=%v", imp, len(errs), replayed, err)
	}

	// Re-submitting same file returns idempotent replay with same import ID.
	imp2, _, replayed2, err := svc.ImportCSV(ctx, tenantA, "usr-a", "req-2", "", ImportCSVInput{
		EntityType: "financial_transactions",
		SourceName: "bank_dec_retry.csv",
		SourceType: "import",
		CSVContent: csvBody,
	})
	if err != nil || !replayed2 || imp2.ID != imp.ID {
		t.Fatalf("expected idempotent replay, got replayed=%v id=%s err=%v", replayed2, imp2.ID, err)
	}

	// Tenant B cannot inspect Tenant A's import errors.
	if _, err := svc.ListImportRowErrors(ctx, tenantB, imp.ID, 20, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant error read, got %v", err)
	}

	// Register versioned dataset + verify duplicate version conflict.
	ds, err := svc.RegisterDataset(ctx, tenantA, "usr-a", "req-3", RegisterDatasetInput{
		Name: "cashflow_daily", Version: "2026.12.v1", DatasetKind: "finance_cashflow", DataOrigin: "imported",
		RowCount: 30, MissingRowCount: 0, DuplicateCount: 0, ObservedDays: 30, MaxDateGapDays: 0,
		SourceImportIDs: []string{imp.ID.String()},
	})
	if err != nil || ds.Status != "eligible" {
		t.Fatalf("expected eligible dataset, got ds=%+v err=%v", ds, err)
	}
	if _, err := svc.RegisterDataset(ctx, tenantA, "usr-a", "req-4", RegisterDatasetInput{
		Name: "cashflow_daily", Version: "2026.12.v1", DatasetKind: "finance_cashflow", DataOrigin: "imported",
		RowCount: 30, ObservedDays: 30,
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate dataset version, got %v", err)
	}
}
