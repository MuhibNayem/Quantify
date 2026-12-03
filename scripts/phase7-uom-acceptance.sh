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
            return response.status, response.read().decode()
    except urllib.error.HTTPError as error:
        return error.code, error.read().decode()


status, body = request(
    f"{kc}/realms/master/protocol/openid-connect/token",
    "POST",
    {"client_id": "admin-cli", "username": "admin", "password": os.environ["KEYCLOAK_ADMIN_PASSWORD"], "grant_type": "password"},
    form=True,
)
assert status == 200, body
admin_headers = {"Authorization": "Bearer " + json.loads(body)["access_token"]}
admin_username = "phase7-admin-" + secrets.token_hex(3)
admin_password = "Phase7-Admin-Pass-123!"
status, body = request(
    f"{kc}/admin/realms/{realm}/users",
    "POST",
    {
        "username": admin_username,
        "email": admin_username + "@example.test",
        "firstName": "Phase",
        "lastName": "Seven",
        "enabled": True,
        "emailVerified": True,
        "requiredActions": [],
        "credentials": [{"type": "password", "value": admin_password, "temporary": False}],
    },
    admin_headers,
)
assert status == 201, body
status, body = request(f"{kc}/admin/realms/{realm}/users?username={urllib.parse.quote(admin_username)}&exact=true", headers=admin_headers)
admin_id = json.loads(body)[0]["id"]
status, body = request(f"{kc}/admin/realms/{realm}/roles/Admin", headers=admin_headers)
admin_role = json.loads(body)
status, body = request(
    f"{kc}/admin/realms/{realm}/users/{admin_id}/role-mappings/realm",
    "POST",
    [{"id": admin_role["id"], "name": admin_role["name"]}],
    admin_headers,
)
assert status == 204, body

jar = http.cookiejar.CookieJar()
opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))


def call(path, data=None, method="GET", csrf=None):
    body = json.dumps(data).encode() if data is not None else None
    req = urllib.request.Request(api + path, data=body, method=method)
    if data is not None:
        req.add_header("Content-Type", "application/json")
    if csrf:
        req.add_header("X-CSRF-Token", csrf)
    try:
        with opener.open(req) as response:
            return response.status, json.loads(response.read() or b"{}")
    except urllib.error.HTTPError as error:
        try:
            return error.code, json.loads(error.read() or b"{}")
        except json.JSONDecodeError:
            return error.code, {}


try:
    status, login = call("/auth/login", {"identifier": admin_username, "password": admin_password}, "POST")
    assert status == 200, login
    csrf = login["csrfToken"]

    status, units = call("/units")
    assert status == 200, units
    dozen = next((unit for unit in units if unit.get("Code") == "dozen"), None)
    assert dozen is not None, units

    suffix = secrets.token_hex(3)
    status, category = call("/categories", {"name": "Phase7 Category " + suffix}, "POST", csrf)
    assert status == 201, category
    status, subcategory = call(f"/categories/{category['ID']}/sub-categories", {"name": "Phase7 Sub " + suffix}, "POST", csrf)
    assert status == 201, subcategory
    status, supplier = call("/suppliers", {"name": "Phase7 Supplier " + suffix}, "POST", csrf)
    assert status == 201, supplier
    status, location = call("/locations", {"name": "Phase7 Location " + suffix}, "POST", csrf)
    assert status == 201, location
    status, product = call(
        "/products",
        {
            "sku": "PHASE7-" + suffix,
            "name": "Phase7 Unit Product",
            "categoryId": category["ID"],
            "subCategoryId": subcategory["ID"],
            "supplierId": supplier["ID"],
            "locationId": location["ID"],
            "purchasePrice": 10,
            "sellingPrice": 20,
        },
        "POST",
        csrf,
    )
    assert status == 201, product
    status, product_unit = call(
        f"/products/{product['ID']}/units",
        {"unitId": dozen["ID"], "factor": 12, "price": 20, "purchasePrice": 10, "isActive": True},
        "POST",
        csrf,
    )
    assert status == 200, product_unit

    status, po = call(
        "/replenishment/purchase-orders",
        {
            "supplierId": supplier["ID"],
            "orderDate": "2026-10-31T00:00:00Z",
            "items": [{"productId": product["ID"], "orderedQuantity": 2, "unitPrice": 10, "unitId": dozen["ID"]}],
        },
        "POST",
        csrf,
    )
    assert status == 201, po
    item = po["PurchaseOrderItems"][0]
    assert item["UnitID"] == dozen["ID"], item
    assert item["UnitFactor"] == 12, item
    assert item["BaseOrderedQuantity"] == 24, item
    print("PASS po-unit-conversion")

    status, approved = call(f"/replenishment/purchase-orders/{po['ID']}/approve", None, "POST", csrf)
    assert status == 200, approved
    status, received = call(
        f"/replenishment/purchase-orders/{po['ID']}/receive",
        {"items": [{"purchaseOrderItemId": item["ID"], "receivedQuantity": 2, "batchNumber": "P7-" + suffix}]},
        "POST",
        csrf,
    )
    assert status == 200, received
    received_item = received["PurchaseOrderItems"][0]
    assert received_item["BaseReceivedQuantity"] == 24, received_item
    assert received["Status"] == "RECEIVED", received
    print("PASS receive-unit-converts-to-base")

    status, stock = call(f"/products/{product['ID']}/stock")
    assert status == 200, stock
    assert stock["currentQuantity"] == 24, stock
    assert stock["batches"][0]["Quantity"] == 24, stock
    assert abs(stock["batches"][0]["UnitCost"] - (10 / 12)) < 0.0001, stock
    print("PASS base-stock-and-batch-cost")
finally:
    request(f"{kc}/admin/realms/{realm}/users/{admin_id}", "DELETE", headers=admin_headers)

print("UOM_ACCEPTANCE=PASS")
PY
