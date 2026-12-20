import hmac
import os

from fastapi import FastAPI, HTTPException, Query, Request, Response
from fastapi.responses import JSONResponse

from app.analyst.tool_harness import (
    AnalystAskRequest,
    AnalystAskResponse,
    ToolSpecResponse,
    list_allowlisted_tools,
    run_analyst_query,
)
from app.modelops.drift import (
    DriftEvaluateRequest,
    DriftEvaluateResponse,
    evaluate_drift,
)
from app.modelops.registry import (
    ExperimentCreateRequest,
    ExperimentRecord,
    ModelCreateRequest,
    ModelOpsError,
    ModelRecord,
    ModelVersionCreateRequest,
    ModelVersionRecord,
    PredictionLineageResponse,
    PredictionLogRequest,
    PredictionRecord,
    PromoteVersionRequest,
    PromotionGateResponse,
    RollbackResponse,
    RollbackVersionRequest,
    default_registry,
)
from app.models.commerce_demand import (
    DemandForecastRequest,
    DemandForecastResponse,
    StockoutRiskRequest,
    StockoutRiskResponse,
    evaluate_stockout_risk,
    forecast_commerce_demand,
)
from app.models.decision_engine import (
    RestockOptimizeRequest,
    RestockOptimizeResponse,
    ScenarioCompareRequest,
    ScenarioCompareResponse,
    compare_scenarios,
    optimize_restock,
)
from app.models.financial_ml import (
    AnomalyDetectionRequest,
    AnomalyDetectionResponse,
    CashFlowForecastRequest,
    CashFlowForecastResponse,
    detect_anomaly_candidates,
    forecast_cashflow,
)
from app.pipelines.data_quality import (
    DataQualityReport,
    DataQualityRequest,
    evaluate_data_quality,
)

app = FastAPI(
    title="CUANIH ML Engine",
    version="0.1.0",
    description="Data science, model training/evaluation and inference service.",
)


INTERNAL_TOKEN_HEADER = "X-Internal-Service-Token"


@app.middleware("http")
async def enforce_internal_service_auth(request: Request, call_next) -> Response:
    if request.url.path.startswith("/api/v1/"):
        expected = os.getenv("ML_ENGINE_INTERNAL_TOKEN", "").strip()
        app_env = os.getenv("APP_ENV", "local").strip().lower()
        if not expected:
            if app_env == "production":
                return JSONResponse(
                    status_code=503,
                    content={"detail": "ML internal service token is not configured for production"},
                )
        else:
            provided = request.headers.get(INTERNAL_TOKEN_HEADER, "").strip()
            if not provided or not hmac.compare_digest(provided, expected):
                return JSONResponse(
                    status_code=401,
                    content={"detail": "unauthorized internal service request"},
                )
    return await call_next(request)


@app.middleware("http")
async def add_security_headers(request: Request, call_next) -> Response:
    response = await call_next(request)
    response.headers["X-Content-Type-Options"] = "nosniff"
    response.headers["X-Frame-Options"] = "DENY"
    response.headers["Referrer-Policy"] = "no-referrer"
    response.headers["Cache-Control"] = "no-store"
    return response


@app.get("/health")
def health() -> dict[str, str]:
    return {"status": "ok", "service": "cuanih-ml-engine"}


@app.get("/ready")
def ready() -> dict[str, str]:
    # Replace with dependency checks when database/model dependencies are introduced.
    return {"status": "ready"}


@app.post("/api/v1/data-quality/evaluate", response_model=DataQualityReport)
def evaluate_dataset_quality(payload: DataQualityRequest) -> DataQualityReport:
    return evaluate_data_quality(payload)


@app.post("/api/v1/commerce/demand-forecast", response_model=DemandForecastResponse)
def commerce_demand_forecast(payload: DemandForecastRequest) -> DemandForecastResponse:
    return forecast_commerce_demand(payload)


@app.post("/api/v1/commerce/stockout-risk", response_model=StockoutRiskResponse)
def commerce_stockout_risk(payload: StockoutRiskRequest) -> StockoutRiskResponse:
    return evaluate_stockout_risk(payload)


@app.post("/api/v1/finance/cashflow-forecast", response_model=CashFlowForecastResponse)
def finance_cashflow_forecast(payload: CashFlowForecastRequest) -> CashFlowForecastResponse:
    return forecast_cashflow(payload)


