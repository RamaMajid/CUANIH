package commerce

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

const (
	MaxDecimalScale = 4
	DefaultPageSize = 20
	MaxPageSize     = 100
)

var (
	ErrNotFound           = errors.New("resource not found")
	ErrConflict           = errors.New("resource conflict")
	ErrCapabilityDisabled = errors.New("required tenant capability is disabled")
	ErrInvalidReference   = errors.New("referenced resource does not exist in this tenant")
)

// ValidationError carries field-level validation failure details.
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("validation failed on %s: %s", e.Field, e.Reason)
}

// Page wraps paginated collection responses.
type Page[T any] struct {
	Items  []T `json:"items"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
	Total  int `json:"total"`
}

// Capabilities controls optional workflow features per tenant.
type Capabilities struct {
	Inventory bool `json:"inventory"`
}

// Product represents a tenant-owned sellable product or service.
type Product struct {
	ID            uuid.UUID `json:"id"`
	TenantID      uuid.UUID `json:"tenant_id"`
	Name          string    `json:"name"`
	Kind          string    `json:"kind"`
	Category      string    `json:"category"`
	SKU           *string   `json:"sku"`
	UnitOfMeasure string    `json:"unit_of_measure"`
	DefaultPrice  string    `json:"default_price"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

// Customer represents a tenant-owned customer record.
type Customer struct {
	ID          uuid.UUID `json:"id"`
	TenantID    uuid.UUID `json:"tenant_id"`
	DisplayName string    `json:"display_name"`
	ContactInfo string    `json:"contact_info"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Supplier represents a tenant-owned supplier record.
type Supplier struct {
	ID          uuid.UUID `json:"id"`
	TenantID    uuid.UUID `json:"tenant_id"`
	DisplayName string    `json:"display_name"`
	ContactInfo string    `json:"contact_info"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Sale represents a recorded sale header with deterministic decimal total and line items.
type Sale struct {
	ID             uuid.UUID  `json:"id"`
	TenantID       uuid.UUID  `json:"tenant_id"`
	CustomerID     *uuid.UUID `json:"customer_id"`
	Status         string     `json:"status"`
	OccurredAt     time.Time  `json:"occurred_at"`
	SourceType     string     `json:"source_type"`
	IdempotencyKey *string    `json:"idempotency_key,omitempty"`
	TotalAmount    string     `json:"total_amount"`
	CurrencyCode   string     `json:"currency_code"`
	CreatedBy      string     `json:"created_by"`
	Items          []SaleItem `json:"items"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
}

// SaleItem represents one line item within a sale.
type SaleItem struct {
	ID        uuid.UUID `json:"id"`
	SaleID    uuid.UUID `json:"sale_id"`
	ProductID uuid.UUID `json:"product_id"`
	Quantity  string    `json:"quantity"`
	UnitPrice string    `json:"unit_price"`
	Discount  string    `json:"discount"`
	LineTotal string    `json:"line_total"`
}

// Purchase represents a recorded purchase header with deterministic decimal total and line items.
type Purchase struct {
	ID             uuid.UUID      `json:"id"`
	TenantID       uuid.UUID      `json:"tenant_id"`
	SupplierID     *uuid.UUID     `json:"supplier_id"`
	Status         string         `json:"status"`
	OccurredAt     time.Time      `json:"occurred_at"`
	SourceType     string         `json:"source_type"`
	IdempotencyKey *string        `json:"idempotency_key,omitempty"`
	TotalAmount    string         `json:"total_amount"`
	CurrencyCode   string         `json:"currency_code"`
	CreatedBy      string         `json:"created_by"`
	Items          []PurchaseItem `json:"items"`
	CreatedAt      time.Time      `json:"created_at"`
	UpdatedAt      time.Time      `json:"updated_at"`
}

// PurchaseItem represents one line item within a purchase.
type PurchaseItem struct {
	ID         uuid.UUID `json:"id"`
	PurchaseID uuid.UUID `json:"purchase_id"`
	ProductID  uuid.UUID `json:"product_id"`
	Quantity   string    `json:"quantity"`
	UnitCost   string    `json:"unit_cost"`
	LineTotal  string    `json:"line_total"`
}

// StockMovement represents a capability-gated inventory quantity change.
type StockMovement struct {
	ID            uuid.UUID `json:"id"`
	TenantID      uuid.UUID `json:"tenant_id"`
	ProductID     uuid.UUID `json:"product_id"`
	MovementType  string    `json:"movement_type"`
	QuantityDelta string    `json:"quantity_delta"`
	OccurredAt    time.Time `json:"occurred_at"`
	SourceType    string    `json:"source_type"`
	ReferenceID   string    `json:"reference_id"`
	CreatedBy     string    `json:"created_by"`
	CreatedAt     time.Time `json:"created_at"`
}

// ParseDecimalStrict parses a decimal string enforcing max scale 4 (NUMERIC(18,4)) without floats.
func ParseDecimalStrict(field, raw string) (decimal.Decimal, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return decimal.Zero, &ValidationError{Field: field, Reason: "is required"}
	}
	d, err := decimal.NewFromString(trimmed)
	if err != nil {
		return decimal.Zero, &ValidationError{Field: field, Reason: "must be a valid decimal string"}
	}
	if -d.Exponent() > MaxDecimalScale {
		return decimal.Zero, &ValidationError{Field: field, Reason: "must have at most 4 decimal places"}
	}
	return d, nil
}

// FormatDecimal formats a decimal consistently to 4 fixed decimal places matching NUMERIC(18,4).
func FormatDecimal(d decimal.Decimal) string {
	return d.StringFixed(MaxDecimalScale)
}

