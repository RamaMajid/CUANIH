from __future__ import annotations

import json
import os
from datetime import UTC, datetime
from threading import RLock
from typing import Any, Literal, Protocol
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


class ModelOpsStore(Protocol):
    """Persistence contract for ModelOps entities so both Postgres and in-memory stores share identical semantics."""

    def clear(self) -> None: ...
    def insert_experiment(self, rec: ExperimentRecord) -> ExperimentRecord: ...
    def get_experiment(self, tenant_id: str, experiment_id: str) -> ExperimentRecord | None: ...
    def insert_model(self, rec: ModelRecord) -> ModelRecord: ...
    def get_model(self, tenant_id: str, model_id: str) -> ModelRecord | None: ...
    def insert_version(self, rec: ModelVersionRecord) -> ModelVersionRecord: ...
    def get_version(self, tenant_id: str, version_id: str) -> ModelVersionRecord | None: ...
    def promote_version_tx(
        self,
        tenant_id: str,
        version: ModelVersionRecord,
        target_status: Literal["staged", "production"],
        approved_by: str | None,
        promoted_at_utc: str,
    ) -> tuple[ModelVersionRecord, str | None]: ...
    def rollback_version_tx(
        self,
        tenant_id: str,
        current: ModelVersionRecord,
        target: ModelVersionRecord,
        operator_id: str,
        executed_at_utc: str,
    ) -> tuple[ModelVersionRecord, ModelVersionRecord]: ...
    def insert_prediction(self, rec: PredictionRecord) -> PredictionRecord: ...
    def get_prediction(self, tenant_id: str, prediction_id: str) -> PredictionRecord | None: ...
    def list_versions(self, tenant_id: str) -> list[ModelVersionRecord]: ...


class InMemoryModelOpsStore:
    """Zero-dependency thread-safe store for fast unit tests and offline fallback."""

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

    def insert_experiment(self, rec: ExperimentRecord) -> ExperimentRecord:
        with self._lock:
            self._experiments[rec.id] = rec
            return rec

    def get_experiment(self, tenant_id: str, experiment_id: str) -> ExperimentRecord | None:
        with self._lock:
            rec = self._experiments.get(experiment_id)
            return rec if rec and rec.tenant_id == tenant_id else None

    def insert_model(self, rec: ModelRecord) -> ModelRecord:
        with self._lock:
            for existing in self._models.values():
                if existing.tenant_id == rec.tenant_id and existing.name == rec.name:
                    raise ModelOpsError(f"Model '{rec.name}' already exists for tenant", status_code=409)
            self._models[rec.id] = rec
            return rec

    def get_model(self, tenant_id: str, model_id: str) -> ModelRecord | None:
        with self._lock:
            rec = self._models.get(model_id)
            return rec if rec and rec.tenant_id == tenant_id else None

    def insert_version(self, rec: ModelVersionRecord) -> ModelVersionRecord:
        with self._lock:
            for existing in self._versions.values():
                if existing.tenant_id == rec.tenant_id and existing.model_id == rec.model_id and existing.version == rec.version:
                    raise ModelOpsError(f"Version '{rec.version}' already exists for model", status_code=409)
            self._versions[rec.id] = rec
            return rec

    def get_version(self, tenant_id: str, version_id: str) -> ModelVersionRecord | None:
        with self._lock:
            rec = self._versions.get(version_id)
            return rec if rec and rec.tenant_id == tenant_id else None

    def list_versions(self, tenant_id: str) -> list[ModelVersionRecord]:
        with self._lock:
            return sorted(
                [v for v in self._versions.values() if v.tenant_id == tenant_id],
                key=lambda v: v.created_at_utc,
                reverse=True,
            )

    def promote_version_tx(
        self,
        tenant_id: str,
        version: ModelVersionRecord,
        target_status: Literal["staged", "production"],
        approved_by: str | None,
        promoted_at_utc: str,
    ) -> tuple[ModelVersionRecord, str | None]:
        with self._lock:
            previous_prod_id: str | None = None
            if target_status == "production":
                for other_id, other in list(self._versions.items()):
                    if (
                        other.tenant_id == tenant_id
                        and other.model_id == version.model_id
                        and other.lifecycle_status == "production"
                        and other_id != version.id
                    ):
                        previous_prod_id = other_id
                        self._versions[other_id] = other.model_copy(update={"lifecycle_status": "archived"})

            updated = version.model_copy(
                update={
                    "lifecycle_status": target_status,
                    "promotion_policy_passed": True,
                    "promoted_by": approved_by,
                    "promoted_at_utc": promoted_at_utc,
                    "rollback_target_version_id": previous_prod_id or version.rollback_target_version_id,
                }
            )
            self._versions[version.id] = updated
            return updated, previous_prod_id

    def rollback_version_tx(
        self,
        tenant_id: str,
        current: ModelVersionRecord,
        target: ModelVersionRecord,
        operator_id: str,
        executed_at_utc: str,
    ) -> tuple[ModelVersionRecord, ModelVersionRecord]:
        with self._lock:
            rolled_back = current.model_copy(update={"lifecycle_status": "rolled_back"})
            restored = target.model_copy(
                update={
                    "lifecycle_status": "production",
                    "promoted_by": operator_id,
                    "promoted_at_utc": executed_at_utc,
                }
            )
            self._versions[current.id] = rolled_back
            self._versions[target.id] = restored
            return rolled_back, restored

    def insert_prediction(self, rec: PredictionRecord) -> PredictionRecord:
        with self._lock:
            self._predictions[rec.id] = rec
            return rec

    def get_prediction(self, tenant_id: str, prediction_id: str) -> PredictionRecord | None:
        with self._lock:
            rec = self._predictions.get(prediction_id)
            return rec if rec and rec.tenant_id == tenant_id else None


