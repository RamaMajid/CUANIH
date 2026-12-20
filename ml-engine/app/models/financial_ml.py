from __future__ import annotations

import math
from datetime import UTC, date, datetime, timedelta
from statistics import median
from typing import Literal

from pydantic import BaseModel, Field

DataOrigin = Literal["production", "imported", "demo", "synthetic"]
FinancialMLStatus = Literal["ok", "insufficient_data", "rejected_leakage"]
Direction = Literal["income", "expense"]

CASHFLOW_BASELINE_VERSION = "cashflow-seasonal-naive-7d-v1"
CASHFLOW_CANDIDATE_VERSION = "cashflow-ewma-dow-v1"
ANOMALY_MODEL_VERSION = "robust-mad-anomaly-v1"
ANOMALY_REVIEW_DISCLAIMER = (
    "Statistical anomaly candidate for human review only; "
    "not a definitive fraud or accounting error determination."
)


class DailyCashFlowPoint(BaseModel):
    date: date
    income: float = Field(ge=0.0)
    expense: float = Field(ge=0.0)


class CashFlowForecastRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    currency_code: str = Field(default="IDR", min_length=3, max_length=3)
    dataset_version: str = Field(default="ad-hoc", min_length=1)
    input_reference: str = Field(default="finance_ledger", min_length=1)
    data_origin: DataOrigin = "production"
    reference_date: date
    opening_balance: float | None = None
    horizon_days: int = Field(default=14, ge=1, le=90)
    min_history_days: int = Field(default=21, ge=14, le=365)
    history: list[DailyCashFlowPoint] = Field(default_factory=list)


class CashFlowModelMetrics(BaseModel):
    model_version: str
    holdout_days: int
    net_mae: float
    net_rmse: float


class CashFlowEvaluationContext(BaseModel):
    split_strategy: str
    train_days: int
    holdout_days: int
    baseline: CashFlowModelMetrics
    candidate: CashFlowModelMetrics
    selected_model: str
    selection_reason: str


class CashFlowForecastPoint(BaseModel):
    date: date
    predicted_income: float
    predicted_expense: float
    predicted_net: float
    net_lower_bound: float
    net_upper_bound: float
    projected_balance: float | None = None
    projected_balance_lower: float | None = None
    projected_balance_upper: float | None = None


class CashFlowForecastResponse(BaseModel):
    tenant_id: str
    currency_code: str
    dataset_version: str
    input_reference: str
    data_origin: DataOrigin
    is_demo_or_synthetic: bool
    status: FinancialMLStatus
    model_version: str | None
    horizon_days: int
    observed_days: int
    coverage_ratio: float
    generated_at_utc: str
    projected_negative_balance_days: int | None
    evaluation: CashFlowEvaluationContext | None
    forecast: list[CashFlowForecastPoint]
    limitations: list[str]


class TransactionObservation(BaseModel):
    transaction_id: str = Field(min_length=1)
    occurred_date: date
    account_id: str = Field(min_length=1)
    category_name: str = Field(min_length=1)
    direction: Direction
    amount: float = Field(gt=0.0)


class AnomalyDetectionRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    currency_code: str = Field(default="IDR", min_length=3, max_length=3)
    dataset_version: str = Field(default="ad-hoc", min_length=1)
    input_reference: str = Field(default="finance_transactions", min_length=1)
    data_origin: DataOrigin = "production"
    reference_date: date
    min_history_transactions: int = Field(default=10, ge=5, le=1000)
    z_score_threshold: float = Field(default=3.5, ge=2.0, le=10.0)
    transactions: list[TransactionObservation] = Field(default_factory=list)


class AnomalyCandidate(BaseModel):
    transaction_id: str
    occurred_date: date
    account_id: str
    category_name: str
    direction: Direction
    amount: float
    reason_code: Literal["statistical_amount_outlier", "potential_duplicate_entry"]
    peer_group: str
    peer_median: float
    robust_z_score: float | None
    review_status: Literal["pending_human_review"] = "pending_human_review"
    is_definitive_fraud_claim: Literal[False] = False
    explanation: str


