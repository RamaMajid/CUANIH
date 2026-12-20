package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lestrrat-go/jwx/v2/jwa"
	"github.com/lestrrat-go/jwx/v2/jwk"

	"github.com/RamaMajid/CUANIH/backend/internal/modules/finance"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

type stubFinanceRepo struct {
	accounts   map[string]finance.Account
	categories map[string]finance.Category
	txs        []finance.Transaction
}

func newStubFinanceRepo() *stubFinanceRepo {
	return &stubFinanceRepo{
		accounts:   map[string]finance.Account{},
		categories: map[string]finance.Category{},
	}
}

func (s *stubFinanceRepo) CreateAccount(_ context.Context, a finance.Account) (finance.Account, error) {
	s.accounts[a.TenantID.String()+"|"+a.ID.String()] = a
	return a, nil
}
func (s *stubFinanceRepo) GetAccount(_ context.Context, tenantID, accountID uuid.UUID) (finance.Account, error) {
	a, ok := s.accounts[tenantID.String()+"|"+accountID.String()]
	if !ok {
		return finance.Account{}, finance.ErrNotFound
	}
	return a, nil
}
func (s *stubFinanceRepo) ListAccounts(_ context.Context, tenantID uuid.UUID, _, _ int) ([]finance.Account, int, error) {
	items, _ := s.ListAllAccounts(context.Background(), tenantID)
	return items, len(items), nil
}
func (s *stubFinanceRepo) ListAllAccounts(_ context.Context, tenantID uuid.UUID) ([]finance.Account, error) {
	out := make([]finance.Account, 0)
	for _, a := range s.accounts {
		if a.TenantID == tenantID {
			out = append(out, a)
		}
	}
	return out, nil
}
func (s *stubFinanceRepo) CreateCategory(_ context.Context, c finance.Category) (finance.Category, error) {
	s.categories[c.TenantID.String()+"|"+c.ID.String()] = c
	return c, nil
}
func (s *stubFinanceRepo) GetCategory(_ context.Context, tenantID, categoryID uuid.UUID) (finance.Category, error) {
	c, ok := s.categories[tenantID.String()+"|"+categoryID.String()]
	if !ok {
		return finance.Category{}, finance.ErrNotFound
	}
	return c, nil
}
func (s *stubFinanceRepo) ListCategories(_ context.Context, tenantID uuid.UUID, _, _ int) ([]finance.Category, int, error) {
	items, _ := s.ListAllCategories(context.Background(), tenantID)
	return items, len(items), nil
}
func (s *stubFinanceRepo) ListAllCategories(_ context.Context, tenantID uuid.UUID) ([]finance.Category, error) {
	out := make([]finance.Category, 0)
	for _, c := range s.categories {
		if c.TenantID == tenantID {
			out = append(out, c)
		}
	}
	return out, nil
}
func (s *stubFinanceRepo) FindTransactionByIdempotencyKey(_ context.Context, _ uuid.UUID, _ string) (*finance.Transaction, error) {
	return nil, nil
}
func (s *stubFinanceRepo) CreateTransaction(_ context.Context, tx finance.Transaction) (finance.Transaction, error) {
	s.txs = append(s.txs, tx)
	return tx, nil
}
func (s *stubFinanceRepo) ListTransactions(_ context.Context, tenantID uuid.UUID, _, _ int) ([]finance.Transaction, int, error) {
	out := make([]finance.Transaction, 0)
	for _, tx := range s.txs {
		if tx.TenantID == tenantID {
			out = append(out, tx)
		}
	}
	return out, len(out), nil
}
func (s *stubFinanceRepo) ListTransactionsBefore(_ context.Context, tenantID uuid.UUID, endUTCExcl time.Time) ([]finance.Transaction, error) {
	out := make([]finance.Transaction, 0)
	for _, tx := range s.txs {
		if tx.TenantID == tenantID && tx.OccurredAt.Before(endUTCExcl) {
			out = append(out, tx)
		}
	}
	return out, nil
}

