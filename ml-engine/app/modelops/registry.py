from __future__ import annotations

from datetime import UTC, datetime
from threading import RLock
from typing import Any, Literal
from uuid import uuid4

from pydantic import BaseModel, Field

UseCase = Literal["demand_forecast", "cashflow_forecast", "anomaly_detection", "segmentation", "other"]
LifecycleStatus = Literal["candidate", "staged", "production", "archived", "rolled_back"]


class ExperimentCreateRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    name: str = Field(min_length=1, max_length=120)
    use_case: UseCase
    dataset_ref: str = Field(min_length=1)
    feature_schema: list[str] = Field(min_length=1)
    hyperparameters: dict[str, Any] = Field(default_factory=dict)
    baseline_mae: float = Field(ge=0.0)
    candidate_mae: float = Field(ge=0.0)
    evaluation_sample_size: int = Field(ge=0)
    data_quality_passed: bool
    leakage_checked: bool
    created_by: str = Field(min_length=1)


class ExperimentRecord(BaseModel):
    id: str
    tenant_id: str
    name: str
    use_case: UseCase
    dataset_ref: str
    feature_schema: list[str]
    hyperparameters: dict[str, Any]
    baseline_mae: float
    candidate_mae: float
    evaluation_sample_size: int
    data_quality_passed: bool
    leakage_checked: bool
    created_by: str
    created_at_utc: str


class ModelCreateRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    name: str = Field(min_length=1, max_length=120)
    use_case: UseCase
    description: str = ""
    created_by: str = Field(min_length=1)


class ModelRecord(BaseModel):
    id: str
    tenant_id: str
    name: str
    use_case: UseCase
    description: str
    created_by: str
    created_at_utc: str


class ModelVersionCreateRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    model_id: str = Field(min_length=1)
    experiment_id: str = Field(min_length=1)
    version: str = Field(min_length=1, max_length=64)


class ModelVersionRecord(BaseModel):
    id: str
    tenant_id: str
    model_id: str
    experiment_id: str
    version: str
    lifecycle_status: LifecycleStatus
    dataset_ref: str
    evaluation_summary: dict[str, Any]
    promotion_policy_passed: bool
    promoted_by: str | None = None
    promoted_at_utc: str | None = None
    rollback_target_version_id: str | None = None
    created_at_utc: str


class PromoteVersionRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    target_status: Literal["staged", "production"] = "production"
    approved_by: str = ""
    min_eval_samples: int = Field(default=7, ge=1)


class PromotionGateResponse(BaseModel):
    allowed: bool
    version: ModelVersionRecord
    failed_gates: list[str]
    archived_previous_production_id: str | None = None


class RollbackVersionRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    operator_id: str = Field(min_length=1)
    target_version_id: str | None = None
    reason: str = Field(min_length=1, max_length=500)


class RollbackResponse(BaseModel):
    rolled_back_version: ModelVersionRecord
    restored_production_version: ModelVersionRecord
    operator_id: str
    reason: str
    executed_at_utc: str


class PredictionLogRequest(BaseModel):
    tenant_id: str = Field(min_length=1)
    model_version_id: str = Field(min_length=1)
    entity_ref: str = Field(min_length=1)
    input_ref: str = Field(min_length=1)
    prediction_payload: dict[str, Any] = Field(default_factory=dict)
    confidence_summary: dict[str, Any] = Field(default_factory=dict)


class PredictionRecord(BaseModel):
    id: str
    tenant_id: str
    model_version_id: str
    entity_ref: str
    input_ref: str
    prediction_payload: dict[str, Any]
    confidence_summary: dict[str, Any]
    predicted_at_utc: str


class PredictionLineageResponse(BaseModel):
    prediction: PredictionRecord
    model_version: ModelVersionRecord
    model: ModelRecord
    experiment: ExperimentRecord


class ModelOpsError(ValueError):
    """Domain error with explicit HTTP status hint."""

    def __init__(self, message: str, status_code: int = 400) -> None:
        super().__init__(message)
        self.status_code = status_code


