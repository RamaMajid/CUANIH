from fastapi import FastAPI

from app.models.commerce_demand import (
    DemandForecastRequest,
    DemandForecastResponse,
    StockoutRiskRequest,
    StockoutRiskResponse,
    evaluate_stockout_risk,
    forecast_commerce_demand,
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
