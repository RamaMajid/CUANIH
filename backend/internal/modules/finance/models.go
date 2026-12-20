package finance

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
	ErrNotFound         = errors.New("finance resource not found")
	ErrConflict         = errors.New("finance resource conflict")
	ErrInvalidReference = errors.New("referenced finance resource does not exist in this tenant")
)

// ValidationError carries field-level input validation errors.
type ValidationError struct {
	Field  string
	Reason string
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("validation failed on %s: %s", e.Field, e.Reason)
}

// Page wraps paginated list responses.
type Page[T any] struct {
	Items  []T `json:"items"`
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
	Total  int `json:"total"`
}

// Account represents a tenant-owned financial account (cash, bank, ewallet, etc.).
type Account struct {
	ID             uuid.UUID `json:"id"`
	TenantID       uuid.UUID `json:"tenant_id"`
	Name           string    `json:"name"`
	AccountType    string    `json:"account_type"`
	CurrencyCode   string    `json:"currency_code"`
	OpeningBalance string    `json:"opening_balance"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// Category represents a tenant-owned income or expense classification.
type Category struct {
	ID           uuid.UUID `json:"id"`
	TenantID     uuid.UUID `json:"tenant_id"`
	Name         string    `json:"name"`
	CategoryType string    `json:"category_type"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Transaction represents an authoritative income or expense ledger entry.
type Transaction struct {
	ID             uuid.UUID `json:"id"`
	TenantID       uuid.UUID `json:"tenant_id"`
	AccountID      uuid.UUID `json:"account_id"`
	CategoryID     uuid.UUID `json:"category_id"`
	Direction      string    `json:"direction"`
	Amount         string    `json:"amount"`
	CurrencyCode   string    `json:"currency_code"`
	OccurredAt     time.Time `json:"occurred_at"`
	SourceType     string    `json:"source_type"`
	ReferenceID    string    `json:"reference_id"`
	Description    string    `json:"description"`
	IdempotencyKey *string   `json:"idempotency_key,omitempty"`
	CreatedBy      string    `json:"created_by"`
	CreatedAt      time.Time `json:"created_at"`
}

// MetricDefinition exposes exact calculation rules for frontend and AI Analyst provenance (FR-022).
type MetricDefinition struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Formula string `json:"formula"`
	Unit    string `json:"unit"`
	Rules   string `json:"rules"`
}

// CategoryTotal summarizes period totals for a single category.
type CategoryTotal struct {
	CategoryID   uuid.UUID `json:"category_id"`
	CategoryName string    `json:"category_name"`
	CategoryType string    `json:"category_type"`
	TotalAmount  string    `json:"total_amount"`
	TxCount      int       `json:"transaction_count"`
}

// AccountReconciliation proves opening + prior + period == closing per account.
type AccountReconciliation struct {
	AccountID        uuid.UUID `json:"account_id"`
	AccountName      string    `json:"account_name"`
	AccountType      string    `json:"account_type"`
	CurrencyCode     string    `json:"currency_code"`
	OpeningForPeriod string    `json:"opening_for_period"`
	PeriodIncome     string    `json:"period_income"`
	PeriodExpense    string    `json:"period_expense"`
	PeriodNet        string    `json:"period_net"`
	ClosingBalance   string    `json:"closing_balance"`
	Balanced         bool      `json:"balanced"`
}

// ReconciliationSummary aggregates balance checks across all tenant accounts in the reporting currency.
type ReconciliationSummary struct {
	Balanced                 bool                    `json:"balanced"`
	SumAccountPeriodNet      string                  `json:"sum_account_period_net"`
	SummaryNetCashFlow       string                  `json:"summary_net_cash_flow"`
	Discrepancy              string                  `json:"discrepancy"`
	TotalOpeningForPeriod    string                  `json:"total_opening_for_period"`
	TotalClosingBalance      string                  `json:"total_closing_balance"`
	Accounts                 []AccountReconciliation `json:"accounts"`
	ExcludedNonMatchingCount int                     `json:"excluded_non_matching_currency_accounts"`
}

// TimeWindow describes the inclusive business dates and half-open UTC bounds used for calculation.
type TimeWindow struct {
	FromDate   string `json:"from_date"`
	ToDate     string `json:"to_date"`
	Timezone   string `json:"timezone"`
	StartUTC   string `json:"start_utc"`
	EndUTCExcl string `json:"end_utc_exclusive"`
}

// CashFlowSummary is the deterministic response for GET /finance/cashflow-summary.
type CashFlowSummary struct {
	TenantID          uuid.UUID             `json:"tenant_id"`
	CurrencyCode      string                `json:"currency_code"`
	Window            TimeWindow            `json:"window"`
	TotalIncome       string                `json:"total_income"`
	TotalExpense      string                `json:"total_expense"`
	NetCashFlow       string                `json:"net_cash_flow"`
	TransactionCount  int                   `json:"transaction_count"`
	ByCategory        []CategoryTotal       `json:"by_category"`
	Reconciliation    ReconciliationSummary `json:"reconciliation"`
	MetricDefinitions []MetricDefinition    `json:"metric_definitions"`
}

// ParseDecimalStrict parses a decimal string enforcing max 4 decimal places without floats.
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
