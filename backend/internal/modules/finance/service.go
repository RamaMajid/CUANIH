package finance

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
)

// CreateAccountInput captures fields for creating a financial account.
type CreateAccountInput struct {
	Name           string `json:"name"`
	AccountType    string `json:"account_type"`
	CurrencyCode   string `json:"currency_code"`
	OpeningBalance string `json:"opening_balance"`
}

// CreateCategoryInput captures fields for creating an income/expense category.
type CreateCategoryInput struct {
	Name         string `json:"name"`
	CategoryType string `json:"category_type"`
}

// CreateTransactionInput captures fields for recording an income or expense transaction.
type CreateTransactionInput struct {
	AccountID    string     `json:"account_id"`
	CategoryID   string     `json:"category_id"`
	Direction    string     `json:"direction"`
	Amount       string     `json:"amount"`
	CurrencyCode string     `json:"currency_code"`
	OccurredAt   *time.Time `json:"occurred_at"`
	SourceType   string     `json:"source_type"`
	ReferenceID  string     `json:"reference_id"`
	Description  string     `json:"description"`
}

// Service enforces Phase 4 financial validation, decimal safety, reconciliation, and auditing.
type Service struct {
	repo    Repository
	auditor audit.Writer
	logger  *slog.Logger
	now     func() time.Time
}

// NewService creates a finance Service.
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

func (s *Service) CreateAccount(ctx context.Context, tenantID uuid.UUID, defaultCurrency, actorUserID, requestID string, in CreateAccountInput) (Account, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Account{}, &ValidationError{Field: "name", Reason: "is required"}
	}
	accType := strings.TrimSpace(in.AccountType)
	switch accType {
	case "cash", "bank", "ewallet", "receivable", "payable", "other":
	default:
		return Account{}, &ValidationError{Field: "account_type", Reason: "must be cash, bank, ewallet, receivable, payable, or other"}
	}

	currency := strings.ToUpper(strings.TrimSpace(in.CurrencyCode))
	if currency == "" {
		currency = strings.ToUpper(strings.TrimSpace(defaultCurrency))
	}
	if len(currency) != 3 {
		return Account{}, &ValidationError{Field: "currency_code", Reason: "must be a 3-letter ISO currency code"}
	}

	opening := decimal.Zero
	if strings.TrimSpace(in.OpeningBalance) != "" {
		var err error
		opening, err = ParseDecimalStrict("opening_balance", in.OpeningBalance)
		if err != nil {
			return Account{}, err
		}
	}

	created, err := s.repo.CreateAccount(ctx, Account{
		ID:             uuid.New(),
		TenantID:       tenantID,
		Name:           name,
		AccountType:    accType,
		CurrencyCode:   currency,
		OpeningBalance: FormatDecimal(opening),
		Status:         "active",
	})
	if err != nil {
		return Account{}, err
	}

	s.auditAction(ctx, tenantID, actorUserID, requestID, "finance.account_created", "financial_account", created.ID.String(), map[string]any{
		"account_type":  created.AccountType,
		"currency_code": created.CurrencyCode,
	})
	return created, nil
}

func (s *Service) ListAccounts(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[Account], error) {
	items, total, err := s.repo.ListAccounts(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[Account]{}, err
	}
	return Page[Account]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

func (s *Service) CreateCategory(ctx context.Context, tenantID uuid.UUID, in CreateCategoryInput) (Category, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Category{}, &ValidationError{Field: "name", Reason: "is required"}
	}
	ctype := strings.TrimSpace(in.CategoryType)
	if ctype != "income" && ctype != "expense" {
		return Category{}, &ValidationError{Field: "category_type", Reason: "must be 'income' or 'expense'"}
	}
	return s.repo.CreateCategory(ctx, Category{
		ID:           uuid.New(),
		TenantID:     tenantID,
		Name:         name,
		CategoryType: ctype,
		Status:       "active",
	})
}

