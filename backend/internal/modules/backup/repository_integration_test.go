//go:build integration

package backup_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/RamaMajid/CUANIH/backend/internal/modules/backup"
)

func TestPostgresBackup_TenantIsolationAndIdempotentRestore(t *testing.T) {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("DATABASE_URL not set; skipping integration test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	tenantA := uuid.New()
	tenantB := uuid.New()
	prodA := uuid.New()
	prodB := uuid.New()

	_, err = pool.Exec(ctx, `INSERT INTO tenants (id, name, currency_code, timezone) VALUES ($1, 'Backup A', 'IDR', 'Asia/Jakarta'), ($2, 'Backup B', 'IDR', 'Asia/Jakarta')`,
		tenantA, tenantB)
	if err != nil {
		t.Fatalf("seed tenants: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM products WHERE tenant_id IN ($1, $2)`, tenantA, tenantB)
		_, _ = pool.Exec(context.Background(), `DELETE FROM tenants WHERE id IN ($1, $2)`, tenantA, tenantB)
	}()

	_, err = pool.Exec(ctx, `
		INSERT INTO products (id, tenant_id, name, kind, category, unit_of_measure, default_price, status)
		VALUES
			($1, $2, 'Tenant A Coffee', 'product', 'Beverage', 'pcs', 25000, 'active'),
			($3, $4, 'Tenant B Secret', 'product', 'Beverage', 'pcs', 99000, 'active')
	`, prodA, tenantA, prodB, tenantB)
	if err != nil {
		t.Fatalf("seed products: %v", err)
	}

	repo := backup.NewPostgresRepository(pool)

	// Export Tenant A: must contain prodA and NEVER leak prodB.
	snapA, err := repo.ExportSnapshot(ctx, tenantA, "Backup A")
	if err != nil {
		t.Fatalf("ExportSnapshot failed: %v", err)
	}
	if snapA.Counts.Products != 1 || snapA.Data.Products[0].ID != prodA {
		t.Fatalf("expected only Tenant A product in snapshot, got %+v", snapA.Data.Products)
	}
	if ok, verifyErr := backup.VerifyChecksum(snapA); verifyErr != nil || !ok {
		t.Fatalf("expected checksum verification to pass")
	}

	// Re-importing into Tenant A when record already exists must skip it idempotently.
	drySkip, err := repo.RestoreSnapshot(ctx, tenantA, "owner-a", snapA.Data, true)
	if err != nil {
		t.Fatalf("dry-run restore failed: %v", err)
	}
	if drySkip.Inserted.Products != 0 || drySkip.Skipped.Products != 1 {
		t.Fatalf("expected 0 inserted / 1 skipped for existing product, got %+v", drySkip)
	}

	// Remove prodA, then dry-run must report 1 to insert without writing, and confirmed restore restores it.
	if _, err := pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, prodA); err != nil {
		t.Fatalf("delete prodA: %v", err)
	}

	dryRes, err := repo.RestoreSnapshot(ctx, tenantA, "owner-a", snapA.Data, true)
	if err != nil {
		t.Fatalf("dry-run after delete failed: %v", err)
	}
	if dryRes.Inserted.Products != 1 {
		t.Fatalf("expected dry-run to preview 1 insert, got %+v", dryRes)
	}

	var countAfterDry int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM products WHERE id = $1`, prodA).Scan(&countAfterDry); err != nil {
		t.Fatalf("count after dry-run: %v", err)
	}
	if countAfterDry != 0 {
		t.Fatalf("dry-run must NOT mutate database, found %d rows", countAfterDry)
	}

	realRes, err := repo.RestoreSnapshot(ctx, tenantA, "owner-a", snapA.Data, false)
	if err != nil {
		t.Fatalf("real restore failed: %v", err)
	}
	if realRes.Inserted.Products != 1 {
		t.Fatalf("expected real restore to insert 1 product, got %+v", realRes)
	}

	var countAfterReal int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM products WHERE id = $1`, prodA).Scan(&countAfterReal); err != nil {
		t.Fatalf("count after restore: %v", err)
	}
	if countAfterReal != 1 {
		t.Fatalf("expected restored product in DB, found %d rows", countAfterReal)
	}
}
