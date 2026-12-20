package tenancy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
)

type stubMembershipReader struct {
	records map[string]TenantContext
}

func (s *stubMembershipReader) GetTenantMembership(_ context.Context, tenantID uuid.UUID, userID string) (TenantContext, error) {
	key := tenantID.String() + "|" + userID
	tc, ok := s.records[key]
	if !ok {
		return TenantContext{}, ErrMembershipNotFound
	}
	return tc, nil
}

type memoryAuditor struct {
	mu     sync.Mutex
	events []audit.Event
}

func (m *memoryAuditor) Record(_ context.Context, ev audit.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, ev)
	return nil
}

func TestRequireTenantAccess(t *testing.T) {
	t.Parallel()

	tenantA := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	tenantB := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	tenantSuspended := uuid.MustParse("33333333-3333-4333-8333-333333333333")

	reader := &stubMembershipReader{
		records: map[string]TenantContext{
			tenantA.String() + "|user-a": {
				TenantID:         tenantA,
				TenantName:       "Toko A",
				TenantStatus:     "active",
				Timezone:         "Asia/Jakarta",
				Currency:         "IDR",
				MembershipStatus: "active",
				Role:             "owner",
				Permissions:      []string{"tenant:read", "tenant:manage"},
			},
			tenantA.String() + "|user-staff": {
				TenantID:         tenantA,
				TenantName:       "Toko A",
				TenantStatus:     "active",
				Timezone:         "Asia/Jakarta",
				Currency:         "IDR",
				MembershipStatus: "active",
				Role:             "staff",
				Permissions:      []string{"tenant:read"},
			},
			tenantA.String() + "|user-suspended": {
				TenantID:         tenantA,
				TenantName:       "Toko A",
				TenantStatus:     "active",
				Timezone:         "Asia/Jakarta",
				Currency:         "IDR",
				MembershipStatus: "suspended",
				Role:             "staff",
				Permissions:      []string{"tenant:read"},
			},
			tenantSuspended.String() + "|user-a": {
				TenantID:         tenantSuspended,
				TenantName:       "Toko Nonaktif",
				TenantStatus:     "suspended",
				Timezone:         "Asia/Jakarta",
				Currency:         "IDR",
				MembershipStatus: "active",
				Role:             "owner",
				Permissions:      []string{"tenant:read"},
			},
			tenantB.String() + "|user-b": {
				TenantID:         tenantB,
				TenantName:       "Toko B",
				TenantStatus:     "active",
				Timezone:         "Asia/Jakarta",
				Currency:         "IDR",
				MembershipStatus: "active",
				Role:             "owner",
				Permissions:      []string{"tenant:read", "tenant:manage"},
			},
		},
	}

	tests := []struct {
		name           string
		userID         string
		targetTenantID string
		requiredPerms  []string
		wantStatus     int
		wantAuditCount int
	}{
		{
			name:           "owner accesses own tenant",
			userID:         "user-a",
			targetTenantID: tenantA.String(),
			requiredPerms:  []string{"tenant:read"},
			wantStatus:     http.StatusOK,
			wantAuditCount: 0,
		},
		{
			name:           "cross-tenant access denied for tenant A owner requesting tenant B",
			userID:         "user-a",
			targetTenantID: tenantB.String(),
			requiredPerms:  []string{"tenant:read"},
			wantStatus:     http.StatusForbidden,
			wantAuditCount: 1,
		},
		{
			name:           "user with no memberships denied",
			userID:         "user-outsider",
			targetTenantID: tenantA.String(),
			requiredPerms:  []string{"tenant:read"},
			wantStatus:     http.StatusForbidden,
			wantAuditCount: 1,
		},
		{
			name:           "suspended membership denied",
			userID:         "user-suspended",
			targetTenantID: tenantA.String(),
			requiredPerms:  []string{"tenant:read"},
			wantStatus:     http.StatusForbidden,
			wantAuditCount: 1,
		},
		{
			name:           "suspended tenant denied",
			userID:         "user-a",
			targetTenantID: tenantSuspended.String(),
			requiredPerms:  []string{"tenant:read"},
			wantStatus:     http.StatusForbidden,
			wantAuditCount: 1,
		},
		{
			name:           "insufficient RBAC permission denied",
			userID:         "user-staff",
			targetTenantID: tenantA.String(),
			requiredPerms:  []string{"tenant:manage"},
			wantStatus:     http.StatusForbidden,
			wantAuditCount: 1,
		},
		{
			name:           "invalid tenant uuid rejected with 400",
			userID:         "user-a",
			targetTenantID: "not-a-uuid",
			requiredPerms:  []string{"tenant:read"},
			wantStatus:     http.StatusBadRequest,
			wantAuditCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			auditor := &memoryAuditor{}
			mux := http.NewServeMux()
			mw := RequireTenantAccess(reader, auditor, nil, tt.requiredPerms...)
			mux.Handle("GET /api/v1/tenants/{tenant_id}/context", mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, ok := FromContext(r.Context()); !ok {
					t.Fatalf("expected TenantContext in context")
				}
				w.WriteHeader(http.StatusOK)
			})))

			req := httptest.NewRequest(http.MethodGet, "/api/v1/tenants/"+tt.targetTenantID+"/context", nil)
			req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UserID: tt.userID}))
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("got status %d, want %d (body=%s)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if len(auditor.events) != tt.wantAuditCount {
				t.Fatalf("got %d audit events, want %d", len(auditor.events), tt.wantAuditCount)
			}
			if tt.wantAuditCount > 0 && auditor.events[0].Outcome != audit.OutcomeDenied {
				t.Fatalf("expected denied audit outcome, got %q", auditor.events[0].Outcome)
			}
		})
	}
}
