from datetime import date, timedelta

from fastapi.testclient import TestClient

from app.main import app


def _build_cashflow_history(days: int, start: date = date(2026, 11, 1)) -> list[dict[str, object]]:
    inc_pattern = [500_000.0, 520_000.0, 550_000.0, 530_000.0, 680_000.0, 900_000.0, 820_000.0]
    exp_pattern = [400_000.0, 380_000.0, 410_000.0, 390_000.0, 450_000.0, 500_000.0, 460_000.0]
    out: list[dict[str, object]] = []
    for i in range(days):
        d = start + timedelta(days=i)
        out.append(
            {
                "date": d.isoformat(),
                "income": inc_pattern[d.weekday()],
                "expense": exp_pattern[d.weekday()],
            }
        )
    return out


def test_cashflow_forecast_compares_baseline_and_exposes_metadata() -> None:
    client = TestClient(app)
    resp = client.post(
        "/api/v1/finance/cashflow-forecast",
        json={
            "tenant_id": "tenant-a",
            "currency_code": "IDR",
            "dataset_version": "fin-2026.12.v1",
            "input_reference": "ledger-snapshot-001",
            "data_origin": "production",
            "reference_date": "2026-12-05",
            "opening_balance": 2_000_000.0,
            "horizon_days": 14,
            "history": _build_cashflow_history(35),
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["status"] == "ok"
    assert body["tenant_id"] == "tenant-a"
    assert body["dataset_version"] == "fin-2026.12.v1"
    assert body["input_reference"] == "ledger-snapshot-001"
    assert body["model_version"] in ("cashflow-seasonal-naive-7d-v1", "cashflow-ewma-dow-v1")
    assert body["evaluation"]["split_strategy"] == "chronological_holdout"
    assert len(body["forecast"]) == 14
    assert body["projected_negative_balance_days"] == 0
    assert all(pt["net_lower_bound"] <= pt["predicted_net"] <= pt["net_upper_bound"] for pt in body["forecast"])
    assert all(pt["projected_balance"] is not None for pt in body["forecast"])


def test_cashflow_forecast_returns_insufficient_data_on_short_history() -> None:
    client = TestClient(app)
    resp = client.post(
        "/api/v1/finance/cashflow-forecast",
        json={
            "tenant_id": "tenant-short",
            "reference_date": "2026-11-10",
            "horizon_days": 7,
            "history": _build_cashflow_history(10),
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["status"] == "insufficient_data"
    assert body["model_version"] is None
    assert body["evaluation"] is None
    assert body["forecast"] == []


def test_cashflow_forecast_rejects_future_leakage() -> None:
    client = TestClient(app)
    history = _build_cashflow_history(25)
    history.append({"date": "2027-01-10", "income": 1_000_000.0, "expense": 100_000.0})
    resp = client.post(
        "/api/v1/finance/cashflow-forecast",
        json={
            "tenant_id": "tenant-a",
            "reference_date": "2026-11-25",
            "history": history,
        },
    )
    assert resp.status_code == 200
    assert resp.json()["status"] == "rejected_leakage"


def test_anomaly_candidates_flags_outlier_and_duplicate_strictly_for_human_review() -> None:
    client = TestClient(app)
    txs: list[dict[str, object]] = []
    start = date(2026, 11, 1)
    # 10 normal utility expenses around 100,000 - 110,000 IDR
    for i in range(10):
        txs.append(
            {
                "transaction_id": f"tx-norm-{i}",
                "occurred_date": (start + timedelta(days=i)).isoformat(),
                "account_id": "acc-bank",
                "category_name": "Utilities",
                "direction": "expense",
                "amount": 100_000.0 + (i % 3) * 5_000.0,
            }
        )
    # 1 extreme statistical outlier
    txs.append(
        {
            "transaction_id": "tx-outlier",
            "occurred_date": "2026-11-15",
            "account_id": "acc-bank",
            "category_name": "Utilities",
            "direction": "expense",
            "amount": 1_250_000.0,
        }
    )
    # 1 same-day duplicate entry matching tx-norm-0
    txs.append(
        {
            "transaction_id": "tx-dup",
            "occurred_date": "2026-11-01",
            "account_id": "acc-bank",
            "category_name": "Utilities",
            "direction": "expense",
            "amount": 100_000.0,
        }
    )

    resp = client.post(
        "/api/v1/finance/anomaly-candidates",
        json={
            "tenant_id": "tenant-a",
            "currency_code": "IDR",
            "dataset_version": "fin-v1",
            "data_origin": "demo",
            "reference_date": "2026-11-20",
            "transactions": txs,
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["status"] == "ok"
    assert body["tenant_id"] == "tenant-a"
    assert body["is_demo_or_synthetic"] is True
    assert "not a definitive fraud" in body["disclaimer"].lower()
    assert body["candidate_count"] == 2

    by_id = {c["transaction_id"]: c for c in body["candidates"]}
    assert by_id["tx-outlier"]["reason_code"] == "statistical_amount_outlier"
    assert by_id["tx-outlier"]["review_status"] == "pending_human_review"
    assert by_id["tx-outlier"]["is_definitive_fraud_claim"] is False

    assert by_id["tx-dup"]["reason_code"] == "potential_duplicate_entry"
    assert by_id["tx-dup"]["review_status"] == "pending_human_review"
    assert by_id["tx-dup"]["is_definitive_fraud_claim"] is False


def test_anomaly_candidates_returns_insufficient_data_on_few_transactions() -> None:
    client = TestClient(app)
    resp = client.post(
        "/api/v1/finance/anomaly-candidates",
        json={
            "tenant_id": "tenant-small",
            "reference_date": "2026-11-20",
            "transactions": [
                {
                    "transaction_id": "tx-1",
                    "occurred_date": "2026-11-01",
                    "account_id": "acc-1",
                    "category_name": "Utilities",
                    "direction": "expense",
                    "amount": 100_000.0,
                }
            ],
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["status"] == "insufficient_data"
    assert body["candidates"] == []