class PostgresModelOpsStore:
    """PostgreSQL store targeting 000008_phase10_modelops tables with per-transaction RLS tenant scoping."""

    def __init__(self, database_url: str) -> None:
        self._database_url = database_url

    def _connect(self):  # type: ignore[no-untyped-def]
        import psycopg

        return psycopg.connect(self._database_url)

    def clear(self) -> None:
        # Never truncate production Postgres tables from clear(); tests clean up their own tenant rows.
        return None

    def _bind_tenant(self, cur: Any, tenant_id: str) -> None:
        cur.execute("SELECT set_config('app.current_tenant_id', %s, true)", (tenant_id,))

    def insert_experiment(self, rec: ExperimentRecord) -> ExperimentRecord:
        baseline_json = json.dumps({"mae": rec.baseline_mae, "evaluation_sample_size": rec.evaluation_sample_size})
        candidate_json = json.dumps({"mae": rec.candidate_mae, "evaluation_sample_size": rec.evaluation_sample_size})
        with self._connect() as conn, conn.cursor() as cur:
            self._bind_tenant(cur, rec.tenant_id)
            cur.execute(
                """
                INSERT INTO experiments (
                    id, tenant_id, name, use_case, dataset_ref, feature_schema, hyperparameters,
                    baseline_metrics, candidate_metrics, data_quality_ok, leakage_checked, status, created_by
                ) VALUES (%s, %s, %s, %s, %s, %s::jsonb, %s::jsonb, %s::jsonb, %s::jsonb, %s, %s, 'completed', %s)
                RETURNING created_at
                """,
                (
                    rec.id,
                    rec.tenant_id,
                    rec.name,
                    rec.use_case,
                    rec.dataset_ref,
                    json.dumps(rec.feature_schema),
                    json.dumps(rec.hyperparameters),
                    baseline_json,
                    candidate_json,
                    rec.data_quality_passed,
                    rec.leakage_checked,
                    rec.created_by,
                ),
            )
            row = cur.fetchone()
            conn.commit()
            if row and row[0]:
                rec = rec.model_copy(update={"created_at_utc": row[0].astimezone(UTC).isoformat()})
        return rec

    def get_experiment(self, tenant_id: str, experiment_id: str) -> ExperimentRecord | None:
        with self._connect() as conn, conn.cursor() as cur:
            self._bind_tenant(cur, tenant_id)
            cur.execute(
                """
                SELECT id::text, tenant_id::text, name, use_case, dataset_ref, feature_schema, hyperparameters,
                       baseline_metrics, candidate_metrics, data_quality_ok, leakage_checked, created_by, created_at
                FROM experiments
                WHERE tenant_id = %s AND id = %s
                """,
                (tenant_id, experiment_id),
            )
            row = cur.fetchone()
        if row is None:
            return None
        base_m = row[7] if isinstance(row[7], dict) else json.loads(row[7] or "{}")
        cand_m = row[8] if isinstance(row[8], dict) else json.loads(row[8] or "{}")
        return ExperimentRecord(
            id=row[0],
            tenant_id=row[1],
            name=row[2],
            use_case=row[3],
            dataset_ref=row[4],
            feature_schema=list(row[5] or []),
            hyperparameters=dict(row[6] or {}),
            baseline_mae=float(base_m.get("mae", 0.0)),
            candidate_mae=float(cand_m.get("mae", 0.0)),
            evaluation_sample_size=int(cand_m.get("evaluation_sample_size", base_m.get("evaluation_sample_size", 0))),
            data_quality_passed=bool(row[9]),
            leakage_checked=bool(row[10]),
            created_by=row[11],
            created_at_utc=row[12].astimezone(UTC).isoformat(),
        )

    def insert_model(self, rec: ModelRecord) -> ModelRecord:
        import psycopg

        try:
            with self._connect() as conn, conn.cursor() as cur:
                self._bind_tenant(cur, rec.tenant_id)
                cur.execute(
                    """
                    INSERT INTO models (id, tenant_id, name, use_case, description, created_by)
                    VALUES (%s, %s, %s, %s, %s, %s)
                    RETURNING created_at
                    """,
                    (rec.id, rec.tenant_id, rec.name, rec.use_case, rec.description, rec.created_by),
                )
                row = cur.fetchone()
                conn.commit()
                if row and row[0]:
                    rec = rec.model_copy(update={"created_at_utc": row[0].astimezone(UTC).isoformat()})
            return rec
        except psycopg.errors.UniqueViolation as exc:
            raise ModelOpsError(f"Model '{rec.name}' already exists for tenant", status_code=409) from exc

    def get_model(self, tenant_id: str, model_id: str) -> ModelRecord | None:
        with self._connect() as conn, conn.cursor() as cur:
            self._bind_tenant(cur, tenant_id)
            cur.execute(
                """
                SELECT id::text, tenant_id::text, name, use_case, description, created_by, created_at
                FROM models
                WHERE tenant_id = %s AND id = %s
                """,
                (tenant_id, model_id),
            )
            row = cur.fetchone()
        if row is None:
            return None
        return ModelRecord(
            id=row[0],
            tenant_id=row[1],
            name=row[2],
            use_case=row[3],
            description=row[4],
            created_by=row[5],
            created_at_utc=row[6].astimezone(UTC).isoformat(),
        )

    def insert_version(self, rec: ModelVersionRecord) -> ModelVersionRecord:
        import psycopg

        try:
            with self._connect() as conn, conn.cursor() as cur:
                self._bind_tenant(cur, rec.tenant_id)
                cur.execute(
                    """
                    INSERT INTO model_versions (
                        id, tenant_id, model_id, experiment_id, version, lifecycle_status,
                        dataset_ref, evaluation_summary, promotion_policy_passed
                    ) VALUES (%s, %s, %s, %s, %s, %s, %s, %s::jsonb, %s)
                    RETURNING created_at
                    """,
                    (
                        rec.id,
                        rec.tenant_id,
                        rec.model_id,
                        rec.experiment_id,
                        rec.version,
                        rec.lifecycle_status,
                        rec.dataset_ref,
                        json.dumps(rec.evaluation_summary),
                        rec.promotion_policy_passed,
                    ),
                )
                row = cur.fetchone()
                conn.commit()
                if row and row[0]:
                    rec = rec.model_copy(update={"created_at_utc": row[0].astimezone(UTC).isoformat()})
            return rec
        except psycopg.errors.UniqueViolation as exc:
            raise ModelOpsError(f"Version '{rec.version}' already exists for model", status_code=409) from exc

    def get_version(self, tenant_id: str, version_id: str) -> ModelVersionRecord | None:
        with self._connect() as conn, conn.cursor() as cur:
            self._bind_tenant(cur, tenant_id)
            cur.execute(
                """
                SELECT id::text, tenant_id::text, model_id::text, experiment_id::text, version, lifecycle_status,
                       dataset_ref, evaluation_summary, promotion_policy_passed, promoted_by, promoted_at,
                       rollback_target_version_id::text, created_at
                FROM model_versions
                WHERE tenant_id = %s AND id = %s
                """,
                (tenant_id, version_id),
            )
            row = cur.fetchone()
        if row is None:
            return None
        return ModelVersionRecord(
            id=row[0],
            tenant_id=row[1],
            model_id=row[2],
            experiment_id=row[3] or "",
            version=row[4],
            lifecycle_status=row[5],
            dataset_ref=row[6],
            evaluation_summary=dict(row[7] or {}),
            promotion_policy_passed=bool(row[8]),
            promoted_by=row[9],
            promoted_at_utc=row[10].astimezone(UTC).isoformat() if row[10] else None,
            rollback_target_version_id=row[11],
            created_at_utc=row[12].astimezone(UTC).isoformat(),
        )

    def promote_version_tx(
        self,
        tenant_id: str,
        version: ModelVersionRecord,
        target_status: Literal["staged", "production"],
        approved_by: str | None,
        promoted_at_utc: str,
    ) -> tuple[ModelVersionRecord, str | None]:
        previous_prod_id: str | None = None
        with self._connect() as conn, conn.cursor() as cur:
            self._bind_tenant(cur, tenant_id)
            if target_status == "production":
                cur.execute(
                    """
                    UPDATE model_versions
                    SET lifecycle_status = 'archived'
                    WHERE tenant_id = %s AND model_id = %s AND lifecycle_status = 'production' AND id <> %s
                    RETURNING id::text
                    """,
                    (tenant_id, version.model_id, version.id),
                )
                prev_row = cur.fetchone()
                if prev_row:
                    previous_prod_id = prev_row[0]

            rb_target = previous_prod_id or version.rollback_target_version_id
            cur.execute(
                """
                UPDATE model_versions
                SET lifecycle_status = %s,
                    promotion_policy_passed = TRUE,
                    promoted_by = %s,
                    promoted_at = %s::timestamptz,
                    rollback_target_version_id = %s
                WHERE tenant_id = %s AND id = %s
                """,
                (target_status, approved_by, promoted_at_utc, rb_target, tenant_id, version.id),
            )
            conn.commit()
        updated = self.get_version(tenant_id, version.id)
        if updated is None:
            raise ModelOpsError("Model version disappeared during promotion", status_code=500)
        return updated, previous_prod_id

    def rollback_version_tx(
        self,
        tenant_id: str,
        current: ModelVersionRecord,
        target: ModelVersionRecord,
        operator_id: str,
        executed_at_utc: str,
    ) -> tuple[ModelVersionRecord, ModelVersionRecord]:
        with self._connect() as conn, conn.cursor() as cur:
            self._bind_tenant(cur, tenant_id)
            cur.execute(
                "UPDATE model_versions SET lifecycle_status = 'rolled_back' WHERE tenant_id = %s AND id = %s",
                (tenant_id, current.id),
            )
            cur.execute(
                """
                UPDATE model_versions
                SET lifecycle_status = 'production', promoted_by = %s, promoted_at = %s::timestamptz
                WHERE tenant_id = %s AND id = %s
                """,
                (operator_id, executed_at_utc, tenant_id, target.id),
            )
            conn.commit()
        rolled_back = self.get_version(tenant_id, current.id)
        restored = self.get_version(tenant_id, target.id)
        if rolled_back is None or restored is None:
            raise ModelOpsError("Failed to reload rolled back versions", status_code=500)
        return rolled_back, restored

    def insert_prediction(self, rec: PredictionRecord) -> PredictionRecord:
        with self._connect() as conn, conn.cursor() as cur:
            self._bind_tenant(cur, rec.tenant_id)
            cur.execute(
                """
                INSERT INTO predictions (
                    id, tenant_id, model_version_id, entity_ref, input_ref, prediction_payload, confidence_summary
                ) VALUES (%s, %s, %s, %s, %s, %s::jsonb, %s::jsonb)
                RETURNING predicted_at
                """,
                (
                    rec.id,
                    rec.tenant_id,
                    rec.model_version_id,
                    rec.entity_ref,
                    rec.input_ref,
                    json.dumps(rec.prediction_payload),
                    json.dumps(rec.confidence_summary),
                ),
            )
            row = cur.fetchone()
            conn.commit()
            if row and row[0]:
                rec = rec.model_copy(update={"predicted_at_utc": row[0].astimezone(UTC).isoformat()})
        return rec

    def list_versions(self, tenant_id: str) -> list[ModelVersionRecord]:
        with self._connect() as conn, conn.cursor() as cur:
            self._bind_tenant(cur, tenant_id)
            cur.execute(
                """
                SELECT id::text, tenant_id::text, model_id::text, experiment_id::text, version,
                       lifecycle_status, dataset_ref, evaluation_summary, promotion_policy_passed,
                       promoted_by, promoted_at, rollback_target_version_id::text, created_at
                FROM model_versions
                WHERE tenant_id = %s
                ORDER BY created_at DESC
                LIMIT 50
                """,
                (tenant_id,),
            )
            rows = cur.fetchall()
            out: list[ModelVersionRecord] = []
            for row in rows:
                out.append(
                    ModelVersionRecord(
                        id=row[0],
                        tenant_id=row[1],
                        model_id=row[2],
                        experiment_id=row[3],
                        version=row[4],
                        lifecycle_status=row[5],
                        dataset_ref=row[6],
                        evaluation_summary=row[7] if isinstance(row[7], dict) else json.loads(row[7] or "{}"),
                        promotion_policy_passed=bool(row[8]),
                        promoted_by=row[9],
                        promoted_at_utc=row[10].astimezone(UTC).isoformat() if row[10] else None,
                        rollback_target_version_id=row[11],
                        created_at_utc=row[12].astimezone(UTC).isoformat() if row[12] else "",
                    )
                )
            return out

    def get_prediction(self, tenant_id: str, prediction_id: str) -> PredictionRecord | None:
        with self._connect() as conn, conn.cursor() as cur:
            self._bind_tenant(cur, tenant_id)
            cur.execute(
                """
                SELECT id::text, tenant_id::text, model_version_id::text, entity_ref, input_ref,
                       prediction_payload, confidence_summary, predicted_at
                FROM predictions
                WHERE tenant_id = %s AND id = %s
                """,
                (tenant_id, prediction_id),
            )
            row = cur.fetchone()
        if row is None:
            return None
        return PredictionRecord(
            id=row[0],
            tenant_id=row[1],
            model_version_id=row[2],
            entity_ref=row[3],
            input_ref=row[4],
            prediction_payload=dict(row[5] or {}),
            confidence_summary=dict(row[6] or {}),
            predicted_at_utc=row[7].astimezone(UTC).isoformat(),
        )


