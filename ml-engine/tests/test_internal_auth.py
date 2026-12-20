from fastapi.testclient import TestClient

from app.main import INTERNAL_TOKEN_HEADER, app

client = TestClient(app)


def test_internal_token_blocks_missing_and_invalid_tokens(monkeypatch) -> None:
    monkeypatch.setenv("ML_ENGINE_INTERNAL_TOKEN", "super-secret-internal-token-32chars")
    monkeypatch.setenv("APP_ENV", "local")

    # Health probe remains accessible without internal token
    assert client.get("/health").status_code == 200

    # Missing header returns 401
    res_missing = client.get("/api/v1/analyst/tools")
    assert res_missing.status_code == 401

    # Wrong token returns 401
    res_wrong = client.get("/api/v1/analyst/tools", headers={INTERNAL_TOKEN_HEADER: "wrong-token"})
    assert res_wrong.status_code == 401

    # Valid token returns 200
    res_ok = client.get(
        "/api/v1/analyst/tools",
        headers={INTERNAL_TOKEN_HEADER: "super-secret-internal-token-32chars"},
    )
    assert res_ok.status_code == 200


def test_production_env_fails_closed_without_internal_token(monkeypatch) -> None:
    monkeypatch.delenv("ML_ENGINE_INTERNAL_TOKEN", raising=False)
    monkeypatch.setenv("APP_ENV", "production")

    res = client.get("/api/v1/analyst/tools")
    assert res.status_code == 503

