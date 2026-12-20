from __future__ import annotations

import math
from datetime import date, timedelta
from typing import Literal

from pydantic import BaseModel, Field

DataOrigin = Literal["production", "imported", "demo", "synthetic"]
ForecastStatus = Literal["ok", "insufficient_data", "rejected_leakage"]
StockRiskStatus = Literal["ok", "capability_disabled", "insufficient_data", "rejected_leakage"]
RiskLevel = Literal["low", "medium", "high", "unknown"]
TrendDirection = Literal["increasing", "decreasing", "stable", "insufficient_data"]

BASELINE_MODEL_VERSION = "seasonal-naive-7d-v1"
CANDIDATE_MODEL_VERSION = "ewma-dow-trend-v1"


class DailyDemandPoint(BaseModel):
    date: date
    quantity: float = Field(ge=0.0)


class DemandForecastRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    product_id: str = Field(min_length=1)
    dataset_version: str = Field(default="ad-hoc", min_length=1)
    data_origin: DataOrigin = "production"
    reference_date: date
    horizon_days: int = Field(default=7, ge=1, le=90)
    min_history_days: int = Field(default=14, ge=7, le=365)
    history: list[DailyDemandPoint] = Field(default_factory=list)


class ModelMetrics(BaseModel):
    model_version: str
    holdout_days: int
    mae: float
    rmse: float
    wape: float | None


class EvaluationContext(BaseModel):
    split_strategy: str
    train_days: int
    holdout_days: int
    baseline: ModelMetrics
    candidate: ModelMetrics
    selected_model: str
    selection_reason: str


class ForecastPoint(BaseModel):
    date: date
    predicted_quantity: float
    lower_bound: float
    upper_bound: float


class DemandTrendSummary(BaseModel):
    direction: TrendDirection
    recent_window_avg: float | None
    prior_window_avg: float | None
    change_percent: float | None


class DemandForecastResponse(BaseModel):
    tenant_id: str
    product_id: str
    dataset_version: str
    data_origin: DataOrigin
    is_demo_or_synthetic: bool
    status: ForecastStatus
    model_version: str | None
    horizon_days: int
    observed_days: int
    coverage_ratio: float
    trend: DemandTrendSummary
    evaluation: EvaluationContext | None
    forecast: list[ForecastPoint]
    limitations: list[str]


class StockoutRiskRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    product_id: str = Field(min_length=1)
    dataset_version: str = Field(default="ad-hoc", min_length=1)
    data_origin: DataOrigin = "production"
    inventory_capability_enabled: bool = False
    reference_date: date
    on_hand_quantity: float = Field(ge=0.0)
    lead_time_days: int = Field(default=7, ge=1, le=90)
    safety_buffer_days: int = Field(default=3, ge=0, le=30)
    min_history_days: int = Field(default=14, ge=7, le=365)
    history: list[DailyDemandPoint] = Field(default_factory=list)


class StockoutRiskResponse(BaseModel):
    tenant_id: str
    product_id: str
    data_origin: DataOrigin
    is_demo_or_synthetic: bool
    status: StockRiskStatus
    risk_level: RiskLevel
    model_version: str | None
    on_hand_quantity: float
    projected_lead_time_demand: float | None
    days_of_supply: float | None
    reorder_point: float | None
    suggested_reorder_quantity: float | None
    requires_human_approval: bool
    assumptions: list[str]
    limitations: list[str]
    forecast_summary: DemandForecastResponse | None


def _aggregate_daily_series(
    history: list[DailyDemandPoint],
) -> tuple[list[date], list[float], int]:
    """Aggregate duplicate dates, fill internal calendar days with 0.0, and return coverage."""
    by_day: dict[date, float] = {}
    for pt in history:
        by_day[pt.date] = by_day.get(pt.date, 0.0) + float(pt.quantity)

    sorted_days = sorted(by_day.keys())
    if not sorted_days:
        return [], [], 0

    start_day = sorted_days[0]
    end_day = sorted_days[-1]
    span_days = (end_day - start_day).days + 1
    dates: list[date] = []
    values: list[float] = []
    for offset in range(span_days):
        d = start_day + timedelta(days=offset)
        dates.append(d)
        values.append(by_day.get(d, 0.0))

    return dates, values, len(by_day)


