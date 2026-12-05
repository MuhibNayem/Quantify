import os
import sys

import pytest
from fastapi import FastAPI
from fastapi.testclient import TestClient

sys.path.append(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

import service_auth  # noqa: E402


def make_app():
    app = FastAPI()
    app.middleware("http")(service_auth.require_service_key)

    @app.get("/health")
    def health():
        return {"status": "ok"}

    @app.post("/agent/run")
    def agent():
        return {"result": "ran"}

    return TestClient(app)


def test_rejects_missing_and_wrong_key(monkeypatch):
    monkeypatch.setenv("AI_SERVICE_SHARED_KEY", "s3cret-key-0123456789")
    client = make_app()
    assert client.post("/agent/run").status_code == 401
    assert client.post("/agent/run", headers={"X-AI-Service-Key": "nope"}).status_code == 401


def test_accepts_correct_key_and_keeps_health_open(monkeypatch):
    monkeypatch.setenv("AI_SERVICE_SHARED_KEY", "s3cret-key-0123456789")
    client = make_app()
    assert client.post("/agent/run", headers={"X-AI-Service-Key": "s3cret-key-0123456789"}).status_code == 200
    assert client.get("/health").status_code == 200


def test_fails_closed_without_configured_key(monkeypatch):
    monkeypatch.delenv("AI_SERVICE_SHARED_KEY", raising=False)
    client = make_app()
    assert client.post("/agent/run", headers={"X-AI-Service-Key": "anything"}).status_code == 503
    assert client.get("/health").status_code == 200


def test_production_requires_a_strong_key(monkeypatch):
    monkeypatch.setenv("APP_ENV", "production")
    monkeypatch.setenv("AI_SERVICE_SHARED_KEY", "short")
    with pytest.raises(RuntimeError):
        service_auth.check_startup()
    monkeypatch.setenv("AI_SERVICE_SHARED_KEY", "a-long-enough-shared-key")
    service_auth.check_startup()
