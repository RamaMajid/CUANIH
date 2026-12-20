-- Phase 4 Finance Workflows schema (PRD FR-017 to FR-022).
-- Fixed-precision NUMERIC(18,4) storage (no binary floats), composite tenant-scoped FKs,
-- UTC TIMESTAMPTZ timestamps, source provenance, and defense-in-depth RLS policies.

CREATE TABLE financial_accounts (
    id              UUID PRIMARY KEY,
    tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    name            TEXT NOT NULL,
    account_type    TEXT NOT NULL CHECK (account_type IN ('cash', 'bank', 'ewallet', 'receivable', 'payable', 'other')),
    currency_code   CHAR(3) NOT NULL DEFAULT 'IDR',
    opening_balance NUMERIC(18,4) NOT NULL DEFAULT 0,
    status          TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_financial_accounts_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT uq_financial_accounts_tenant_name UNIQUE (tenant_id, name)
);

CREATE TABLE financial_categories (
    id            UUID PRIMARY KEY,
    tenant_id     UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    name          TEXT NOT NULL,
    category_type TEXT NOT NULL CHECK (category_type IN ('income', 'expense')),
    status        TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_financial_categories_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT uq_financial_categories_tenant_name_type UNIQUE (tenant_id, name, category_type)
);

CREATE TABLE financial_transactions (
    id              UUID PRIMARY KEY,
    tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    account_id      UUID NOT NULL,
    category_id     UUID NOT NULL,
    direction       TEXT NOT NULL CHECK (direction IN ('income', 'expense')),
    amount          NUMERIC(18,4) NOT NULL CHECK (amount > 0),
    currency_code   CHAR(3) NOT NULL DEFAULT 'IDR',
    occurred_at     TIMESTAMPTZ NOT NULL,
    source_type     TEXT NOT NULL DEFAULT 'manual' CHECK (source_type IN ('manual', 'sale', 'purchase', 'import', 'integration', 'demo')),
    reference_id    TEXT NOT NULL DEFAULT '',
    description     TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT,
    created_by      TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_fin_tx_account_tenant FOREIGN KEY (account_id, tenant_id)
        REFERENCES financial_accounts (id, tenant_id) ON DELETE RESTRICT,
    CONSTRAINT fk_fin_tx_category_tenant FOREIGN KEY (category_id, tenant_id)
        REFERENCES financial_categories (id, tenant_id) ON DELETE RESTRICT
);

CREATE UNIQUE INDEX uq_fin_tx_tenant_idempotency
    ON financial_transactions (tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';
CREATE INDEX idx_fin_tx_tenant_occurred
    ON financial_transactions (tenant_id, occurred_at DESC);
CREATE INDEX idx_fin_tx_tenant_account_occurred
    ON financial_transactions (tenant_id, account_id, occurred_at DESC);

ALTER TABLE financial_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE financial_categories ENABLE ROW LEVEL SECURITY;
ALTER TABLE financial_transactions ENABLE ROW LEVEL SECURITY;

CREATE POLICY financial_accounts_tenant_isolation ON financial_accounts
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY financial_categories_tenant_isolation ON financial_categories
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY financial_transactions_tenant_isolation ON financial_transactions
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
