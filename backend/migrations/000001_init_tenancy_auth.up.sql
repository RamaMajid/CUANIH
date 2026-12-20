-- Phase 2 foundation schema: tenants, roles, memberships, and audit_events.
-- Compatible with golang-migrate and PostgreSQL 16+.

CREATE TABLE tenants (
    id            UUID PRIMARY KEY,
    name          TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    timezone      TEXT NOT NULL DEFAULT 'Asia/Jakarta',
    currency_code CHAR(3) NOT NULL DEFAULT 'IDR',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE roles (
    id          UUID PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE CHECK (name IN ('owner', 'staff', 'analyst')),
    scope       TEXT NOT NULL DEFAULT 'tenant' CHECK (scope IN ('tenant', 'system')),
    permissions JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- user_id is TEXT (not UUID) to align with Better Auth's user.id format (ADR 0002).
CREATE TABLE memberships (
    id         UUID PRIMARY KEY,
    tenant_id  UUID NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
    user_id    TEXT NOT NULL,
    role_id    UUID NOT NULL REFERENCES roles(id) ON DELETE RESTRICT,
    status     TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_memberships_tenant_user UNIQUE (tenant_id, user_id),
    CONSTRAINT uq_memberships_id_tenant UNIQUE (id, tenant_id)
);

CREATE INDEX idx_memberships_user_status ON memberships (user_id, status);
CREATE INDEX idx_memberships_tenant_role ON memberships (tenant_id, role_id);

-- Security-sensitive and consequential action audit log.
-- tenant_id is nullable so denied probes against non-existent tenants can still be audited.
CREATE TABLE audit_events (
    id            UUID PRIMARY KEY,
    tenant_id     UUID REFERENCES tenants(id) ON DELETE RESTRICT,
    actor_user_id TEXT NOT NULL,
    action        TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id   TEXT NOT NULL,
    outcome       TEXT NOT NULL CHECK (outcome IN ('allowed', 'denied', 'error')),
    request_id    TEXT NOT NULL,
    metadata      JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_audit_events_tenant_created ON audit_events (tenant_id, created_at DESC);
CREATE INDEX idx_audit_events_actor_created ON audit_events (actor_user_id, created_at DESC);

