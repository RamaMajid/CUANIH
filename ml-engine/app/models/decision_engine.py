from __future__ import annotations

from datetime import UTC, datetime
from typing import Literal

from pydantic import BaseModel, Field

ScenarioObjective = Literal["maximize_net_profit", "maximize_ending_cash"]
FeasibilityStatus = Literal["feasible", "infeasible"]


class ScenarioBaseline(BaseModel):
    opening_cash: float
    unit_price: float = Field(gt=0.0)
    unit_cost: float = Field(ge=0.0)
    expected_units: float = Field(ge=0.0)
    fixed_operating_cost: float = Field(ge=0.0)


class ScenarioConstraints(BaseModel):
    min_ending_cash: float | None = None
    min_gross_margin_pct: float | None = Field(default=None, ge=0.0, le=100.0)
    max_additional_outlay: float | None = Field(default=None, ge=0.0)


class ScenarioOption(BaseModel):
    name: str = Field(min_length=1)
    price_change_pct: float = Field(default=0.0, ge=-90.0, le=500.0)
    volume_change_pct: float = Field(default=0.0, ge=-100.0, le=500.0)
    unit_cost_change_pct: float = Field(default=0.0, ge=-90.0, le=500.0)
    fixed_cost_delta: float = 0.0
    one_time_cash_outlay: float = Field(default=0.0, ge=0.0)


class ScenarioCompareRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    currency_code: str = Field(default="IDR", min_length=3, max_length=3)
    objective: ScenarioObjective = "maximize_net_profit"
    baseline: ScenarioBaseline
    constraints: ScenarioConstraints = Field(default_factory=ScenarioConstraints)
    scenarios: list[ScenarioOption] = Field(min_length=1, max_length=10)


class ScenarioOutcome(BaseModel):
    name: str
    status: FeasibilityStatus
    projected_revenue: float
    projected_cogs: float
    projected_gross_profit: float
    gross_margin_pct: float
    projected_net_profit: float
    projected_ending_cash: float
    delta_net_profit_vs_baseline: float
    delta_ending_cash_vs_baseline: float
    violated_constraints: list[str]


class ScenarioCompareResponse(BaseModel):
    tenant_id: str
    currency_code: str
    objective: ScenarioObjective
    constraints_applied: ScenarioConstraints
    assumptions: list[str]
    baseline_net_profit: float
    baseline_ending_cash: float
    recommended_scenario: str | None
    feasible_count: int
    requires_human_approval: Literal[True] = True
    autonomous_execution_blocked: Literal[True] = True
    generated_at_utc: str
    outcomes: list[ScenarioOutcome]


class RestockCandidateItem(BaseModel):
    product_id: str = Field(min_length=1)
    product_name: str = Field(min_length=1)
    unit_cost: float = Field(gt=0.0)
    unit_selling_price: float = Field(gt=0.0)
    unit_space: float = Field(default=1.0, gt=0.0)
    min_order_qty: int = Field(default=0, ge=0)
    max_order_qty: int = Field(ge=0)


class RestockOptimizeRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    currency_code: str = Field(default="IDR", min_length=3, max_length=3)
    max_budget: float = Field(ge=0.0)
    max_storage_capacity: float = Field(gt=0.0)
    items: list[RestockCandidateItem] = Field(min_length=1, max_length=200)


class RestockAllocation(BaseModel):
    product_id: str
    product_name: str
    recommended_qty: int
    unit_cost: float
    unit_margin: float
    total_cost: float
    expected_gross_profit: float
    space_used: float


class RestockOptimizeResponse(BaseModel):
    tenant_id: str
    currency_code: str
    objective: str
    constraints: dict[str, float]
    assumptions: list[str]
    status: FeasibilityStatus
    infeasibility_reasons: list[str]
    total_cost: float
    total_expected_gross_profit: float
    total_space_used: float
    budget_utilization_pct: float
    storage_utilization_pct: float
    requires_human_approval: Literal[True] = True
    autonomous_execution_blocked: Literal[True] = True
    generated_at_utc: str
    allocations: list[RestockAllocation]


