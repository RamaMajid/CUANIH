<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="frontend/public/brand/cuanih-logo-dark.svg" />
    <source media="(prefers-color-scheme: light)" srcset="frontend/public/brand/cuanih-logo-light.svg" />
    <img alt="CUANIH — Commerce, Unified Analytics & Intelligence Hub" src="frontend/public/brand/cuanih-logo-light.svg" width="260" />
  </picture>
</p>

<h1 align="center">CUANIH</h1>
<p align="center">
  <strong>Commerce, Unified Analytics &amp; Intelligence Hub</strong><br />
  <em>Business clarity, made human.</em>
</p>

<p align="center">
  Local-first, multi-tenant business analytics, deterministic finance, and guarded AI decision platform built for Indonesian UMKM (MSMEs).
</p>

---

## Overview

**CUANIH** helps business owners and operational teams run daily commerce, reconcile cash flow with exact decimal precision, validate spreadsheet imports, forecast demand and cash flow, evaluate what-if scenarios, and ask plain-language questions to a locally hosted AI Business Analyst—all without mandatory paid cloud APIs.

### Core Capabilities

- **Multi-Tenant Security & Access Control:** Email/password authentication via Better Auth with asymmetric EdDSA (`Ed25519`) JWTs, local JWKS verification in Go, PostgreSQL role-based permissions (`owner`, `staff`, `analyst`), Row-Level Security (`app.current_tenant_id`), and structured audit logging.
- **Commerce Operations:** Manage products and services, record manual sales and supplier purchases, maintain customer and supplier directories, and toggle optional physical inventory tracking (`stock-movements`) per business workflow.
- **Deterministic Financial Ledger:** Fixed-precision decimal accounting (`NUMERIC(18,4)`) for accounts, categories, income/expense transactions, explicit business timezone boundaries (`Asia/Jakarta` stored in UTC), automated account reconciliation, and plain-language metric definitions with expandable technical formulas.
- **Validated CSV Imports:** Duplicate-safe (`SHA-256` content hashing + idempotency keys) bulk CSV uploads with row-level error inspection, dataset quality checks, and strict separation between real business data and `DEMO` samples.
- **Forecasting, Anomaly Review & ModelOps:** 7-day product demand forecasts, capability-gated stockout risk alerts, 14-day net cash-flow forecasts compared against simple baselines, statistical anomaly candidates flagged strictly for human review, and PostgreSQL-persisted model governance with PSI/z-shift drift monitoring.
- **Decision Intelligence:** Compare pricing, cash-flow stress, and restock optimization scenarios with explicit feasibility constraints and mandatory owner approval (autonomous execution is blocked by design).
- **Guarded Local AI Business Analyst:** Runs locally with optional Ollama models or falls back cleanly to deterministic backend summaries using allowlisted read-only tools, prompt-injection guards, and cited data freshness timestamps.

---

## Brand Identity: Logo & Color System

CUANIH uses the **Warm Terracotta** identity paired with a **Warm Glass Bento** interface crafted to feel approachable for everyday UMKM owners while keeping financial tables and metrics crisp and accessible (WCAG 2.2 AA).

### Concept A Logo

The **Concept A** mark depicts a warm terracotta open C-arc enclosing unified analytical data nodes—symbolizing commerce streams converging into clear business insight.

| Variant | Asset Path | Usage |
| :--- | :--- | :--- |
| Horizontal Logo (Light) | `frontend/public/brand/cuanih-logo-light.svg` | Light mode headers, auth card, 404 page |
| Horizontal Logo (Dark) | `frontend/public/brand/cuanih-logo-dark.svg` | Dark mode headers, auth card, 404 page |
| Icon Mark (Light) | `frontend/public/brand/cuanih-icon-light.svg` | Compact badges & light icon surfaces |
| Icon Mark (Dark) | `frontend/public/brand/cuanih-icon-dark.svg` | Compact badges & dark icon surfaces |
| App Favicon | `frontend/src/app/icon.svg` | Browser tab & bookmark icon |

### Color Palette

Brand colors and semantic status colors are kept strictly separate so status indicators never conflict with brand accents.

