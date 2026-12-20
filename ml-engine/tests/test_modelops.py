from fastapi.testclient import TestClient

from app.main import app
from app.modelops.registry import default_registry


def setup_function() -> None:
    default_registry.clear()


def test_modelops_lifecycle_promotion_gates_rollback_and_lineage() -> None:
    client = TestClient(app)

    # 1. Register model
    model_resp = client.post(
        "/api/v1/modelops/models",
        json={
            "tenant_id": "tenant-a",
            "name": "daily-demand-forecaster",
            "use_case": "demand_forecast",
            "description": "Tenant A daily demand forecast model",
            "created_by": "analyst-1",
        },
    )
    assert model_resp.status_code == 201
    model_id = model_resp.json()["id"]

    # 2. Experiment v1 passes baseline & quality gates
    exp1_resp = client.post(
        "/api/v1/modelops/experiments",
        json={
            "tenant_id": "tenant-a",
            "name": "exp-v1",
            "use_case": "demand_forecast",
            "dataset_ref": "ds-sales-2026-11@v1",
            "feature_schema": ["day_of_week", "rolling_7d_mean"],
            "hyperparameters": {"alpha": 0.3},
            "baseline_mae": 12.5,
            "candidate_mae": 9.2,
            "evaluation_sample_size": 14,
            "data_quality_passed": True,
            "leakage_checked": True,
            "created_by": "analyst-1",
        },
    )
    assert exp1_resp.status_code == 201
    exp1_id = exp1_resp.json()["id"]

    v1_resp = client.post(
        "/api/v1/modelops/model-versions",
        json={
            "tenant_id": "tenant-a",
            "model_id": model_id,
            "experiment_id": exp1_id,
            "version": "1.0.0",
        },
    )
    assert v1_resp.status_code == 201
    v1_id = v1_resp.json()["id"]
    assert v1_resp.json()["lifecycle_status"] == "candidate"

    # Attempting production promotion WITHOUT approved_by must fail closed (FR-056)
    no_approver = client.post(
        f"/api/v1/modelops/model-versions/{v1_id}/promote",
        json={"tenant_id": "tenant-a", "target_status": "production", "approved_by": ""},
    )
    assert no_approver.status_code == 200
    assert no_approver.json()["allowed"] is False
    assert "explicit_human_approval_required_for_production" in no_approver.json()["failed_gates"]
    assert no_approver.json()["version"]["lifecycle_status"] == "candidate"

    # Controlled promotion with operator approval succeeds
    prom1 = client.post(
        f"/api/v1/modelops/model-versions/{v1_id}/promote",
        json={"tenant_id": "tenant-a", "target_status": "production", "approved_by": "owner-1"},
    )
    assert prom1.status_code == 200
    assert prom1.json()["allowed"] is True
    assert prom1.json()["version"]["lifecycle_status"] == "production"
    assert prom1.json()["version"]["promotion_policy_passed"] is True

    # 3. Experiment v2 fails baseline comparison -> promotion MUST be blocked
    exp_bad = client.post(
        "/api/v1/modelops/experiments",
        json={
            "tenant_id": "tenant-a",
            "name": "exp-v2-bad",
            "use_case": "demand_forecast",
            "dataset_ref": "ds-sales-2026-12@v2",
            "feature_schema": ["day_of_week"],
            "baseline_mae": 10.0,
            "candidate_mae": 15.0,
            "evaluation_sample_size": 14,
            "data_quality_passed": True,
            "leakage_checked": False,
            "created_by": "analyst-1",
        },
    ).json()
    v_bad = client.post(
        "/api/v1/modelops/model-versions",
        json={
            "tenant_id": "tenant-a",
            "model_id": model_id,
            "experiment_id": exp_bad["id"],
            "version": "1.1.0-bad",
        },
    ).json()
    prom_bad = client.post(
        f"/api/v1/modelops/model-versions/{v_bad['id']}/promote",
        json={"tenant_id": "tenant-a", "target_status": "production", "approved_by": "owner-1"},
    ).json()
    assert prom_bad["allowed"] is False
    assert any("candidate_worse_than_baseline" in g for g in prom_bad["failed_gates"])
    assert "leakage_check_not_verified" in prom_bad["failed_gates"]

    # 4. Experiment v2-good passes -> promotes to production, archives v1, records rollback target
    exp2 = client.post(
        "/api/v1/modelops/experiments",
        json={
            "tenant_id": "tenant-a",
            "name": "exp-v2-good",
            "use_case": "demand_forecast",
            "dataset_ref": "ds-sales-2026-12@v3",
            "feature_schema": ["day_of_week", "rolling_7d_mean", "promo_flag"],
            "baseline_mae": 11.0,
            "candidate_mae": 8.4,
            "evaluation_sample_size": 21,
            "data_quality_passed": True,
            "leakage_checked": True,
            "created_by": "analyst-1",
        },
    ).json()
    v2 = client.post(
        "/api/v1/modelops/model-versions",
        json={
            "tenant_id": "tenant-a",
            "model_id": model_id,
            "experiment_id": exp2["id"],
            "version": "2.0.0",
        },
    ).json()
    prom2 = client.post(
        f"/api/v1/modelops/model-versions/{v2['id']}/promote",
        json={"tenant_id": "tenant-a", "target_status": "production", "approved_by": "owner-1"},
    ).json()
    assert prom2["allowed"] is True
    assert prom2["archived_previous_production_id"] == v1_id
    assert prom2["version"]["rollback_target_version_id"] == v1_id

    # 5. Record prediction & verify full lineage + cross-tenant isolation
    pred = client.post(
        "/api/v1/modelops/predictions",
        json={
            "tenant_id": "tenant-a",
            "model_version_id": v2["id"],
            "entity_ref": "product:kopi-arabika",
            "input_ref": "window:2026-12-01..2026-12-20",
            "prediction_payload": {"horizon_7d_units": 140},
            "confidence_summary": {"interval_pct": 80},
        },
    )
    assert pred.status_code == 201
    pred_id = pred.json()["id"]

    lineage = client.get(f"/api/v1/modelops/predictions/{pred_id}/lineage", params={"tenant_id": "tenant-a"})
    assert lineage.status_code == 200
    lin_body = lineage.json()
    assert lin_body["model"]["id"] == model_id
    assert lin_body["model_version"]["version"] == "2.0.0"
    assert lin_body["experiment"]["dataset_ref"] == "ds-sales-2026-12@v3"

    # Cross-tenant lineage read MUST fail (404)
    cross = client.get(f"/api/v1/modelops/predictions/{pred_id}/lineage", params={"tenant_id": "tenant-b"})
    assert cross.status_code == 404

    # 6. Rollback v2 -> restores v1 to production and marks v2 as rolled_back
    rb = client.post(
        f"/api/v1/modelops/model-versions/{v2['id']}/rollback",
        json={
            "tenant_id": "tenant-a",
            "operator_id": "owner-1",
            "reason": "Observed post-release drift",
        },
    )
    assert rb.status_code == 200
    rb_body = rb.json()
    assert rb_body["rolled_back_version"]["lifecycle_status"] == "rolled_back"
    assert rb_body["restored_production_version"]["id"] == v1_id
    assert rb_body["restored_production_version"]["lifecycle_status"] == "production"


