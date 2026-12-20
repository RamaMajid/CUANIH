# Backend Business Modules

Each module owns its HTTP handlers, application services, domain models, and tenant-scoped persistence interfaces:

```text
internal/modules/
├── identity/    # /api/v1/me and tenant context resolution
├── commerce/    # Catalog, sales, customers, suppliers, purchases, optional stock movements & capabilities
├── finance/     # Accounts, categories, transactions, decimal cash-flow summaries & reconciliation
├── dataeng/     # Idempotent SHA-256 CSV imports, row-level errors & versioned datasets
├── decisions/   # What-if scenarios, feasibility tracking & owner approval gates
├── analyst/     # Allowlisted read-only tools, prompt-injection guards & local AI analyst bridge
└── mlbridge/    # Authenticated Go-to-ML Engine HTTP proxy endpoints
```

Avoid circular imports and direct cross-module table writes. All tenant-owned queries must scope strictly by verified `tenant_id` inside RLS-protected transactions.
