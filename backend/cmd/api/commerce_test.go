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

	"github.com/RamaMajid/CUANIH/backend/internal/modules/commerce"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

type stubCommerceRepo struct {
	caps     map[uuid.UUID]commerce.Capabilities
	products map[string]commerce.Product
	sales    []commerce.Sale
}

func newStubCommerceRepo() *stubCommerceRepo {
	return &stubCommerceRepo{
		caps:     map[uuid.UUID]commerce.Capabilities{},
		products: map[string]commerce.Product{},
	}
}

func (s *stubCommerceRepo) GetCapabilities(_ context.Context, tenantID uuid.UUID) (commerce.Capabilities, error) {
	return s.caps[tenantID], nil
}
func (s *stubCommerceRepo) UpsertCapabilities(_ context.Context, tenantID uuid.UUID, caps commerce.Capabilities) (commerce.Capabilities, error) {
	s.caps[tenantID] = caps
	return caps, nil
}
func (s *stubCommerceRepo) CreateProduct(_ context.Context, p commerce.Product) (commerce.Product, error) {
	s.products[p.TenantID.String()+"|"+p.ID.String()] = p
	return p, nil
}
func (s *stubCommerceRepo) GetProduct(_ context.Context, tenantID, productID uuid.UUID) (commerce.Product, error) {
	p, ok := s.products[tenantID.String()+"|"+productID.String()]
	if !ok {
		return commerce.Product{}, commerce.ErrNotFound
	}
	return p, nil
}
func (s *stubCommerceRepo) ListProducts(_ context.Context, tenantID uuid.UUID, _, _ int) ([]commerce.Product, int, error) {
	out := make([]commerce.Product, 0)
	for _, p := range s.products {
		if p.TenantID == tenantID {
			out = append(out, p)
		}
	}
	return out, len(out), nil
}
func (s *stubCommerceRepo) CreateCustomer(_ context.Context, c commerce.Customer) (commerce.Customer, error) {
	return c, nil
}
func (s *stubCommerceRepo) ListCustomers(_ context.Context, _ uuid.UUID, _, _ int) ([]commerce.Customer, int, error) {
	return []commerce.Customer{}, 0, nil
}
func (s *stubCommerceRepo) CreateSupplier(_ context.Context, sp commerce.Supplier) (commerce.Supplier, error) {
	return sp, nil
}
func (s *stubCommerceRepo) ListSuppliers(_ context.Context, _ uuid.UUID, _, _ int) ([]commerce.Supplier, int, error) {
	return []commerce.Supplier{}, 0, nil
}
func (s *stubCommerceRepo) FindSaleByIdempotencyKey(_ context.Context, tenantID uuid.UUID, key string) (*commerce.Sale, error) {
	for i := range s.sales {
		if s.sales[i].TenantID == tenantID && s.sales[i].IdempotencyKey != nil && *s.sales[i].IdempotencyKey == key {
			cp := s.sales[i]
			return &cp, nil
		}
	}
	return nil, nil
}
func (s *stubCommerceRepo) CreateSale(_ context.Context, sale commerce.Sale) (commerce.Sale, error) {
	s.sales = append(s.sales, sale)
	return sale, nil
}
func (s *stubCommerceRepo) ListSales(_ context.Context, tenantID uuid.UUID, _, _ int) ([]commerce.Sale, int, error) {
	out := make([]commerce.Sale, 0)
	for _, sl := range s.sales {
		if sl.TenantID == tenantID {
			out = append(out, sl)
		}
	}
	return out, len(out), nil
}
func (s *stubCommerceRepo) FindPurchaseByIdempotencyKey(_ context.Context, _ uuid.UUID, _ string) (*commerce.Purchase, error) {
	return nil, nil
}
func (s *stubCommerceRepo) CreatePurchase(_ context.Context, p commerce.Purchase) (commerce.Purchase, error) {
	return p, nil
}
func (s *stubCommerceRepo) ListPurchases(_ context.Context, _ uuid.UUID, _, _ int) ([]commerce.Purchase, int, error) {
	return []commerce.Purchase{}, 0, nil
}
func (s *stubCommerceRepo) CreateStockMovement(_ context.Context, mv commerce.StockMovement) (commerce.StockMovement, error) {
	return mv, nil
}
func (s *stubCommerceRepo) ListStockMovements(_ context.Context, _ uuid.UUID, _, _ int) ([]commerce.StockMovement, int, error) {
	return []commerce.StockMovement{}, 0, nil
}

