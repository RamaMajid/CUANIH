# CUANIH Go Core Backend

Modular-monolith HTTP API written in **Go 1.23**, serving as the authoritative transactional, authorization, financial calculation, and AI/ML orchestration boundary for CUANIH.

---

## Key Responsibilities

- **Asymmetric JWT Verification & Tenancy:** Verifies Better Auth EdDSA (`Ed25519`) JWTs locally via JWKS (`internal/platform/auth`), resolves active tenant memberships and RBAC roles from PostgreSQL (`internal/platform/tenancy`), and enforces PostgreSQL Row-Level Security inside tenant transactions (`database.WithTenantTx`).
- **Deterministic Decimal Finance:** Computes income, expense, net cash flow, and multi-account reconciliation using `shopspring/decimal` (`NUMERIC(18,4)`) with explicit business timezone windows converted to UTC.
- **Modular Business Domains:**
  - `identity` — `/api/v1/me` and `/api/v1/tenants/{id}/context`
  - `commerce` — products, sales, customers, suppliers, purchases, capability-gated stock movements, and tenant workflow capabilities
  - `finance` — accounts, categories, transactions, cash-flow summaries, reconciliation, and metric definitions
  - `dataeng` — idempotent `SHA-256` CSV imports, row-level validation errors, and versioned datasets
  - `decisions` — what-if scenarios, feasibility tracking, and owner approval gates (autonomous execution blocked)
  - `analyst` — allowlisted read-only tool execution, prompt-injection guards, optional Ollama adapter, and deterministic fallback
  - `mlbridge` — authenticated, tenant-scoped HTTP bridge forwarding verified operational data to the Python ML Engine
  - `backup` — owner-only tenant JSON snapshot export (`SHA-256` sealed) and dry-run/confirmed non-destructive merge restore
- **Security & Observability:** Request IDs, structured JSON logging, OWASP security headers, CORS allowlist, per-IP fixed-window rate limiting (optional Redis store via `REDIS_URL` with automatic in-memory fallback), audit event recording, `/health`, and Prometheus `/metrics`.

---

## Layout

```text
backend/
├── cmd/api/                 # Server entrypoint & end-to-end handler tests
├── internal/
│   ├── modules/             # Business domain modules
│   └── platform/            # Shared auth, tenancy, database/RLS, audit, config, httpx
└── migrations/              # Versioned PostgreSQL migrations (000001–000008)
```

---

## Running Locally

1. Copy `.env.example` to `.env` and ensure PostgreSQL is running with all migrations applied (`../scripts/migrate.ps1` or `../scripts/migrate.sh`).
2. Start the server:

```bash
go run ./cmd/api
```

Endpoints:
- Health check: `http://localhost:8080/health`
- Prometheus metrics: `http://localhost:8080/metrics`

---

## Testing & Quality Checks

```bash
gofmt -l .                              # Verify formatting
go vet ./...                            # Static analysis
go test -race ./...                     # Unit & handler tests
go test -tags=integration -race ./...   # Live PostgreSQL + RLS integration tests (requires DATABASE_URL)
go build ./...                          # Verify compilation
```
