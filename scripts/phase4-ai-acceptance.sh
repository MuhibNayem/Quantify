#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

for required in KEYCLOAK_DB_PASSWORD KEYCLOAK_ADMIN_PASSWORD KEYCLOAK_BACKEND_CLIENT_SECRET KEYCLOAK_PROVISIONER_CLIENT_SECRET KEYCLOAK_AI_CLIENT_SECRET; do
	if [ -z "${!required:-}" ]; then
		echo "missing required environment variable: $required" >&2
		exit 2
	fi
done

curl -fsS http://localhost:8080/ready >/dev/null
curl -fsS http://localhost:8001/health >/dev/null

if docker compose exec -T ai-service sh -c 'env | grep -q "^AI_AGENT_PASSWORD="'; then
	echo "AI_AGENT_PASSWORD is still present in the AI service environment" >&2
	exit 1
fi
echo "PASS ai-password-env-absent"

docker compose exec -T ai-service python - <<'PY'
import asyncio
import base64
import json
import sys

from backend_client import BackendClient


async def main():
    client = BackendClient()
    await client.ensure_auth()
    payload = client.token.split(".")[1]
    payload += "=" * (-len(payload) % 4)
    claims = json.loads(base64.urlsafe_b64decode(payload))
    assert claims.get("aud") == "quantify-api", claims.get("aud")
    assert "AIService" in claims.get("realm_access", {}).get("roles", [])
    assert "X-CSRF-Token" not in client._get_headers()
    print("PASS ai-client-credentials-token")
    print("PASS ai-api-audience")
    print("PASS ai-realm-role")
    print("PASS ai-no-csrf")

    products = await client.client.get(client.base_url + "/api/v1/products", headers=client._get_headers())
    assert products.status_code == 200, products.text
    print("PASS ai-products-read")

    users = await client.client.get(client.base_url + "/api/v1/users", headers=client._get_headers())
    assert users.status_code == 403, users.text
    print("PASS ai-users-denied")

    settings = await client.client.get(client.base_url + "/api/v1/settings/configurations", headers=client._get_headers())
    assert settings.status_code == 200, settings.text
    print("PASS ai-settings-read")

    await client.close()


asyncio.run(main())
PY

docker compose exec -T db psql -U user -d inventory_db -tAc "SELECT CASE WHEN r.name = 'AIService' AND u.password = '' AND u.is_active AND u.keycloak_sub IS NOT NULL THEN 'PASS' ELSE 'FAIL' END FROM users u JOIN roles r ON r.id = u.role_id WHERE u.username = 'ai-agent';" | grep -qx PASS
echo "PASS ai-local-user-least-privilege"

echo "AI_ACCEPTANCE=PASS"
