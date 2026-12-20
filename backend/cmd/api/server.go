package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/RamaMajid/CUANIH/backend/internal/modules/identity"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/audit"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/auth"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/httpx"
	"github.com/RamaMajid/CUANIH/backend/internal/platform/tenancy"
)

// DBPinger checks PostgreSQL connectivity for /ready.
type DBPinger interface {
	Ping(ctx context.Context) error
}

// ServerDeps groups dependencies required to build the API HTTP handler.
type ServerDeps struct {
	Logger         *slog.Logger
	DB             DBPinger
	Verifier       auth.Verifier
	Identity       identity.Repository
	Auditor        audit.Writer
	AllowedOrigins []string
}

type healthResponse struct {
	Status  string `json:"status"`
	Service string `json:"service"`
}

type readyChecks struct {
	Database string `json:"database"`
	JWKS     string `json:"jwks"`
}

type readyResponse struct {
	Status string      `json:"status"`
	Checks readyChecks `json:"checks"`
}

// NewHandler wires routes and platform middleware according to the Phase 2 API contract.
func NewHandler(deps ServerDeps) http.Handler {
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}

	mux := http.NewServeMux()
	idHandler := identity.NewHandler(deps.Identity, logger)
	requireAuth := auth.RequireAuth(deps.Verifier)
	requireTenantRead := tenancy.RequireTenantAccess(deps.Identity, deps.Auditor, logger, "tenant:read")

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, healthResponse{
			Status:  "ok",
			Service: "cuanih-api",
		})
	})

	mux.HandleFunc("GET /ready", func(w http.ResponseWriter, r *http.Request) {
		checkCtx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()

		checks := readyChecks{
			Database: "ok",
			JWKS:     "ok",
		}
		ready := true

		if deps.DB == nil || deps.DB.Ping(checkCtx) != nil {
			checks.Database = "unavailable"
			ready = false
		}
		if deps.Verifier == nil || deps.Verifier.Ping(checkCtx) != nil {
			checks.JWKS = "unavailable"
			ready = false
		}

		if !ready {
			httpx.WriteError(w, r, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "required service dependencies are unavailable")
			return
		}

		httpx.WriteJSON(w, http.StatusOK, readyResponse{
			Status: "ready",
			Checks: checks,
		})
	})

	mux.Handle("GET /api/v1/me", requireAuth(http.HandlerFunc(idHandler.HandleMe)))
	mux.Handle("GET /api/v1/tenants/{tenant_id}/context", requireAuth(requireTenantRead(http.HandlerFunc(idHandler.HandleTenantContext))))

	// Outer middleware order: RequestID -> Recovery -> Logging -> CORS -> Router.
	var handler http.Handler = mux
	handler = httpx.CORSMiddleware(deps.AllowedOrigins)(handler)
	handler = httpx.LoggingMiddleware(logger)(handler)
	handler = httpx.RecoveryMiddleware(logger)(handler)
	handler = httpx.RequestIDMiddleware(handler)
	return handler
}