func TestServer_CommerceRBACAndCrossTenantIsolation(t *testing.T) {
	t.Parallel()

	const (
		issuer   = "http://localhost:3000"
		audience = "cuanih-api"
		kid      = "commerce-kid-1"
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
				Role: "owner", Permissions: []string{"tenant:read", "tenant:manage", "commerce:write"},
			},
			tenantA.String() + "|staff-a": {
				TenantID: tenantA, TenantName: "Toko A", TenantStatus: "active",
				Timezone: "Asia/Jakarta", Currency: "IDR", MembershipStatus: "active",
				Role: "staff", Permissions: []string{"tenant:read", "commerce:write"},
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
		Commerce: newStubCommerceRepo(),
		Auditor:  &fakeAuditWriter{},
	})

	now := time.Now().UTC()
	ownerTok := makeSignedJWT(t, privJWK, kid, "owner-a", "owner@a.id", issuer, audience, now.Add(-time.Minute), now.Add(10*time.Minute))
	staffTok := makeSignedJWT(t, privJWK, kid, "staff-a", "staff@a.id", issuer, audience, now.Add(-time.Minute), now.Add(10*time.Minute))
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

	// 1. Owner creates product -> 201
	rec := doReq(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/products", ownerTok, `{"name":"Kopi Susu","kind":"product","default_price":"18000"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("owner create product: got %d, want 201 (%s)", rec.Code, rec.Body.String())
	}
	var createdProd commerce.Product
	_ = json.Unmarshal(rec.Body.Bytes(), &createdProd)

	// 2. Analyst can read products (200) but cannot create product (403)
	if r := doReq(http.MethodGet, "/api/v1/tenants/"+tenantA.String()+"/products", analystTok, ""); r.Code != http.StatusOK {
		t.Fatalf("analyst list products: got %d, want 200", r.Code)
	}
	if r := doReq(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/products", analystTok, `{"name":"Blocked","kind":"product","default_price":"1000"}`); r.Code != http.StatusForbidden {
		t.Fatalf("analyst create product: got %d, want 403", r.Code)
	}

	// 3. Staff cannot toggle capabilities (403), owner can (200)
	if r := doReq(http.MethodPut, "/api/v1/tenants/"+tenantA.String()+"/capabilities", staffTok, `{"inventory":true}`); r.Code != http.StatusForbidden {
		t.Fatalf("staff update capabilities: got %d, want 403", r.Code)
	}
	if r := doReq(http.MethodGet, "/api/v1/tenants/"+tenantA.String()+"/stock-movements", ownerTok, ""); r.Code != http.StatusForbidden {
		t.Fatalf("stock movements while disabled: got %d, want 403", r.Code)
	}
	if r := doReq(http.MethodPut, "/api/v1/tenants/"+tenantA.String()+"/capabilities", ownerTok, `{"inventory":true}`); r.Code != http.StatusOK {
		t.Fatalf("owner enable inventory: got %d, want 200", r.Code)
	}

	// 4. Cross-tenant access to Tenant B products and sales is strictly denied (403)
	if r := doReq(http.MethodGet, "/api/v1/tenants/"+tenantB.String()+"/products", ownerTok, ""); r.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant GET products: got %d, want 403", r.Code)
	}
	if r := doReq(http.MethodPost, "/api/v1/tenants/"+tenantB.String()+"/sales", ownerTok, `{"items":[{"product_id":"`+createdProd.ID.String()+`","quantity":"1","unit_price":"1000"}]}`); r.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant POST sales: got %d, want 403", r.Code)
	}

	// 5. Invalid negative price rejected with 400 BAD_REQUEST
	if r := doReq(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/products", ownerTok, `{"name":"Negative","kind":"product","default_price":"-5"}`); r.Code != http.StatusBadRequest {
		t.Fatalf("negative price: got %d, want 400", r.Code)
	}
}

