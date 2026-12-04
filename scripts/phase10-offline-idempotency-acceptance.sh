#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

for name in KEYCLOAK_DB_PASSWORD KEYCLOAK_ADMIN_PASSWORD KEYCLOAK_BACKEND_CLIENT_SECRET KEYCLOAK_PROVISIONER_CLIENT_SECRET KEYCLOAK_AI_CLIENT_SECRET; do
	if [ -z "${!name:-}" ]; then
		echo "missing required environment variable: $name" >&2
		exit 2
	fi
done

curl -fsS http://localhost:8080/ready >/dev/null
curl -fsS "${KEYCLOAK_HEALTH_URL:-http://localhost:9005/health/ready}" >/dev/null

python3 - <<'PY'
import http.cookiejar
import json
import os
import secrets
import urllib.error
import urllib.parse
import urllib.request

api = "http://localhost:8080/api/v1"
kc = "http://localhost:8081"
realm = "quantify"


def request(url, method="GET", data=None, headers=None, form=False):
    body = None
    if data is not None:
        body = urllib.parse.urlencode(data).encode() if form else json.dumps(data).encode()
    req = urllib.request.Request(url, data=body, method=method)
    if data is not None:
        req.add_header("Content-Type", "application/x-www-form-urlencoded" if form else "application/json")
    for key, value in (headers or {}).items():
        req.add_header(key, value)
    try:
        with urllib.request.urlopen(req) as response:
            return response.status, response.read().decode(), dict(response.headers)
    except urllib.error.HTTPError as error:
        return error.code, error.read().decode(), dict(error.headers)


status, body, _ = request(
    f"{kc}/realms/master/protocol/openid-connect/token",
    "POST",
    {"client_id": "admin-cli", "username": "admin", "password": os.environ["KEYCLOAK_ADMIN_PASSWORD"], "grant_type": "password"},
    form=True,
)
assert status == 200, body
admin_headers = {"Authorization": "Bearer " + json.loads(body)["access_token"]}
admin_username = "phase10-admin-" + secrets.token_hex(3)
admin_password = "Phase10-Admin-Pass-123!"
status, body, _ = request(
    f"{kc}/admin/realms/{realm}/users",
    "POST",
    {
        "username": admin_username,
        "email": admin_username + "@example.test",
        "firstName": "Phase",
        "lastName": "Ten",
        "enabled": True,
        "emailVerified": True,
        "requiredActions": [],
        "credentials": [{"type": "password", "value": admin_password, "temporary": False}],
    },
    admin_headers,
)
assert status == 201, body
status, body, _ = request(f"{kc}/admin/realms/{realm}/users?username={urllib.parse.quote(admin_username)}&exact=true", headers=admin_headers)
admin_id = json.loads(body)[0]["id"]
status, body, _ = request(f"{kc}/admin/realms/{realm}/roles/Admin", headers=admin_headers)
admin_role = json.loads(body)
status, body, _ = request(
    f"{kc}/admin/realms/{realm}/users/{admin_id}/role-mappings/realm",
    "POST",
    [{"id": admin_role["id"], "name": admin_role["name"]}],
    admin_headers,
)
assert status == 204, body

jar = http.cookiejar.CookieJar()
opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))


def call(path, data=None, method="GET", csrf=None, headers=None):
    body = json.dumps(data).encode() if data is not None else None
    req = urllib.request.Request(api + path, data=body, method=method)
    if data is not None:
        req.add_header("Content-Type", "application/json")
    if csrf:
        req.add_header("X-CSRF-Token", csrf)
    for key, value in (headers or {}).items():
        req.add_header(key, value)
    try:
        with opener.open(req) as response:
            return response.status, json.loads(response.read() or b"{}"), dict(response.headers)
    except urllib.error.HTTPError as error:
        try:
            return error.code, json.loads(error.read() or b"{}"), dict(error.headers)
        except json.JSONDecodeError:
            return error.code, {}, dict(error.headers)


try:
    status, login, _ = call("/auth/login", {"identifier": admin_username, "password": admin_password}, "POST")
    assert status == 200, login
    csrf = login["csrfToken"]

    suffix = secrets.token_hex(3)
    status, category, _ = call("/categories", {"name": "Phase10 Category " + suffix}, "POST", csrf)
    assert status == 201, category
    status, subcategory, _ = call(f"/categories/{category['ID']}/sub-categories", {"name": "Phase10 Sub " + suffix}, "POST", csrf)
    assert status == 201, subcategory
    status, supplier, _ = call("/suppliers", {"name": "Phase10 Supplier " + suffix}, "POST", csrf)
    assert status == 201, supplier
    status, location, _ = call("/locations", {"name": "Phase10 Location " + suffix}, "POST", csrf)
    assert status == 201, location
    status, product, _ = call(
        "/products",
        {
            "sku": "PHASE10-" + suffix,
            "name": "Phase10 Offline Product",
            "categoryId": category["ID"],
            "subCategoryId": subcategory["ID"],
            "supplierId": supplier["ID"],
            "locationId": location["ID"],
            "purchasePrice": 5,
            "sellingPrice": 10,
        },
        "POST",
        csrf,
    )
    assert status == 201, product
    status, batch, _ = call(
        f"/products/{product['ID']}/stock/batches",
        {"quantity": 10, "batchNumber": "P10-" + suffix},
        "POST",
        csrf,
    )
    assert status == 201, batch

    key = "offline-" + secrets.token_hex(8)
    payload = {
        "items": [{"productId": product["ID"], "quantity": 2}],
        "paymentMethod": "cash",
    }
    status, first, headers = call("/sales/checkout", payload, "POST", csrf, {"Idempotency-Key": key})
    assert status == 201, (status, first)
    assert first.get("replayed") is False, first
    print("PASS first-offline-care-checkout")

    status, replay, headers = call("/sales/checkout", payload, "POST", csrf, {"Idempotency-Key": key})
    assert status == 200, (status, replay)
    assert replay.get("replayed") is True, replay
    assert headers.get("Idempotent-Replayed") == "true", headers
    print("PASS duplicate-replay-deduplicated")

    status, orders, _ = call("/sales/orders")
    assert status == 200, orders
    assert len(orders.get("orders", [])) == 1, orders
    status, stock, _ = call(f"/products/{product['ID']}/stock")
    assert status == 200 and stock["currentQuantity"] == 8, stock
    print("PASS replay-does-not-double-deduct-stock")

    second_key = "offline-" + secrets.token_hex(8)
    status, second, _ = call("/sales/checkout", payload, "POST", csrf, {"Idempotency-Key": second_key})
    assert status == 201, (status, second)
    status, orders, _ = call("/sales/orders")
    assert status == 200 and len(orders.get("orders", [])) == 2, orders
    print("PASS distinct-key-creates-new-checkout")
finally:
    request(f"{kc}/admin/realms/{realm}/users/{admin_id}", "DELETE", headers=admin_headers)

print("OFFLINE_IDEMPOTENCY_ACCEPTANCE=PASS")
PY
