package commerce

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
)

// CreateProductInput captures validated fields for creating a product or service.
type CreateProductInput struct {
	Name          string  `json:"name"`
	Kind          string  `json:"kind"`
	Category      string  `json:"category"`
	SKU           *string `json:"sku"`
	UnitOfMeasure string  `json:"unit_of_measure"`
	DefaultPrice  string  `json:"default_price"`
}

// CreatePartyInput captures validated fields for creating a customer or supplier.
type CreatePartyInput struct {
	DisplayName string `json:"display_name"`
	ContactInfo string `json:"contact_info"`
}

// SaleItemInput captures one line item on a sale request.
type SaleItemInput struct {
	ProductID string `json:"product_id"`
	Quantity  string `json:"quantity"`
	UnitPrice string `json:"unit_price"`
	Discount  string `json:"discount"`
}

// CreateSaleInput captures fields for recording a sale.
type CreateSaleInput struct {
	CustomerID *string         `json:"customer_id"`
	Status     string          `json:"status"`
	OccurredAt *time.Time      `json:"occurred_at"`
	SourceType string          `json:"source_type"`
	Items      []SaleItemInput `json:"items"`
}

// PurchaseItemInput captures one line item on a purchase request.
type PurchaseItemInput struct {
	ProductID string `json:"product_id"`
	Quantity  string `json:"quantity"`
	UnitCost  string `json:"unit_cost"`
}

// CreatePurchaseInput captures fields for recording a purchase.
type CreatePurchaseInput struct {
	SupplierID *string             `json:"supplier_id"`
	Status     string              `json:"status"`
	OccurredAt *time.Time          `json:"occurred_at"`
	SourceType string              `json:"source_type"`
	Items      []PurchaseItemInput `json:"items"`
}

// CreateStockMovementInput captures fields for recording a stock movement.
type CreateStockMovementInput struct {
	ProductID     string     `json:"product_id"`
	MovementType  string     `json:"movement_type"`
	QuantityDelta string     `json:"quantity_delta"`
	OccurredAt    *time.Time `json:"occurred_at"`
	SourceType    string     `json:"source_type"`
	ReferenceID   string     `json:"reference_id"`
}

// Service enforces Phase 3 commerce domain rules, decimal math, capability gating, and auditing.
type Service struct {
	repo    Repository
	auditor audit.Writer
	logger  *slog.Logger
	now     func() time.Time
}

// NewService constructs a commerce Service.
func NewService(repo Repository, auditor audit.Writer, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{
		repo:    repo,
		auditor: auditor,
		logger:  logger,
		now:     func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) GetCapabilities(ctx context.Context, tenantID uuid.UUID) (Capabilities, error) {
	return s.repo.GetCapabilities(ctx, tenantID)
}

func (s *Service) UpdateCapabilities(ctx context.Context, tenantID uuid.UUID, actorUserID, requestID string, caps Capabilities) (Capabilities, error) {
	updated, err := s.repo.UpsertCapabilities(ctx, tenantID, caps)
	if err != nil {
		return Capabilities{}, err
	}
	s.auditAction(ctx, tenantID, actorUserID, requestID, "commerce.capabilities_updated", "business_profile", tenantID.String(), map[string]any{
		"inventory": updated.Inventory,
	})
	return updated, nil
}

func (s *Service) CreateProduct(ctx context.Context, tenantID uuid.UUID, in CreateProductInput) (Product, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Product{}, &ValidationError{Field: "name", Reason: "is required"}
	}
	kind := strings.TrimSpace(in.Kind)
	if kind != "product" && kind != "service" {
		return Product{}, &ValidationError{Field: "kind", Reason: "must be 'product' or 'service'"}
	}
	price, err := ParseDecimalStrict("default_price", in.DefaultPrice)
	if err != nil {
		return Product{}, err
	}
	if price.IsNegative() {
		return Product{}, &ValidationError{Field: "default_price", Reason: "must be non-negative"}
	}

	uom := strings.TrimSpace(in.UnitOfMeasure)
	if uom == "" {
		uom = "unit"
	}
	var sku *string
	if in.SKU != nil && strings.TrimSpace(*in.SKU) != "" {
		v := strings.TrimSpace(*in.SKU)
		sku = &v
	}

	return s.repo.CreateProduct(ctx, Product{
		ID:            uuid.New(),
		TenantID:      tenantID,
		Name:          name,
		Kind:          kind,
		Category:      strings.TrimSpace(in.Category),
		SKU:           sku,
		UnitOfMeasure: uom,
		DefaultPrice:  FormatDecimal(price),
		Status:        "active",
	})
}

