# CUANIH Python ML Engine

FastAPI service powering forecasting, statistical anomaly screening, constrained scenario optimization, ModelOps governance, and local AI analyst assistance for CUANIH.

---

## Capabilities

- **Data Quality & Leakage Checks (`app/pipelines/`):** Validates schema completeness, chronological ordering, duplicate records, missing-value ratios, and train/test leakage before modeling.
- **Commerce Forecasting (`app/models/`):** 7-day product demand forecasts with simple baseline comparison, chronological holdout evaluation, confidence bounds, explicit `insufficient_data` states, and capability-gated stockout risk alerts.
- **Financial Intelligence (`app/models/`):** 14-day net cash-flow forecasting and statistical anomaly candidate detection flagged strictly for human review (never automated fraud or error claims).
- **Decision Optimization (`app/models/`):** Pricing/margin, cash-flow stress, and constrained restock comparisons with explicit infeasibility explanations and mandatory human approval.
- **Local AI Analyst Harness (`app/analyst/`):** Generates grounded explanations from verified backend tool payloads via optional local Ollama models, with automatic deterministic fallback when offline.
- **ModelOps Registry & Drift Monitor (`app/modelops/`):** PostgreSQL-backed experiment, model version, and prediction lineage persistence plus numeric drift monitoring (Population Stability Index, mean z-shift, missing-rate delta).

---

## Running Locally

```bash
python -m venv .venv
# Windows: .venv\Scripts\activate
# macOS/Linux: source .venv/bin/activate
pip install -r requirements.txt
uvicorn app.main:app --reload --port 8001
```

Health check: `http://localhost:8001/health`

---

## Testing & Linting

```bash
ruff check .
pytest
```

---

## ModelOps Governance & Rollback Runbook

Every candidate model must pass all policy gates before promotion to `production`:
1. `data_quality_passed = true` and `leakage_checked = true` on the linked experiment.
2. Chronological holdout `candidate_mae <= baseline_mae` with `evaluation_sample_size >= min_eval_samples`.
3. Explicit human operator approval (`approved_by`) for `production` promotion (automatic promotion is blocked).

### Controlled Rollback (No Retraining Required)

When drift monitoring (`POST /api/v1/modelops/drift/evaluate`) reports `critical` drift or production quality degrades:
1. Identify the active `production` `version_id` and its verified `rollback_target_version_id`.
2. Trigger rollback:
   ```http
   POST /api/v1/modelops/model-versions/{active_version_id}/rollback
   {
     "tenant_id": "<tenant-uuid>",
     "operator_id": "<owner-or-analyst-id>",
     "reason": "Critical PSI drift detected on recent sales window"
   }
   ```
3. Confirm the faulty version transitions to `rolled_back` and the prior verified version is restored to `production`.
4. Audit affected forecasts via `GET /api/v1/modelops/predictions/{prediction_id}/lineage?tenant_id=<tenant-uuid>` before starting a controlled retraining run.
