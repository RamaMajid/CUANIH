# AGENTS.md — CUANIH Project Instructions

## 1. Mission

Build CUANIH (Commerce, Unified Analytics & Intelligence Hub), a local-first, multi-tenant business intelligence platform for general UMKM. Help business owners and operational staff understand business performance and make better decisions using trustworthy operational data, deterministic calculations, ML and a locally hosted AI assistant.

## 2. Product constraints

- Target market is general UMKM. Do not assume every business has identical workflows.
- Prefer a general-purpose core with capability-based or industry-specific extensions.
- Deployment is local-first. Do not introduce mandatory paid cloud APIs.
- Support both business owners and operational staff with role-appropriate access.
- Data sources are hybrid: manual entry, files/imports and integrations.
- Hardware profile is unknown. Keep the baseline CPU-compatible; GPU acceleration is optional.
- Distinguish production/business data, imported data, demo data and synthetic training data.
- Never fabricate business metrics, model accuracy, forecasts or source provenance.
- When historical data is insufficient, say so and use a clearly labelled baseline only when defensible.
- The LLM is an explanation and interaction layer, not the source of truth for calculations.
- Financial calculations must be deterministic, tested and backend-controlled.
- Tool execution must enforce user authorization and tenant scope. Consequential actions require human approval.
- Tenant isolation, auditability, backup/recovery and privacy are non-negotiable.

## 3. Technology status

The following is the current proposed stack, not a final approval:
- Go modular monolith for core business APIs.
- Python service for data science, training and inference.
- Next.js + TypeScript for the web frontend.
- PostgreSQL for transactional and analytical storage initially.
- Redis for cache, queues or coordination only where justified.
- Docker Compose for local orchestration.
- Ollama for optional local LLM runtime.
- MLflow for experiment/model tracking if the operational cost is justified.
- Prometheus/Grafana for observability when useful.

Do not add a technology just because it is listed. Record material decisions in `docs/architecture/adr/` and update the stack status.

## 4. Development sequence

Backend, data foundations and AI capabilities are prioritized before full frontend implementation. Minimal admin pages, API docs or test utilities may be added when required to validate backend behavior, but do not start broad frontend feature work prematurely.

Follow the phases in `docs/delivery/ROADMAP.md`. Do not silently skip acceptance criteria or move a phase to complete while release-blocking tests are failing.

## 5. Required workflow for every task
### Local skill routing (override default `.agents/skills/` references)
- **Always active:** `agy`, `/ponytail`, `/verification-loop`, `/antislop`.
- **Codebase & architecture discovery:** `/graphify` (query `graphify-out/` before raw file searches when present), `/architecture-decision-records`, `/domain-modeling`.
- **Backend (Go):** `/golang-how-to`, `/golang-database`, `/golang-error-handling`, `/golang-security`, `/golang-testing`, `/api-design`, `/contract-first`.
- **Database & migrations (PostgreSQL):** `/supabase-postgres-best-practices`, `/database-migrations`.
- **Authentication (if using Better Auth in Next.js):** `/create-auth`, `/better-auth-best-practices`, `/better-auth-security-best-practices` (must document Go API session/JWT verification boundary in `docs/architecture/adr/`).
- **Frontend (Next.js + TS):** `/modern-web-guidance`, `/ui-ux-pro-max`, `/nextjs-turbopack`, `/typescript-patterns`, `/react-patterns`, `/frontend-a11y`.
- **ML Engine & AI Analyst:** `/ml-adoption-playbook`, `/mle-workflow`, `/python-patterns`, `/python-testing`, `/agent-harness-construction`, `/agent-security-hardening`.
- **Infra & planning:** `/docker-patterns`, `/to-tickets`, `/test-collaboration`.### Local skill routing (override default `.agents/skills/` references)
- **Always active:** `agy`, `/ponytail`, `/verification-loop`.
- **Codebase & architecture discovery:** `/graphify` (query `graphify-out/` before raw file searches when present), `/architecture-decision-records`, `/domain-modeling`.
- **Backend (Go):** `/golang-how-to`, `/golang-database`, `/golang-error-handling`, `/golang-security`, `/golang-testing`, `/api-design`, `/contract-first`.
- **Database & migrations (PostgreSQL):** `/supabase-postgres-best-practices`, `/database-migrations`.
- **Authentication (if using Better Auth in Next.js):** `/create-auth`, `/better-auth-best-practices`, `/better-auth-security-best-practices` (must document Go API session/JWT verification boundary in `docs/architecture/adr/`).
- **Frontend (Next.js + TS):** `/modern-web-guidance`, `/ui-ux-pro-max`, `/nextjs-turbopack`, `/typescript-patterns`, `/react-patterns`, `/frontend-a11y`.
- **ML Engine & AI Analyst:** `/ml-adoption-playbook`, `/mle-workflow`, `/python-patterns`, `/python-testing`, `/agent-harness-construction`, `/agent-security-hardening`.
- **Infra & planning:** `/docker-patterns`, `/to-tickets`, `/test-collaboration`.