func (s *Service) ListProducts(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[Product], error) {
	items, total, err := s.repo.ListProducts(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[Product]{}, err
	}
	return Page[Product]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

func (s *Service) CreateCustomer(ctx context.Context, tenantID uuid.UUID, in CreatePartyInput) (Customer, error) {
	name := strings.TrimSpace(in.DisplayName)
	if name == "" {
		return Customer{}, &ValidationError{Field: "display_name", Reason: "is required"}
	}
	return s.repo.CreateCustomer(ctx, Customer{
		ID:          uuid.New(),
		TenantID:    tenantID,
		DisplayName: name,
		ContactInfo: strings.TrimSpace(in.ContactInfo),
		Status:      "active",
	})
}

func (s *Service) ListCustomers(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[Customer], error) {
	items, total, err := s.repo.ListCustomers(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[Customer]{}, err
	}
	return Page[Customer]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

func (s *Service) CreateSupplier(ctx context.Context, tenantID uuid.UUID, in CreatePartyInput) (Supplier, error) {
	name := strings.TrimSpace(in.DisplayName)
	if name == "" {
		return Supplier{}, &ValidationError{Field: "display_name", Reason: "is required"}
	}
	return s.repo.CreateSupplier(ctx, Supplier{
		ID:          uuid.New(),
		TenantID:    tenantID,
		DisplayName: name,
		ContactInfo: strings.TrimSpace(in.ContactInfo),
		Status:      "active",
	})
}

func (s *Service) ListSuppliers(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[Supplier], error) {
	items, total, err := s.repo.ListSuppliers(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[Supplier]{}, err
	}
	return Page[Supplier]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

// CreateSale validates line items, computes deterministic decimal totals, and supports idempotent replay.
func (s *Service) CreateSale(
	ctx context.Context,
	tenantID uuid.UUID,
	currencyCode, actorUserID, requestID, idempotencyKey string,
	in CreateSaleInput,
) (Sale, bool, error) {
	if idempotencyKey != "" {
		existing, err := s.repo.FindSaleByIdempotencyKey(ctx, tenantID, idempotencyKey)
		if err != nil {
			return Sale{}, false, err
		}
		if existing != nil {
			return *existing, true, nil
		}
	}

	if len(in.Items) == 0 {
		return Sale{}, false, &ValidationError{Field: "items", Reason: "must contain at least one line item"}
	}

	status, err := validateDocStatus(in.Status)
	if err != nil {
		return Sale{}, false, err
	}
	sourceType, err := validateDocSourceType(in.SourceType)
	if err != nil {
		return Sale{}, false, err
	}
	customerID, err := parseOptionalUUID("customer_id", in.CustomerID)
	if err != nil {
		return Sale{}, false, err
	}

	occurredAt := s.now().UTC()
	if in.OccurredAt != nil {
		occurredAt = in.OccurredAt.UTC()
	}

	saleID := uuid.New()
	total := decimal.Zero
	items := make([]SaleItem, 0, len(in.Items))

	for i, raw := range in.Items {
		prodID, parseErr := uuid.Parse(strings.TrimSpace(raw.ProductID))
		if parseErr != nil {
			return Sale{}, false, &ValidationError{Field: fmt.Sprintf("items[%d].product_id", i), Reason: "must be a valid UUID"}
		}
		qty, parseErr := ParseDecimalStrict(fmt.Sprintf("items[%d].quantity", i), raw.Quantity)
		if parseErr != nil {
			return Sale{}, false, parseErr
		}
		if !qty.IsPositive() {
			return Sale{}, false, &ValidationError{Field: fmt.Sprintf("items[%d].quantity", i), Reason: "must be greater than zero"}
		}
		unitPrice, parseErr := ParseDecimalStrict(fmt.Sprintf("items[%d].unit_price", i), raw.UnitPrice)
		if parseErr != nil {
			return Sale{}, false, parseErr
		}
		if unitPrice.IsNegative() {
			return Sale{}, false, &ValidationError{Field: fmt.Sprintf("items[%d].unit_price", i), Reason: "must be non-negative"}
		}
		discount := decimal.Zero
		if strings.TrimSpace(raw.Discount) != "" {
			discount, parseErr = ParseDecimalStrict(fmt.Sprintf("items[%d].discount", i), raw.Discount)
			if parseErr != nil {
				return Sale{}, false, parseErr
			}
			if discount.IsNegative() {
				return Sale{}, false, &ValidationError{Field: fmt.Sprintf("items[%d].discount", i), Reason: "must be non-negative"}
			}
		}

		gross := qty.Mul(unitPrice).Round(MaxDecimalScale)
		if discount.GreaterThan(gross) {
			return Sale{}, false, &ValidationError{Field: fmt.Sprintf("items[%d].discount", i), Reason: "cannot exceed line gross amount"}
		}
		lineTotal := gross.Sub(discount).Round(MaxDecimalScale)
		total = total.Add(lineTotal)

		items = append(items, SaleItem{
			ID:        uuid.New(),
			SaleID:    saleID,
			ProductID: prodID,
			Quantity:  FormatDecimal(qty),
			UnitPrice: FormatDecimal(unitPrice),
			Discount:  FormatDecimal(discount),
			LineTotal: FormatDecimal(lineTotal),
		})
	}

	var idemPtr *string
	if idempotencyKey != "" {
		k := idempotencyKey
		idemPtr = &k
	}
	if strings.TrimSpace(currencyCode) == "" {
		currencyCode = "IDR"
	}

	created, err := s.repo.CreateSale(ctx, Sale{
		ID:             saleID,
		TenantID:       tenantID,
		CustomerID:     customerID,
		Status:         status,
		OccurredAt:     occurredAt,
		SourceType:     sourceType,
		IdempotencyKey: idemPtr,
		TotalAmount:    FormatDecimal(total),
		CurrencyCode:   currencyCode,
		CreatedBy:      actorUserID,
		Items:          items,
	})
	if err != nil {
		return Sale{}, false, err
	}

	s.auditAction(ctx, tenantID, actorUserID, requestID, "commerce.sale_created", "sale", created.ID.String(), map[string]any{
		"total_amount": created.TotalAmount,
		"source_type":  created.SourceType,
		"item_count":   len(created.Items),
	})
	return created, false, nil
}

func (s *Service) ListSales(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[Sale], error) {
	items, total, err := s.repo.ListSales(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[Sale]{}, err
	}
	return Page[Sale]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

// CreatePurchase validates line items, computes deterministic decimal totals, and supports idempotent replay.
func (s *Service) CreatePurchase(
	ctx context.Context,
	tenantID uuid.UUID,
	currencyCode, actorUserID, requestID, idempotencyKey string,
	in CreatePurchaseInput,
) (Purchase, bool, error) {
	if idempotencyKey != "" {
		existing, err := s.repo.FindPurchaseByIdempotencyKey(ctx, tenantID, idempotencyKey)
		if err != nil {
			return Purchase{}, false, err
		}
		if existing != nil {
			return *existing, true, nil
		}
	}

	if len(in.Items) == 0 {
		return Purchase{}, false, &ValidationError{Field: "items", Reason: "must contain at least one line item"}
	}

	status, err := validateDocStatus(in.Status)
	if err != nil {
		return Purchase{}, false, err
	}
	sourceType, err := validateDocSourceType(in.SourceType)
	if err != nil {
		return Purchase{}, false, err
	}
	supplierID, err := parseOptionalUUID("supplier_id", in.SupplierID)
	if err != nil {
		return Purchase{}, false, err
	}

	occurredAt := s.now().UTC()
	if in.OccurredAt != nil {
		occurredAt = in.OccurredAt.UTC()
	}

	purchaseID := uuid.New()
	total := decimal.Zero
	items := make([]PurchaseItem, 0, len(in.Items))

	for i, raw := range in.Items {
		prodID, parseErr := uuid.Parse(strings.TrimSpace(raw.ProductID))
		if parseErr != nil {
			return Purchase{}, false, &ValidationError{Field: fmt.Sprintf("items[%d].product_id", i), Reason: "must be a valid UUID"}
		}
		qty, parseErr := ParseDecimalStrict(fmt.Sprintf("items[%d].quantity", i), raw.Quantity)
		if parseErr != nil {
			return Purchase{}, false, parseErr
		}
		if !qty.IsPositive() {
			return Purchase{}, false, &ValidationError{Field: fmt.Sprintf("items[%d].quantity", i), Reason: "must be greater than zero"}
		}
		unitCost, parseErr := ParseDecimalStrict(fmt.Sprintf("items[%d].unit_cost", i), raw.UnitCost)
		if parseErr != nil {
			return Purchase{}, false, parseErr
		}
		if unitCost.IsNegative() {
			return Purchase{}, false, &ValidationError{Field: fmt.Sprintf("items[%d].unit_cost", i), Reason: "must be non-negative"}
		}

		lineTotal := qty.Mul(unitCost).Round(MaxDecimalScale)
		total = total.Add(lineTotal)

		items = append(items, PurchaseItem{
			ID:         uuid.New(),
			PurchaseID: purchaseID,
			ProductID:  prodID,
			Quantity:   FormatDecimal(qty),
			UnitCost:   FormatDecimal(unitCost),
			LineTotal:  FormatDecimal(lineTotal),
		})
	}

	var idemPtr *string
	if idempotencyKey != "" {
		k := idempotencyKey
		idemPtr = &k
	}
	if strings.TrimSpace(currencyCode) == "" {
		currencyCode = "IDR"
	}

	created, err := s.repo.CreatePurchase(ctx, Purchase{
		ID:             purchaseID,
		TenantID:       tenantID,
		SupplierID:     supplierID,
		Status:         status,
		OccurredAt:     occurredAt,
		SourceType:     sourceType,
		IdempotencyKey: idemPtr,
		TotalAmount:    FormatDecimal(total),
		CurrencyCode:   currencyCode,
		CreatedBy:      actorUserID,
		Items:          items,
	})
	if err != nil {
		return Purchase{}, false, err
	}

	s.auditAction(ctx, tenantID, actorUserID, requestID, "commerce.purchase_created", "purchase", created.ID.String(), map[string]any{
		"total_amount": created.TotalAmount,
		"source_type":  created.SourceType,
		"item_count":   len(created.Items),
	})
	return created, false, nil
}

func (s *Service) ListPurchases(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[Purchase], error) {
	items, total, err := s.repo.ListPurchases(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[Purchase]{}, err
	}
	return Page[Purchase]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

// CreateStockMovement records inventory changes only when the tenant has inventory capability enabled and product is physical.
func (s *Service) CreateStockMovement(
	ctx context.Context,
	tenantID uuid.UUID,
	actorUserID, requestID string,
	in CreateStockMovementInput,
) (StockMovement, error) {
	caps, err := s.repo.GetCapabilities(ctx, tenantID)
	if err != nil {
		return StockMovement{}, err
	}
	if !caps.Inventory {
		return StockMovement{}, ErrCapabilityDisabled
	}

	productID, err := uuid.Parse(strings.TrimSpace(in.ProductID))
	if err != nil {
		return StockMovement{}, &ValidationError{Field: "product_id", Reason: "must be a valid UUID"}
	}
	product, err := s.repo.GetProduct(ctx, tenantID, productID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return StockMovement{}, ErrInvalidReference
		}
		return StockMovement{}, err
	}
	if product.Kind != "product" {
		return StockMovement{}, &ValidationError{Field: "product_id", Reason: "stock movements are only supported for physical products, not services"}
	}

	mvType := strings.TrimSpace(in.MovementType)
	delta, err := ParseDecimalStrict("quantity_delta", in.QuantityDelta)
	if err != nil {
		return StockMovement{}, err
	}
	switch mvType {
	case "in":
		if !delta.IsPositive() {
			return StockMovement{}, &ValidationError{Field: "quantity_delta", Reason: "must be positive for movement_type 'in'"}
		}
	case "out":
		if !delta.IsNegative() {
			return StockMovement{}, &ValidationError{Field: "quantity_delta", Reason: "must be negative for movement_type 'out'"}
		}
	case "adjustment":
		if delta.IsZero() {
			return StockMovement{}, &ValidationError{Field: "quantity_delta", Reason: "must be non-zero"}
		}
	default:
		return StockMovement{}, &ValidationError{Field: "movement_type", Reason: "must be 'in', 'out', or 'adjustment'"}
	}

	sourceType := strings.TrimSpace(in.SourceType)
	if sourceType == "" {
		sourceType = "manual"
	}
	switch sourceType {
	case "manual", "sale", "purchase", "import", "adjustment":
	default:
		return StockMovement{}, &ValidationError{Field: "source_type", Reason: "must be manual, sale, purchase, import, or adjustment"}
	}

	occurredAt := s.now().UTC()
	if in.OccurredAt != nil {
		occurredAt = in.OccurredAt.UTC()
	}

	created, err := s.repo.CreateStockMovement(ctx, StockMovement{
		ID:            uuid.New(),
		TenantID:      tenantID,
		ProductID:     productID,
		MovementType:  mvType,
		QuantityDelta: FormatDecimal(delta),
		OccurredAt:    occurredAt,
		SourceType:    sourceType,
		ReferenceID:   strings.TrimSpace(in.ReferenceID),
		CreatedBy:     actorUserID,
	})
	if err != nil {
		return StockMovement{}, err
	}

	s.auditAction(ctx, tenantID, actorUserID, requestID, "commerce.stock_movement_created", "stock_movement", created.ID.String(), map[string]any{
		"product_id":     created.ProductID.String(),
		"movement_type":  created.MovementType,
		"quantity_delta": created.QuantityDelta,
	})
	return created, nil
}

func (s *Service) ListStockMovements(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[StockMovement], error) {
	caps, err := s.repo.GetCapabilities(ctx, tenantID)
	if err != nil {
		return Page[StockMovement]{}, err
	}
	if !caps.Inventory {
		return Page[StockMovement]{}, ErrCapabilityDisabled
	}

	items, total, err := s.repo.ListStockMovements(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[StockMovement]{}, err
	}
	return Page[StockMovement]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

func validateDocStatus(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "completed", nil
	}
	switch s {
	case "draft", "completed", "cancelled":
		return s, nil
	default:
		return "", &ValidationError{Field: "status", Reason: "must be draft, completed, or cancelled"}
	}
}

func validateDocSourceType(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "manual", nil
	}
	switch s {
	case "manual", "import", "integration", "demo":
		return s, nil
	default:
		return "", &ValidationError{Field: "source_type", Reason: "must be manual, import, integration, or demo"}
	}
}

func parseOptionalUUID(field string, raw *string) (*uuid.UUID, error) {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil, nil
	}
	id, err := uuid.Parse(strings.TrimSpace(*raw))
	if err != nil {
		return nil, &ValidationError{Field: field, Reason: "must be a valid UUID"}
	}
	return &id, nil
}

func (s *Service) auditAction(ctx context.Context, tenantID uuid.UUID, actorUserID, requestID, action, resourceType, resourceID string, meta map[string]any) {
	if s.auditor == nil {
		return
	}
	tid := tenantID
	if err := s.auditor.Record(ctx, audit.Event{
		TenantID:     &tid,
		ActorUserID:  actorUserID,
		Action:       action,
		ResourceType: resourceType,
		ResourceID:   resourceID,
		Outcome:      audit.OutcomeAllowed,
		RequestID:    requestID,
		Metadata:     meta,
	}); err != nil {
		s.logger.ErrorContext(ctx, "failed to record commerce audit event",
			slog.String("request_id", requestID),
			slog.String("action", action),
			slog.String("error", err.Error()),
		)
	}
}