| Role | Name | Hex | Purpose |
| :--- | :--- | :--- | :--- |
| Primary Brand | **Terracotta** | `#A74735` | Primary CTAs, active nav pill, focus accent (`5.84:1` with `#FFFFFF`) |
| Secondary Brand | **Burnt Clay** | `#D27B55` | Warm borders, subtle ambient washes, chart estimates |
| Dark Ink / Dock | **Earth Charcoal** | `#293A3A` | Primary light-mode text, sculpted center navigation dock |
| Light Canvas | **Warm Sand** | `#F2E8D9` | Light-mode ambient workspace background |
| Warm Accent | **Soft Clay** | `#E7B99B` | Soft ambient highlights & dark-mode accents |
| Muted Accent | **Olive Sage** | `#78866B` | Subtle secondary botanical balance |
| Dark Canvas | **Deep Charcoal** | `#242D2B` | Dark-mode workspace background (`#F5EDE3` primary text) |

- **Semantic Status Colors:** Dedicated Light & Dark tokens for `Success`, `Warning`, `Danger`, `Info`, and `Neutral`—always paired with explicit text labels (never color alone).
- **Typography:** `Plus Jakarta Sans` (headings), `Inter` (UI & body), and `JetBrains Mono` (tabular monetary values & metrics), with offline-safe system fallbacks.

---

## Architecture & Tech Stack

| Component | Stack | Port (Local) | Responsibility |
| :--- | :--- | :--- | :--- |
| **Frontend** (`frontend/`) | Next.js 16, React 19, TypeScript, Better Auth | `3000` | Warm Glass Bento dashboard, Better Auth session & EdDSA JWKS issuer |
| **Core Backend** (`backend/`) | Go 1.23, `pgx/v5`, `shopspring/decimal` | `8080` | Multi-tenant REST API, JWT/JWKS verification, RBAC, RLS transactions, deterministic finance, ML bridge |
| **ML Engine** (`ml-engine/`) | Python 3.12+, FastAPI, Pydantic, `psycopg` | `8001` | Forecasting, anomaly screening, optimization, ModelOps registry & drift monitoring, AI analyst harness |
| **Database** | PostgreSQL 16 (Docker Compose) | `55432` (host) / `5432` (container) | Transactional ledger, Better Auth tables, RLS policies, ModelOps registry |
| **Optional Services** | Redis 7, Ollama (local LLM), Prometheus | `6379` / `11434` / `9090` | Optional caching, local LLM narration, and observability metrics |

---

## Repository Structure

```text
CUANIH/
├── .github/workflows/       # Independent CI/CD pipelines (Backend, Frontend, ML Engine)
├── backend/                 # Go modular monolith API + SQL migrations
│   ├── cmd/api/             # HTTP server entrypoint & integration tests
│   ├── internal/modules/    # Domain modules (identity, commerce, finance, dataeng, decisions, analyst, mlbridge)
│   ├── internal/platform/   # Shared platform (auth, tenancy, database/RLS, audit, config, httpx)
│   └── migrations/          # Versioned SQL migrations (000001–000008)
├── frontend/                # Next.js 16 TypeScript web application
│   ├── public/brand/        # Concept A SVG logos and icon marks (light & dark)
│   └── src/                 # App Router pages, Better Auth routes, Warm Glass Bento UI
├── ml-engine/               # Python FastAPI ML, optimization & AI analyst service
│   ├── app/                 # Models, pipelines, ModelOps governance & analyst engine
│   └── tests/               # Pytest test suite
├── infra/                   # Observability configuration & local deployment guide
├── scripts/                 # Idempotent migration runner, safe demo seeder & backup/restore scripts
├── docker-compose.yml       # Local orchestration with profiles (data, core, ai, observability)
└── .env.example             # Local environment variable template (placeholders only)
```

---

## Quick Start (Local Development)

### Prerequisites