def _predict_seasonal_naive(train_values: list[float], steps: int, season: int = 7) -> list[float]:
    if not train_values:
        return [0.0] * steps
    n = len(train_values)
    out: list[float] = []
    for step in range(steps):
        if n >= season:
            idx = n - season + (step % season)
            out.append(max(0.0, train_values[idx]))
        else:
            out.append(max(0.0, train_values[-1]))
    return out


def _predict_ewma_dow(
    train_dates: list[date],
    train_values: list[float],
    forecast_dates: list[date],
    alpha: float = 0.35,
) -> list[float]:
    """CPU-friendly EWMA level with day-of-week seasonal factors and dampened slope."""
    if not train_values:
        return [0.0] * len(forecast_dates)

    level = train_values[0]
    for v in train_values[1:]:
        level = alpha * v + (1.0 - alpha) * level

    overall_mean = sum(train_values) / len(train_values)
    dow_buckets: dict[int, list[float]] = {d: [] for d in range(7)}
    for d, v in zip(train_dates, train_values, strict=True):
        dow_buckets[d.weekday()].append(v)

    dow_factors: dict[int, float] = {}
    for wd, vals in dow_buckets.items():
        if vals and overall_mean > 0:
            raw_factor = (sum(vals) / len(vals)) / overall_mean
            # Clamp seasonal factor to avoid extreme spikes on small UMKM datasets.
            dow_factors[wd] = min(max(raw_factor, 0.5), 1.8)
        else:
            dow_factors[wd] = 1.0

    # Dampened recent trend (difference between last 7d mean and prior 7d mean).
    slope_per_day = 0.0
    if len(train_values) >= 14:
        recent_mean = sum(train_values[-7:]) / 7.0
        prior_mean = sum(train_values[-14:-7]) / 7.0
        slope_per_day = ((recent_mean - prior_mean) / 7.0) * 0.25

    preds: list[float] = []
    for step_idx, fdate in enumerate(forecast_dates, start=1):
        damped_level = max(0.0, level + slope_per_day * min(step_idx, 14))
        pred = max(0.0, damped_level * dow_factors[fdate.weekday()])
        preds.append(pred)
    return preds


def _compute_metrics(model_version: str, actuals: list[float], preds: list[float]) -> ModelMetrics:
    n = len(actuals)
    abs_errors = [abs(a - p) for a, p in zip(actuals, preds, strict=True)]
    sq_errors = [(a - p) ** 2 for a, p in zip(actuals, preds, strict=True)]
    mae = round(sum(abs_errors) / n, 4) if n > 0 else 0.0
    rmse = round(math.sqrt(sum(sq_errors) / n), 4) if n > 0 else 0.0
    actual_sum = sum(actuals)
    wape = round(sum(abs_errors) / actual_sum, 4) if actual_sum > 0 else None
    return ModelMetrics(
        model_version=model_version,
        holdout_days=n,
        mae=mae,
        rmse=rmse,
        wape=wape,
    )


def _compute_trend(values: list[float]) -> DemandTrendSummary:
    if len(values) < 14:
        return DemandTrendSummary(
            direction="insufficient_data",
            recent_window_avg=None,
            prior_window_avg=None,
            change_percent=None,
        )
    recent_avg = sum(values[-7:]) / 7.0
    prior_avg = sum(values[-14:-7]) / 7.0
    if prior_avg == 0:
        direction: TrendDirection = "increasing" if recent_avg > 0 else "stable"
        return DemandTrendSummary(
            direction=direction,
            recent_window_avg=round(recent_avg, 4),
            prior_window_avg=0.0,
            change_percent=None,
        )
    pct = ((recent_avg - prior_avg) / prior_avg) * 100.0
    if pct > 5.0:
        direction = "increasing"
    elif pct < -5.0:
        direction = "decreasing"
    else:
        direction = "stable"
    return DemandTrendSummary(
        direction=direction,
        recent_window_avg=round(recent_avg, 4),
        prior_window_avg=round(prior_avg, 4),
        change_percent=round(pct, 2),
    )


