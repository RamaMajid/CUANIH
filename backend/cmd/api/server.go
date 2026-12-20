package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/RamaMajid/CUANIH/backend/internal/modules/analyst"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/backup"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/commerce"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/dataeng"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/decisions"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/finance"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/identity"
	"github.com/RamaMajid/CUANIH/backend/internal/modules/mlbridge"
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
	Logger           *slog.Logger
	DB               DBPinger
	Verifier         auth.Verifier
	Identity         identity.Repository
	Commerce         commerce.Repository
	Finance          finance.Repository
	DataEng          dataeng.Repository
	Decisions        decisions.Repository
	Analyst          analyst.Repository
	AnalystLLM       analyst.LLMClient
	MLBridge         mlbridge.Client
	Backup           backup.Repository
	Auditor          audit.Writer
	AllowedOrigins   []string
	RedisURL         string
	RateLimitGeneral int
	RateLimitHeavy   int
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
	metrics := httpx.NewOperationalMetrics()
	generalLimiter := httpx.NewRateLimiter(deps.RateLimitGeneral, time.Minute)
	heavyLimiter := httpx.NewRateLimiter(deps.RateLimitHeavy, time.Minute)
	if deps.RedisURL != "" {
		if genStore, err := httpx.NewRedisRateLimitStore(deps.RedisURL, "cuanih:rl:general"); err == nil {
			generalLimiter.WithStore(genStore)
		} else {
			logger.Warn("redis rate limiter disabled for general tier; using in-memory store", slog.String("error", err.Error()))
		}
		if heavyStore, err := httpx.NewRedisRateLimitStore(deps.RedisURL, "cuanih:rl:heavy"); err == nil {
			heavyLimiter.WithStore(heavyStore)
		} else {
			logger.Warn("redis rate limiter disabled for heavy tier; using in-memory store", slog.String("error", err.Error()))
		}
	}
	limitHeavy := heavyLimiter.Middleware
	idHandler := identity.NewHandler(deps.Identity, logger)
	requireAuth := auth.RequireAuth(deps.Verifier)
	requireTenantRead := tenancy.RequireTenantAccess(deps.Identity, deps.Auditor, logger, "tenant:read")
	requireCommerceWrite := tenancy.RequireTenantAccess(deps.Identity, deps.Auditor, logger, "commerce:write")
	requireFinanceWrite := tenancy.RequireTenantAccess(deps.Identity, deps.Auditor, logger, "finance:write")
	requireAnalyticsRead := tenancy.RequireTenantAccess(deps.Identity, deps.Auditor, logger, "analytics:read")
	requireTenantManage := tenancy.RequireTenantAccess(deps.Identity, deps.Auditor, logger, "tenant:manage")

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, healthResponse{
			Status:  "ok",
			Service: "cuanih-api",
		})
	})

	mux.Handle("GET /metrics", metrics)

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
	if mgmtRepo, ok := deps.Identity.(identity.ManagementRepository); ok {
		mgmtHandler := identity.NewManagementHandler(mgmtRepo, deps.Auditor, logger)
		mux.Handle("POST /api/v1/tenants", limitHeavy(requireAuth(http.HandlerFunc(mgmtHandler.HandleCreateTenant))))
		mux.Handle("GET /api/v1/tenants/{tenant_id}/members", requireAuth(requireTenantManage(http.HandlerFunc(mgmtHandler.HandleListMembers))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/members", limitHeavy(requireAuth(requireTenantManage(http.HandlerFunc(mgmtHandler.HandleAddMember)))))
		mux.Handle("PATCH /api/v1/tenants/{tenant_id}/members/{member_user_id}", requireAuth(requireTenantManage(http.HandlerFunc(mgmtHandler.HandleUpdateMember))))
	}

	if deps.Commerce != nil {
		commerceSvc := commerce.NewService(deps.Commerce, deps.Auditor, logger)
		commerceHandler := commerce.NewHandler(commerceSvc, logger)

		mux.Handle("GET /api/v1/tenants/{tenant_id}/capabilities", requireAuth(requireTenantRead(http.HandlerFunc(commerceHandler.HandleGetCapabilities))))
		mux.Handle("PUT /api/v1/tenants/{tenant_id}/capabilities", requireAuth(requireTenantManage(http.HandlerFunc(commerceHandler.HandleUpdateCapabilities))))

		mux.Handle("GET /api/v1/tenants/{tenant_id}/products", requireAuth(requireTenantRead(http.HandlerFunc(commerceHandler.HandleListProducts))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/products", requireAuth(requireCommerceWrite(http.HandlerFunc(commerceHandler.HandleCreateProduct))))

		mux.Handle("GET /api/v1/tenants/{tenant_id}/customers", requireAuth(requireTenantRead(http.HandlerFunc(commerceHandler.HandleListCustomers))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/customers", requireAuth(requireCommerceWrite(http.HandlerFunc(commerceHandler.HandleCreateCustomer))))

		mux.Handle("GET /api/v1/tenants/{tenant_id}/suppliers", requireAuth(requireTenantRead(http.HandlerFunc(commerceHandler.HandleListSuppliers))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/suppliers", requireAuth(requireCommerceWrite(http.HandlerFunc(commerceHandler.HandleCreateSupplier))))

		mux.Handle("GET /api/v1/tenants/{tenant_id}/sales", requireAuth(requireTenantRead(http.HandlerFunc(commerceHandler.HandleListSales))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/sales", requireAuth(requireCommerceWrite(http.HandlerFunc(commerceHandler.HandleCreateSale))))

		mux.Handle("GET /api/v1/tenants/{tenant_id}/purchases", requireAuth(requireTenantRead(http.HandlerFunc(commerceHandler.HandleListPurchases))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/purchases", requireAuth(requireCommerceWrite(http.HandlerFunc(commerceHandler.HandleCreatePurchase))))

		mux.Handle("GET /api/v1/tenants/{tenant_id}/stock-movements", requireAuth(requireTenantRead(http.HandlerFunc(commerceHandler.HandleListStockMovements))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/stock-movements", requireAuth(requireCommerceWrite(http.HandlerFunc(commerceHandler.HandleCreateStockMovement))))

		if mutRepo, ok := deps.Commerce.(commerce.MutationRepository); ok {
			mutHandler := commerce.NewMutationHandler(mutRepo, deps.Auditor, logger)
			mux.Handle("PATCH /api/v1/tenants/{tenant_id}/products/{product_id}", requireAuth(requireCommerceWrite(http.HandlerFunc(mutHandler.HandleUpdateProduct))))
			mux.Handle("PATCH /api/v1/tenants/{tenant_id}/customers/{customer_id}", requireAuth(requireCommerceWrite(http.HandlerFunc(mutHandler.HandleUpdateCustomer))))
			mux.Handle("PATCH /api/v1/tenants/{tenant_id}/suppliers/{supplier_id}", requireAuth(requireCommerceWrite(http.HandlerFunc(mutHandler.HandleUpdateSupplier))))
		}
	}

	if deps.Finance != nil {
		financeSvc := finance.NewService(deps.Finance, deps.Auditor, logger)
		financeHandler := finance.NewHandler(financeSvc, logger)

		mux.Handle("GET /api/v1/tenants/{tenant_id}/finance/accounts", requireAuth(requireTenantRead(http.HandlerFunc(financeHandler.HandleListAccounts))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/finance/accounts", requireAuth(requireFinanceWrite(http.HandlerFunc(financeHandler.HandleCreateAccount))))

		mux.Handle("GET /api/v1/tenants/{tenant_id}/finance/categories", requireAuth(requireTenantRead(http.HandlerFunc(financeHandler.HandleListCategories))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/finance/categories", requireAuth(requireFinanceWrite(http.HandlerFunc(financeHandler.HandleCreateCategory))))

		mux.Handle("GET /api/v1/tenants/{tenant_id}/finance/transactions", requireAuth(requireTenantRead(http.HandlerFunc(financeHandler.HandleListTransactions))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/finance/transactions", requireAuth(requireFinanceWrite(http.HandlerFunc(financeHandler.HandleCreateTransaction))))

		mux.Handle("GET /api/v1/tenants/{tenant_id}/finance/cashflow-summary", requireAuth(requireTenantRead(http.HandlerFunc(financeHandler.HandleCashFlowSummary))))

		if finMutRepo, ok := deps.Finance.(finance.MutationRepository); ok {
			finMutHandler := finance.NewMutationHandler(finMutRepo, deps.Auditor, logger)
			mux.Handle("PATCH /api/v1/tenants/{tenant_id}/finance/accounts/{account_id}", requireAuth(requireFinanceWrite(http.HandlerFunc(finMutHandler.HandleUpdateAccount))))
			mux.Handle("POST /api/v1/tenants/{tenant_id}/finance/transactions/{transaction_id}/reverse", requireAuth(requireFinanceWrite(http.HandlerFunc(finMutHandler.HandleReverseTransaction))))
		}
	}

	if deps.DataEng != nil {
		dataSvc := dataeng.NewService(deps.DataEng, deps.Auditor, logger)
		dataHandler := dataeng.NewHandler(dataSvc, logger)

		mux.Handle("POST /api/v1/tenants/{tenant_id}/imports/csv", limitHeavy(requireAuth(requireCommerceWrite(http.HandlerFunc(dataHandler.HandleImportCSV)))))
		mux.Handle("GET /api/v1/tenants/{tenant_id}/imports", requireAuth(requireTenantRead(http.HandlerFunc(dataHandler.HandleListImports))))
		mux.Handle("GET /api/v1/tenants/{tenant_id}/imports/{import_id}/errors", requireAuth(requireTenantRead(http.HandlerFunc(dataHandler.HandleListImportErrors))))
		mux.Handle("GET /api/v1/tenants/{tenant_id}/datasets", requireAuth(requireTenantRead(http.HandlerFunc(dataHandler.HandleListDatasets))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/datasets", requireAuth(requireAnalyticsRead(http.HandlerFunc(dataHandler.HandleRegisterDataset))))
	}

	if deps.Decisions != nil {
		decSvc := decisions.NewService(deps.Decisions, deps.Auditor, logger)
		decHandler := decisions.NewHandler(decSvc, logger)

		mux.Handle("GET /api/v1/tenants/{tenant_id}/scenarios", requireAuth(requireTenantRead(http.HandlerFunc(decHandler.HandleListScenarios))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/scenarios", requireAuth(requireAnalyticsRead(http.HandlerFunc(decHandler.HandleCreateScenario))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/scenarios/{scenario_id}/decision", requireAuth(requireTenantManage(http.HandlerFunc(decHandler.HandleDecideScenario))))
	}

	if deps.Analyst != nil {
		aiSvc := analyst.NewService(deps.Analyst, deps.AnalystLLM, deps.Auditor, logger)
		aiHandler := analyst.NewHandler(aiSvc, logger)

		mux.Handle("GET /api/v1/tenants/{tenant_id}/analyst/tools", requireAuth(requireTenantRead(http.HandlerFunc(aiHandler.HandleListTools))))
		mux.Handle("GET /api/v1/tenants/{tenant_id}/analyst/conversations", requireAuth(requireTenantRead(http.HandlerFunc(aiHandler.HandleListConversations))))
		mux.Handle("GET /api/v1/tenants/{tenant_id}/analyst/conversations/{conversation_id}", requireAuth(requireTenantRead(http.HandlerFunc(aiHandler.HandleGetConversation))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/analyst/ask", limitHeavy(requireAuth(requireTenantRead(http.HandlerFunc(aiHandler.HandleAsk)))))
	}

	if deps.MLBridge != nil {
		mlHandler := mlbridge.NewHandler(deps.MLBridge, deps.Auditor, logger)

		mux.Handle("POST /api/v1/tenants/{tenant_id}/intelligence/data-quality", limitHeavy(requireAuth(requireAnalyticsRead(mlHandler.ForwardTo("data_quality", "/api/v1/data-quality/evaluate")))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/intelligence/demand-forecast", limitHeavy(requireAuth(requireAnalyticsRead(mlHandler.ForwardTo("demand_forecast", "/api/v1/commerce/demand-forecast")))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/intelligence/stockout-risk", limitHeavy(requireAuth(requireAnalyticsRead(mlHandler.ForwardTo("stockout_risk", "/api/v1/commerce/stockout-risk")))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/intelligence/cashflow-forecast", limitHeavy(requireAuth(requireAnalyticsRead(mlHandler.ForwardTo("cashflow_forecast", "/api/v1/finance/cashflow-forecast")))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/intelligence/anomaly-candidates", limitHeavy(requireAuth(requireAnalyticsRead(mlHandler.ForwardTo("anomaly_candidates", "/api/v1/finance/anomaly-candidates")))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/intelligence/scenario-compare", limitHeavy(requireAuth(requireAnalyticsRead(mlHandler.ForwardTo("scenario_compare", "/api/v1/decisions/scenario-compare")))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/intelligence/optimize-restock", limitHeavy(requireAuth(requireAnalyticsRead(mlHandler.ForwardTo("optimize_restock", "/api/v1/decisions/optimize-restock")))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/intelligence/drift-evaluate", limitHeavy(requireAuth(requireAnalyticsRead(mlHandler.ForwardTo("drift_evaluate", "/api/v1/modelops/drift/evaluate")))))
		mux.Handle("GET /api/v1/tenants/{tenant_id}/intelligence/model-versions", requireAuth(requireAnalyticsRead(http.HandlerFunc(mlHandler.HandleListModelVersions))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/intelligence/model-versions/{version_id}/rollback", limitHeavy(requireAuth(requireTenantManage(http.HandlerFunc(mlHandler.HandleRollbackModelVersion)))))
	}

	if deps.Backup != nil {
		bkpHandler := backup.NewHandler(deps.Backup, deps.Auditor, logger)
		mux.Handle("GET /api/v1/tenants/{tenant_id}/backup/export", limitHeavy(requireAuth(requireTenantManage(http.HandlerFunc(bkpHandler.HandleExport)))))
		mux.Handle("POST /api/v1/tenants/{tenant_id}/backup/restore", limitHeavy(requireAuth(requireTenantManage(http.HandlerFunc(bkpHandler.HandleRestore)))))
	}

	// Outer middleware order: RequestID -> Recovery -> SecurityHeaders -> Metrics -> Logging -> RateLimit -> CORS -> Router.
	var handler http.Handler = mux
	handler = httpx.CORSMiddleware(deps.AllowedOrigins)(handler)
	handler = generalLimiter.Middleware(handler)
	handler = httpx.LoggingMiddleware(logger)(handler)
	handler = metrics.Middleware(handler)
	handler = httpx.SecurityHeadersMiddleware(handler)
	handler = httpx.RecoveryMiddleware(logger)(handler)
	handler = httpx.RequestIDMiddleware(handler)
	return handler
}