def test_drift_monitor_detects_stable_shifted_and_insufficient_data() -> None:
    client = TestClient(app)

    # Stable distribution -> severity=none
    stable = client.post(
        "/api/v1/modelops/drift/evaluate",
        json={
            "tenant_id": "tenant-a",
            "model_version_id": "ver-1",
            "feature_or_target_name": "daily_revenue",
            "reference_values": [100, 105, 98, 102, 110, 95, 104, 101, 99, 106, 103, 97],
            "current_values": [101, 104, 99, 103, 108, 96, 105, 100, 98, 107, 102, 99],
        },
    )
    assert stable.status_code == 200
    assert stable.json()["severity"] == "none"
    assert stable.json()["auto_promotion_blocked"] is True

    # Strongly shifted distribution -> severity=critical
    shifted = client.post(
        "/api/v1/modelops/drift/evaluate",
        json={
            "tenant_id": "tenant-a",
            "model_version_id": "ver-1",
            "feature_or_target_name": "daily_revenue",
            "reference_values": [100, 105, 98, 102, 110, 95, 104, 101, 99, 106, 103, 97],
            "current_values": [240, 260, 255, 245, 270, 250, 265, 248, 252, 258, 262, 249],
        },
    )
    assert shifted.status_code == 200
    assert shifted.json()["severity"] == "critical"
    assert shifted.json()["mean_z_shift"] >= 2.0

    # Small sample -> severity=insufficient_data (never fabricates PSI)
    small = client.post(
        "/api/v1/modelops/drift/evaluate",
        json={
            "tenant_id": "tenant-a",
            "model_version_id": "ver-1",
            "feature_or_target_name": "daily_revenue",
            "reference_values": [100, 102, 105],
            "current_values": [200, 210, 220],
        },
    )
    assert small.status_code == 200
    assert small.json()["severity"] == "insufficient_data"
    assert small.json()["psi"] is None