class ModelOpsRegistry:
    """Tenant-scoped ModelOps governance service backed by a pluggable ModelOpsStore (FR-052 to FR-056)."""

    def __init__(self, store: ModelOpsStore | None = None) -> None:
        self._store: ModelOpsStore = store or InMemoryModelOpsStore()

    def clear(self) -> None:
        self._store.clear()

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
        return self._store.insert_experiment(rec)

    def register_model(self, req: ModelCreateRequest) -> ModelRecord:
        rec = ModelRecord(
            id=str(uuid4()),
            tenant_id=req.tenant_id,
            name=req.name,
            use_case=req.use_case,
            description=req.description,
            created_by=req.created_by,
            created_at_utc=datetime.now(UTC).isoformat(),
        )
        return self._store.insert_model(rec)

    def register_model_version(self, req: ModelVersionCreateRequest) -> ModelVersionRecord:
        model = self._store.get_model(req.tenant_id, req.model_id)
        if model is None:
            raise ModelOpsError("Model not found for tenant", status_code=404)
        exp = self._store.get_experiment(req.tenant_id, req.experiment_id)
        if exp is None:
            raise ModelOpsError("Experiment not found for tenant", status_code=404)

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
        return self._store.insert_version(rec)

    def promote_version(self, version_id: str, req: PromoteVersionRequest) -> PromotionGateResponse:
        """Fail-closed controlled promotion (FR-056): never auto-promotes without policy & operator approval."""
        ver = self._store.get_version(req.tenant_id, version_id)
        if ver is None:
            raise ModelOpsError("Model version not found for tenant", status_code=404)
        exp = self._store.get_experiment(req.tenant_id, ver.experiment_id)
        if exp is None:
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

        updated, previous_prod_id = self._store.promote_version_tx(
            tenant_id=req.tenant_id,
            version=ver,
            target_status=req.target_status,
            approved_by=req.approved_by.strip() or None,
            promoted_at_utc=datetime.now(UTC).isoformat(),
        )
        return PromotionGateResponse(
            allowed=True,
            version=updated,
            failed_gates=[],
            archived_previous_production_id=previous_prod_id,
        )

    def rollback_version(self, version_id: str, req: RollbackVersionRequest) -> RollbackResponse:
        """Roll back an active production version to a known-good previous version without retraining."""
        current = self._store.get_version(req.tenant_id, version_id)
        if current is None:
            raise ModelOpsError("Model version not found for tenant", status_code=404)
        if current.lifecycle_status != "production":
            raise ModelOpsError("Only a production model version can be rolled back", status_code=409)

        target_id = req.target_version_id or current.rollback_target_version_id
        if not target_id:
            raise ModelOpsError("No rollback target version available", status_code=400)

        target = self._store.get_version(req.tenant_id, target_id)
        if target is None or target.model_id != current.model_id:
            raise ModelOpsError("Rollback target version not found for this model and tenant", status_code=404)
        if not target.promotion_policy_passed:
            raise ModelOpsError("Rollback target must have previously passed promotion policy gates", status_code=409)

        now_iso = datetime.now(UTC).isoformat()
        rolled_back, restored = self._store.rollback_version_tx(
            tenant_id=req.tenant_id,
            current=current,
            target=target,
            operator_id=req.operator_id,
            executed_at_utc=now_iso,
        )
        return RollbackResponse(
            rolled_back_version=rolled_back,
            restored_production_version=restored,
            operator_id=req.operator_id,
            reason=req.reason,
            executed_at_utc=now_iso,
        )

    def record_prediction(self, req: PredictionLogRequest) -> PredictionRecord:
        ver = self._store.get_version(req.tenant_id, req.model_version_id)
        if ver is None:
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
        return self._store.insert_prediction(rec)

    def list_model_versions(self, tenant_id: str) -> list[ModelVersionRecord]:
        return self._store.list_versions(tenant_id)

    def get_prediction_lineage(self, prediction_id: str, tenant_id: str) -> PredictionLineageResponse:
        pred = self._store.get_prediction(tenant_id, prediction_id)
        if pred is None:
            raise ModelOpsError("Prediction not found for tenant", status_code=404)
        ver = self._store.get_version(tenant_id, pred.model_version_id)
        if ver is None:
            raise ModelOpsError("Model version not found for tenant", status_code=404)
        model = self._store.get_model(tenant_id, ver.model_id)
        exp = self._store.get_experiment(tenant_id, ver.experiment_id)
        if model is None or exp is None:
            raise ModelOpsError("Incomplete model lineage for tenant", status_code=404)
        return PredictionLineageResponse(
            prediction=pred,
            model_version=ver,
            model=model,
            experiment=exp,
        )


def build_default_registry() -> ModelOpsRegistry:
    """Use PostgresModelOpsStore when DATABASE_URL is configured (unless ML_MODELOPS_STORE=memory)."""
    db_url = os.getenv("DATABASE_URL", "").strip()
    store_mode = os.getenv("ML_MODELOPS_STORE", "").strip().lower()
    if db_url and store_mode != "memory":
        return ModelOpsRegistry(PostgresModelOpsStore(db_url))
    return ModelOpsRegistry(InMemoryModelOpsStore())


default_registry = build_default_registry()
