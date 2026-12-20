//go:build integration

package analyst

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

func TestPostgresRepository_ConversationsToolsAndTenantIsolation(t *testing.T) {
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
	if _, err := pool.Exec(ctx, "INSERT INTO tenants (id, name) VALUES ($1, 'AI Toko A'), ($2, 'AI Toko B')", tenantA, tenantB); err != nil {
		t.Fatalf("seeding tenants: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, "DELETE FROM conversations WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM products WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id IN ($1, $2)", tenantA, tenantB)
	}()

	// Seed 1 active product for Tenant A so deterministic tool returns grounded data.
	if _, err := pool.Exec(ctx,
		"INSERT INTO products (id, tenant_id, name, kind, sku, unit_of_measure, default_price, status) VALUES ($1, $2, 'Teh Melati', 'product', 'SKU-AI-1', 'pcs', 12000.0000, 'active')",
		uuid.New(), tenantA,
	); err != nil {
		t.Fatalf("seeding product: %v", err)
	}

	svc := NewService(NewPostgresRepository(pool), nil, nil, nil)
	tcA := tenancy.TenantContext{
		TenantID:    tenantA,
		Role:        "owner",
		Permissions: []string{"tenant:read", "analytics:read"},
	}

	resp, err := svc.Ask(ctx, tcA, "usr-a", "req-ai-1", AskInput{
		Question: "How many active products do we have?",
		RequestedTools: []RequestedTool{
			{ToolName: "get_product_catalog_summary", Arguments: map[string]any{}},
		},
	})
	if err != nil {
		t.Fatalf("Ask failed: %v", err)
	}
	if len(resp.ToolExecutions) != 1 || resp.ToolExecutions[0].Status != "succeeded" {
		t.Fatalf("expected 1 succeeded tool execution, got %+v", resp.ToolExecutions)
	}

	// Tenant A can fetch conversation detail with messages and tool executions.
	detail, err := svc.GetConversationDetail(ctx, tenantA, resp.ConversationID)
	if err != nil {
		t.Fatalf("GetConversationDetail Tenant A failed: %v", err)
	}
	if len(detail.Messages) != 2 || len(detail.ToolExecutions) != 1 {
		t.Fatalf("expected 2 messages and 1 tool execution, got msgs=%d execs=%d", len(detail.Messages), len(detail.ToolExecutions))
	}

	// Tenant B MUST NOT be able to read Tenant A's conversation.
	if _, err := svc.GetConversationDetail(ctx, tenantB, resp.ConversationID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for Tenant B cross-tenant conversation read, got %v", err)
	}
}