func (s *Service) ListCategories(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[Category], error) {
	items, total, err := s.repo.ListCategories(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[Category]{}, err
	}
	return Page[Category]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

// CreateTransaction validates account/category ownership, direction/currency alignment, and idempotency.
func (s *Service) CreateTransaction(
	ctx context.Context,
	tenantID uuid.UUID,
	actorUserID, requestID, idempotencyKey string,
	in CreateTransactionInput,
) (Transaction, bool, error) {
	if idempotencyKey != "" {
		existing, err := s.repo.FindTransactionByIdempotencyKey(ctx, tenantID, idempotencyKey)
		if err != nil {
			return Transaction{}, false, err
		}
		if existing != nil {
			return *existing, true, nil
		}
	}

	accountID, err := uuid.Parse(strings.TrimSpace(in.AccountID))
	if err != nil {
		return Transaction{}, false, &ValidationError{Field: "account_id", Reason: "must be a valid UUID"}
	}
	categoryID, err := uuid.Parse(strings.TrimSpace(in.CategoryID))
	if err != nil {
		return Transaction{}, false, &ValidationError{Field: "category_id", Reason: "must be a valid UUID"}
	}
	direction := strings.TrimSpace(in.Direction)
	if direction != "income" && direction != "expense" {
		return Transaction{}, false, &ValidationError{Field: "direction", Reason: "must be 'income' or 'expense'"}
	}

	amount, err := ParseDecimalStrict("amount", in.Amount)
	if err != nil {
		return Transaction{}, false, err
	}
	if !amount.IsPositive() {
		return Transaction{}, false, &ValidationError{Field: "amount", Reason: "must be greater than zero"}
	}

	sourceType := strings.TrimSpace(in.SourceType)
	if sourceType == "" {
		sourceType = "manual"
	}
	switch sourceType {
	case "manual", "sale", "purchase", "import", "integration", "demo":
	default:
		return Transaction{}, false, &ValidationError{Field: "source_type", Reason: "must be manual, sale, purchase, import, integration, or demo"}
	}

	account, err := s.repo.GetAccount(ctx, tenantID, accountID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Transaction{}, false, ErrInvalidReference
		}
		return Transaction{}, false, err
	}
	category, err := s.repo.GetCategory(ctx, tenantID, categoryID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Transaction{}, false, ErrInvalidReference
		}
		return Transaction{}, false, err
	}

	if category.CategoryType != direction {
		return Transaction{}, false, &ValidationError{
			Field:  "category_id",
			Reason: "category_type must match transaction direction",
		}
	}

	currency := strings.ToUpper(strings.TrimSpace(in.CurrencyCode))
	if currency == "" {
		currency = strings.ToUpper(strings.TrimSpace(account.CurrencyCode))
	}
	if !strings.EqualFold(currency, strings.TrimSpace(account.CurrencyCode)) {
		return Transaction{}, false, &ValidationError{
			Field:  "currency_code",
			Reason: "must match the financial account currency",
		}
	}

	occurredAt := s.now().UTC()
	if in.OccurredAt != nil {
		occurredAt = in.OccurredAt.UTC()
	}

	var idemPtr *string
	if idempotencyKey != "" {
		k := idempotencyKey
		idemPtr = &k
	}

	created, err := s.repo.CreateTransaction(ctx, Transaction{
		ID:             uuid.New(),
		TenantID:       tenantID,
		AccountID:      accountID,
		CategoryID:     categoryID,
		Direction:      direction,
		Amount:         FormatDecimal(amount),
		CurrencyCode:   currency,
		OccurredAt:     occurredAt,
		SourceType:     sourceType,
		ReferenceID:    strings.TrimSpace(in.ReferenceID),
		Description:    strings.TrimSpace(in.Description),
		IdempotencyKey: idemPtr,
		CreatedBy:      actorUserID,
	})
	if err != nil {
		return Transaction{}, false, err
	}

	s.auditAction(ctx, tenantID, actorUserID, requestID, "finance.transaction_created", "financial_transaction", created.ID.String(), map[string]any{
		"direction":     created.Direction,
		"amount":        created.Amount,
		"currency_code": created.CurrencyCode,
		"source_type":   created.SourceType,
	})
	return created, false, nil
}

func (s *Service) ListTransactions(ctx context.Context, tenantID uuid.UUID, limit, offset int) (Page[Transaction], error) {
	items, total, err := s.repo.ListTransactions(ctx, tenantID, limit, offset)
	if err != nil {
		return Page[Transaction]{}, err
	}
	return Page[Transaction]{Items: items, Limit: limit, Offset: offset, Total: total}, nil
}

// GetCashFlowSummary loads tenant accounts, categories, and transactions up to the timezone-bounded EndUTC and computes deterministic totals.
func (s *Service) GetCashFlowSummary(ctx context.Context, tenantID uuid.UUID, currencyCode, fromDate, toDate, timezone string) (CashFlowSummary, error) {
	bounds, err := ResolveDateRangeInTimezone(fromDate, toDate, timezone)
	if err != nil {
		return CashFlowSummary{}, err
	}

	accounts, err := s.repo.ListAllAccounts(ctx, tenantID)
	if err != nil {
		return CashFlowSummary{}, err
	}
	categories, err := s.repo.ListAllCategories(ctx, tenantID)
	if err != nil {
		return CashFlowSummary{}, err
	}
	txs, err := s.repo.ListTransactionsBefore(ctx, tenantID, bounds.EndUTC)
	if err != nil {
		return CashFlowSummary{}, err
	}

	return ComputeCashFlowSummary(CashFlowInput{
		TenantID:     tenantID,
		CurrencyCode: currencyCode,
		Bounds:       bounds,
		Accounts:     accounts,
		Categories:   categories,
		Transactions: txs,
	})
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
		s.logger.ErrorContext(ctx, "failed to record finance audit event",
			slog.String("request_id", requestID),
			slog.String("action", action),
			slog.String("error", err.Error()),
		)
	}
}