- Docker Desktop / Docker Engine with Compose
- Go `1.23+`
- Node.js `20+` (`npm`)
- Python `3.11+`
- *(Optional)* [Ollama](https://ollama.com/) running locally for LLM narration in the AI Analyst

### 1. Configure Environment Templates

Copy the example templates and update local placeholders before starting:

```bash
cp .env.example .env
cp backend/.env.example backend/.env
cp frontend/.env.example frontend/.env.local
```

> **Port note:** Docker Compose exposes PostgreSQL on host port `55432` by default (to avoid clashing with local Postgres installs) while keeping `5432` inside the container network.

### 2. Start PostgreSQL & Run Migrations

```bash
docker compose --profile data up -d postgres
```

Apply all database migrations idempotently:

```powershell
# Windows PowerShell
.\scripts\migrate.ps1
```

```bash
# macOS / Linux
./scripts/migrate.sh
```

### 3. Start the Python ML Engine

```bash
cd ml-engine
python -m venv .venv
# Windows: .venv\Scripts\activate
# macOS/Linux: source .venv/bin/activate
pip install -r requirements.txt
uvicorn app.main:app --reload --port 8001
```

### 4. Start the Go Core API

```bash
cd backend
go run ./cmd/api
```

### 5. Start the Next.js Frontend

```bash
cd frontend
npm install
npm run dev
```

### Local Endpoints

- **Web Dashboard:** `http://localhost:3000`
- **Auth & JWKS Diagnostics:** `http://localhost:3000/auth-check`
- **Go Core API Health & Metrics:** `http://localhost:8080/health` and `http://localhost:8080/metrics`
- **Python ML Engine Health:** `http://localhost:8001/health`

---

## Demo Accounts & Safe Demo Seed

To explore every CUANIH feature immediately—including multi-tenant switching, RBAC boundaries, 28-day sales and cash-flow charts, anomaly screening, forecasts, ModelOps rollback, scenario approvals, AI Analyst citations, and verified tenant backup/restore—run the non-destructive demo seeder after applying database migrations and Better Auth tables:

```bash
# Run from the repository root (requires frontend dependencies installed)
npm --prefix frontend run seed:demo
```

**Built-in safety guarantees:**
- **Non-destructive & idempotent:** Uses fixed deterministic IDs and `ON CONFLICT DO NOTHING`. Running it multiple times will never duplicate demo rows or modify existing user/business records.
- **Explicit `DEMO` provenance:** Operational transactions, imports, and datasets are tagged with `source_type='demo'` / `data_origin='demo'` and written inside PostgreSQL RLS transactions.
- **Production safety guard:** Automatically refuses to run when `APP_ENV=production` or `NODE_ENV=production` unless you explicitly opt in for an intentional cloud demo deployment (`ALLOW_DEMO_SEED=true node scripts/seed-demo.mjs`).

### Ready-to-Use Demo Accounts

All seeded demo accounts share the same demo password (overridable via `DEMO_SEED_PASSWORD` before seeding): **`DemoCuanih!2026`**

> **Security notice:** These credentials are for local testing and disposable demo/portfolio deployments only. Never enable demo accounts in a live production business environment.

| Account | Email | Scope | Assigned Workspaces & Roles | Best For Trying |
| :--- | :--- | :--- | :--- | :--- |
| **Raka Pratama** | `owner.multi@demo.cuanih.id` | **Multi-tenant (3)** | `owner` @ **Warung Kopi Nusantara (Demo)**<br>`owner` @ **Toko Batik & Kerajinan Jogja (Demo)**<br>`analyst` @ **Bengkel & Jasa Servis Kilat (Demo)** | Workspace switcher in the profile menu, mixed role permissions per business, Team & Role Access, Backup & Recovery, Scenario approval, ModelOps rollback |
| **Siti Rahma** | `owner.coffee@demo.cuanih.id` | **Single-tenant (1)** | `owner` @ **Warung Kopi Nusantara (Demo)** | Complete retail/F&B owner workflow with inventory enabled, 28 days of sales/cash flow, CSV row-error inspection, ML Insights, Scenarios, AI Analyst |
| **Budi Santoso** | `staff.coffee@demo.cuanih.id` | **Single-tenant (1)** | `staff` @ **Warung Kopi Nusantara (Demo)** | Operational staff RBAC (`commerce:write`, `finance:write`)—can record sales/expenses and edit items, while owner-only menus (Team, Backup, Approvals, Rollback) remain restricted |
| **Dewi Lestari** | `analyst.multi@demo.cuanih.id` | **Multi-tenant (2)** | `analyst` @ **Warung Kopi Nusantara (Demo)**<br>`analyst` @ **Bengkel & Jasa Servis Kilat (Demo)** | Read-only financial/commerce views (`analytics:read`), cross-business ML forecasting, and creating what-if scenarios without write access to cash ledgers |
| **Andi Wijaya** | `owner.service@demo.cuanih.id` | **Single-tenant (1)** | `owner` @ **Bengkel & Jasa Servis Kilat (Demo)** | Service-only UMKM workflow (physical inventory capability disabled by default; toggleable in Commerce -> Inventory & Capabilities) |
| **Maya Putri** | `newuser@demo.cuanih.id` | **0 businesses** | None (fresh user) | First-time **"Create Your First Business Workspace"** onboarding flow, or testing **Team & Role Access** by inviting this email from an Owner account |

### Quick Feature Walkthrough Using the Demo Data

1. **Sign in as `owner.multi@demo.cuanih.id`** (`DemoCuanih!2026`) at `http://localhost:3000`.
2. **Overview:** Inspect the reconciled KPI cards, live SVG cash-flow trend chart, and plain-language metric definitions.
3. **Switch Workspaces:** Open the top-right profile/settings menu and switch between **Warung Kopi Nusantara** (`owner`), **Toko Batik & Kerajinan Jogja** (`owner`), and **Bengkel & Jasa Servis Kilat** (`analyst`) to observe full tenant isolation and dynamic role permissions.
4. **Commerce & Finance:** Search/filter/paginate the catalog and ledger, click **Edit** or **Archive/Restore** on products/customers/suppliers/accounts, test immutable **Reverse** on a transaction, and click **Export CSV**.
5. **Imports:** Inspect the pre-seeded `completed_with_errors` import's row-level error report and verified datasets, or upload a new `.csv` file.
6. **ML Insights & ModelOps:** Click **Run Intelligence Suite** (with ML Engine running on `:8001`) to generate 7-day demand forecasts, low-stock alerts (Gayo Arabika beans), 14-day cash-flow forecasts, outlier anomaly review (the IDR 4.85M espresso repair expense), drift checks, and inspect/roll back the seeded `v1.1.0` -> `v1.0.0` ModelOps registry.
7. **Scenarios & AI Analyst:** Approve or reject the pending Ramadan Restock scenario, review why the bulk-purchase stress test is marked infeasible, and ask follow-up questions in **AI Analyst**.
8. **Team & Backup (Owner-Only):** Open **Team & Role Access** to invite `newuser@demo.cuanih.id`, and open **Backup & Recovery** to download a SHA-256 verified JSON snapshot and run a dry-run restore preview.

### Backup & Restore (PostgreSQL)

```bash
# Create compressed backup + SHA-256 checksum
./scripts/backup-postgres.sh   # or .\scripts\backup-postgres.ps1

# Restore into a target database
./scripts/restore-postgres.sh <backup.dump>
```

---

## Component Documentation

- [Backend Guide](backend/README.md) — Go API architecture, authentication, RLS, migrations, and testing.
- [Frontend Guide](frontend/README.md) — Warm Glass Bento UI, CUANIH logo & colors, Better Auth setup, and accessibility.
- [ML Engine Guide](ml-engine/README.md) — Forecasting, anomaly screening, ModelOps governance, and rollback runbook.
- [Local Deployment Guide](infra/DEPLOYMENT.md) — Docker Compose profiles (`data`, `core`, `ai`, `observability`) and operations.

---

## Engineering & Safety Principles

- **Tenant isolation is non-negotiable:** Every tenant-owned query verifies JWT identity, active PostgreSQL membership, RBAC permission, and Row-Level Security.
- **Deterministic financial truth:** Authoritative financial calculations run strictly on the Go backend using fixed-precision `NUMERIC(18,4)` decimals—never floating point and never fabricated by an LLM.
- **Honest data provenance:** `ACTUAL`, `ESTIMATE`, `FORECAST`, and `DEMO` records are visually distinguished across charts, KPIs, and imports.
- **Human-in-the-loop governance:** Consequential business scenarios and model promotions never execute autonomously; explicit human approval is required.
- **Local-first privacy:** Works fully on local CPU hardware without requiring external paid APIs.
