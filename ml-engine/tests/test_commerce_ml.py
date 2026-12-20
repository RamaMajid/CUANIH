from datetime import date, timedelta

from fastapi.testclient import TestClient

from app.main import app


def _build_seasonal_history(days: int, start: date = date(2026, 11, 1)) -> list[dict[str, object]]:
    # Weekday pattern with gentle upward trend so chronological holdout has signal.
    pattern = [10.0, 11.0, 12.0, 11.0, 14.0, 20.0, 18.0]
    out: list[dict[str, object]] = []
    for i in range(days):
        d = start + timedelta(days=i)
        qty = pattern[d.weekday()] + (i * 0.25)
        out.append({"date": d.isoformat(), "quantity": round(qty, 2)})
    return out


def test_demand_forecast_runs_chronological_eval_and_compares_baseline() -> None:
    client = TestClient(app)
    history = _build_seasonal_history(28)
    resp = client.post(
        "/api/v1/commerce/demand-forecast",
        json={
            "tenant_id": "tenant-a",
            "product_id": "prod-1",
            "dataset_version": "sales-v1",
            "data_origin": "production",
            "reference_date": "2026-11-28",
            "horizon_days": 7,
            "history": history,
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["status"] == "ok"
    assert body["is_demo_or_synthetic"] is False
    assert body["model_version"] in ("seasonal-naive-7d-v1", "ewma-dow-trend-v1")
    assert body["evaluation"]["split_strategy"] == "chronological_holdout"
    assert body["evaluation"]["baseline"]["model_version"] == "seasonal-naive-7d-v1"
    assert body["evaluation"]["candidate"]["model_version"] == "ewma-dow-trend-v1"
    assert len(body["forecast"]) == 7
    assert all(pt["lower_bound"] <= pt["predicted_quantity"] <= pt["upper_bound"] for pt in body["forecast"])
    assert body["trend"]["direction"] in ("increasing", "stable")


def test_demand_forecast_returns_insufficient_data_without_fabricating_metrics() -> None:
    client = TestClient(app)
    resp = client.post(
        "/api/v1/commerce/demand-forecast",
        json={
            "tenant_id": "tenant-a",
            "product_id": "prod-new",
            "reference_date": "2026-11-10",
            "horizon_days": 7,
            "history": _build_seasonal_history(5),
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["status"] == "insufficient_data"
    assert body["model_version"] is None
    assert body["evaluation"] is None
    assert body["forecast"] == []
    assert len(body["limitations"]) >= 1


def test_demand_forecast_rejects_future_observation_leakage() -> None:
    client = TestClient(app)
    history = _build_seasonal_history(20)
    history.append({"date": "2026-12-15", "quantity": 99.0})  # after reference_date
    resp = client.post(
        "/api/v1/commerce/demand-forecast",
        json={
            "tenant_id": "tenant-a",
            "product_id": "prod-1",
            "reference_date": "2026-11-20",
            "history": history,
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["status"] == "rejected_leakage"
    assert body["forecast"] == []


def test_stockout_risk_enforces_capability_gate_and_risk_levels() -> None:
    client = TestClient(app)
    history = _build_seasonal_history(28)

    # 1. Disabled inventory capability -> refused honestly
    disabled = client.post(
        "/api/v1/commerce/stockout-risk",
        json={
            "tenant_id": "tenant-service-only",
            "product_id": "svc-1",
            "inventory_capability_enabled": False,
            "reference_date": "2026-11-28",
            "on_hand_quantity": 0,
            "history": history,
        },
    )
    assert disabled.status_code == 200
    assert disabled.json()["status"] == "capability_disabled"
    assert disabled.json()["risk_level"] == "unknown"

    # 2. Enabled with low stock -> high risk + advisory reorder requiring human approval
    high_risk = client.post(
        "/api/v1/commerce/stockout-risk",
        json={
            "tenant_id": "tenant-retail",
            "product_id": "prod-1",
            "data_origin": "demo",
            "inventory_capability_enabled": True,
            "reference_date": "2026-11-28",
            "on_hand_quantity": 25.0,
            "lead_time_days": 7,
            "safety_buffer_days": 3,
            "history": history,
        },
    )
    assert high_risk.status_code == 200
    hr = high_risk.json()
    assert hr["status"] == "ok"
    assert hr["risk_level"] == "high"
    assert hr["requires_human_approval"] is True
    assert hr["is_demo_or_synthetic"] is True
    assert hr["suggested_reorder_quantity"] > 0

    # 3. Enabled with ample stock -> low risk
    low_risk = client.post(
        "/api/v1/commerce/stockout-risk",
        json={
            "tenant_id": "tenant-retail",
            "product_id": "prod-1",
            "inventory_capability_enabled": True,
            "reference_date": "2026-11-28",
            "on_hand_quantity": 1000.0,
            "lead_time_days": 7,
            "safety_buffer_days": 3,
            "history": history,
        },
    )
    assert low_risk.status_code == 200
    assert low_risk.json()["risk_level"] == "low"
    assert low_risk.json()["suggested_reorder_quantity"] == 0.0
