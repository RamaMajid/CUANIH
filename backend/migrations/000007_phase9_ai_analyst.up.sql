-- Phase 9 Local AI Business Analyst schema (PRD FR-042 to FR-048).
-- Stores tenant-scoped conversations, messages with citations, and auditable tool_executions.

CREATE TABLE conversations (
    id         UUID PRIMARY KEY,
    tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    user_id    TEXT NOT NULL,
    title      TEXT NOT NULL,
    status     TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'archived')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_conversations_id_tenant UNIQUE (id, tenant_id)
);

CREATE INDEX idx_conversations_tenant_user ON conversations (tenant_id, user_id, updated_at DESC);

CREATE TABLE messages (
    id              UUID PRIMARY KEY,
    tenant_id       UUID NOT NULL,
    conversation_id UUID NOT NULL,
    role            TEXT NOT NULL CHECK (role IN ('user', 'assistant', 'system')),
    content         TEXT NOT NULL,
    citations       JSONB NOT NULL DEFAULT '[]'::jsonb,
    model_provider  TEXT NOT NULL DEFAULT 'deterministic_fallback',
    model_name      TEXT NOT NULL DEFAULT '',
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_messages_conversation_tenant FOREIGN KEY (conversation_id, tenant_id)
        REFERENCES conversations (id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX idx_messages_conversation ON messages (tenant_id, conversation_id, created_at ASC);

CREATE TABLE tool_executions (
    id              UUID PRIMARY KEY,
    tenant_id       UUID NOT NULL,
    conversation_id UUID NOT NULL,
    message_id      UUID,
    actor_user_id   TEXT NOT NULL,
    tool_name       TEXT NOT NULL,
    input_payload   JSONB NOT NULL DEFAULT '{}'::jsonb,
    output_summary  JSONB NOT NULL DEFAULT '{}'::jsonb,
    status          TEXT NOT NULL CHECK (status IN ('succeeded', 'denied', 'validation_error', 'execution_error')),
    error_reason    TEXT NOT NULL DEFAULT '',
    duration_ms     INTEGER NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_tool_executions_conversation_tenant FOREIGN KEY (conversation_id, tenant_id)
        REFERENCES conversations (id, tenant_id) ON DELETE CASCADE
);

CREATE INDEX idx_tool_executions_conversation ON tool_executions (tenant_id, conversation_id, created_at ASC);
CREATE INDEX idx_tool_executions_tenant_status ON tool_executions (tenant_id, status, created_at DESC);

ALTER TABLE conversations ENABLE ROW LEVEL SECURITY;
ALTER TABLE messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE tool_executions ENABLE ROW LEVEL SECURITY;

CREATE POLICY conversations_tenant_isolation ON conversations
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY messages_tenant_isolation ON messages
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

CREATE POLICY tool_executions_tenant_isolation ON tool_executions
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);