class AnomalyDetectionResponse(BaseModel):
    tenant_id: str
    currency_code: str
    dataset_version: str
    input_reference: str
    data_origin: DataOrigin
    is_demo_or_synthetic: bool
    status: FinancialMLStatus
    model_version: str | None
    evaluated_transactions: int
    candidate_count: int
    disclaimer: str
    generated_at_utc: str
    candidates: list[AnomalyCandidate]
    limitations: list[str]


def _aggregate_daily_cashflow(
    history: list[DailyCashFlowPoint],
) -> tuple[list[date], list[float], list[float], int]:
    by_day: dict[date, tuple[float, float]] = {}
    for pt in history:
        prev_inc, prev_exp = by_day.get(pt.date, (0.0, 0.0))
        by_day[pt.date] = (prev_inc + float(pt.income), prev_exp + float(pt.expense))

    sorted_days = sorted(by_day.keys())
    if not sorted_days:
        return [], [], [], 0

    start_day = sorted_days[0]
    end_day = sorted_days[-1]
    span_days = (end_day - start_day).days + 1
    dates: list[date] = []
    incomes: list[float] = []
    expenses: list[float] = []
    for offset in range(span_days):
        d = start_day + timedelta(days=offset)
        inc, exp = by_day.get(d, (0.0, 0.0))
        dates.append(d)
        incomes.append(inc)
        expenses.append(exp)
    return dates, incomes, expenses, len(by_day)


def _seasonal_naive(series: list[float], steps: int, season: int = 7) -> list[float]:
    if not series:
        return [0.0] * steps
    n = len(series)
    return [
        max(0.0, series[n - season + (s % season)] if n >= season else series[-1])
        for s in range(steps)
    ]


def _ewma_dow(
    train_dates: list[date],
    train_values: list[float],
    target_dates: list[date],
    alpha: float = 0.30,
) -> list[float]:
    if not train_values:
        return [0.0] * len(target_dates)

    level = train_values[0]
    for v in train_values[1:]:
        level = alpha * v + (1.0 - alpha) * level

    mean_val = sum(train_values) / len(train_values)
    buckets: dict[int, list[float]] = {wd: [] for wd in range(7)}
    for d, v in zip(train_dates, train_values, strict=True):
        buckets[d.weekday()].append(v)

    factors: dict[int, float] = {}
    for wd, vals in buckets.items():
        if vals and mean_val > 0:
            factors[wd] = min(max((sum(vals) / len(vals)) / mean_val, 0.5), 1.8)
        else:
            factors[wd] = 1.0

    return [max(0.0, level * factors[d.weekday()]) for d in target_dates]


def _net_metrics(model_version: str, actual_net: list[float], pred_net: list[float]) -> CashFlowModelMetrics:
    n = len(actual_net)
    abs_errs = [abs(a - p) for a, p in zip(actual_net, pred_net, strict=True)]
    sq_errs = [(a - p) ** 2 for a, p in zip(actual_net, pred_net, strict=True)]
    return CashFlowModelMetrics(
        model_version=model_version,
        holdout_days=n,
        net_mae=round(sum(abs_errs) / n, 4) if n > 0 else 0.0,
        net_rmse=round(math.sqrt(sum(sq_errs) / n), 4) if n > 0 else 0.0,
    )


