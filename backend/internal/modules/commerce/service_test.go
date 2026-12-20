package commerce

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
)

type memRepo struct {
	mu        sync.Mutex
	caps      map[uuid.UUID]Capabilities
	products  map[string]Product
	customers []Customer
	suppliers []Supplier
	sales     []Sale
	purchases []Purchase
	movements []StockMovement
}

func newMemRepo() *memRepo {
	return &memRepo{
		caps:     map[uuid.UUID]Capabilities{},
		products: map[string]Product{},
	}
}

func (m *memRepo) GetCapabilities(_ context.Context, tenantID uuid.UUID) (Capabilities, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.caps[tenantID], nil
}

func (m *memRepo) UpsertCapabilities(_ context.Context, tenantID uuid.UUID, caps Capabilities) (Capabilities, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.caps[tenantID] = caps
	return caps, nil
}

func (m *memRepo) CreateProduct(_ context.Context, p Product) (Product, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.products[p.TenantID.String()+"|"+p.ID.String()] = p
	return p, nil
}

func (m *memRepo) GetProduct(_ context.Context, tenantID, productID uuid.UUID) (Product, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.products[tenantID.String()+"|"+productID.String()]
	if !ok {
		return Product{}, ErrNotFound
	}
	return p, nil
}

func (m *memRepo) ListProducts(_ context.Context, tenantID uuid.UUID, limit, offset int) ([]Product, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Product
	for _, p := range m.products {
		if p.TenantID == tenantID {
			out = append(out, p)
		}
	}
	return out, len(out), nil
}

func (m *memRepo) CreateCustomer(_ context.Context, c Customer) (Customer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.customers = append(m.customers, c)
	return c, nil
}

func (m *memRepo) ListCustomers(_ context.Context, tenantID uuid.UUID, _, _ int) ([]Customer, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Customer
	for _, c := range m.customers {
		if c.TenantID == tenantID {
			out = append(out, c)
		}
	}
	return out, len(out), nil
}

func (m *memRepo) CreateSupplier(_ context.Context, s Supplier) (Supplier, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.suppliers = append(m.suppliers, s)
	return s, nil
}

func (m *memRepo) ListSuppliers(_ context.Context, tenantID uuid.UUID, _, _ int) ([]Supplier, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Supplier
	for _, s := range m.suppliers {
		if s.TenantID == tenantID {
			out = append(out, s)
		}
	}
	return out, len(out), nil
}

func (m *memRepo) FindSaleByIdempotencyKey(_ context.Context, tenantID uuid.UUID, key string) (*Sale, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.sales {
		if m.sales[i].TenantID == tenantID && m.sales[i].IdempotencyKey != nil && *m.sales[i].IdempotencyKey == key {
			cp := m.sales[i]
			return &cp, nil
		}
	}
	return nil, nil
}

func (m *memRepo) CreateSale(_ context.Context, sale Sale) (Sale, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, item := range sale.Items {
		if _, ok := m.products[sale.TenantID.String()+"|"+item.ProductID.String()]; !ok {
			return Sale{}, ErrInvalidReference
		}
	}
	m.sales = append(m.sales, sale)
	return sale, nil
}

func (m *memRepo) ListSales(_ context.Context, tenantID uuid.UUID, _, _ int) ([]Sale, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Sale
	for _, s := range m.sales {
		if s.TenantID == tenantID {
			out = append(out, s)
		}
	}
	return out, len(out), nil
}

func (m *memRepo) FindPurchaseByIdempotencyKey(_ context.Context, tenantID uuid.UUID, key string) (*Purchase, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.purchases {
		if m.purchases[i].TenantID == tenantID && m.purchases[i].IdempotencyKey != nil && *m.purchases[i].IdempotencyKey == key {
			cp := m.purchases[i]
			return &cp, nil
		}
	}
	return nil, nil
}

func (m *memRepo) CreatePurchase(_ context.Context, purchase Purchase) (Purchase, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, item := range purchase.Items {
		if _, ok := m.products[purchase.TenantID.String()+"|"+item.ProductID.String()]; !ok {
			return Purchase{}, ErrInvalidReference
		}
	}
	m.purchases = append(m.purchases, purchase)
	return purchase, nil
}

func (m *memRepo) ListPurchases(_ context.Context, tenantID uuid.UUID, _, _ int) ([]Purchase, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Purchase
	for _, p := range m.purchases {
		if p.TenantID == tenantID {
			out = append(out, p)
		}
	}
	return out, len(out), nil
}

