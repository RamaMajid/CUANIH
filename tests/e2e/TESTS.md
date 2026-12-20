# Phase 2 E2E Test Suite — Auth & Multi-Tenancy

Suite file: `tests/e2e/auth-tenancy.e2e.mjs` (Node built-in `node:test`, zero extra test-runner dependencies).

## PRD Traceability Matrix

| Test Case | PRD Requirement(s) | Verification Scope |
| :--- | :--- | :--- |
| `TC-01` | `FR-001`, `FR-058` | Better Auth `/api/auth/ok`, OKP/Ed25519 `/api/auth/jwks`, Go `/health`, Go `/ready` (`database: ok`, `jwks: ok`) without secret leaks |
| `TC-02` | `FR-001` | Local email sign-up, sign-out, sign-in, and cookie-backed `/api/auth/get-session` verification |
| `TC-03` | `FR-001`, `FR-003` | Short-lived EdDSA JWT minted via `/api/auth/token`, verified by Go `GET /api/v1/me` (`200 OK`), matching `user_id`, memberships list, and echoed `X-Request-ID` |
| `TC-04` | `NFR-001`, `NFR-002` | Missing token, malformed `Authorization` header, and tampered JWT signature rejected (`401 UNAUTHORIZED`) |
| `TC-05` | `FR-002`, `FR-003`, `FR-004`, `FR-005`, `FR-006` | Active `owner` membership on Tenant A returns `200 OK` with tenant profile (`timezone`, `currency`), PostgreSQL-backed `role`, `permissions`, and UTC `server_time_utc` |
| `TC-06` | `FR-002`, `FR-005`, `FR-007`, `NFR-001`, `NFR-002` | Cross-tenant isolation: Tenant A owner accessing Tenant B returns `403 FORBIDDEN` and inserts a `denied` record in `audit_events` |
| `TC-07` | `FR-004`, `FR-007`, `NFR-002` | Suspended membership denied (`403`); reactivated `staff` role returns `200` with least-privilege permissions (no `tenant:manage`) |
| `TC-08` | `NFR-001` | CORS preflight allows configured frontend origin (`204`, exposes `X-Request-ID`) and rejects unknown origins (`403`, no wildcard) |
| `TC-09` | `FR-001` | Sign-out invalidates the Better Auth session (`get-session` returns `null`) and blocks subsequent `/api/auth/token` minting (`401`) |

## How to Run Locally

Prerequisites:
1. PostgreSQL 16 running with Stage 2 migrations (`backend/migrations/000001..000002`) and Better Auth tables (`user`, `session`, `account`, `verification`, `jwks`) applied.
2. Local `frontend/.env.local` and `backend/.env` configured (gitignored).
3. Next.js running on `http://localhost:3000` and Go Core API running on `http://localhost:8080`.

Command:

```bash
npm --prefix frontend run test:e2e
```

The suite isolates all created fixtures with random UUIDs per run and cleans up only its own rows in `after()`.
