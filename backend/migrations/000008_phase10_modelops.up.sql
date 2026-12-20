-- Phase 10 ModelOps, Registry & Drift Monitoring schema (PRD FR-052 to FR-056).
-- Tracks tenant-scoped experiments, models, model_versions (with promotion policy invariant), and predictions.

CREATE TABLE experiments (
    id                UUID PRIMARY KEY,
    tenant_id         UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    name              TEXT NOT NULL,
    use_case          TEXT NOT NULL CHECK (use_case IN ('demand_forecast', 'cashflow_forecast', 'anomaly_detection', 'segmentation', 'other')),
    dataset_ref       TEXT NOT NULL,
    feature_schema    JSONB NOT NULL DEFAULT '[]'::jsonb,
    hyperparameters   JSONB NOT NULL DEFAULT '{}'::jsonb,
    baseline_metrics  JSONB NOT NULL DEFAULT '{}'::jsonb,
    candidate_metrics JSONB NOT NULL DEFAULT '{}'::jsonb,
    data_quality_ok   BOOLEAN NOT NULL DEFAULT FALSE,
    leakage_checked   BOOLEAN NOT NULL DEFAULT FALSE,
    status            TEXT NOT NULL DEFAULT 'completed' CHECK (status IN ('running', 'completed', 'failed')),
    created_by        TEXT NOT NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_experiments_id_tenant UNIQUE (id, tenant_id)
);

CREATE INDEX idx_experiments_tenant_usecase ON experiments (tenant_id, use_case, created_at DESC);

CREATE TABLE models (
    id          UUID PRIMARY KEY,
    tenant_id   UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    name        TEXT NOT NULL,
    use_case    TEXT NOT NULL CHECK (use_case IN ('demand_forecast', 'cashflow_forecast', 'anomaly_detection', 'segmentation', 'other')),
    description TEXT NOT NULL DEFAULT '',
    created_by  TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_models_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT uq_models_tenant_name UNIQUE (tenant_id, name)
);

CREATE TABLE model_versions (
    id                         UUID PRIMARY KEY,
    tenant_id                  UUID NOT NULL,
    model_id                   UUID NOT NULL,
    experiment_id              UUID,
    version                    TEXT NOT NULL,
    lifecycle_status           TEXT NOT NULL DEFAULT 'candidate' CHECK (lifecycle_status IN ('candidate', 'staged', 'production', 'archived', 'rolled_back')),
    dataset_ref                TEXT NOT NULL,
    evaluation_summary         JSONB NOT NULL DEFAULT '{}'::jsonb,
    promotion_policy_passed    BOOLEAN NOT NULL DEFAULT FALSE,
    promoted_by                TEXT,
    promoted_at                TIMESTAMPTZ,
    rollback_target_version_id UUID,
    created_at                 TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_model_versions_id_tenant UNIQUE (id, tenant_id),
    CONSTRAINT uq_model_versions_model_ver UNIQUE (tenant_id, model_id, version),
    CONSTRAINT chk_model_versions_controlled_promotion CHECK (lifecycle_status <> 'production' OR promotion_policy_passed = TRUE),
    CONSTRAINT fk_model_versions_model_tenant FOREIGN KEY (model_id, tenant_id)
        REFERENCES models (id, tenant_id) ON DELETE RESTRICT,
    CONSTRAINT fk_model_versions_experiment_tenant FOREIGN KEY (experiment_id, tenant_id)
        REFERENCES experiments (id, tenant_id) ON DELETE SET NULL
);

CREATE INDEX idx_model_versions_tenant_status ON model_versions (tenant_id, model_id, lifecycle_status);

CREATE TABLE predictions (
    id                 UUID PRIMARY KEY,
    tenant_id          UUID NOT NULL,
    model_version_id   UUID NOT NULL,
    entity_ref         TEXT NOT NULL,
    input_ref          TEXT NOT NULL,
    prediction_payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    confidence_summary JSONB NOT NULL DEFAULT '{}'::jsonb,
    predicted_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_predictions_version_tenant FOREIGN KEY (model_version_id, tenant_id)
        REFERENCES model_versions (id, tenant_id) ON DELETE RESTRICT
);

CREATE INDEX idx_predictions_tenant_version_time ON predictions (tenant_id, model_version_id, predicted_at DESC);

ALTER TABLE experiments ENABLE ROW LEVEL SECURITY;
ALTER TABLE models ENABLE ROW LEVEL SECURITY;
ALTER TABLE model_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE predictions ENABLE ROW LEVEL SECURITY;

CREATE POLICY experiments_tenant_isolation ON experiments
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY models_tenant_isolation ON models
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY model_versions_tenant_isolation ON model_versions
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY predictions_tenant_isolation ON predictions
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
