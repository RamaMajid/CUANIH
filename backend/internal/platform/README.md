# Backend Platform Packages

Shared cross-cutting infrastructure for the Go Core API (no domain business logic):

```text
internal/platform/
├── config/      # Environment variable loading & validation
├── database/    # pgx connection pool & RLS tenant transaction helper (WithTenantTx)
├── auth/        # Local EdDSA JWKS fetcher, cache & JWT claim verification
├── tenancy/     # PostgreSQL membership & RBAC permission resolution
├── audit/       # Structured security & business-action audit event writer
└── httpx/       # Request IDs, CORS allowlist, OWASP security headers, JSON errors & /metrics
```
