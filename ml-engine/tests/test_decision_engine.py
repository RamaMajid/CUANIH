from fastapi.testclient import TestClient

from app.main import app


def test_scenario_compare_ranks_feasible_and_flags_constraint_violations() -> None:
    client = TestClient(app)
    resp = client.post(
        "/api/v1/decisions/scenario-compare",
        json={
            "tenant_id": "tenant-a",
            "currency_code": "IDR",
            "objective": "maximize_net_profit",
            "baseline": {
                "opening_cash": 10_000_000,
                "unit_price": 25_000,
                "unit_cost": 15_000,
                "expected_units": 500,
                "fixed_operating_cost": 3_000_000,
            },
            "constraints": {
                "min_ending_cash": 8_000_000,
                "min_gross_margin_pct": 35.0,
            },
            "scenarios": [
                {
                    "name": "Modest Price Lift",
                    "price_change_pct": 8.0,
                    "volume_change_pct": -3.0,
                },
                {
                    "name": "Heavy Discount & Capex",
                    "price_change_pct": -25.0,
                    "volume_change_pct": 20.0,
                    "one_time_cash_outlay": 6_000_000,
                },
            ],
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["requires_human_approval"] is True
    assert body["autonomous_execution_blocked"] is True
    assert body["recommended_scenario"] == "Modest Price Lift"
    assert body["feasible_count"] == 1

    by_name = {o["name"]: o for o in body["outcomes"]}
    assert by_name["Modest Price Lift"]["status"] == "feasible"
    assert by_name["Heavy Discount & Capex"]["status"] == "infeasible"
    assert len(by_name["Heavy Discount & Capex"]["violated_constraints"]) >= 2


def test_optimize_restock_respects_budget_and_storage_constraints() -> None:
    client = TestClient(app)
    resp = client.post(
        "/api/v1/decisions/optimize-restock",
        json={
            "tenant_id": "tenant-a",
            "currency_code": "IDR",
            "max_budget": 1_000_000,
            "max_storage_capacity": 50.0,
            "items": [
                {
                    "product_id": "p-high-margin",
                    "product_name": "Kopi Specialty",
                    "unit_cost": 20_000,
                    "unit_selling_price": 40_000,
                    "unit_space": 1.0,
                    "min_order_qty": 5,
                    "max_order_qty": 30,
                },
                {
                    "product_id": "p-low-margin",
                    "product_name": "Gula Pasir",
                    "unit_cost": 15_000,
                    "unit_selling_price": 18_000,
                    "unit_space": 1.0,
                    "min_order_qty": 5,
                    "max_order_qty": 40,
                },
            ],
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["status"] == "feasible"
    assert body["requires_human_approval"] is True
    assert body["autonomous_execution_blocked"] is True
    assert body["total_cost"] <= 1_000_000
    assert body["total_space_used"] <= 50.0

    by_id = {a["product_id"]: a for a in body["allocations"]}
    # High-margin item should max out at 30 units (600,000), remaining 400,000 / 20 space -> 20 units of low-margin (300,000)
    assert by_id["p-high-margin"]["recommended_qty"] == 30
    assert by_id["p-low-margin"]["recommended_qty"] == 20


def test_optimize_restock_reports_infeasible_cases_honestly() -> None:
    client = TestClient(app)
    resp = client.post(
        "/api/v1/decisions/optimize-restock",
        json={
            "tenant_id": "tenant-a",
            "max_budget": 100_000,
            "max_storage_capacity": 10.0,
            "items": [
                {
                    "product_id": "p1",
                    "product_name": "Beras Karung",
                    "unit_cost": 50_000,
                    "unit_selling_price": 65_000,
                    "unit_space": 5.0,
                    "min_order_qty": 5,  # costs 250k and uses 25 space -> violates BOTH
                    "max_order_qty": 10,
                }
            ],
        },
    )
    assert resp.status_code == 200
    body = resp.json()
    assert body["status"] == "infeasible"
    assert body["allocations"] == []
    assert len(body["infeasibility_reasons"]) == 2
