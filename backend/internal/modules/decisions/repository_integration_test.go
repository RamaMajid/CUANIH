//go:build integration

package decisions

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
)

func TestPostgresRepository_ScenariosApprovalAndTenantIsolation(t *testing.T) {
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
	if _, err := pool.Exec(ctx, "INSERT INTO tenants (id, name) VALUES ($1, 'Dec Toko A'), ($2, 'Dec Toko B')", tenantA, tenantB); err != nil {
		t.Fatalf("seeding tenants: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, "DELETE FROM scenarios WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id IN ($1, $2)", tenantA, tenantB)
	}()

	svc := NewService(NewPostgresRepository(pool), nil, nil)
	sc, err := svc.CreateScenario(ctx, tenantA, "usr-a", "req-1", CreateScenarioInput{
		Name:         "Q1 Pricing Test",
		ScenarioType: "pricing_margin",
		Objective:    "maximize_net_profit",
		ResultStatus: "feasible",
		Summary:      map[string]any{"recommended": "Modest Lift"},
	})
	if err != nil || sc.ApprovalStatus != "pending_approval" || !sc.LatestResult.AutonomousExecutionBlocked {
		t.Fatalf("unexpected created scenario: %+v err=%v", sc, err)
	}

	if _, err := svc.DecideScenario(ctx, tenantB, sc.ID, "usr-b", "req-2", ApprovalDecisionInput{Decision: "approved"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for Tenant B cross-tenant approval, got %v", err)
	}

	approved, err := svc.DecideScenario(ctx, tenantA, sc.ID, "owner-a", "req-3", ApprovalDecisionInput{Decision: "approved", Note: "Approved"})
	if err != nil || approved.ApprovalStatus != "approved" {
		t.Fatalf("expected approved scenario, got %+v err=%v", approved, err)
	}
}
