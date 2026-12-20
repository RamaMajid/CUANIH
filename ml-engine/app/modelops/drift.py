from __future__ import annotations

import math
from datetime import UTC, datetime
from statistics import mean, pstdev
from typing import Literal

from pydantic import BaseModel, Field

DriftSeverity = Literal["insufficient_data", "none", "warning", "critical"]


class DriftEvaluateRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    model_version_id: str = Field(min_length=1)
    feature_or_target_name: str = Field(min_length=1)
    reference_values: list[float | None] = Field(min_length=1)
    current_values: list[float | None] = Field(min_length=1)
    min_samples: int = Field(default=10, ge=5, le=1000)


class DriftEvaluateResponse(BaseModel):
    tenant_id: str
    model_version_id: str
    feature_or_target_name: str
    severity: DriftSeverity
    psi: float | None = None
    mean_z_shift: float | None = None
    reference_missing_rate: float
    current_missing_rate: float
    missing_rate_delta: float
    reference_valid_count: int
    current_valid_count: int
    auto_promotion_blocked: Literal[True] = True
    recommended_action: str
    evaluated_at_utc: str


def _quantile_edges(sorted_vals: list[float], bins: int) -> list[float]:
    n = len(sorted_vals)
    edges = [sorted_vals[0]]
    for i in range(1, bins):
        idx = min(n - 1, int(round((i / bins) * (n - 1))))
        val = sorted_vals[idx]
        if val > edges[-1]:
            edges.append(val)
    if sorted_vals[-1] > edges[-1]:
        edges.append(sorted_vals[-1])
    return edges


def _bin_proportions(vals: list[float], edges: list[float]) -> list[float]:
    n = len(vals)
    num_bins = max(1, len(edges) - 1)
    counts = [0] * num_bins
    for v in vals:
        placed = False
        for i in range(num_bins):
            low = edges[i]
            high = edges[i + 1]
            if i == num_bins - 1:
                if v <= high or v >= low:
                    counts[i] += 1
                    placed = True
                    break
            elif v <= high:
                counts[i] += 1
                placed = True
                break
        if not placed:
            counts[-1] += 1
    eps = 1e-6
    return [max(c / n, eps) for c in counts]


def evaluate_drift(req: DriftEvaluateRequest) -> DriftEvaluateResponse:
    """Measure feature or prediction drift using PSI, mean z-shift, and missing-rate delta (FR-055)."""
    now_iso = datetime.now(UTC).isoformat()
    ref_valid = [v for v in req.reference_values if v is not None and math.isfinite(v)]
    cur_valid = [v for v in req.current_values if v is not None and math.isfinite(v)]

    ref_missing = 1.0 - (len(ref_valid) / len(req.reference_values))
    cur_missing = 1.0 - (len(cur_valid) / len(req.current_values))
    missing_delta = cur_missing - ref_missing

    if len(ref_valid) < req.min_samples or len(cur_valid) < req.min_samples:
        return DriftEvaluateResponse(
            tenant_id=req.tenant_id,
            model_version_id=req.model_version_id,
            feature_or_target_name=req.feature_or_target_name,
            severity="insufficient_data",
            reference_missing_rate=round(ref_missing, 4),
            current_missing_rate=round(cur_missing, 4),
            missing_rate_delta=round(missing_delta, 4),
            reference_valid_count=len(ref_valid),
            current_valid_count=len(cur_valid),
            recommended_action=(
                f"Collect at least {req.min_samples} valid observations in both reference and current windows before scoring drift."
            ),
            evaluated_at_utc=now_iso,
        )

    ref_mean = mean(ref_valid)
    cur_mean = mean(cur_valid)
    ref_std = pstdev(ref_valid)
    z_shift = abs(cur_mean - ref_mean) / ref_std if ref_std > 1e-9 else (0.0 if abs(cur_mean - ref_mean) <= 1e-9 else 10.0)

    edges = _quantile_edges(sorted(ref_valid), bins=5)
    if len(edges) >= 2:
        ref_props = _bin_proportions(ref_valid, edges)
        cur_props = _bin_proportions(cur_valid, edges)
        psi = sum((c - r) * math.log(c / r) for r, c in zip(ref_props, cur_props, strict=True))
    else:
        psi = 0.0 if z_shift < 1e-6 else 1.0

    if psi >= 0.25 or z_shift >= 2.0 or missing_delta >= 0.10:
        severity: DriftSeverity = "critical"
        action = (
            "Critical drift detected: inspect upstream data quality, run a controlled retraining experiment, "
            "and require promotion-policy & operator approval before replacing production (or roll back to previous version)."
        )
    elif psi >= 0.10 or z_shift >= 1.0 or missing_delta >= 0.05:
        severity = "warning"
        action = "Moderate distribution shift detected: monitor upcoming windows and verify recent imports/schema changes."
    else:
        severity = "none"
        action = "Distribution is stable within monitoring thresholds; continue routine observation."

    return DriftEvaluateResponse(
        tenant_id=req.tenant_id,
        model_version_id=req.model_version_id,
        feature_or_target_name=req.feature_or_target_name,
        severity=severity,
        psi=round(psi, 4),
        mean_z_shift=round(z_shift, 4),
        reference_missing_rate=round(ref_missing, 4),
        current_missing_rate=round(cur_missing, 4),
        missing_rate_delta=round(missing_delta, 4),
        reference_valid_count=len(ref_valid),
        current_valid_count=len(cur_valid),
        recommended_action=action,
        evaluated_at_utc=now_iso,
    )
