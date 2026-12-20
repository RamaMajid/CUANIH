-- Phase 8 Decision Intelligence schema (PRD FR-038 to FR-041).
-- Enforces tenant scoping, human approval state tracking, and non-autonomous execution invariant.

CREATE TABLE scenarios (
    id              UUID PRIMARY KEY,
    tenant_id       UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    name            TEXT NOT NULL,
    scenario_type   TEXT NOT NULL CHECK (scenario_type IN ('pricing_margin', 'cashflow_stress', 'restock_optimization', 'custom')),
    objective       TEXT NOT NULL,
    assumptions     JSONB NOT NULL DEFAULT '{}'::jsonb,
    constraints     JSONB NOT NULL DEFAULT '{}'::jsonb,
    approval_status TEXT NOT NULL DEFAULT 'pending_approval' CHECK (approval_status IN ('pending_approval', 'approved', 'rejected')),
    approved_by     TEXT,
    approved_at     TIMESTAMPTZ,
    approval_note   TEXT NOT NULL DEFAULT '',
    created_by      TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_scenarios_id_tenant UNIQUE (id, tenant_id)
);

CREATE INDEX idx_scenarios_tenant_created ON scenarios (tenant_id, created_at DESC);

CREATE TABLE scenario_results (
    id                           UUID PRIMARY KEY,
    tenant_id                    UUID NOT NULL,
    scenario_id                  UUID NOT NULL,
    status                       TEXT NOT NULL CHECK (status IN ('feasible', 'infeasible')),
    summary                      JSONB NOT NULL DEFAULT '{}'::jsonb,
    recommendations              JSONB NOT NULL DEFAULT '[]'::jsonb,
    infeasibility_reasons        JSONB NOT NULL DEFAULT '[]'::jsonb,
    autonomous_execution_blocked BOOLEAN NOT NULL DEFAULT TRUE CHECK (autonomous_execution_blocked = TRUE),
    created_at                   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_scenario_results_scenario_tenant FOREIGN KEY (scenario_id, tenant_id)
        REFERENCES scenarios (id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX idx_scenario_results_scenario ON scenario_results (tenant_id, scenario_id, created_at DESC);

ALTER TABLE scenarios ENABLE ROW LEVEL SECURITY;
ALTER TABLE scenario_results ENABLE ROW LEVEL SECURITY;

CREATE POLICY scenarios_tenant_isolation ON scenarios
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY scenario_results_tenant_isolation ON scenario_results
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
