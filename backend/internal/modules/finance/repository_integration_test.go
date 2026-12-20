//go:build integration

package finance

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
)

func TestPostgresRepository_FinanceReconciliationAndCrossTenantFKs(t *testing.T) {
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
	if _, err := pool.Exec(ctx, "INSERT INTO tenants (id, name, timezone, currency_code) VALUES ($1, 'Fin Toko A', 'Asia/Jakarta', 'IDR'), ($2, 'Fin Toko B', 'Asia/Jakarta', 'IDR')", tenantA, tenantB); err != nil {
		t.Fatalf("seeding tenants: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, "DELETE FROM financial_transactions WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM financial_categories WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM financial_accounts WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id IN ($1, $2)", tenantA, tenantB)
	}()

	repo := NewPostgresRepository(pool)
	svc := NewService(repo, nil, nil)

	accA, err := svc.CreateAccount(ctx, tenantA, "IDR", "usr-a", "req-1", CreateAccountInput{
		Name: "Kas Utama", AccountType: "cash", OpeningBalance: "500000.00",
	})
	if err != nil {
		t.Fatalf("creating account A: %v", err)
	}
	accB, err := svc.CreateAccount(ctx, tenantB, "IDR", "usr-b", "req-2", CreateAccountInput{
		Name: "Kas Utama", AccountType: "cash", OpeningBalance: "100000.00",
	})
	if err != nil {
		t.Fatalf("creating account B (same name allowed in separate tenant): %v", err)
	}

	incCatA, _ := svc.CreateCategory(ctx, tenantA, CreateCategoryInput{Name: "Penjualan", CategoryType: "income"})
	expCatA, _ := svc.CreateCategory(ctx, tenantA, CreateCategoryInput{Name: "Listrik", CategoryType: "expense"})

	// Cross-tenant account reference must fail.
	if _, _, err := svc.CreateTransaction(ctx, tenantA, "usr-a", "req-3", "", CreateTransactionInput{
		AccountID: accB.ID.String(), CategoryID: incCatA.ID.String(), Direction: "income", Amount: "10000",
	}); !errors.Is(err, ErrInvalidReference) {
		t.Fatalf("expected ErrInvalidReference for Tenant B account, got %v", err)
	}

	// Post transactions across Asia/Jakarta business day 2026-12-20.
	t1 := time.Date(2026, 12, 19, 17, 30, 0, 0, time.UTC) // 2026-12-20 00:30 +0700 (in period)
	t2 := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)  // 2026-12-20 17:00 +0700 (in period)
	if _, _, err := svc.CreateTransaction(ctx, tenantA, "usr-a", "req-4", "int-fin-1", CreateTransactionInput{
		AccountID: accA.ID.String(), CategoryID: incCatA.ID.String(), Direction: "income", Amount: "200000.50", OccurredAt: &t1,
	}); err != nil {
		t.Fatalf("creating income tx: %v", err)
	}
	if _, _, err := svc.CreateTransaction(ctx, tenantA, "usr-a", "req-5", "int-fin-2", CreateTransactionInput{
		AccountID: accA.ID.String(), CategoryID: expCatA.ID.String(), Direction: "expense", Amount: "75000.25", OccurredAt: &t2,
	}); err != nil {
		t.Fatalf("creating expense tx: %v", err)
	}

	summaryA, err := svc.GetCashFlowSummary(ctx, tenantA, "IDR", "2026-12-20", "2026-12-20", "Asia/Jakarta")
	if err != nil {
		t.Fatalf("getting summary A: %v", err)
	}
	if summaryA.TotalIncome != "200000.5000" || summaryA.TotalExpense != "75000.2500" || summaryA.NetCashFlow != "125000.2500" {
		t.Fatalf("unexpected summary A totals: %+v", summaryA)
	}
	if !summaryA.Reconciliation.Balanced || summaryA.Reconciliation.TotalClosingBalance != "625000.2500" {
		t.Fatalf("unexpected reconciliation A: %+v", summaryA.Reconciliation)
	}

	// Tenant B summary must be isolated (0 income, 0 expense, opening 100000).
	summaryB, err := svc.GetCashFlowSummary(ctx, tenantB, "IDR", "2026-12-20", "2026-12-20", "Asia/Jakarta")
	if err != nil {
		t.Fatalf("getting summary B: %v", err)
	}
	if summaryB.TransactionCount != 0 || summaryB.NetCashFlow != "0.0000" || summaryB.Reconciliation.TotalClosingBalance != "100000.0000" {
		t.Fatalf("expected isolated Tenant B summary, got %+v", summaryB)
	}
}