func (m *memRepo) CreateStockMovement(_ context.Context, mv StockMovement) (StockMovement, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.movements = append(m.movements, mv)
	return mv, nil
}

func (m *memRepo) ListStockMovements(_ context.Context, tenantID uuid.UUID, _, _ int) ([]StockMovement, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []StockMovement
	for _, mv := range m.movements {
		if mv.TenantID == tenantID {
			out = append(out, mv)
		}
	}
	return out, len(out), nil
}

type memAuditor struct {
	mu     sync.Mutex
	events []audit.Event
}

func (a *memAuditor) Record(_ context.Context, ev audit.Event) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.events = append(a.events, ev)
	return nil
}

func TestService_SaleDecimalMathAndIdempotency(t *testing.T) {
	t.Parallel()

	repo := newMemRepo()
	auditor := &memAuditor{}
	svc := NewService(repo, auditor, nil)

	tenantID := uuid.New()
	prod, err := svc.CreateProduct(context.Background(), tenantID, CreateProductInput{
		Name:         "Kopi Arabika 250g",
		Kind:         "product",
		DefaultPrice: "19999.99",
	})
	if err != nil {
		t.Fatalf("creating product: %v", err)
	}

	// Deterministic decimal check: 3 * 19999.99 - 5000.50 = 54999.4700 (no float drift)
	sale, replayed, err := svc.CreateSale(context.Background(), tenantID, "IDR", "usr-1", "req-1", "idem-sale-1", CreateSaleInput{
		Items: []SaleItemInput{
			{ProductID: prod.ID.String(), Quantity: "3", UnitPrice: "19999.99", Discount: "5000.50"},
		},
	})
	if err != nil || replayed {
		t.Fatalf("expected fresh sale creation, replayed=%v err=%v", replayed, err)
	}
	if sale.TotalAmount != "54999.4700" {
		t.Fatalf("got total %q, want 54999.4700", sale.TotalAmount)
	}

	// Idempotent replay returns identical sale ID without duplicating.
	replayedSale, replayed, err := svc.CreateSale(context.Background(), tenantID, "IDR", "usr-1", "req-2", "idem-sale-1", CreateSaleInput{
		Items: []SaleItemInput{
			{ProductID: prod.ID.String(), Quantity: "3", UnitPrice: "19999.99", Discount: "5000.50"},
		},
	})
	if err != nil || !replayed || replayedSale.ID != sale.ID {
		t.Fatalf("expected idempotent replay of %s, got replayed=%v id=%s err=%v", sale.ID, replayed, replayedSale.ID, err)
	}
	if len(repo.sales) != 1 {
		t.Fatalf("expected 1 stored sale, got %d", len(repo.sales))
	}
	if len(auditor.events) != 1 {
		t.Fatalf("expected 1 audit event for created sale, got %d", len(auditor.events))
	}
}

func TestService_ValidationRejectsInvalidQuantitiesAndPrices(t *testing.T) {
	t.Parallel()

	repo := newMemRepo()
	svc := NewService(repo, nil, nil)
	tenantID := uuid.New()
	prod, _ := svc.CreateProduct(context.Background(), tenantID, CreateProductInput{
		Name:         "Teh Tubruk",
		Kind:         "product",
		DefaultPrice: "10000",
	})

	tests := []struct {
		name string
		fn   func() error
	}{
		{
			name: "negative product default price",
			fn: func() error {
				_, err := svc.CreateProduct(context.Background(), tenantID, CreateProductInput{
					Name: "Bad", Kind: "product", DefaultPrice: "-1.00",
				})
				return err
			},
		},
		{
			name: "too many decimal places (>4)",
			fn: func() error {
				_, err := svc.CreateProduct(context.Background(), tenantID, CreateProductInput{
					Name: "BadScale", Kind: "product", DefaultPrice: "10.12345",
				})
				return err
			},
		},
		{
			name: "sale with zero quantity",
			fn: func() error {
				_, _, err := svc.CreateSale(context.Background(), tenantID, "IDR", "u1", "r1", "", CreateSaleInput{
					Items: []SaleItemInput{{ProductID: prod.ID.String(), Quantity: "0", UnitPrice: "1000"}},
				})
				return err
			},
		},
		{
			name: "sale with negative quantity",
			fn: func() error {
				_, _, err := svc.CreateSale(context.Background(), tenantID, "IDR", "u1", "r1", "", CreateSaleInput{
					Items: []SaleItemInput{{ProductID: prod.ID.String(), Quantity: "-2", UnitPrice: "1000"}},
				})
				return err
			},
		},
		{
			name: "sale with negative unit price",
			fn: func() error {
				_, _, err := svc.CreateSale(context.Background(), tenantID, "IDR", "u1", "r1", "", CreateSaleInput{
					Items: []SaleItemInput{{ProductID: prod.ID.String(), Quantity: "1", UnitPrice: "-500"}},
				})
				return err
			},
		},
		{
			name: "sale with discount exceeding gross",
			fn: func() error {
				_, _, err := svc.CreateSale(context.Background(), tenantID, "IDR", "u1", "r1", "", CreateSaleInput{
					Items: []SaleItemInput{{ProductID: prod.ID.String(), Quantity: "1", UnitPrice: "1000", Discount: "1001"}},
				})
				return err
			},
		},
		{
			name: "purchase with negative unit cost",
			fn: func() error {
				_, _, err := svc.CreatePurchase(context.Background(), tenantID, "IDR", "u1", "r1", "", CreatePurchaseInput{
					Items: []PurchaseItemInput{{ProductID: prod.ID.String(), Quantity: "2", UnitCost: "-10"}},
				})
				return err
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.fn()
			var valErr *ValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("expected ValidationError, got %v", err)
			}
		})
	}
}

