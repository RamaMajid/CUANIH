# CUANIH Python ML Engine

Create and activate a virtual environment, then:

```bash
pip install -r requirements.txt
uvicorn app.main:app --reload --port 8001
```

Health endpoint: `http://localhost:8001/health`.

## ModelOps Governance & Rollback Runbook (FR-052 to FR-056)

Every candidate model must pass all policy gates before promotion to `production`:
1. `data_quality_passed = true` and `leakage_checked = true` on the linked experiment.
2. Chronological holdout `candidate_mae <= baseline_mae` with `evaluation_sample_size >= min_eval_samples`.
3. Explicit human operator approval (`approved_by`) for `production` promotion (no automatic promotion).

### Rollback Procedure (No Retraining Required)

When drift monitoring (`POST /api/v1/modelops/drift/evaluate`) reports `critical` drift or production quality degrades:
1. Identify the active `production` `version_id` and its verified `rollback_target_version_id`.
2. Trigger controlled rollback:
   ```http
   POST /api/v1/modelops/model-versions/{active_version_id}/rollback
   {
     "tenant_id": "<tenant-uuid>",
     "operator_id": "<owner-or-analyst-id>",
     "reason": "Critical PSI drift detected on recent sales window"
   }
   ```
3. Verify the faulty version transitions to `rolled_back` and the prior verified version is restored to `production`.
4. Audit affected forecasts via `GET /api/v1/modelops/predictions/{prediction_id}/lineage?tenant_id=<tenant-uuid>` before running a new controlled retraining experiment.
