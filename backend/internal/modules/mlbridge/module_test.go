package mlbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

type captureAuditor struct {
	events []audit.Event
}

func (a *captureAuditor) Record(_ context.Context, ev audit.Event) error {
	a.events = append(a.events, ev)
	return nil
}

func withVerifiedContext(r *http.Request, tenantID uuid.UUID, userID string) *http.Request {
	ctx := auth.WithIdentity(r.Context(), auth.Identity{UserID: userID, Email: "owner@umkm.id"})
	ctx = tenancy.WithTenantContext(ctx, tenancy.TenantContext{
		TenantID:    tenantID,
		Currency:    "IDR",
		Role:        "owner",
		Permissions: []string{"tenant:read", "analytics:read"},
	})
	return r.WithContext(ctx)
}

func TestHandler_ForwardsVerifiedTenantAndReturnsMLResponse(t *testing.T) {
	t.Parallel()
	tenantA := uuid.New()

	var received map[string]any
	mlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/commerce/demand-forecast" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewDecoder(r.Body).Decode(&received)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok","horizon_days":7}`))
	}))
	defer mlSrv.Close()

	aud := &captureAuditor{}
	h := NewHandler(NewHTTPClient(mlSrv.URL, 3*time.Second), aud, nil)
	fn := h.ForwardTo("demand_forecast", "/api/v1/commerce/demand-forecast")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/intelligence/demand-forecast", bytes.NewBufferString(`{"horizon_days":7}`))
	req = withVerifiedContext(req, tenantA, "owner-1")
	rec := httptest.NewRecorder()
	fn.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("got status %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	if received["tenant_id"] != tenantA.String() {
		t.Fatalf("expected verified tenant_id %s stamped into forwarded payload, got %v", tenantA, received["tenant_id"])
	}
	if len(aud.events) != 1 || aud.events[0].Outcome != audit.OutcomeAllowed {
		t.Fatalf("expected allowed audit event, got %+v", aud.events)
	}
}

func TestHandler_BlocksCrossTenantBodyOverrideWithoutCallingMLEngine(t *testing.T) {
	t.Parallel()
	tenantA := uuid.New()
	tenantB := uuid.New()
	called := false

	mlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))
	defer mlSrv.Close()

	aud := &captureAuditor{}
	h := NewHandler(NewHTTPClient(mlSrv.URL, 3*time.Second), aud, nil)
	fn := h.ForwardTo("cashflow_forecast", "/api/v1/finance/cashflow-forecast")

	body := `{"tenant_id":"` + tenantB.String() + `","horizon_days":14}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/intelligence/cashflow-forecast", bytes.NewBufferString(body))
	req = withVerifiedContext(req, tenantA, "owner-1")
	rec := httptest.NewRecorder()
	fn.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("got status %d, want 403", rec.Code)
	}
	if called {
		t.Fatalf("ML Engine must never be called when payload tenant_id mismatches verified scope")
	}
	if len(aud.events) != 1 || aud.events[0].Outcome != audit.OutcomeDenied {
		t.Fatalf("expected denied audit event, got %+v", aud.events)
	}
}

func TestHandler_DegradesGracefullyWhenMLEngineUnavailable(t *testing.T) {
	t.Parallel()
	tenantA := uuid.New()

	// Closed test server simulates unreachable ML engine
	mlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	deadURL := mlSrv.URL
	mlSrv.Close()

	h := NewHandler(NewHTTPClient(deadURL, 2*time.Second), nil, nil)
	fn := h.ForwardTo("optimize_restock", "/api/v1/decisions/optimize-restock")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/intelligence/optimize-restock", bytes.NewBufferString(`{"max_budget":100000}`))
	req = withVerifiedContext(req, tenantA, "owner-1")
	rec := httptest.NewRecorder()
	fn.ServeHTTP(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("got status %d, want 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "ML_ENGINE_UNAVAILABLE") {
		t.Fatalf("expected ML_ENGINE_UNAVAILABLE envelope, got: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), deadURL) {
		t.Fatalf("503 response must not leak internal ML engine URL: %s", rec.Body.String())
	}
}

func TestHandler_SendsInternalServiceTokenAndHandles401(t *testing.T) {
	t.Parallel()
	tenantA := uuid.New()
	var seenToken string

	mlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenToken = r.Header.Get(InternalTokenHeader)
		if seenToken != "expected-secret-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer mlSrv.Close()

	// Valid token succeeds
	hValid := NewHandler(NewHTTPClient(mlSrv.URL, 3*time.Second).WithInternalToken("expected-secret-token"), nil, nil)
	reqOk := withVerifiedContext(
		httptest.NewRequest(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/intelligence/drift-evaluate", bytes.NewBufferString(`{}`)),
		tenantA, "owner-1",
	)
	recOk := httptest.NewRecorder()
	hValid.ForwardTo("drift_evaluate", "/api/v1/modelops/drift/evaluate").ServeHTTP(recOk, reqOk)
	if recOk.Code != http.StatusOK || seenToken != "expected-secret-token" {
		t.Fatalf("expected 200 with internal token header, got code=%d token=%q", recOk.Code, seenToken)
	}

	// Wrong token maps to 503 ML_ENGINE_AUTH_ERROR
	hBad := NewHandler(NewHTTPClient(mlSrv.URL, 3*time.Second).WithInternalToken("wrong-token"), nil, nil)
	reqBad := withVerifiedContext(
		httptest.NewRequest(http.MethodPost, "/api/v1/tenants/"+tenantA.String()+"/intelligence/drift-evaluate", bytes.NewBufferString(`{}`)),
		tenantA, "owner-1",
	)
	recBad := httptest.NewRecorder()
	hBad.ForwardTo("drift_evaluate", "/api/v1/modelops/drift/evaluate").ServeHTTP(recBad, reqBad)
	if recBad.Code != http.StatusServiceUnavailable || !strings.Contains(recBad.Body.String(), "ML_ENGINE_AUTH_ERROR") {
		t.Fatalf("expected 503 ML_ENGINE_AUTH_ERROR, got %d (%s)", recBad.Code, recBad.Body.String())
	}
}