func TestService_StockMovementCapabilityAndProductTypeGates(t *testing.T) {
	t.Parallel()

	repo := newMemRepo()
	svc := NewService(repo, &memAuditor{}, nil)
	tenantA := uuid.New()
	tenantB := uuid.New()

	physicalProd, _ := svc.CreateProduct(context.Background(), tenantA, CreateProductInput{
		Name: "Beras 5kg", Kind: "product", DefaultPrice: "75000",
	})
	serviceProd, _ := svc.CreateProduct(context.Background(), tenantA, CreateProductInput{
		Name: "Jasa Pengiriman", Kind: "service", DefaultPrice: "15000",
	})
	otherTenantProd, _ := svc.CreateProduct(context.Background(), tenantB, CreateProductInput{
		Name: "Tenant B Item", Kind: "product", DefaultPrice: "5000",
	})

	// 1. Blocked when inventory capability is disabled by default.
	if _, err := svc.CreateStockMovement(context.Background(), tenantA, "u1", "r1", CreateStockMovementInput{
		ProductID: physicalProd.ID.String(), MovementType: "in", QuantityDelta: "10",
	}); !errors.Is(err, ErrCapabilityDisabled) {
		t.Fatalf("expected ErrCapabilityDisabled, got %v", err)
	}

	// 2. Enable inventory capability.
	if _, err := svc.UpdateCapabilities(context.Background(), tenantA, "u1", "r2", Capabilities{Inventory: true}); err != nil {
		t.Fatalf("enabling inventory: %v", err)
	}

	// 3. Reject service product for stock movement.
	if _, err := svc.CreateStockMovement(context.Background(), tenantA, "u1", "r3", CreateStockMovementInput{
		ProductID: serviceProd.ID.String(), MovementType: "in", QuantityDelta: "5",
	}); err == nil {
		t.Fatalf("expected validation error for service product stock movement")
	}

	// 4. Reject cross-tenant product reference.
	if _, err := svc.CreateStockMovement(context.Background(), tenantA, "u1", "r4", CreateStockMovementInput{
		ProductID: otherTenantProd.ID.String(), MovementType: "in", QuantityDelta: "5",
	}); !errors.Is(err, ErrInvalidReference) {
		t.Fatalf("expected ErrInvalidReference for Tenant B product, got %v", err)
	}

	// 5. Reject wrong sign for movement_type 'out'.
	if _, err := svc.CreateStockMovement(context.Background(), tenantA, "u1", "r5", CreateStockMovementInput{
		ProductID: physicalProd.ID.String(), MovementType: "out", QuantityDelta: "5",
	}); err == nil {
		t.Fatalf("expected validation error for positive delta on movement_type 'out'")
	}

	// 6. Valid movement succeeds.
	mv, err := svc.CreateStockMovement(context.Background(), tenantA, "u1", "r6", CreateStockMovementInput{
		ProductID: physicalProd.ID.String(), MovementType: "in", QuantityDelta: "12.5",
	})
	if err != nil {
		t.Fatalf("expected valid stock movement, got %v", err)
	}
	if mv.QuantityDelta != "12.5000" {
		t.Fatalf("got quantity_delta %q, want 12.5000", mv.QuantityDelta)
	}
}
