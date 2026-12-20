from fastapi.testclient import TestClient

from app.main import app


def test_health_and_ready_emit_security_headers_without_secret_leakage() -> None:
    client = TestClient(app)
    for path in ("/health", "/ready"):
        resp = client.get(path)
        assert resp.status_code == 200
        assert resp.headers.get("x-content-type-options") == "nosniff"
        assert resp.headers.get("x-frame-options") == "DENY"
        assert resp.headers.get("referrer-policy") == "no-referrer"
        assert resp.headers.get("cache-control") == "no-store"

        body_lower = resp.text.lower()
        for sensitive in ("postgres", "password", "secret", "token", "database_url", "ollama"):
            assert sensitive not in body_lower

