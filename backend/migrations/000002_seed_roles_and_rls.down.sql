DROP POLICY IF EXISTS audit_events_tenant_isolation ON audit_events;
DROP POLICY IF EXISTS memberships_tenant_or_self_isolation ON memberships;

ALTER TABLE audit_events DISABLE ROW LEVEL SECURITY;
ALTER TABLE memberships DISABLE ROW LEVEL SECURITY;

DELETE FROM roles WHERE name IN ('owner', 'staff', 'analyst');

