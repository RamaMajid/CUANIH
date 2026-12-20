from fastapi import FastAPI

from app.analyst.tool_harness import (
    AnalystAskRequest,
    AnalystAskResponse,
    ToolSpecResponse,
    list_allowlisted_tools,
    run_analyst_query,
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
