from fastapi import FastAPI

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