def forecast_cashflow(req: CashFlowForecastRequest) -> CashFlowForecastResponse:
    """Run leakage check, sufficiency gate, chronological holdout evaluation, and cash-flow forecast."""
    now_iso = datetime.now(UTC).isoformat()
    currency = req.currency_code.upper()
    is_demo = req.data_origin in ("demo", "synthetic")
    limitations: list[str] = []
    if is_demo:
        limitations.append("Generated from demo or synthetic financial data; not based on live ledger actuals.")

    future_pts = [pt for pt in req.history if pt.date > req.reference_date]
    if future_pts:
        limitations.append(
            f"Detected {len(future_pts)} observation(s) after reference_date {req.reference_date.isoformat()}; refused to train due to data leakage."
        )
        return CashFlowForecastResponse(
            tenant_id=req.tenant_id,
            currency_code=currency,
            dataset_version=req.dataset_version,
            input_reference=req.input_reference,
            data_origin=req.data_origin,
            is_demo_or_synthetic=is_demo,
            status="rejected_leakage",
            model_version=None,
            horizon_days=req.horizon_days,
            observed_days=0,
            coverage_ratio=0.0,
            generated_at_utc=now_iso,
            projected_negative_balance_days=None,
            evaluation=None,
            forecast=[],
            limitations=limitations,
        )

    dates, incomes, expenses, observed_days = _aggregate_daily_cashflow(req.history)
    span_days = len(dates)
    coverage = round(observed_days / span_days, 4) if span_days > 0 else 0.0

    if observed_days < req.min_history_days or span_days < req.min_history_days:
        limitations.append(
            f"Insufficient cash-flow history: observed {observed_days} day(s) over {span_days}-day span; minimum required is {req.min_history_days} days."
        )
        return CashFlowForecastResponse(
            tenant_id=req.tenant_id,
            currency_code=currency,
            dataset_version=req.dataset_version,
            input_reference=req.input_reference,
            data_origin=req.data_origin,
            is_demo_or_synthetic=is_demo,
            status="insufficient_data",
            model_version=None,
            horizon_days=req.horizon_days,
            observed_days=observed_days,
            coverage_ratio=coverage,
            generated_at_utc=now_iso,
            projected_negative_balance_days=None,
            evaluation=None,
            forecast=[],
            limitations=limitations,
        )

    holdout_days = min(7, max(5, span_days // 4))
    train_dates = dates[:-holdout_days]
    train_inc = incomes[:-holdout_days]
    train_exp = expenses[:-holdout_days]
    val_dates = dates[-holdout_days:]
    val_net = [i - e for i, e in zip(incomes[-holdout_days:], expenses[-holdout_days:], strict=True)]

    base_val_inc = _seasonal_naive(train_inc, holdout_days)
    base_val_exp = _seasonal_naive(train_exp, holdout_days)
    base_val_net = [i - e for i, e in zip(base_val_inc, base_val_exp, strict=True)]

    cand_val_inc = _ewma_dow(train_dates, train_inc, val_dates)
    cand_val_exp = _ewma_dow(train_dates, train_exp, val_dates)
    cand_val_net = [i - e for i, e in zip(cand_val_inc, cand_val_exp, strict=True)]

    base_metrics = _net_metrics(CASHFLOW_BASELINE_VERSION, val_net, base_val_net)
    cand_metrics = _net_metrics(CASHFLOW_CANDIDATE_VERSION, val_net, cand_val_net)

    if cand_metrics.net_mae < base_metrics.net_mae:
        selected_model = CASHFLOW_CANDIDATE_VERSION
        selected_val_net = cand_val_net
        selection_reason = (
            f"Candidate {CASHFLOW_CANDIDATE_VERSION} improved chronological {holdout_days}-day holdout net MAE "
            f"({cand_metrics.net_mae} < {base_metrics.net_mae})."
        )
    else:
        selected_model = CASHFLOW_BASELINE_VERSION
        selected_val_net = base_val_net
        selection_reason = (
            f"Retained baseline {CASHFLOW_BASELINE_VERSION} because candidate net MAE ({cand_metrics.net_mae}) "
            f"did not beat baseline ({base_metrics.net_mae})."
        )

    residuals = [a - p for a, p in zip(val_net, selected_val_net, strict=True)]
    sigma = math.sqrt(sum(r * r for r in residuals) / len(residuals)) if residuals else 0.0
    half_band = 1.28 * sigma

    forecast_dates = [req.reference_date + timedelta(days=i) for i in range(1, req.horizon_days + 1)]
    if selected_model == CASHFLOW_CANDIDATE_VERSION:
        fut_inc = _ewma_dow(dates, incomes, forecast_dates)
        fut_exp = _ewma_dow(dates, expenses, forecast_dates)
    else:
        fut_inc = _seasonal_naive(incomes, req.horizon_days)
        fut_exp = _seasonal_naive(expenses, req.horizon_days)

    running_balance = req.opening_balance
    running_low = req.opening_balance
    running_high = req.opening_balance
    negative_days = 0 if req.opening_balance is not None else None
    points: list[CashFlowForecastPoint] = []

    for fdate, inc, exp in zip(forecast_dates, fut_inc, fut_exp, strict=True):
        net = inc - exp
        net_low = net - half_band
        net_high = net + half_band
        proj_bal: float | None = None
        proj_low: float | None = None
        proj_high: float | None = None
        if running_balance is not None and running_low is not None and running_high is not None:
            running_balance += net
            running_low += net_low
            running_high += net_high
            proj_bal = round(running_balance, 4)
            proj_low = round(running_low, 4)
            proj_high = round(running_high, 4)
            if negative_days is not None and running_balance < 0:
                negative_days += 1

        points.append(
            CashFlowForecastPoint(
                date=fdate,
                predicted_income=round(inc, 4),
                predicted_expense=round(exp, 4),
                predicted_net=round(net, 4),
                net_lower_bound=round(net_low, 4),
                net_upper_bound=round(net_high, 4),
                projected_balance=proj_bal,
                projected_balance_lower=proj_low,
                projected_balance_upper=proj_high,
            )
        )

    if coverage < 0.8:
        limitations.append(
            f"Calendar coverage is {coverage:.0%}; zero-filled days with no recorded ledger activity may widen forecast uncertainty."
        )
    limitations.append("Forecast assumes cash-basis historical patterns continue without unrecorded lump-sum obligations.")

    return CashFlowForecastResponse(
        tenant_id=req.tenant_id,
        currency_code=currency,
        dataset_version=req.dataset_version,
        input_reference=req.input_reference,
        data_origin=req.data_origin,
        is_demo_or_synthetic=is_demo,
        status="ok",
        model_version=selected_model,
        horizon_days=req.horizon_days,
        observed_days=observed_days,
        coverage_ratio=coverage,
        generated_at_utc=now_iso,
        projected_negative_balance_days=negative_days,
        evaluation=CashFlowEvaluationContext(
            split_strategy="chronological_holdout",
            train_days=len(train_inc),
            holdout_days=holdout_days,
            baseline=base_metrics,
            candidate=cand_metrics,
            selected_model=selected_model,
            selection_reason=selection_reason,
        ),
        forecast=points,
        limitations=limitations,
    )


def detect_anomaly_candidates(req: AnomalyDetectionRequest) -> AnomalyDetectionResponse:
    """Flag explainable statistical outliers and potential duplicate entries strictly for human review (FR-036)."""
    now_iso = datetime.now(UTC).isoformat()
    currency = req.currency_code.upper()
    is_demo = req.data_origin in ("demo", "synthetic")
    limitations: list[str] = []
    if is_demo:
        limitations.append("Evaluated on demo or synthetic transactions; not live accounting records.")

    future_txs = [tx for tx in req.transactions if tx.occurred_date > req.reference_date]
    if future_txs:
        limitations.append(
            f"Detected {len(future_txs)} transaction(s) after reference_date {req.reference_date.isoformat()}; refused due to future timestamp leakage."
        )
        return AnomalyDetectionResponse(
            tenant_id=req.tenant_id,
            currency_code=currency,
            dataset_version=req.dataset_version,
            input_reference=req.input_reference,
            data_origin=req.data_origin,
            is_demo_or_synthetic=is_demo,
            status="rejected_leakage",
            model_version=None,
            evaluated_transactions=0,
            candidate_count=0,
            disclaimer=ANOMALY_REVIEW_DISCLAIMER,
            generated_at_utc=now_iso,
            candidates=[],
            limitations=limitations,
        )

    total = len(req.transactions)
    if total < req.min_history_transactions:
        limitations.append(
            f"Insufficient transaction history ({total} < {req.min_history_transactions}) to establish a reliable statistical peer baseline."
        )
        return AnomalyDetectionResponse(
            tenant_id=req.tenant_id,
            currency_code=currency,
            dataset_version=req.dataset_version,
            input_reference=req.input_reference,
            data_origin=req.data_origin,
            is_demo_or_synthetic=is_demo,
            status="insufficient_data",
            model_version=None,
            evaluated_transactions=total,
            candidate_count=0,
            disclaimer=ANOMALY_REVIEW_DISCLAIMER,
            generated_at_utc=now_iso,
            candidates=[],
            limitations=limitations,
        )

    by_cat: dict[tuple[str, str], list[float]] = {}
    by_dir: dict[str, list[float]] = {}
    for tx in req.transactions:
        by_cat.setdefault((tx.direction, tx.category_name.lower()), []).append(tx.amount)
        by_dir.setdefault(tx.direction, []).append(tx.amount)

    candidates: list[AnomalyCandidate] = []
    seen_fingerprints: dict[tuple[str, str, str, str, float], str] = {}

    for tx in req.transactions:
        # Check 1: Potential same-day duplicate entry (same account, category, direction, amount).
        fp = (
            tx.occurred_date.isoformat(),
            tx.account_id,
            tx.category_name.lower(),
            tx.direction,
            round(tx.amount, 4),
        )
        if fp in seen_fingerprints:
            peer_vals = by_cat[(tx.direction, tx.category_name.lower())]
            candidates.append(
                AnomalyCandidate(
                    transaction_id=tx.transaction_id,
                    occurred_date=tx.occurred_date,
                    account_id=tx.account_id,
                    category_name=tx.category_name,
                    direction=tx.direction,
                    amount=round(tx.amount, 4),
                    reason_code="potential_duplicate_entry",
                    peer_group=f"{tx.direction}:{tx.category_name}",
                    peer_median=round(float(median(peer_vals)), 4),
                    robust_z_score=None,
                    explanation=(
                        f"Matches transaction {seen_fingerprints[fp]} on same date, account, category, and amount "
                        f"({tx.amount:,.2f} {currency}); please confirm whether both entries are intentional."
                    ),
                )
            )
        else:
            seen_fingerprints[fp] = tx.transaction_id

        # Check 2: Robust Median/MAD outlier detection within category peer group (fallback to direction).
        cat_vals = by_cat[(tx.direction, tx.category_name.lower())]
        if len(cat_vals) >= 5:
            peer_vals = cat_vals
            peer_label = f"{tx.direction}:{tx.category_name}"
        else:
            peer_vals = by_dir[tx.direction]
            peer_label = f"{tx.direction}:all_categories"

        if len(peer_vals) < 5:
            continue

        med = float(median(peer_vals))
        mad = float(median([abs(v - med) for v in peer_vals]))

        if mad > 0:
            robust_z = 0.6745 * abs(tx.amount - med) / mad
            if robust_z >= req.z_score_threshold:
                candidates.append(
                    AnomalyCandidate(
                        transaction_id=tx.transaction_id,
                        occurred_date=tx.occurred_date,
                        account_id=tx.account_id,
                        category_name=tx.category_name,
                        direction=tx.direction,
                        amount=round(tx.amount, 4),
                        reason_code="statistical_amount_outlier",
                        peer_group=peer_label,
                        peer_median=round(med, 4),
                        robust_z_score=round(robust_z, 2),
                        explanation=(
                            f"Amount {tx.amount:,.2f} {currency} deviates strongly from peer median "
                            f"{med:,.2f} {currency} in {peer_label} (robust z-score {robust_z:.2f} >= {req.z_score_threshold})."
                        ),
                    )
                )
        elif med > 0 and tx.amount >= med * 2.5:
            candidates.append(
                AnomalyCandidate(
                    transaction_id=tx.transaction_id,
                    occurred_date=tx.occurred_date,
                    account_id=tx.account_id,
                    category_name=tx.category_name,
                    direction=tx.direction,
                    amount=round(tx.amount, 4),
                    reason_code="statistical_amount_outlier",
                    peer_group=peer_label,
                    peer_median=round(med, 4),
                    robust_z_score=None,
                    explanation=(
                        f"Amount {tx.amount:,.2f} {currency} is {tx.amount / med:.1f}x the constant peer median "
                        f"{med:,.2f} {currency} in {peer_label}; flagged for manual review."
                    ),
                )
            )

    limitations.append(
        "Unusual seasonal events, bulk supplier restocks, or annual renewals can trigger statistical flags without indicating error."
    )

    return AnomalyDetectionResponse(
        tenant_id=req.tenant_id,
        currency_code=currency,
        dataset_version=req.dataset_version,
        input_reference=req.input_reference,
        data_origin=req.data_origin,
        is_demo_or_synthetic=is_demo,
        status="ok",
        model_version=ANOMALY_MODEL_VERSION,
        evaluated_transactions=total,
        candidate_count=len(candidates),
        disclaimer=ANOMALY_REVIEW_DISCLAIMER,
        generated_at_utc=now_iso,
        candidates=candidates,
        limitations=limitations,
    )
