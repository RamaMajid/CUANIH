package identity

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

type fakeManagementRepo struct {
	lastOwnerErr bool
	userNotFound bool
}

func (f *fakeManagementRepo) CreateTenantWithOwner(_ context.Context, _, name, _, _ string) (MembershipSummary, error) {
	return MembershipSummary{
		TenantID:   uuid.New(),
		TenantName: name,
		Role:       "owner",
		Status:     "active",
	}, nil
}

func (f *fakeManagementRepo) ListTenantMembers(_ context.Context, _ uuid.UUID) ([]TenantMember, error) {
	return []TenantMember{
		{UserID: "u-owner", Email: "owner@toko.id", Name: "Owner", Role: "owner", Status: "active", CreatedAt: time.Now().UTC()},
	}, nil
}

func (f *fakeManagementRepo) AddTenantMemberByEmail(_ context.Context, _ uuid.UUID, email, roleName string) (TenantMember, error) {
	if f.userNotFound {
		return TenantMember{}, ErrUserNotFound
	}
	return TenantMember{UserID: "u-staff", Email: email, Name: "Staff", Role: roleName, Status: "active", CreatedAt: time.Now().UTC()}, nil
}

func (f *fakeManagementRepo) UpdateTenantMember(_ context.Context, _ uuid.UUID, memberUserID, roleName, status string) (TenantMember, error) {
	if f.lastOwnerErr {
		return TenantMember{}, ErrLastOwner
	}
	return TenantMember{UserID: memberUserID, Email: "staff@toko.id", Role: roleName, Status: status, CreatedAt: time.Now().UTC()}, nil
}

func TestManagementHandler_CreateTenantValidationAndSuccess(t *testing.T) {
	h := NewManagementHandler(&fakeManagementRepo{}, nil, nil)

	// Invalid timezone returns 400
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/tenants", bytes.NewBufferString(`{"name":"Toko Baru","timezone":"Not/Real","currency_code":"IDR"}`))
	reqBad = reqBad.WithContext(auth.WithIdentity(reqBad.Context(), auth.Identity{UserID: "u-1"}))
	recBad := httptest.NewRecorder()
	h.HandleCreateTenant(recBad, reqBad)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid timezone, got %d", recBad.Code)
	}

	// Valid payload returns 201
	reqOk := httptest.NewRequest(http.MethodPost, "/api/v1/tenants", bytes.NewBufferString(`{"name":"Warung Sejahtera","timezone":"Asia/Jakarta","currency_code":"IDR"}`))
	reqOk = reqOk.WithContext(auth.WithIdentity(reqOk.Context(), auth.Identity{UserID: "u-1"}))
	recOk := httptest.NewRecorder()
	h.HandleCreateTenant(recOk, reqOk)
	if recOk.Code != http.StatusCreated || !strings.Contains(recOk.Body.String(), "Warung Sejahtera") {
		t.Fatalf("expected 201 with tenant name, got %d (%s)", recOk.Code, recOk.Body.String())
	}
}

func TestManagementHandler_ProtectsLastOwnerAndRejectsUnknownEmail(t *testing.T) {
	tenantID := uuid.New()
	withOwnerCtx := func(r *http.Request) *http.Request {
		ctx := auth.WithIdentity(r.Context(), auth.Identity{UserID: "u-owner"})
		ctx = tenancy.WithTenantContext(ctx, tenancy.TenantContext{TenantID: tenantID, Role: "owner", Permissions: []string{"tenant:manage"}})
		return r.WithContext(ctx)
	}

	// Unknown user email returns 404 USER_NOT_FOUND
	hNotFound := NewManagementHandler(&fakeManagementRepo{userNotFound: true}, nil, nil)
	reqAdd := withOwnerCtx(httptest.NewRequest(http.MethodPost, "/api/v1/tenants/"+tenantID.String()+"/members", bytes.NewBufferString(`{"email":"ghost@toko.id","role":"staff"}`)))
	recAdd := httptest.NewRecorder()
	hNotFound.HandleAddMember(recAdd, reqAdd)
	if recAdd.Code != http.StatusNotFound || !strings.Contains(recAdd.Body.String(), "USER_NOT_FOUND") {
		t.Fatalf("expected 404 USER_NOT_FOUND, got %d (%s)", recAdd.Code, recAdd.Body.String())
	}

	// Demoting last owner returns 409 LAST_OWNER_REQUIRED
	hLast := NewManagementHandler(&fakeManagementRepo{lastOwnerErr: true}, nil, nil)
	reqUpd := withOwnerCtx(httptest.NewRequest(http.MethodPatch, "/api/v1/tenants/"+tenantID.String()+"/members/u-owner", bytes.NewBufferString(`{"role":"staff"}`)))
	reqUpd.SetPathValue("member_user_id", "u-owner")
	recUpd := httptest.NewRecorder()
	hLast.HandleUpdateMember(recUpd, reqUpd)
	if recUpd.Code != http.StatusConflict || !strings.Contains(recUpd.Body.String(), "LAST_OWNER_REQUIRED") {
		t.Fatalf("expected 409 LAST_OWNER_REQUIRED, got %d (%s)", recUpd.Code, recUpd.Body.String())
	}
}

