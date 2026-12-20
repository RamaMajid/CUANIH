-- Seed baseline tenant roles and enable defense-in-depth PostgreSQL RLS policies.
-- Application transactions can set `SET LOCAL app.current_tenant_id = '<uuid>'`
-- and `SET LOCAL app.current_user_id = '<user_id>'` alongside Go service-layer checks.

INSERT INTO roles (id, name, scope, permissions)
VALUES
    (
        '00000000-0000-4000-8000-000000000001',
        'owner',
        'tenant',
        '["tenant:read","tenant:manage","members:manage","audit:read","commerce:write","finance:write","analytics:read"]'::jsonb
    ),
    (
        '00000000-0000-4000-8000-000000000002',
        'staff',
        'tenant',
        '["tenant:read","commerce:write","finance:write"]'::jsonb
    ),
    (
        '00000000-0000-4000-8000-000000000003',
        'analyst',
        'tenant',
        '["tenant:read","analytics:read","audit:read"]'::jsonb
    )
ON CONFLICT (name) DO NOTHING;

-- Enable RLS on tenant-owned tables (enforced for non-owner application DB roles).
ALTER TABLE memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_events ENABLE ROW LEVEL SECURITY;

CREATE POLICY memberships_tenant_or_self_isolation ON memberships
    USING (
        tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
        OR user_id = NULLIF(current_setting('app.current_user_id', true), '')
    )
    WITH CHECK (
        tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
    );

CREATE POLICY audit_events_tenant_isolation ON audit_events
    USING (
        tenant_id IS NOT NULL
        AND tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
    )
    WITH CHECK (
        tenant_id IS NULL
        OR tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid
    );