func TestServer_FinanceRBACReconciliationAndCrossTenant(t *testing.T) {
	t.Parallel()

	const (
		issuer   = "http://localhost:3000"
		audience = "cuanih-api"
		kid      = "finance-kid-1"
	)

	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	privJWK, _ := jwk.FromRaw(priv)
	pubJWK, _ := jwk.FromRaw(pub)
	_ = pubJWK.Set(jwk.KeyIDKey, kid)
	_ = pubJWK.Set(jwk.AlgorithmKey, jwa.EdDSA)

	keySet := jwk.NewSet()
	_ = keySet.AddKey(pubJWK)
	verifier, err := auth.NewStaticJWKSVerifier(keySet, issuer, audience, nil)
	if err != nil {
		t.Fatalf("creating verifier: %v", err)
	}

	tenantA := uuid.MustParse("aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa")
	tenantB := uuid.MustParse("bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb")

	idRepo := &fakeIdentityRepo{
		tenants: map[string]tenancy.TenantContext{
			tenantA.String() + "|owner-a": {
				TenantID: tenantA, TenantName: "Toko A", TenantStatus: "active",
				Timezone: "Asia/Jakarta", Currency: "IDR", MembershipStatus: "active",
				Role: "owner", Permissions: []string{"tenant:read", "finance:write"},
			},
			tenantA.String() + "|analyst-a": {
				TenantID: tenantA, TenantName: "Toko A", TenantStatus: "active",
				Timezone: "Asia/Jakarta", Currency: "IDR", MembershipStatus: "active",
				Role: "analyst", Permissions: []string{"tenant:read", "analytics:read"},
			},
		},
	}

	handler := NewHandler(ServerDeps{
		DB:       fakePinger{},
		Verifier: verifier,
		Identity: idRepo,
		Finance:  newStubFinanceRepo(),
		Auditor:  &fakeAuditWriter{},
	})

	now := time.Now().UTC()
	ownerTok := makeSignedJWT(t, privJWK, kid, "owner-a", "owner@a.id", issuer, audience, now.Add(-time.Minute), now.Add(10*time.Minute))
	analystTok := makeSignedJWT(t, privJWK, kid, "analyst-a", "analyst@a.id", issuer, audience, now.Add(-time.Minute), now.Add(10*time.Minute))

	doReq := func(method, path, token, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Authorization", "Bearer "+token)
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Owner creates account & category
	accRec := doReq(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/finance/accounts", ownerTok, `{"name":"Kas","account_type":"cash","opening_balance":"100000"}`)
	if accRec.Code != http.StatusCreated {
		t.Fatalf("create account: got %d (%s)", accRec.Code, accRec.Body.String())
	}
	var acc finance.Account
	_ = json.Unmarshal(accRec.Body.Bytes(), &acc)

	catRec := doReq(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/finance/categories", ownerTok, `{"name":"Penjualan","category_type":"income"}`)
	if catRec.Code != http.StatusCreated {
		t.Fatalf("create category: got %d (%s)", catRec.Code, catRec.Body.String())
	}
	var cat finance.Category
	_ = json.Unmarshal(catRec.Body.Bytes(), &cat)

	// 2. Analyst cannot post transaction (403)
	if r := doReq(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/finance/transactions", analystTok, `{"account_id":"`+acc.ID.String()+`","category_id":"`+cat.ID.String()+`","direction":"income","amount":"50000"}`); r.Code != http.StatusForbidden {
		t.Fatalf("analyst create tx: got %d, want 403", r.Code)
	}

	// 3. Owner posts transaction (201) and analyst reads cashflow-summary (200)
	txBody := `{"account_id":"` + acc.ID.String() + `","category_id":"` + cat.ID.String() + `","direction":"income","amount":"50000.50","occurred_at":"2026-12-20T05:00:00Z"}`
	if r := doReq(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/finance/transactions", ownerTok, txBody); r.Code != http.StatusCreated {
		t.Fatalf("owner create tx: got %d (%s)", r.Code, r.Body.String())
	}

	sumRec := doReq(http.MethodGet, "/api/v1/tenants/"+tenantA.String()+"/finance/cashflow-summary?from=2026-12-20&to=2026-12-20", analystTok, "")
	if sumRec.Code != http.StatusOK {
		t.Fatalf("analyst cashflow summary: got %d (%s)", sumRec.Code, sumRec.Body.String())
	}
	var summary finance.CashFlowSummary
	_ = json.Unmarshal(sumRec.Body.Bytes(), &summary)
	if summary.TotalIncome != "50000.5000" || !summary.Reconciliation.Balanced || len(summary.MetricDefinitions) == 0 {
		t.Fatalf("unexpected cashflow summary: %+v", summary)
	}

	// 4. Cross-tenant cashflow summary denied (403)
	if r := doReq(http.MethodGet, "/api/v1/tenants/"+tenantB.String()+"/finance/cashflow-summary?from=2026-12-20&to=2026-12-20", ownerTok, ""); r.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant cashflow summary: got %d, want 403", r.Code)
	}
}