1. Read this file and the relevant skill(s) in `.agents/skills/`.
2. Inspect existing code and tests before changing files.
3. State the scope and expected behavior.
4. Prefer small, reviewable changes.
5. Add or update tests for behavior changes.
6. Run relevant formatting, linting, static checks and tests.
7. Report:
   - what changed;
   - files added/modified;
   - commands executed and actual results;
   - known limitations and unresolved risks;
   - exact files to stage and suggested commit command.
8. Never claim a test passed unless it was actually run and passed.

## 6. Architecture and code quality

- Keep business domains explicit and modular.
- Avoid premature microservices. Start with a modular monolith for core transactions unless an ADR justifies separation.
- Keep ML lifecycle and model dependencies isolated from the transactional Go API.
- Define API contracts before cross-service integration.
- Use migrations; never rely on manual production schema edits.
- Use UTC timestamps internally and explicit timezone handling at presentation boundaries.
- Use decimal-safe representations for money. Do not use binary floating point for authoritative financial amounts.
- Make imports idempotent where possible and preserve source/provenance metadata.
- Design long-running jobs to be retry-safe and observable.
- Add pagination, filtering and bounded batch processing to potentially large endpoints/jobs.

## 7. Security requirements

- Enforce tenant scope on every tenant-owned read and write at the service/data-access boundary.
- Never trust a tenant ID supplied by a client without verifying membership and permission.
- Use least privilege and explicit authorization.
- Validate input at boundaries; encode output appropriately.
- Do not log passwords, tokens, secrets, raw credentials or unnecessary personal/financial data.
- Keep secrets out of source control. Use `.env.example` with placeholders only.
- Audit security-sensitive actions and consequential business changes.
- Add tests proving cross-tenant access is denied.
- Do not disable security checks merely to make tests pass.

## 8. AI and ML safety

- Establish data quality and leakage checks before training.
- Use chronological/time-aware validation for time-series forecasting.
- Compare candidate models with simple baselines.
- Track model version, dataset/version, features, evaluation metrics and training configuration.
- Do not deploy a model solely because it has a high metric on a single split.
- Return confidence/uncertainty and data sufficiency information where appropriate.
- LLM tool calls must use allowlisted tools, schema validation, tenant-scoped authorization and audit records.
- LLM-generated recommendations must be traceable to data and calculations.

## 9. Frontend design constraints

- Brand direction: Friendly Professional / Warm Terracotta.
- Proposed palette: Terracotta `#A74735`, Burnt Clay `#D27B55`, Earth Charcoal `#293A3A`, Warm Sand `#F2E8D9`, Soft Clay `#E7B99B`, Olive Sage `#78866B`.
- Typography direction: Plus Jakarta Sans for headings, Inter for UI/body, JetBrains Mono for numeric/technical data.
- Support light and dark themes.
- Use semantic colors separately from brand colors.
- Do not rely on color alone to communicate status.
- Prioritize legibility, clear hierarchy and accessible contrast over decoration.

## 10. Git and destructive operations

- Do not commit, push, merge or publish unless explicitly requested.
- Do not force-push or rewrite shared history.
- Do not run destructive database commands against any environment containing user data.
- Never use `migrate:fresh`, `db reset`, volume deletion or equivalent destructive commands without explicit, informed authorization and a disposable environment.
- Do not add generated documentation or tooling files beyond the task scope without justification.

## 11. Definition of done

A task is done only when:
- requirements and behavior are clear;
- implementation is scoped and maintainable;
- tests cover important success and failure paths;
- relevant checks have actually passed;
- tenant/security implications are considered;
- docs/contracts are updated where needed;
- limitations are reported honestly;
- a phase report and exact commit instructions are provided.