@app.post("/api/v1/finance/anomaly-candidates", response_model=AnomalyDetectionResponse)
def finance_anomaly_candidates(payload: AnomalyDetectionRequest) -> AnomalyDetectionResponse:
    return detect_anomaly_candidates(payload)


@app.post("/api/v1/decisions/scenario-compare", response_model=ScenarioCompareResponse)
def decisions_scenario_compare(payload: ScenarioCompareRequest) -> ScenarioCompareResponse:
    return compare_scenarios(payload)


@app.post("/api/v1/decisions/optimize-restock", response_model=RestockOptimizeResponse)
def decisions_optimize_restock(payload: RestockOptimizeRequest) -> RestockOptimizeResponse:
    return optimize_restock(payload)


@app.get("/api/v1/analyst/tools", response_model=list[ToolSpecResponse])
def analyst_list_tools() -> list[ToolSpecResponse]:
    return list_allowlisted_tools()


@app.post("/api/v1/analyst/ask", response_model=AnalystAskResponse)
def analyst_ask(payload: AnalystAskRequest) -> AnalystAskResponse:
    return run_analyst_query(payload)


@app.post("/api/v1/modelops/experiments", response_model=ExperimentRecord, status_code=201)
def modelops_register_experiment(payload: ExperimentCreateRequest) -> ExperimentRecord:
    return default_registry.register_experiment(payload)


@app.post("/api/v1/modelops/models", response_model=ModelRecord, status_code=201)
def modelops_register_model(payload: ModelCreateRequest) -> ModelRecord:
    try:
        return default_registry.register_model(payload)
    except ModelOpsError as exc:
        raise HTTPException(status_code=exc.status_code, detail=str(exc)) from exc


@app.get("/api/v1/modelops/model-versions", response_model=list[ModelVersionRecord])
def modelops_list_model_versions(tenant_id: str = Query(min_length=1)) -> list[ModelVersionRecord]:
    return default_registry.list_model_versions(tenant_id)


@app.post("/api/v1/modelops/model-versions", response_model=ModelVersionRecord, status_code=201)
def modelops_register_model_version(payload: ModelVersionCreateRequest) -> ModelVersionRecord:
    try:
        return default_registry.register_model_version(payload)
    except ModelOpsError as exc:
        raise HTTPException(status_code=exc.status_code, detail=str(exc)) from exc


@app.post("/api/v1/modelops/model-versions/{version_id}/promote", response_model=PromotionGateResponse)
def modelops_promote_version(version_id: str, payload: PromoteVersionRequest) -> PromotionGateResponse:
    try:
        return default_registry.promote_version(version_id, payload)
    except ModelOpsError as exc:
        raise HTTPException(status_code=exc.status_code, detail=str(exc)) from exc


@app.post("/api/v1/modelops/model-versions/{version_id}/rollback", response_model=RollbackResponse)
def modelops_rollback_version(version_id: str, payload: RollbackVersionRequest) -> RollbackResponse:
    try:
        return default_registry.rollback_version(version_id, payload)
    except ModelOpsError as exc:
        raise HTTPException(status_code=exc.status_code, detail=str(exc)) from exc


@app.post("/api/v1/modelops/predictions", response_model=PredictionRecord, status_code=201)
def modelops_record_prediction(payload: PredictionLogRequest) -> PredictionRecord:
    try:
        return default_registry.record_prediction(payload)
    except ModelOpsError as exc:
        raise HTTPException(status_code=exc.status_code, detail=str(exc)) from exc


@app.get("/api/v1/modelops/predictions/{prediction_id}/lineage", response_model=PredictionLineageResponse)
def modelops_prediction_lineage(
    prediction_id: str,
    tenant_id: str = Query(min_length=1),
) -> PredictionLineageResponse:
    try:
        return default_registry.get_prediction_lineage(prediction_id, tenant_id)
    except ModelOpsError as exc:
        raise HTTPException(status_code=exc.status_code, detail=str(exc)) from exc


@app.post("/api/v1/modelops/drift/evaluate", response_model=DriftEvaluateResponse)
def modelops_evaluate_drift(payload: DriftEvaluateRequest) -> DriftEvaluateResponse:
    return evaluate_drift(payload)
