import os
from uuid import uuid4

import pytest
from fastapi.testclient import TestClient

from app.main import app
from app.modelops.registry import (
    ExperimentCreateRequest,
    InMemoryModelOpsStore,
    ModelCreateRequest,
    ModelOpsError,
    ModelOpsRegistry,
    ModelVersionCreateRequest,
    PostgresModelOpsStore,
    PredictionLogRequest,
    PromoteVersionRequest,
    RollbackVersionRequest,
    default_registry,
)


def setup_function() -> None:
    default_registry._store = InMemoryModelOpsStore()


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


def test_postgres_modelops_persistence_survives_registry_restart() -> None:
    db_url = os.getenv("DATABASE_URL", "").strip()
    if not db_url:
        pytest.skip("DATABASE_URL not set; skipping live Postgres ModelOps persistence test")

    import psycopg

    tenant_a = str(uuid4())
    tenant_b = str(uuid4())

    with psycopg.connect(db_url) as conn, conn.cursor() as cur:
        cur.execute(
            "INSERT INTO tenants (id, name) VALUES (%s, 'MLOps Toko A'), (%s, 'MLOps Toko B')",
            (tenant_a, tenant_b),
        )
        conn.commit()

    try:
        # Registry instance #1 creates experiment, model, v1 -> prod, v2 -> prod, and prediction.
        reg1 = ModelOpsRegistry(PostgresModelOpsStore(db_url))
        model = reg1.register_model(
            ModelCreateRequest(
                tenant_id=tenant_a,
                name="pg-demand-model",
                use_case="demand_forecast",
                created_by="analyst-pg",
            )
        )
        exp1 = reg1.register_experiment(
            ExperimentCreateRequest(
                tenant_id=tenant_a,
                name="pg-exp-1",
                use_case="demand_forecast",
                dataset_ref="ds-pg@1",
                feature_schema=["day_of_week"],
                baseline_mae=12.0,
                candidate_mae=9.0,
                evaluation_sample_size=14,
                data_quality_passed=True,
                leakage_checked=True,
                created_by="analyst-pg",
            )
        )
        v1 = reg1.register_model_version(
            ModelVersionCreateRequest(tenant_id=tenant_a, model_id=model.id, experiment_id=exp1.id, version="1.0.0")
        )
        prom1 = reg1.promote_version(
            v1.id, PromoteVersionRequest(tenant_id=tenant_a, target_status="production", approved_by="owner-pg")
        )
        assert prom1.allowed is True

        exp2 = reg1.register_experiment(
            ExperimentCreateRequest(
                tenant_id=tenant_a,
                name="pg-exp-2",
                use_case="demand_forecast",
                dataset_ref="ds-pg@2",
                feature_schema=["day_of_week", "rolling_7d"],
                baseline_mae=11.0,
                candidate_mae=8.0,
                evaluation_sample_size=14,
                data_quality_passed=True,
                leakage_checked=True,
                created_by="analyst-pg",
            )
        )
        v2 = reg1.register_model_version(
            ModelVersionCreateRequest(tenant_id=tenant_a, model_id=model.id, experiment_id=exp2.id, version="2.0.0")
        )
        prom2 = reg1.promote_version(
            v2.id, PromoteVersionRequest(tenant_id=tenant_a, target_status="production", approved_by="owner-pg")
        )
        assert prom2.allowed is True
        assert prom2.archived_previous_production_id == v1.id

        pred = reg1.record_prediction(
            PredictionLogRequest(
                tenant_id=tenant_a,
                model_version_id=v2.id,
                entity_ref="product:pg-sku-1",
                input_ref="window:2026-12",
                prediction_payload={"units": 42},
            )
        )

        # Fresh registry instance #2 simulates full service restart -> records MUST survive!
        reg2 = ModelOpsRegistry(PostgresModelOpsStore(db_url))
        lineage = reg2.get_prediction_lineage(pred.id, tenant_a)
        assert lineage.model.id == model.id
        assert lineage.model_version.version == "2.0.0"
        assert lineage.experiment.dataset_ref == "ds-pg@2"

        # Cross-tenant lineage lookup MUST fail on Postgres store too.
        with pytest.raises(ModelOpsError) as exc_info:
            reg2.get_prediction_lineage(pred.id, tenant_b)
        assert exc_info.value.status_code == 404

        # Rollback via reg2 and verify persistence via reg3
        rb = reg2.rollback_version(
            v2.id,
            RollbackVersionRequest(tenant_id=tenant_a, operator_id="owner-pg", reason="PG restart drill"),
        )
        assert rb.rolled_back_version.lifecycle_status == "rolled_back"
        assert rb.restored_production_version.id == v1.id

        reg3 = ModelOpsRegistry(PostgresModelOpsStore(db_url))
        reloaded_lineage = reg3.get_prediction_lineage(pred.id, tenant_a)
        assert reloaded_lineage.model_version.lifecycle_status == "rolled_back"
    finally:
        with psycopg.connect(db_url) as conn, conn.cursor() as cur:
            cur.execute("DELETE FROM predictions WHERE tenant_id IN (%s, %s)", (tenant_a, tenant_b))
            cur.execute("DELETE FROM model_versions WHERE tenant_id IN (%s, %s)", (tenant_a, tenant_b))
            cur.execute("DELETE FROM models WHERE tenant_id IN (%s, %s)", (tenant_a, tenant_b))
            cur.execute("DELETE FROM experiments WHERE tenant_id IN (%s, %s)", (tenant_a, tenant_b))
            cur.execute("DELETE FROM tenants WHERE id IN (%s, %s)", (tenant_a, tenant_b))
            conn.commit()
