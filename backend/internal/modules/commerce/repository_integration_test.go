//go:build integration

package commerce

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/database"
)

func TestPostgresRepository_CrossTenantForeignKeysAndCRUD(t *testing.T) {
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
	if _, err := pool.Exec(ctx, "INSERT INTO tenants (id, name) VALUES ($1, 'Int Toko A'), ($2, 'Int Toko B')", tenantA, tenantB); err != nil {
		t.Fatalf("seeding tenants: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, "DELETE FROM stock_movements WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM purchases WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM sales WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM suppliers WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM customers WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM products WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM business_profiles WHERE tenant_id IN ($1, $2)", tenantA, tenantB)
		_, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id IN ($1, $2)", tenantA, tenantB)
	}()

	repo := NewPostgresRepository(pool)
	svc := NewService(repo, nil, nil)

	sku := "SKU-SHARED-01"
	prodA, err := svc.CreateProduct(ctx, tenantA, CreateProductInput{
		Name: "Kopi A", Kind: "product", SKU: &sku, DefaultPrice: "25000.00",
	})
	if err != nil {
		t.Fatalf("creating Tenant A product: %v", err)
	}
	// Duplicate SKU in same tenant must conflict.
	if _, err := svc.CreateProduct(ctx, tenantA, CreateProductInput{
		Name: "Kopi A Dup", Kind: "product", SKU: &sku, DefaultPrice: "25000.00",
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict for duplicate SKU in Tenant A, got %v", err)
	}
	// Same SKU in Tenant B is allowed (tenant-scoped uniqueness).
	prodB, err := svc.CreateProduct(ctx, tenantB, CreateProductInput{
		Name: "Kopi B", Kind: "product", SKU: &sku, DefaultPrice: "30000.00",
	})
	if err != nil {
		t.Fatalf("expected same SKU allowed in Tenant B, got %v", err)
	}

	// Composite DB FK must reject Tenant A sale referencing Tenant B's product.
	if _, _, err := svc.CreateSale(ctx, tenantA, "IDR", "usr-a", "req-fk", "", CreateSaleInput{
		Items: []SaleItemInput{{ProductID: prodB.ID.String(), Quantity: "1", UnitPrice: "30000"}},
	}); !errors.Is(err, ErrInvalidReference) {
		t.Fatalf("expected ErrInvalidReference from composite tenant FK, got %v", err)
	}

	// Valid sale, purchase, and capability-gated stock movement on Tenant A.
	sale, _, err := svc.CreateSale(ctx, tenantA, "IDR", "usr-a", "req-sale", "int-sale-1", CreateSaleInput{
		Items: []SaleItemInput{{ProductID: prodA.ID.String(), Quantity: "2", UnitPrice: "25000.00", Discount: "2500.00"}},
	})
	if err != nil || sale.TotalAmount != "47500.0000" {
		t.Fatalf("expected valid Tenant A sale (47500.0000), got total=%q err=%v", sale.TotalAmount, err)
	}

	if _, err := svc.UpdateCapabilities(ctx, tenantA, "usr-a", "req-cap", Capabilities{Inventory: true}); err != nil {
		t.Fatalf("updating capabilities: %v", err)
	}
	if _, err := svc.CreateStockMovement(ctx, tenantA, "usr-a", "req-mv", CreateStockMovementInput{
		ProductID: prodA.ID.String(), MovementType: "out", QuantityDelta: "-2", SourceType: "sale", ReferenceID: sale.ID.String(),
	}); err != nil {
		t.Fatalf("creating stock movement: %v", err)
	}

	// Listing Tenant B sales must return 0 (complete isolation).
	pageB, err := svc.ListSales(ctx, tenantB, 20, 0)
	if err != nil || pageB.Total != 0 || len(pageB.Items) != 0 {
		t.Fatalf("expected 0 sales in Tenant B, got total=%d len=%d err=%v", pageB.Total, len(pageB.Items), err)
	}
}

