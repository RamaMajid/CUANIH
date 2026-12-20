package finance

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
)

type memRepo struct {
	mu         sync.Mutex
	accounts   map[string]Account
	categories map[string]Category
	txs        []Transaction
}

func newMemRepo() *memRepo {
	return &memRepo{
		accounts:   map[string]Account{},
		categories: map[string]Category{},
	}
}

func (m *memRepo) CreateAccount(_ context.Context, a Account) (Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.accounts[a.TenantID.String()+"|"+a.ID.String()] = a
	return a, nil
}
func (m *memRepo) GetAccount(_ context.Context, tenantID, accountID uuid.UUID) (Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.accounts[tenantID.String()+"|"+accountID.String()]
	if !ok {
		return Account{}, ErrNotFound
	}
	return a, nil
}
func (m *memRepo) ListAccounts(_ context.Context, tenantID uuid.UUID, _, _ int) ([]Account, int, error) {
	items, _ := m.ListAllAccounts(context.Background(), tenantID)
	return items, len(items), nil
}
func (m *memRepo) ListAllAccounts(_ context.Context, tenantID uuid.UUID) ([]Account, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Account
	for _, a := range m.accounts {
		if a.TenantID == tenantID {
			out = append(out, a)
		}
	}
	return out, nil
}
func (m *memRepo) CreateCategory(_ context.Context, c Category) (Category, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.categories[c.TenantID.String()+"|"+c.ID.String()] = c
	return c, nil
}
func (m *memRepo) GetCategory(_ context.Context, tenantID, categoryID uuid.UUID) (Category, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.categories[tenantID.String()+"|"+categoryID.String()]
	if !ok {
		return Category{}, ErrNotFound
	}
	return c, nil
}
func (m *memRepo) ListCategories(_ context.Context, tenantID uuid.UUID, _, _ int) ([]Category, int, error) {
	items, _ := m.ListAllCategories(context.Background(), tenantID)
	return items, len(items), nil
}
func (m *memRepo) ListAllCategories(_ context.Context, tenantID uuid.UUID) ([]Category, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Category
	for _, c := range m.categories {
		if c.TenantID == tenantID {
			out = append(out, c)
		}
	}
	return out, nil
}
func (m *memRepo) FindTransactionByIdempotencyKey(_ context.Context, tenantID uuid.UUID, key string) (*Transaction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.txs {
		if m.txs[i].TenantID == tenantID && m.txs[i].IdempotencyKey != nil && *m.txs[i].IdempotencyKey == key {
			cp := m.txs[i]
			return &cp, nil
		}
	}
	return nil, nil
}
func (m *memRepo) CreateTransaction(_ context.Context, tx Transaction) (Transaction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.txs = append(m.txs, tx)
	return tx, nil
}
func (m *memRepo) ListTransactions(_ context.Context, tenantID uuid.UUID, _, _ int) ([]Transaction, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Transaction
	for _, tx := range m.txs {
		if tx.TenantID == tenantID {
			out = append(out, tx)
		}
	}
	return out, len(out), nil
}
func (m *memRepo) ListTransactionsBefore(_ context.Context, tenantID uuid.UUID, endUTCExcl time.Time) ([]Transaction, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Transaction
	for _, tx := range m.txs {
		if tx.TenantID == tenantID && tx.OccurredAt.Before(endUTCExcl) {
			out = append(out, tx)
		}
	}
	return out, nil
}

type noopAuditor struct{}

func (noopAuditor) Record(_ context.Context, _ audit.Event) error { return nil }

func TestService_TransactionValidationAndIdempotency(t *testing.T) {
	t.Parallel()

	repo := newMemRepo()
	svc := NewService(repo, noopAuditor{}, nil)
	tenantA := uuid.New()
	tenantB := uuid.New()

	accA, _ := svc.CreateAccount(context.Background(), tenantA, "IDR", "u1", "r1", CreateAccountInput{
		Name: "Kas A", AccountType: "cash", OpeningBalance: "100000",
	})
	accB, _ := svc.CreateAccount(context.Background(), tenantB, "IDR", "u2", "r2", CreateAccountInput{
		Name: "Kas B", AccountType: "cash",
	})
	incCatA, _ := svc.CreateCategory(context.Background(), tenantA, CreateCategoryInput{Name: "Sales", CategoryType: "income"})
	expCatA, _ := svc.CreateCategory(context.Background(), tenantA, CreateCategoryInput{Name: "Utilities", CategoryType: "expense"})

	// 1. Reject direction vs category_type mismatch
	if _, _, err := svc.CreateTransaction(context.Background(), tenantA, "u1", "r3", "", CreateTransactionInput{
		AccountID: accA.ID.String(), CategoryID: expCatA.ID.String(), Direction: "income", Amount: "5000",
	}); err == nil {
		t.Fatalf("expected validation error when posting income to expense category")
	}

	// 2. Reject currency mismatch against account currency
	if _, _, err := svc.CreateTransaction(context.Background(), tenantA, "u1", "r4", "", CreateTransactionInput{
		AccountID: accA.ID.String(), CategoryID: incCatA.ID.String(), Direction: "income", Amount: "5000", CurrencyCode: "USD",
	}); err == nil {
		t.Fatalf("expected validation error for mismatched currency")
	}

	// 3. Reject zero/negative amount
	if _, _, err := svc.CreateTransaction(context.Background(), tenantA, "u1", "r5", "", CreateTransactionInput{
		AccountID: accA.ID.String(), CategoryID: incCatA.ID.String(), Direction: "income", Amount: "0",
	}); err == nil {
		t.Fatalf("expected validation error for zero amount")
	}

	// 4. Reject cross-tenant account reference
	if _, _, err := svc.CreateTransaction(context.Background(), tenantA, "u1", "r6", "", CreateTransactionInput{
		AccountID: accB.ID.String(), CategoryID: incCatA.ID.String(), Direction: "income", Amount: "5000",
	}); !errors.Is(err, ErrInvalidReference) {
		t.Fatalf("expected ErrInvalidReference for Tenant B account, got %v", err)
	}

	// 5. Valid transaction + idempotent replay
	tx, replayed, err := svc.CreateTransaction(context.Background(), tenantA, "u1", "r7", "fin-idem-1", CreateTransactionInput{
		AccountID: accA.ID.String(), CategoryID: incCatA.ID.String(), Direction: "income", Amount: "50000.25",
	})
	if err != nil || replayed || tx.Amount != "50000.2500" {
		t.Fatalf("expected fresh transaction 50000.2500, got replayed=%v amount=%q err=%v", replayed, tx.Amount, err)
	}
	tx2, replayed2, err := svc.CreateTransaction(context.Background(), tenantA, "u1", "r8", "fin-idem-1", CreateTransactionInput{
		AccountID: accA.ID.String(), CategoryID: incCatA.ID.String(), Direction: "income", Amount: "50000.25",
	})
	if err != nil || !replayed2 || tx2.ID != tx.ID {
		t.Fatalf("expected idempotent replay, got replayed=%v id=%s err=%v", replayed2, tx2.ID, err)
	}
}
