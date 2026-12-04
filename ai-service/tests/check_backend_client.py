import asyncio
import os
import sys

import httpx

sys.path.append(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))

os.environ["BACKEND_URL"] = "http://backend.test"
os.environ["KEYCLOAK_URL"] = "http://keycloak.test"
os.environ["KEYCLOAK_REALM"] = "quantify"
os.environ["AI_CLIENT_ID"] = "quantify-ai-service"
os.environ["AI_CLIENT_SECRET"] = "test-client-secret"

from backend_client import BackendClient


async def run():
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

    client = BackendClient()
    await client.client.aclose()
    client.client = httpx.AsyncClient(transport=httpx.MockTransport(handler))
    try:
        result = await client.get_inventory_status()
        client.token_expires_at = 0
        await client.get_inventory_status()
    finally:
        await client.close()

    assert result == {"items": []}
    assert len(token_requests) == 2
    assert b"grant_type=client_credentials" in token_requests[0].content
    assert len(api_requests) == 2
    assert api_requests[0].headers["Authorization"] == "Bearer service-token"
    assert "X-CSRF-Token" not in api_requests[0].headers
    print("AI_CLIENT_CREDENTIALS=PASS")
    print("AI_TOKEN_REFRESH=PASS")
    print("AI_BEARER_HEADER=PASS")
    print("AI_CSRF_HEADER=ABSENT")


try:
    asyncio.run(run())
finally:
    os.environ.pop("AI_CLIENT_SECRET", None)
    try:
        BackendClient()
    except RuntimeError as error:
        assert "AI_CLIENT_SECRET" in str(error)
        print("AI_PASSWORD_ENV=NOT_REQUIRED")
    else:
        raise AssertionError("missing AI_CLIENT_SECRET must fail closed")
