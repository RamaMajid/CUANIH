from datetime import date, datetime, timedelta, timezone

from fastapi.testclient import TestClient

from app.main import app


def _make_daily_records(days: int, start: date = date(2026, 11, 1)) -> list[dict[str, object]]:
    return [
        {
            "occurred_at": (start + timedelta(days=offset)).isoformat(),
            "product_id": "prod-1",
            "quantity": "10.0000",
        }
        for offset in range(days)
    ]


def test_data_quality_passes_clean_production_dataset() -> None:
    client = TestClient(app)
    resp = client.post(
        "/api/v1/data-quality/evaluate",
        json={
            "tenant_id": "tenant-a",
            "dataset_name": "daily_sales",
            "dataset_version": "v1.0.0",
            "data_origin": "production",
            "required_fields": ["occurred_at", "product_id", "quantity"],
            "key_fields": ["occurred_at", "product_id"],
            "reference_utc": datetime(2026, 12, 20, 0, 0, tzinfo=timezone.utc).isoformat(),
            "records": _make_daily_records(20),
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["eligible_for_modeling"] is True
    assert body["eligible_for_production_model"] is True
    assert body["is_demo_or_synthetic"] is False
    assert body["observed_days"] == 20
    assert body["max_consecutive_gap_days"] == 0
    assert body["failed_gates"] == []


def test_data_quality_flags_demo_origin_as_non_production() -> None:
    client = TestClient(app)
    resp = client.post(
        "/api/v1/data-quality/evaluate",
        json={
            "tenant_id": "tenant-a",
            "dataset_name": "demo_sales",
            "dataset_version": "v1.0.0",
            "data_origin": "demo",
            "required_fields": ["occurred_at", "product_id", "quantity"],
            "key_fields": ["occurred_at", "product_id"],
            "reference_utc": datetime(2026, 12, 20, 0, 0, tzinfo=timezone.utc).isoformat(),
            "records": _make_daily_records(16),
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["eligible_for_modeling"] is True
    assert body["is_demo_or_synthetic"] is True
    assert body["eligible_for_production_model"] is False


def test_data_quality_rejects_gaps_duplicates_missing_and_future_leakage() -> None:
    client = TestClient(app)
    records = [
        {"occurred_at": "2026-11-01", "product_id": "p1", "quantity": "5"},
        {"occurred_at": "2026-11-01", "product_id": "p1", "quantity": "5"},  # duplicate
        {"occurred_at": "2026-11-20", "product_id": "p1", "quantity": ""},   # 18-day gap + missing
        {"occurred_at": "2027-01-15T00:00:00Z", "product_id": "p1", "quantity": "3"},  # future leakage
    ]
    resp = client.post(
        "/api/v1/data-quality/evaluate",
        json={
            "tenant_id": "tenant-a",
            "dataset_name": "dirty_sales",
            "dataset_version": "v1.0.0",
            "data_origin": "imported",
            "required_fields": ["occurred_at", "product_id", "quantity"],
            "key_fields": ["occurred_at", "product_id"],
            "reference_utc": datetime(2026, 12, 20, 0, 0, tzinfo=timezone.utc).isoformat(),
            "records": records,
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["eligible_for_modeling"] is False
    gates = set(body["failed_gates"])
    assert {
        "completeness_below_threshold",
        "duplicate_ratio_exceeded",
        "future_timestamp_leakage_detected",
        "insufficient_history_days",
        "date_gap_exceeds_threshold",
    }.issubset(gates)
