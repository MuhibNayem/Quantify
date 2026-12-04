import asyncio
import os
import sys

import httpx
import pytest

sys.path.append(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

from backend_client import BackendClient


def test_client_credentials_auth_and_bearer_headers(monkeypatch):
    for key, value in {
        "BACKEND_URL": "http://backend.test",
        "KEYCLOAK_URL": "http://keycloak.test",
        "KEYCLOAK_REALM": "quantify",
        "AI_CLIENT_ID": "quantify-ai-service",
        "AI_CLIENT_SECRET": "test-client-secret",
    }.items():
        monkeypatch.setenv(key, value)

    token_requests = []
    api_requests = []

    def handler(request: httpx.Request) -> httpx.Response:
        if request.url.path.endswith("/protocol/openid-connect/token"):
            token_requests.append(request)
            return httpx.Response(200, json={"access_token": "service-token", "expires_in": 300})
        if request.url.path == "/api/v1/products":
            api_requests.append(request)
            return httpx.Response(200, json={"items": []})
        return httpx.Response(404)

    async def scenario():
        client = BackendClient()
        await client.client.aclose()
        client.client = httpx.AsyncClient(transport=httpx.MockTransport(handler))
        try:
            return await client.get_inventory_status()
        finally:
            await client.close()

    result = asyncio.run(scenario())

    assert result == {"items": []}
    assert len(token_requests) == 1
    assert b"grant_type=client_credentials" in token_requests[0].content
    assert len(api_requests) == 1
    assert api_requests[0].headers["Authorization"] == "Bearer service-token"
    assert "X-CSRF-Token" not in api_requests[0].headers


def test_client_secret_is_required(monkeypatch):
    monkeypatch.delenv("AI_CLIENT_SECRET", raising=False)
    monkeypatch.setenv("KEYCLOAK_URL", "http://keycloak.test")
    with pytest.raises(RuntimeError, match="AI_CLIENT_SECRET"):
        BackendClient()
