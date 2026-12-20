package commerce

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

type fakeMutationRepo struct {
	notFound bool
}

func (f *fakeMutationRepo) UpdateProduct(_ context.Context, tenantID, productID uuid.UUID, in UpdateProductInput) (Product, error) {
	if f.notFound {
		return Product{}, ErrNotFound
	}
	st := "active"
	if in.Status != nil {
		st = *in.Status
	}
	price := "50000.0000"
	if in.DefaultPrice != nil {
		price = *in.DefaultPrice
	}
	return Product{ID: productID, TenantID: tenantID, Name: "Updated Item", DefaultPrice: price, Status: st}, nil
}

func (f *fakeMutationRepo) UpdateCustomer(_ context.Context, tenantID, customerID uuid.UUID, in UpdatePartyInput) (Customer, error) {
	if f.notFound {
		return Customer{}, ErrNotFound
	}
	st := "active"
	if in.Status != nil {
		st = *in.Status
	}
	return Customer{ID: customerID, TenantID: tenantID, DisplayName: "Updated Cust", Status: st}, nil
}

func (f *fakeMutationRepo) UpdateSupplier(_ context.Context, tenantID, supplierID uuid.UUID, in UpdatePartyInput) (Supplier, error) {
	if f.notFound {
		return Supplier{}, ErrNotFound
	}
	return Supplier{ID: supplierID, TenantID: tenantID, DisplayName: "Updated Sup", Status: "active"}, nil
}

func TestMutationHandler_UpdateProductValidationAndArchive(t *testing.T) {
	tenantID := uuid.New()
	prodID := uuid.New()
	h := NewMutationHandler(&fakeMutationRepo{}, nil, nil)

	withCtx := func(r *http.Request) *http.Request {
		ctx := auth.WithIdentity(r.Context(), auth.Identity{UserID: "u-1"})
		ctx = tenancy.WithTenantContext(ctx, tenancy.TenantContext{TenantID: tenantID, Role: "owner", Permissions: []string{"commerce:write"}})
		r.SetPathValue("product_id", prodID.String())
		return r.WithContext(ctx)
	}

	// Negative price rejected
	reqBad := withCtx(httptest.NewRequest(http.MethodPatch, "/products", bytes.NewBufferString(`{"default_price":"-10"}`)))
	recBad := httptest.NewRecorder()
	h.HandleUpdateProduct(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for negative price, got %d", recBad.Code)
	}

	// Valid archive succeeds
	reqOk := withCtx(httptest.NewRequest(http.MethodPatch, "/products", bytes.NewBufferString(`{"status":"archived","default_price":"55000"}`)))
	recOk := httptest.NewRecorder()
	h.HandleUpdateProduct(recOk, reqOk)
	if recOk.Code != http.StatusOK || !strings.Contains(recOk.Body.String(), `"archived"`) {
		t.Fatalf("expected 200 archived, got %d (%s)", recOk.Code, recOk.Body.String())
	}
}

