package decisions

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type memRepo struct {
	mu        sync.Mutex
	scenarios map[string]Scenario
}

func newMemRepo() *memRepo {
	return &memRepo{scenarios: map[string]Scenario{}}
}

func (m *memRepo) CreateScenarioWithResult(_ context.Context, sc Scenario, res ScenarioResult) (Scenario, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sc.LatestResult = &res
	m.scenarios[sc.TenantID.String()+"|"+sc.ID.String()] = sc
	return sc, nil
}

func (m *memRepo) GetScenario(_ context.Context, tenantID, scenarioID uuid.UUID) (Scenario, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	sc, ok := m.scenarios[tenantID.String()+"|"+scenarioID.String()]
	if !ok {
		return Scenario{}, ErrNotFound
	}
	return sc, nil
}

func (m *memRepo) ListScenarios(_ context.Context, tenantID uuid.UUID, _, _ int) ([]Scenario, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Scenario
	for _, sc := range m.scenarios {
		if sc.TenantID == tenantID {
			out = append(out, sc)
		}
	}
	return out, len(out), nil
}

func (m *memRepo) RecordApproval(_ context.Context, tenantID, scenarioID uuid.UUID, decision, approverID, note string, approvedAt time.Time) (Scenario, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := tenantID.String() + "|" + scenarioID.String()
	sc, ok := m.scenarios[key]
	if !ok {
		return Scenario{}, ErrNotFound
	}
	sc.ApprovalStatus = decision
	sc.ApprovedBy = &approverID
	sc.ApprovedAt = &approvedAt
	sc.ApprovalNote = note
	m.scenarios[key] = sc
	return sc, nil
}

func TestService_HumanApprovalAndInfeasibleGuard(t *testing.T) {
	t.Parallel()

	svc := NewService(newMemRepo(), nil, nil)
	tenantA := uuid.New()
	tenantB := uuid.New()

	// 1. Feasible scenario starts pending_approval and blocks autonomous execution.
	feasible, err := svc.CreateScenario(context.Background(), tenantA, "usr-a", "req-1", CreateScenarioInput{
		Name:         "Q1 Restock Plan",
		ScenarioType: "restock_optimization",
		Objective:    "maximize_expected_gross_profit",
		ResultStatus: "feasible",
	})
	if err != nil {
		t.Fatalf("creating feasible scenario: %v", err)
	}
	if feasible.ApprovalStatus != "pending_approval" || !feasible.LatestResult.AutonomousExecutionBlocked {
		t.Fatalf("expected pending_approval with autonomous_execution_blocked=true, got %+v", feasible)
	}

	// 2. Cross-tenant approval attempt by Tenant B fails with ErrNotFound.
	if _, err := svc.DecideScenario(context.Background(), tenantB, feasible.ID, "usr-b", "req-2", ApprovalDecisionInput{Decision: "approved"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for cross-tenant approval, got %v", err)
	}

	// 3. Tenant A owner approves feasible scenario cleanly.
	approved, err := svc.DecideScenario(context.Background(), tenantA, feasible.ID, "owner-a", "req-3", ApprovalDecisionInput{
		Decision: "approved", Note: "Reviewed cash reserve",
	})
	if err != nil || approved.ApprovalStatus != "approved" || approved.ApprovedBy == nil || *approved.ApprovedBy != "owner-a" {
		t.Fatalf("expected approved scenario, got %+v err=%v", approved, err)
	}

	// 4. Infeasible scenario requires explicit reasons and CANNOT be approved.
	infeasible, err := svc.CreateScenario(context.Background(), tenantA, "usr-a", "req-4", CreateScenarioInput{
		Name:                 "Over-Budget Restock",
		ScenarioType:         "restock_optimization",
		Objective:            "maximize_expected_gross_profit",
		ResultStatus:         "infeasible",
		InfeasibilityReasons: []string{"minimum order exceeds budget"},
	})
	if err != nil {
		t.Fatalf("creating infeasible scenario: %v", err)
	}
	if _, err := svc.DecideScenario(context.Background(), tenantA, infeasible.ID, "owner-a", "req-5", ApprovalDecisionInput{Decision: "approved"}); !errors.Is(err, ErrInfeasibleApproval) {
		t.Fatalf("expected ErrInfeasibleApproval, got %v", err)
	}
}