def compare_scenarios(req: ScenarioCompareRequest) -> ScenarioCompareResponse:
    """Evaluate what-if scenarios against explicit constraints and rank feasible choices (FR-038, FR-040)."""
    currency = req.currency_code.upper()
    b = req.baseline
    base_rev = b.unit_price * b.expected_units
    base_cogs = b.unit_cost * b.expected_units
    base_net = base_rev - base_cogs - b.fixed_operating_cost
    base_cash = b.opening_cash + base_net

    outcomes: list[ScenarioOutcome] = []
    for opt in req.scenarios:
        price = b.unit_price * (1.0 + opt.price_change_pct / 100.0)
        units = max(0.0, b.expected_units * (1.0 + opt.volume_change_pct / 100.0))
        cost = b.unit_cost * (1.0 + opt.unit_cost_change_pct / 100.0)
        fixed = max(0.0, b.fixed_operating_cost + opt.fixed_cost_delta)

        rev = price * units
        cogs = cost * units
        gross = rev - cogs
        margin_pct = (gross / rev) * 100.0 if rev > 0 else 0.0
        net = gross - fixed
        ending_cash = b.opening_cash + net - opt.one_time_cash_outlay

        violations: list[str] = []
        if req.constraints.min_ending_cash is not None and ending_cash < req.constraints.min_ending_cash:
            violations.append(
                f"projected_ending_cash ({ending_cash:,.2f}) below min_ending_cash ({req.constraints.min_ending_cash:,.2f})"
            )
        if req.constraints.min_gross_margin_pct is not None and margin_pct < req.constraints.min_gross_margin_pct:
            violations.append(
                f"gross_margin_pct ({margin_pct:.2f}%) below min_gross_margin_pct ({req.constraints.min_gross_margin_pct:.2f}%)"
            )
        if (
            req.constraints.max_additional_outlay is not None
            and opt.one_time_cash_outlay > req.constraints.max_additional_outlay
        ):
            violations.append(
                f"one_time_cash_outlay ({opt.one_time_cash_outlay:,.2f}) exceeds max_additional_outlay ({req.constraints.max_additional_outlay:,.2f})"
            )

        status: FeasibilityStatus = "feasible" if not violations else "infeasible"
        outcomes.append(
            ScenarioOutcome(
                name=opt.name,
                status=status,
                projected_revenue=round(rev, 4),
                projected_cogs=round(cogs, 4),
                projected_gross_profit=round(gross, 4),
                gross_margin_pct=round(margin_pct, 2),
                projected_net_profit=round(net, 4),
                projected_ending_cash=round(ending_cash, 4),
                delta_net_profit_vs_baseline=round(net - base_net, 4),
                delta_ending_cash_vs_baseline=round(ending_cash - base_cash, 4),
                violated_constraints=violations,
            )
        )

    feasible = [o for o in outcomes if o.status == "feasible"]
    recommended: str | None = None
    if feasible:
        if req.objective == "maximize_ending_cash":
            best = max(feasible, key=lambda o: (o.projected_ending_cash, o.projected_net_profit))
        else:
            best = max(feasible, key=lambda o: (o.projected_net_profit, o.projected_ending_cash))
        recommended = best.name

    assumptions = [
        "Scenario projections are deterministic what-if calculations based on user-supplied baseline inputs.",
        "Volume elasticity and cost deltas are applied directly as specified; external market shocks are not modeled.",
        "All recommendations require explicit human approval before any operational or financial change.",
    ]

    return ScenarioCompareResponse(
        tenant_id=req.tenant_id,
        currency_code=currency,
        objective=req.objective,
        constraints_applied=req.constraints,
        assumptions=assumptions,
        baseline_net_profit=round(base_net, 4),
        baseline_ending_cash=round(base_cash, 4),
        recommended_scenario=recommended,
        feasible_count=len(feasible),
        generated_at_utc=datetime.now(UTC).isoformat(),
        outcomes=outcomes,
    )