class ModelOpsRegistry:
    """Tenant-scoped in-memory ModelOps registry implementing FR-052 to FR-056 governance rules."""

    def __init__(self) -> None:
        self._lock = RLock()
        self._experiments: dict[str, ExperimentRecord] = {}
        self._models: dict[str, ModelRecord] = {}
        self._versions: dict[str, ModelVersionRecord] = {}
        self._predictions: dict[str, PredictionRecord] = {}

    def clear(self) -> None:
        with self._lock:
            self._experiments.clear()
            self._models.clear()
            self._versions.clear()
            self._predictions.clear()

    def register_experiment(self, req: ExperimentCreateRequest) -> ExperimentRecord:
        rec = ExperimentRecord(
            id=str(uuid4()),
            tenant_id=req.tenant_id,
            name=req.name,
            use_case=req.use_case,
            dataset_ref=req.dataset_ref,
            feature_schema=req.feature_schema,
            hyperparameters=req.hyperparameters,
            baseline_mae=req.baseline_mae,
            candidate_mae=req.candidate_mae,
            evaluation_sample_size=req.evaluation_sample_size,
            data_quality_passed=req.data_quality_passed,
            leakage_checked=req.leakage_checked,
            created_by=req.created_by,
            created_at_utc=datetime.now(UTC).isoformat(),
        )
        with self._lock:
            self._experiments[rec.id] = rec
        return rec

    def register_model(self, req: ModelCreateRequest) -> ModelRecord:
        with self._lock:
            for existing in self._models.values():
                if existing.tenant_id == req.tenant_id and existing.name == req.name:
                    raise ModelOpsError(f"Model '{req.name}' already exists for tenant", status_code=409)
            rec = ModelRecord(
                id=str(uuid4()),
                tenant_id=req.tenant_id,
                name=req.name,
                use_case=req.use_case,
                description=req.description,
                created_by=req.created_by,
                created_at_utc=datetime.now(UTC).isoformat(),
            )
            self._models[rec.id] = rec
            return rec

    def register_model_version(self, req: ModelVersionCreateRequest) -> ModelVersionRecord:
        with self._lock:
            model = self._models.get(req.model_id)
            if model is None or model.tenant_id != req.tenant_id:
                raise ModelOpsError("Model not found for tenant", status_code=404)
            exp = self._experiments.get(req.experiment_id)
            if exp is None or exp.tenant_id != req.tenant_id:
                raise ModelOpsError("Experiment not found for tenant", status_code=404)
            for existing in self._versions.values():
                if existing.tenant_id == req.tenant_id and existing.model_id == req.model_id and existing.version == req.version:
                    raise ModelOpsError(f"Version '{req.version}' already exists for model", status_code=409)

            rec = ModelVersionRecord(
                id=str(uuid4()),
                tenant_id=req.tenant_id,
                model_id=req.model_id,
                experiment_id=req.experiment_id,
                version=req.version,
                lifecycle_status="candidate",
                dataset_ref=exp.dataset_ref,
                evaluation_summary={
                    "baseline_mae": exp.baseline_mae,
                    "candidate_mae": exp.candidate_mae,
                    "evaluation_sample_size": exp.evaluation_sample_size,
                    "data_quality_passed": exp.data_quality_passed,
                    "leakage_checked": exp.leakage_checked,
                },
                promotion_policy_passed=False,
                created_at_utc=datetime.now(UTC).isoformat(),
            )
            self._versions[rec.id] = rec
            return rec

    def promote_version(self, version_id: str, req: PromoteVersionRequest) -> PromotionGateResponse:
        """Fail-closed controlled promotion (FR-056): never auto-promotes without policy & operator approval."""
        with self._lock:
            ver = self._versions.get(version_id)
            if ver is None or ver.tenant_id != req.tenant_id:
                raise ModelOpsError("Model version not found for tenant", status_code=404)
            exp = self._experiments.get(ver.experiment_id)
            if exp is None or exp.tenant_id != req.tenant_id:
                raise ModelOpsError("Linked experiment not found for tenant", status_code=404)

            failed_gates: list[str] = []
            if not exp.data_quality_passed:
                failed_gates.append("data_quality_gate_failed")
            if not exp.leakage_checked:
                failed_gates.append("leakage_check_not_verified")
            if exp.evaluation_sample_size < req.min_eval_samples:
                failed_gates.append(
                    f"insufficient_evaluation_samples ({exp.evaluation_sample_size} < {req.min_eval_samples})"
                )
            if exp.candidate_mae > exp.baseline_mae:
                failed_gates.append(
                    f"candidate_worse_than_baseline (candidate_mae={exp.candidate_mae} > baseline_mae={exp.baseline_mae})"
                )
            if req.target_status == "production" and not req.approved_by.strip():
                failed_gates.append("explicit_human_approval_required_for_production")

            if failed_gates:
                return PromotionGateResponse(
                    allowed=False,
                    version=ver,
                    failed_gates=failed_gates,
                )

            previous_prod_id: str | None = None
            if req.target_status == "production":
                for other_id, other in list(self._versions.items()):
                    if (
                        other.tenant_id == req.tenant_id
                        and other.model_id == ver.model_id
                        and other.lifecycle_status == "production"
                        and other_id != ver.id
                    ):
                        previous_prod_id = other_id
                        self._versions[other_id] = other.model_copy(update={"lifecycle_status": "archived"})

            updated = ver.model_copy(
                update={
                    "lifecycle_status": req.target_status,
                    "promotion_policy_passed": True,
                    "promoted_by": req.approved_by.strip() or None,
                    "promoted_at_utc": datetime.now(UTC).isoformat(),
                    "rollback_target_version_id": previous_prod_id or ver.rollback_target_version_id,
                }
            )
            self._versions[ver.id] = updated
            return PromotionGateResponse(
                allowed=True,
                version=updated,
                failed_gates=[],
                archived_previous_production_id=previous_prod_id,
            )

    def rollback_version(self, version_id: str, req: RollbackVersionRequest) -> RollbackResponse:
        """Roll back an active production version to a known-good previous version without retraining."""
        with self._lock:
            current = self._versions.get(version_id)
            if current is None or current.tenant_id != req.tenant_id:
                raise ModelOpsError("Model version not found for tenant", status_code=404)
            if current.lifecycle_status != "production":
                raise ModelOpsError("Only a production model version can be rolled back", status_code=409)

            target_id = req.target_version_id or current.rollback_target_version_id
            if not target_id:
                raise ModelOpsError("No rollback target version available", status_code=400)

            target = self._versions.get(target_id)
            if target is None or target.tenant_id != req.tenant_id or target.model_id != current.model_id:
                raise ModelOpsError("Rollback target version not found for this model and tenant", status_code=404)
            if not target.promotion_policy_passed:
                raise ModelOpsError("Rollback target must have previously passed promotion policy gates", status_code=409)

            now_iso = datetime.now(UTC).isoformat()
            rolled_back = current.model_copy(update={"lifecycle_status": "rolled_back"})
            restored = target.model_copy(
                update={
                    "lifecycle_status": "production",
                    "promoted_by": req.operator_id,
                    "promoted_at_utc": now_iso,
                }
            )
            self._versions[current.id] = rolled_back
            self._versions[target.id] = restored
            return RollbackResponse(
                rolled_back_version=rolled_back,
                restored_production_version=restored,
                operator_id=req.operator_id,
                reason=req.reason,
                executed_at_utc=now_iso,
            )

    def record_prediction(self, req: PredictionLogRequest) -> PredictionRecord:
        with self._lock:
            ver = self._versions.get(req.model_version_id)
            if ver is None or ver.tenant_id != req.tenant_id:
                raise ModelOpsError("Model version not found for tenant", status_code=404)
            rec = PredictionRecord(
                id=str(uuid4()),
                tenant_id=req.tenant_id,
                model_version_id=req.model_version_id,
                entity_ref=req.entity_ref,
                input_ref=req.input_ref,
                prediction_payload=req.prediction_payload,
                confidence_summary=req.confidence_summary,
                predicted_at_utc=datetime.now(UTC).isoformat(),
            )
            self._predictions[rec.id] = rec
            return rec

    def get_prediction_lineage(self, prediction_id: str, tenant_id: str) -> PredictionLineageResponse:
        with self._lock:
            pred = self._predictions.get(prediction_id)
            if pred is None or pred.tenant_id != tenant_id:
                raise ModelOpsError("Prediction not found for tenant", status_code=404)
            ver = self._versions[pred.model_version_id]
            model = self._models[ver.model_id]
            exp = self._experiments[ver.experiment_id]
            return PredictionLineageResponse(
                prediction=pred,
                model_version=ver,
                model=model,
                experiment=exp,
            )


default_registry = ModelOpsRegistry()
