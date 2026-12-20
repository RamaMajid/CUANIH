from __future__ import annotations

from datetime import date, datetime, timezone
from typing import Any, Literal

from pydantic import BaseModel, Field

DataOrigin = Literal["production", "imported", "demo", "synthetic"]


class QualityThresholds(BaseModel):
    max_missing_ratio: float = Field(default=0.05, ge=0.0, le=1.0)
    max_duplicate_ratio: float = Field(default=0.02, ge=0.0, le=1.0)
    min_history_days: int = Field(default=14, ge=1)
    max_consecutive_gap_days: int = Field(default=7, ge=0)


class DataQualityRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    dataset_name: str = Field(min_length=1)
    dataset_version: str = Field(min_length=1)
    data_origin: DataOrigin
    required_fields: list[str] = Field(min_length=1)
    timestamp_field: str = Field(default="occurred_at", min_length=1)
    key_fields: list[str] = Field(default_factory=list)
    reference_utc: datetime | None = None
    thresholds: QualityThresholds = Field(default_factory=QualityThresholds)
    records: list[dict[str, Any]] = Field(default_factory=list)


class DataQualityReport(BaseModel):
    tenant_id: str
    dataset_name: str
    dataset_version: str
    data_origin: DataOrigin
    is_demo_or_synthetic: bool
    eligible_for_modeling: bool
    eligible_for_production_model: bool
    total_rows: int
    missing_cell_ratio: float
    duplicate_rows: int
    duplicate_ratio: float
    future_timestamp_rows: int
    observed_days: int
    max_consecutive_gap_days: int
    min_date: str | None
    max_date: str | None
    failed_gates: list[str]


def _parse_iso_datetime(raw: Any) -> datetime | None:
    if not isinstance(raw, str):
        return None
    text = raw.strip()
    if not text:
        return None
    normalized = text[:-1] + "+00:00" if text.endswith("Z") else text
    try:
        dt = datetime.fromisoformat(normalized)
    except ValueError:
        return None
    if dt.tzinfo is None:
        return dt.replace(tzinfo=timezone.utc)
    return dt.astimezone(timezone.utc)


def _is_missing(value: Any) -> bool:
    if value is None:
        return True
    if isinstance(value, str) and value.strip() == "":
        return True
    return False


def evaluate_data_quality(req: DataQualityRequest) -> DataQualityReport:
    """Evaluate completeness, continuity, duplicates, leakage, and origin labeling."""
    total_rows = len(req.records)
    reference = (req.reference_utc or datetime.now(timezone.utc)).astimezone(timezone.utc)
    is_demo_or_synthetic = req.data_origin in ("demo", "synthetic")
    failed_gates: list[str] = []

    if total_rows == 0:
        failed_gates.append("empty_dataset")
        return DataQualityReport(
            tenant_id=req.tenant_id,
            dataset_name=req.dataset_name,
            dataset_version=req.dataset_version,
            data_origin=req.data_origin,
            is_demo_or_synthetic=is_demo_or_synthetic,
            eligible_for_modeling=False,
            eligible_for_production_model=False,
            total_rows=0,
            missing_cell_ratio=1.0,
            duplicate_rows=0,
            duplicate_ratio=0.0,
            future_timestamp_rows=0,
            observed_days=0,
            max_consecutive_gap_days=0,
            min_date=None,
            max_date=None,
            failed_gates=failed_gates,
        )

    total_cells = total_rows * len(req.required_fields)
    missing_cells = 0
    duplicate_rows = 0
    future_rows = 0
    seen_keys: set[tuple[Any, ...]] = set()
    observed_dates: set[date] = set()

    key_cols = req.key_fields if req.key_fields else req.required_fields

    for row in req.records:
        for field in req.required_fields:
            if _is_missing(row.get(field)):
                missing_cells += 1

        row_key = tuple(str(row.get(k, "")).strip() for k in key_cols)
        if row_key in seen_keys:
            duplicate_rows += 1
        else:
            seen_keys.add(row_key)

        ts = _parse_iso_datetime(row.get(req.timestamp_field))
        if ts is not None:
            if ts > reference:
                future_rows += 1
            observed_dates.add(ts.date())

    missing_ratio = round(missing_cells / total_cells, 6) if total_cells > 0 else 0.0
    duplicate_ratio = round(duplicate_rows / total_rows, 6)
    sorted_dates = sorted(observed_dates)
    observed_days = len(sorted_dates)

    max_gap = 0
    for idx in range(1, len(sorted_dates)):
        gap = (sorted_dates[idx] - sorted_dates[idx - 1]).days - 1
        if gap > max_gap:
            max_gap = gap

    if missing_ratio > req.thresholds.max_missing_ratio:
        failed_gates.append("completeness_below_threshold")
    if duplicate_ratio > req.thresholds.max_duplicate_ratio:
        failed_gates.append("duplicate_ratio_exceeded")
    if future_rows > 0:
        failed_gates.append("future_timestamp_leakage_detected")
    if observed_days < req.thresholds.min_history_days:
        failed_gates.append("insufficient_history_days")
    if max_gap > req.thresholds.max_consecutive_gap_days:
        failed_gates.append("date_gap_exceeds_threshold")

    eligible = len(failed_gates) == 0
    return DataQualityReport(
        tenant_id=req.tenant_id,
        dataset_name=req.dataset_name,
        dataset_version=req.dataset_version,
        data_origin=req.data_origin,
        is_demo_or_synthetic=is_demo_or_synthetic,
        eligible_for_modeling=eligible,
        eligible_for_production_model=eligible and not is_demo_or_synthetic,
        total_rows=total_rows,
        missing_cell_ratio=missing_ratio,
        duplicate_rows=duplicate_rows,
        duplicate_ratio=duplicate_ratio,
        future_timestamp_rows=future_rows,
        observed_days=observed_days,
        max_consecutive_gap_days=max_gap,
        min_date=sorted_dates[0].isoformat() if sorted_dates else None,
        max_date=sorted_dates[-1].isoformat() if sorted_dates else None,
        failed_gates=failed_gates,
    )