def optimize_restock(req: RestockOptimizeRequest) -> RestockOptimizeResponse:
    """Constrained restock allocation maximizing expected gross profit under budget & storage bounds (FR-039..041)."""
    currency = req.currency_code.upper()
    now_iso = datetime.now(UTC).isoformat()
    objective = "maximize_expected_gross_profit_subject_to_budget_and_storage"
    constraints = {
        "max_budget": req.max_budget,
        "max_storage_capacity": req.max_storage_capacity,
    }
    assumptions = [
        "Unit purchase costs and selling prices are constant over the restock batch.",
        "Greedy marginal profit-per-cost allocation prioritizes positive-margin SKUs within budget and storage limits.",
        "Advisory only: purchase orders are never executed autonomously and require explicit human approval.",
    ]

    infeasibility_reasons: list[str] = []
    min_budget = 0.0
    min_space = 0.0
    for item in req.items:
        if item.min_order_qty > item.max_order_qty:
            infeasibility_reasons.append(
                f"Item {item.product_id} has min_order_qty ({item.min_order_qty}) > max_order_qty ({item.max_order_qty})."
            )
        min_budget += item.min_order_qty * item.unit_cost
        min_space += item.min_order_qty * item.unit_space

    if min_budget > req.max_budget + 1e-9:
        infeasibility_reasons.append(
            f"Mandatory minimum orders require {min_budget:,.2f} {currency}, exceeding max_budget ({req.max_budget:,.2f} {currency})."
        )
    if min_space > req.max_storage_capacity + 1e-9:
        infeasibility_reasons.append(
            f"Mandatory minimum orders require {min_space:.2f} storage units, exceeding max_storage_capacity ({req.max_storage_capacity:.2f})."
        )

    if infeasibility_reasons:
        return RestockOptimizeResponse(
            tenant_id=req.tenant_id,
            currency_code=currency,
            objective=objective,
            constraints=constraints,
            assumptions=assumptions,
            status="infeasible",
            infeasibility_reasons=infeasibility_reasons,
            total_cost=0.0,
            total_expected_gross_profit=0.0,
            total_space_used=0.0,
            budget_utilization_pct=0.0,
            storage_utilization_pct=0.0,
            generated_at_utc=now_iso,
            allocations=[],
        )

    # Start with mandatory minimum quantities.
    qtys: dict[str, int] = {item.product_id: item.min_order_qty for item in req.items}
    remaining_budget = req.max_budget - min_budget
    remaining_space = req.max_storage_capacity - min_space

    # Allocate remaining budget/space to positive-margin SKUs ranked by margin per unit cost.
    ranked = sorted(
        req.items,
        key=lambda it: ((it.unit_selling_price - it.unit_cost) / it.unit_cost, it.unit_selling_price - it.unit_cost),
        reverse=True,
    )
    for item in ranked:
        margin = item.unit_selling_price - item.unit_cost
        if margin <= 0:
            continue
        headroom = item.max_order_qty - qtys[item.product_id]
        if headroom <= 0:
            continue
        max_by_budget = int((remaining_budget + 1e-9) // item.unit_cost)
        max_by_space = int((remaining_space + 1e-9) // item.unit_space)
        add_qty = min(headroom, max_by_budget, max_by_space)
        if add_qty > 0:
            qtys[item.product_id] += add_qty
            remaining_budget -= add_qty * item.unit_cost
            remaining_space -= add_qty * item.unit_space

    allocations: list[RestockAllocation] = []
    total_cost = 0.0
    total_profit = 0.0
    total_space = 0.0
    for item in req.items:
        q = qtys[item.product_id]
        unit_margin = item.unit_selling_price - item.unit_cost
        item_cost = q * item.unit_cost
        item_profit = q * unit_margin
        item_space = q * item.unit_space
        total_cost += item_cost
        total_profit += item_profit
        total_space += item_space
        allocations.append(
            RestockAllocation(
                product_id=item.product_id,
                product_name=item.product_name,
                recommended_qty=q,
                unit_cost=round(item.unit_cost, 4),
                unit_margin=round(unit_margin, 4),
                total_cost=round(item_cost, 4),
                expected_gross_profit=round(item_profit, 4),
                space_used=round(item_space, 4),
            )
        )

    budget_util = round((total_cost / req.max_budget) * 100.0, 2) if req.max_budget > 0 else 0.0
    storage_util = round((total_space / req.max_storage_capacity) * 100.0, 2) if req.max_storage_capacity > 0 else 0.0

    return RestockOptimizeResponse(
        tenant_id=req.tenant_id,
        currency_code=currency,
        objective=objective,
        constraints=constraints,
        assumptions=assumptions,
        status="feasible",
        infeasibility_reasons=[],
        total_cost=round(total_cost, 4),
        total_expected_gross_profit=round(total_profit, 4),
        total_space_used=round(total_space, 4),
        budget_utilization_pct=budget_util,
        storage_utilization_pct=storage_util,
        generated_at_utc=now_iso,
        allocations=allocations,
    )