def forecast_commerce_demand(req: DemandForecastRequest) -> DemandForecastResponse:
    """Run leakage check, sufficiency gate, chronological holdout evaluation, and forecast."""
    is_demo_or_synthetic = req.data_origin in ("demo", "synthetic")
    limitations: list[str] = []
    if is_demo_or_synthetic:
        limitations.append("Generated from demo or synthetic data; do not use for live purchasing decisions.")

    # Guard 1: Strict chronological leakage check (no observations after reference_date).
    future_points = [pt for pt in req.history if pt.date > req.reference_date]
    if future_points:
        limitations.append(
            f"Detected {len(future_points)} observation(s) after reference_date {req.reference_date.isoformat()}; refused to train due to data leakage."
        )
        return DemandForecastResponse(
            tenant_id=req.tenant_id,
            product_id=req.product_id,
            dataset_version=req.dataset_version,
            data_origin=req.data_origin,
            is_demo_or_synthetic=is_demo_or_synthetic,
            status="rejected_leakage",
            model_version=None,
            horizon_days=req.horizon_days,
            observed_days=0,
            coverage_ratio=0.0,
            trend=_compute_trend([]),
            evaluation=None,
            forecast=[],
            limitations=limitations,
        )

    dates, values, observed_days = _aggregate_daily_series(req.history)
    span_days = len(dates)
    coverage = round(observed_days / span_days, 4) if span_days > 0 else 0.0

    # Guard 2: Minimum history sufficiency gate.
    if observed_days < req.min_history_days or span_days < req.min_history_days:
        limitations.append(
            f"Insufficient sales history: observed {observed_days} day(s) over {span_days}-day span; minimum required is {req.min_history_days} days."
        )
        return DemandForecastResponse(
            tenant_id=req.tenant_id,
            product_id=req.product_id,
            dataset_version=req.dataset_version,
            data_origin=req.data_origin,
            is_demo_or_synthetic=is_demo_or_synthetic,
            status="insufficient_data",
            model_version=None,
            horizon_days=req.horizon_days,
            observed_days=observed_days,
            coverage_ratio=coverage,
            trend=_compute_trend(values),
            evaluation=None,
            forecast=[],
            limitations=limitations,
        )

    # Chronological holdout split (never random shuffle).
    holdout_days = min(7, max(3, span_days // 4))
    train_dates = dates[:-holdout_days]
    train_values = values[:-holdout_days]
    val_dates = dates[-holdout_days:]
    val_values = values[-holdout_days:]

    baseline_val_preds = _predict_seasonal_naive(train_values, holdout_days)
    candidate_val_preds = _predict_ewma_dow(train_dates, train_values, val_dates)

    baseline_metrics = _compute_metrics(BASELINE_MODEL_VERSION, val_values, baseline_val_preds)
    candidate_metrics = _compute_metrics(CANDIDATE_MODEL_VERSION, val_values, candidate_val_preds)

    if candidate_metrics.mae < baseline_metrics.mae:
        selected_model = CANDIDATE_MODEL_VERSION
        selected_val_preds = candidate_val_preds
        selection_reason = (
            f"Candidate {CANDIDATE_MODEL_VERSION} beat baseline {BASELINE_MODEL_VERSION} "
            f"on chronological {holdout_days}-day holdout MAE ({candidate_metrics.mae} < {baseline_metrics.mae})."
        )
    else:
        selected_model = BASELINE_MODEL_VERSION
        selected_val_preds = baseline_val_preds
        selection_reason = (
            f"Retained baseline {BASELINE_MODEL_VERSION} because candidate MAE ({candidate_metrics.mae}) "
            f"did not improve on baseline MAE ({baseline_metrics.mae})."
        )

    # Empirical residual spread from holdout predictions for uncertainty bounds (~80% band).
    residuals = [a - p for a, p in zip(val_values, selected_val_preds, strict=True)]
    sigma = math.sqrt(sum(r * r for r in residuals) / len(residuals)) if residuals else 0.0
    half_band = 1.28 * sigma

    forecast_dates = [req.reference_date + timedelta(days=i) for i in range(1, req.horizon_days + 1)]
    if selected_model == CANDIDATE_MODEL_VERSION:
        raw_forecast = _predict_ewma_dow(dates, values, forecast_dates)
    else:
        raw_forecast = _predict_seasonal_naive(values, req.horizon_days)

    forecast_points = [
        ForecastPoint(
            date=fdate,
            predicted_quantity=round(pred, 4),
            lower_bound=round(max(0.0, pred - half_band), 4),
            upper_bound=round(pred + half_band, 4),
        )
        for fdate, pred in zip(forecast_dates, raw_forecast, strict=True)
    ]

    if coverage < 0.8:
        limitations.append(
            f"Sparse calendar coverage ({coverage:.0%}); zero-filled missing dates may bias demand downward."
        )

    return DemandForecastResponse(
        tenant_id=req.tenant_id,
        product_id=req.product_id,
        dataset_version=req.dataset_version,
        data_origin=req.data_origin,
        is_demo_or_synthetic=is_demo_or_synthetic,
        status="ok",
        model_version=selected_model,
        horizon_days=req.horizon_days,
        observed_days=observed_days,
        coverage_ratio=coverage,
        trend=_compute_trend(values),
        evaluation=EvaluationContext(
            split_strategy="chronological_holdout",
            train_days=len(train_values),
            holdout_days=holdout_days,
            baseline=baseline_metrics,
            candidate=candidate_metrics,
            selected_model=selected_model,
            selection_reason=selection_reason,
        ),
        forecast=forecast_points,
        limitations=limitations,
    )


def evaluate_stockout_risk(req: StockoutRiskRequest) -> StockoutRiskResponse:
    """Capability-gated stockout risk & advisory reorder recommendation (FR-031, FR-033)."""
    is_demo_or_synthetic = req.data_origin in ("demo", "synthetic")
    assumptions = [
        f"Lead time assumed constant at {req.lead_time_days} day(s).",
        f"Safety stock buffer set to {req.safety_buffer_days} day(s) of forecasted demand.",
        "Advisory only: purchasing or stock transfers require explicit human approval.",
    ]

    if not req.inventory_capability_enabled:
        return StockoutRiskResponse(
            tenant_id=req.tenant_id,
            product_id=req.product_id,
            data_origin=req.data_origin,
            is_demo_or_synthetic=is_demo_or_synthetic,
            status="capability_disabled",
            risk_level="unknown",
            model_version=None,
            on_hand_quantity=req.on_hand_quantity,
            projected_lead_time_demand=None,
            days_of_supply=None,
            reorder_point=None,
            suggested_reorder_quantity=None,
            requires_human_approval=True,
            assumptions=assumptions,
            limitations=["Inventory capability is not enabled for this tenant (PRD FR-031)."],
            forecast_summary=None,
        )

    horizon = req.lead_time_days + req.safety_buffer_days
    forecast_res = forecast_commerce_demand(
        DemandForecastRequest(
            tenant_id=req.tenant_id,
            product_id=req.product_id,
            dataset_version=req.dataset_version,
            data_origin=req.data_origin,
            reference_date=req.reference_date,
            horizon_days=horizon,
            min_history_days=req.min_history_days,
            history=req.history,
        )
    )

    if forecast_res.status != "ok":
        return StockoutRiskResponse(
            tenant_id=req.tenant_id,
            product_id=req.product_id,
            data_origin=req.data_origin,
            is_demo_or_synthetic=is_demo_or_synthetic,
            status=forecast_res.status,
            risk_level="unknown",
            model_version=None,
            on_hand_quantity=req.on_hand_quantity,
            projected_lead_time_demand=None,
            days_of_supply=None,
            reorder_point=None,
            suggested_reorder_quantity=None,
            requires_human_approval=True,
            assumptions=assumptions,
            limitations=forecast_res.limitations,
            forecast_summary=forecast_res,
        )

    lead_time_demand = sum(p.predicted_quantity for p in forecast_res.forecast[: req.lead_time_days])
    reorder_point = sum(p.predicted_quantity for p in forecast_res.forecast[:horizon])
    avg_daily_demand = lead_time_demand / req.lead_time_days if req.lead_time_days > 0 else 0.0
    days_of_supply = round(req.on_hand_quantity / avg_daily_demand, 2) if avg_daily_demand > 0 else None

    if req.on_hand_quantity <= lead_time_demand:
        risk_level: RiskLevel = "high"
    elif req.on_hand_quantity <= reorder_point:
        risk_level = "medium"
    else:
        risk_level = "low"

    suggested_reorder = round(max(0.0, reorder_point - req.on_hand_quantity), 4)

    return StockoutRiskResponse(
        tenant_id=req.tenant_id,
        product_id=req.product_id,
        data_origin=req.data_origin,
        is_demo_or_synthetic=is_demo_or_synthetic,
        status="ok",
        risk_level=risk_level,
        model_version=forecast_res.model_version,
        on_hand_quantity=req.on_hand_quantity,
        projected_lead_time_demand=round(lead_time_demand, 4),
        days_of_supply=days_of_supply,
        reorder_point=round(reorder_point, 4),
        suggested_reorder_quantity=suggested_reorder,
        requires_human_approval=True,
        assumptions=assumptions,
        limitations=forecast_res.limitations,
        forecast_summary=forecast_res,
    )
