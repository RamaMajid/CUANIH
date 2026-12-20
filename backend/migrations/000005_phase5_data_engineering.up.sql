-- Phase 5 Data Engineering, Imports & Provenance schema (PRD FR-016, FR-049 to FR-051).
-- Preserves import provenance, content-hash idempotency, row-level errors, and versioned datasets.

CREATE TABLE data_imports (
    id                 UUID PRIMARY KEY,
    tenant_id          UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    entity_type        TEXT NOT NULL CHECK (entity_type IN ('products', 'sales', 'purchases', 'financial_transactions')),
    source_name        TEXT NOT NULL,
    source_type        TEXT NOT NULL DEFAULT 'import' CHECK (source_type IN ('import', 'demo', 'synthetic', 'integration')),
    content_sha256     CHAR(64) NOT NULL,
    idempotency_key    TEXT,
    status             TEXT NOT NULL CHECK (status IN ('pending', 'completed', 'completed_with_errors', 'failed')),
    total_rows         INTEGER NOT NULL DEFAULT 0 CHECK (total_rows >= 0),
    valid_rows         INTEGER NOT NULL DEFAULT 0 CHECK (valid_rows >= 0),
    error_rows         INTEGER NOT NULL DEFAULT 0 CHECK (error_rows >= 0),
    validation_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    imported_by        TEXT NOT NULL,
    imported_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_data_imports_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT uq_data_imports_tenant_entity_hash UNIQUE (tenant_id, entity_type, content_sha256)
);

CREATE UNIQUE INDEX uq_data_imports_tenant_idempotency
    ON data_imports (tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';
CREATE INDEX idx_data_imports_tenant_imported
    ON data_imports (tenant_id, imported_at DESC);

CREATE TABLE import_row_errors (
    id          UUID PRIMARY KEY,
    tenant_id   UUID NOT NULL,
    import_id   UUID NOT NULL,
    row_number  INTEGER NOT NULL CHECK (row_number >= 1),
    error_code  TEXT NOT NULL,
    field_name  TEXT NOT NULL DEFAULT '',
    message     TEXT NOT NULL,
    raw_excerpt JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_import_row_errors_import_tenant FOREIGN KEY (import_id, tenant_id)
        REFERENCES data_imports (id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX idx_import_row_errors_import_row
    ON import_row_errors (tenant_id, import_id, row_number ASC);

CREATE TABLE datasets (
    id             UUID PRIMARY KEY,
    tenant_id      UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    name           TEXT NOT NULL,
    version        TEXT NOT NULL,
    dataset_kind   TEXT NOT NULL CHECK (dataset_kind IN ('commerce_demand', 'finance_cashflow', 'inventory_stock', 'general')),
    data_origin    TEXT NOT NULL CHECK (data_origin IN ('production', 'imported', 'demo', 'synthetic')),
    status         TEXT NOT NULL CHECK (status IN ('draft', 'eligible', 'rejected')),
    row_count      INTEGER NOT NULL DEFAULT 0 CHECK (row_count >= 0),
    provenance     JSONB NOT NULL DEFAULT '{}'::jsonb,
    quality_report JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_by     TEXT NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_datasets_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT uq_datasets_tenant_name_version UNIQUE (tenant_id, name, version)
);

CREATE INDEX idx_datasets_tenant_created
    ON datasets (tenant_id, created_at DESC);

ALTER TABLE data_imports ENABLE ROW LEVEL SECURITY;
ALTER TABLE import_row_errors ENABLE ROW LEVEL SECURITY;
ALTER TABLE datasets ENABLE ROW LEVEL SECURITY;

CREATE POLICY data_imports_tenant_isolation ON data_imports
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY import_row_errors_tenant_isolation ON import_row_errors
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY datasets_tenant_isolation ON datasets
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
