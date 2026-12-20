import assert from "node:assert/strict";
import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { after, before, describe, it } from "node:test";
import { createRequire } from "node:module";

const require = createRequire(new URL("../../frontend/package.json", import.meta.url));
const { Pool } = require("pg");

function loadDotEnvIfPresent(filePath) {
  if (!fs.existsSync(filePath)) return;
  for (const line of fs.readFileSync(filePath, "utf8").split(/\r?\n/)) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) continue;
    const idx = trimmed.indexOf("=");
    if (idx <= 0) continue;
    const key = trimmed.slice(0, idx).trim();
    const val = trimmed.slice(idx + 1).trim();
    if (!(key in process.env)) {
      process.env[key] = val;
    }
  }
}

const repoRoot = path.resolve(new URL("../..", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1"));
loadDotEnvIfPresent(path.join(repoRoot, "backend", ".env"));
loadDotEnvIfPresent(path.join(repoRoot, "frontend", ".env.local"));

const FRONTEND_URL = (process.env.E2E_FRONTEND_URL ?? "http://localhost:3000").replace(/\/+$/, "");
const BACKEND_URL = (process.env.E2E_BACKEND_URL ?? "http://localhost:8080").replace(/\/+$/, "");
const DATABASE_URL = process.env.DATABASE_URL;

const OWNER_ROLE_ID = "00000000-0000-4000-8000-000000000001";
const STAFF_ROLE_ID = "00000000-0000-4000-8000-000000000002";

function extractCookieHeader(res) {
  const cookies = typeof res.headers.getSetCookie === "function" ? res.headers.getSetCookie() : [];
  return cookies.map((c) => c.split(";")[0]).join("; ");
}

function tamperJwtSignature(jwtToken) {
  const parts = jwtToken.split(".");
  assert.equal(parts.length, 3, "JWT must have 3 dot-separated segments");
  const sig = parts[2];
  const flipped = (sig[0] === "A" ? "B" : "A") + sig.slice(1);
  return `${parts[0]}.${parts[1]}.${flipped}`;
}

describe("Phase 2 E2E: Better Auth + Go Core API + PostgreSQL Multi-Tenancy", () => {
  const runId = crypto.randomUUID().slice(0, 8);
  const email = `e2e-${runId}@cuanih.local`;
  const password = `E2ePass-${runId}!99`;
  const tenantA = crypto.randomUUID();
  const tenantB = crypto.randomUUID();
  const tenantC = crypto.randomUUID();

  let pool;
  let userId = "";
  let sessionCookie = "";
  let activeJwt = "";

  before(async () => {
    assert.ok(DATABASE_URL, "DATABASE_URL must be set (via env or backend/.env)");
    pool = new Pool({ connectionString: DATABASE_URL, max: 4 });
    await pool.query("SELECT 1");
  });

  after(async () => {
    if (!pool) return;
    try {
      if (userId) {
        await pool.query("DELETE FROM audit_events WHERE actor_user_id = $1", [userId]);
        await pool.query("DELETE FROM memberships WHERE user_id = $1", [userId]);
        await pool.query('DELETE FROM session WHERE "userId" = $1', [userId]);
        await pool.query('DELETE FROM account WHERE "userId" = $1', [userId]);
        await pool.query('DELETE FROM "user" WHERE id = $1', [userId]);
      }
      await pool.query("DELETE FROM tenants WHERE id = ANY($1::uuid[])", [[tenantA, tenantB, tenantC]]);
    } finally {
      await pool.end();
    }
  });

  it("TC-01 [FR-001, FR-058]: Next.js auth health, Go /health, and Go /ready respond healthy", async () => {
    const authOk = await fetch(`${FRONTEND_URL}/api/auth/ok`);
    assert.equal(authOk.status, 200);

    const goHealth = await fetch(`${BACKEND_URL}/health`);
    assert.equal(goHealth.status, 200);
    const healthBody = await goHealth.json();
    assert.equal(healthBody.status, "ok");

    // Ensure JWKS has at least one Ed25519 key before Go /ready checks it.
    const jwksRes = await fetch(`${FRONTEND_URL}/api/auth/jwks`);
    assert.equal(jwksRes.status, 200);
    const jwks = await jwksRes.json();
    assert.ok(Array.isArray(jwks.keys) && jwks.keys.length >= 1, "JWKS must expose at least one key");
    assert.equal(jwks.keys[0].kty, "OKP");
    assert.equal(jwks.keys[0].crv, "Ed25519");

    const goReady = await fetch(`${BACKEND_URL}/ready`);
    assert.equal(goReady.status, 200);
    const readyBody = await goReady.json();
    assert.equal(readyBody.status, "ready");
    assert.equal(readyBody.checks.database, "ok");
    assert.equal(readyBody.checks.jwks, "ok");
  });

  it("TC-02 [FR-001]: Sign up, sign out, and sign in via Better Auth establishes a verified session", async () => {
    const signUpRes = await fetch(`${FRONTEND_URL}/api/auth/sign-up/email`, {
      method: "POST",
      headers: { "Content-Type": "application/json", Origin: FRONTEND_URL },
      body: JSON.stringify({ name: "E2E Owner", email, password }),
    });
    assert.equal(signUpRes.status, 200, "sign-up should succeed");
    const signUpBody = await signUpRes.json();
    assert.ok(signUpBody.user?.id, "sign-up must return user.id");
    userId = signUpBody.user.id;

    const initialCookie = extractCookieHeader(signUpRes);
    assert.ok(initialCookie.length > 0, "sign-up must set session cookie");

    // Sign out from initial sign-up session, then verify sign-in flow works cleanly.
    const outRes = await fetch(`${FRONTEND_URL}/api/auth/sign-out`, {
      method: "POST",
      headers: { Cookie: initialCookie, Origin: FRONTEND_URL },
    });
    assert.equal(outRes.status, 200);

    const signInRes = await fetch(`${FRONTEND_URL}/api/auth/sign-in/email`, {
      method: "POST",
      headers: { "Content-Type": "application/json", Origin: FRONTEND_URL },
      body: JSON.stringify({ email, password }),
    });
    assert.equal(signInRes.status, 200, "sign-in should succeed");
    sessionCookie = extractCookieHeader(signInRes);
    assert.ok(sessionCookie.length > 0, "sign-in must set session cookie");

    const sessRes = await fetch(`${FRONTEND_URL}/api/auth/get-session`, {
      headers: { Cookie: sessionCookie },
    });
    assert.equal(sessRes.status, 200);
    const sessBody = await sessRes.json();
    assert.equal(sessBody.user.id, userId);
    assert.equal(sessBody.user.email, email);
  });

  it("TC-03 [FR-001, FR-003]: Minted EdDSA JWT accesses Go GET /api/v1/me with matching identity and X-Request-ID", async () => {
    // Seed Tenant A (owner), Tenant B (no membership), Tenant C (suspended initially).
    await pool.query(
      "INSERT INTO tenants (id, name, timezone, currency_code) VALUES ($1, $2, 'Asia/Jakarta', 'IDR'), ($3, $4, 'Asia/Jakarta', 'IDR'), ($5, $6, 'Asia/Makassar', 'IDR')",
      [tenantA, "Warung Alpha", tenantB, "Warung Beta", tenantC, "Warung Gamma"],
    );
    await pool.query(
      "INSERT INTO memberships (id, tenant_id, user_id, role_id, status) VALUES ($1, $2, $3, $4, 'active'), ($5, $6, $3, $7, 'suspended')",
      [crypto.randomUUID(), tenantA, userId, OWNER_ROLE_ID, crypto.randomUUID(), tenantC, STAFF_ROLE_ID],
    );

    const tokRes = await fetch(`${FRONTEND_URL}/api/auth/token`, {
      headers: { Cookie: sessionCookie },
    });
    assert.equal(tokRes.status, 200);
    const tokBody = await tokRes.json();
    assert.equal(typeof tokBody.token, "string");
    activeJwt = tokBody.token;

    const reqId = `e2e-me-${runId}`;
    const meRes = await fetch(`${BACKEND_URL}/api/v1/me`, {
      headers: {
        Authorization: `Bearer ${activeJwt}`,
        Origin: FRONTEND_URL,
        "X-Request-ID": reqId,
      },
    });
    assert.equal(meRes.status, 200);
    assert.equal(meRes.headers.get("x-request-id"), reqId);
    assert.equal(meRes.headers.get("access-control-allow-origin"), FRONTEND_URL);

    const meBody = await meRes.json();
    assert.equal(meBody.user_id, userId);
    assert.equal(meBody.email, email);
    assert.equal(meBody.memberships.length, 2);
  });

  it("TC-04 [NFR-001, NFR-002]: Missing, malformed, or tampered JWT is rejected with 401 UNAUTHORIZED", async () => {
    const noTokenRes = await fetch(`${BACKEND_URL}/api/v1/me`);
    assert.equal(noTokenRes.status, 401);
    const noTokenBody = await noTokenRes.json();
    assert.equal(noTokenBody.error.code, "UNAUTHORIZED");
    assert.ok(noTokenBody.error.request_id);

    const tamperedRes = await fetch(`${BACKEND_URL}/api/v1/me`, {
      headers: { Authorization: `Bearer ${tamperJwtSignature(activeJwt)}` },
    });
    assert.equal(tamperedRes.status, 401);
    const tamperedBody = await tamperedRes.json();
    assert.equal(tamperedBody.error.code, "UNAUTHORIZED");

    const malformedRes = await fetch(`${BACKEND_URL}/api/v1/me`, {
      headers: { Authorization: "Basic dXNlcjpwYXNz" },
    });
    assert.equal(malformedRes.status, 401);
  });

  it("TC-05 [FR-002, FR-003, FR-004, FR-005, FR-006]: Active membership on Tenant A returns 200 OK with PostgreSQL role and tenant profile", async () => {
    const res = await fetch(`${BACKEND_URL}/api/v1/tenants/${tenantA}/context`, {
      headers: { Authorization: `Bearer ${activeJwt}`, Origin: FRONTEND_URL },
    });
    assert.equal(res.status, 200);
    const body = await res.json();
    assert.equal(body.tenant_id, tenantA);
    assert.equal(body.tenant_name, "Warung Alpha");
    assert.equal(body.timezone, "Asia/Jakarta");
    assert.equal(body.currency, "IDR");
    assert.equal(body.role, "owner");
    assert.ok(body.permissions.includes("tenant:read"));
    assert.ok(body.permissions.includes("tenant:manage"));
    assert.ok(!Number.isNaN(Date.parse(body.server_time_utc)), "server_time_utc must be valid RFC3339");
  });

  it("TC-06 [FR-002, FR-005, FR-007, NFR-001, NFR-002]: Cross-tenant access (Tenant A owner -> Tenant B) returns 403 FORBIDDEN and writes audit_events", async () => {
    const reqId = `e2e-xtenant-${runId}`;
    const res = await fetch(`${BACKEND_URL}/api/v1/tenants/${tenantB}/context`, {
      headers: {
        Authorization: `Bearer ${activeJwt}`,
        Origin: FRONTEND_URL,
        "X-Request-ID": reqId,
      },
    });
    assert.equal(res.status, 403);
    const body = await res.json();
    assert.equal(body.error.code, "FORBIDDEN");
    assert.equal(body.error.request_id, reqId);

    const auditRows = await pool.query(
      "SELECT action, resource_id, outcome, request_id FROM audit_events WHERE actor_user_id = $1 AND resource_id = $2",
      [userId, tenantB],
    );
    assert.equal(auditRows.rowCount, 1);
    assert.equal(auditRows.rows[0].outcome, "denied");
    assert.equal(auditRows.rows[0].request_id, reqId);
  });

  it("TC-07 [FR-004, FR-007, NFR-002]: Suspended membership is denied (403); reactivated staff role enforces least privilege", async () => {
    const deniedRes = await fetch(`${BACKEND_URL}/api/v1/tenants/${tenantC}/context`, {
      headers: { Authorization: `Bearer ${activeJwt}` },
    });
    assert.equal(deniedRes.status, 403);

    await pool.query(
      "UPDATE memberships SET status = 'active' WHERE tenant_id = $1 AND user_id = $2",
      [tenantC, userId],
    );

    const allowedRes = await fetch(`${BACKEND_URL}/api/v1/tenants/${tenantC}/context`, {
      headers: { Authorization: `Bearer ${activeJwt}` },
    });
    assert.equal(allowedRes.status, 200);
    const body = await allowedRes.json();
    assert.equal(body.role, "staff");
    assert.equal(body.timezone, "Asia/Makassar");
    assert.ok(body.permissions.includes("tenant:read"));
    assert.ok(!body.permissions.includes("tenant:manage"), "staff must not receive owner-only permission");
  });

  it("TC-08 [NFR-001]: CORS allows configured frontend origin and rejects unknown origins", async () => {
    const okPreflight = await fetch(`${BACKEND_URL}/api/v1/me`, {
      method: "OPTIONS",
      headers: {
        Origin: FRONTEND_URL,
        "Access-Control-Request-Method": "GET",
        "Access-Control-Request-Headers": "Authorization, X-Request-ID",
      },
    });
    assert.equal(okPreflight.status, 204);
    assert.equal(okPreflight.headers.get("access-control-allow-origin"), FRONTEND_URL);
    assert.equal(okPreflight.headers.get("access-control-expose-headers"), "X-Request-ID");

    const badPreflight = await fetch(`${BACKEND_URL}/api/v1/me`, {
      method: "OPTIONS",
      headers: {
        Origin: "https://untrusted.example",
        "Access-Control-Request-Method": "GET",
      },
    });
    assert.equal(badPreflight.status, 403);
    assert.equal(badPreflight.headers.get("access-control-allow-origin"), null);
  });

  it("TC-09 [FR-001]: Sign out clears the Better Auth session and blocks minting new JWTs", async () => {
    const outRes = await fetch(`${FRONTEND_URL}/api/auth/sign-out`, {
      method: "POST",
      headers: { Cookie: sessionCookie, Origin: FRONTEND_URL },
    });
    assert.equal(outRes.status, 200);

    const sessRes = await fetch(`${FRONTEND_URL}/api/auth/get-session`, {
      headers: { Cookie: sessionCookie },
    });
    assert.equal(sessRes.status, 200);
    const sessBody = await sessRes.json();
    assert.equal(sessBody, null, "session must be null after sign-out");

    const tokAfterOut = await fetch(`${FRONTEND_URL}/api/auth/token`, {
      headers: { Cookie: sessionCookie },
    });
    assert.equal(tokAfterOut.status, 401, "minting a new JWT must fail after sign-out");
  });
});
