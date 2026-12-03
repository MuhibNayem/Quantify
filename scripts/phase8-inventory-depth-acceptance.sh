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
admin_username = "phase8-admin-" + secrets.token_hex(3)
admin_password = "Phase8-Admin-Pass-123!"
status, body = request(
    f"{kc}/admin/realms/{realm}/users",
    "POST",
    {
        "username": admin_username,
        "email": admin_username + "@example.test",
        "firstName": "Phase",
        "lastName": "Eight",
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

    suffix = secrets.token_hex(3)
    status, category = call("/categories", {"name": "Phase8 Category " + suffix}, "POST", csrf)
    assert status == 201, category
    status, subcategory = call(f"/categories/{category['ID']}/sub-categories", {"name": "Phase8 Sub " + suffix}, "POST", csrf)
    assert status == 201, subcategory
    status, supplier = call("/suppliers", {"name": "Phase8 Supplier " + suffix}, "POST", csrf)
    assert status == 201, supplier
    status, location = call("/locations", {"name": "Phase8 Wire Shop " + suffix}, "POST", csrf)
    assert status == 201, location
    status, product = call(
        "/products",
        {
            "sku": "PHASE8-" + suffix,
            "name": "Phase8 Wire",
            "categoryId": category["ID"],
            "subCategoryId": subcategory["ID"],
            "supplierId": supplier["ID"],
            "locationId": location["ID"],
            "purchasePrice": 0.5,
            "sellingPrice": 1.0,
        },
        "POST",
        csrf,
    )
    assert status == 201, product
    status, coil = call(
        f"/products/{product['ID']}/stock/batches",
        {"quantity": 100, "batchNumber": "COIL-" + suffix},
        "POST",
        csrf,
    )
    assert status == 201, coil

    status, remnant = call(
        f"/inventory/batches/{coil['ID']}/split",
        {"quantity": 30, "batchNumber": "REMNANT-" + suffix, "reason": "wire cut"},
        "POST",
        csrf,
    )
    assert status == 201, remnant
    status, after_split = call(f"/products/{product['ID']}/stock")
    assert status == 200, after_split
    assert after_split["currentQuantity"] == 100, after_split
    assert len(after_split["batches"]) == 2, after_split
    print("PASS batch-split-preserves-total")

    status, stocktake = call(
        "/inventory/stocktakes",
        {"locationId": location["ID"], "notes": "Phase 8 cycle count"},
        "POST",
        csrf,
    )
    assert status == 201, stocktake
    assert stocktake["Status"] == "OPEN", stocktake
    lines = stocktake["Lines"]
    assert len(lines) == 2, stocktake
    counts = []
    target_variance = False
    for line in lines:
        counted = line["SystemQuantity"]
        if not target_variance:
            counted = counted - 5
            target_variance = True
        counts.append({"lineId": line["ID"], "countedQuantity": counted})
    status, counted = call(f"/inventory/stocktakes/{stocktake['ID']}/counts", {"counts": counts}, "PUT", csrf)
    assert status == 200, counted
    assert counted["Status"] == "COUNTING", counted
    print("PASS stocktake-count-saved")

    status, finalized = call(f"/inventory/stocktakes/{stocktake['ID']}/finalize", {}, "POST", csrf)
    assert status == 200, finalized
    assert finalized["Status"] == "FINALIZED", finalized
    assert finalized["FinalizedAt"] is not None, finalized
    status, after_count = call(f"/products/{product['ID']}/stock")
    assert status == 200, after_count
    assert after_count["currentQuantity"] == 95, after_count
    print("PASS stocktake-finalized-with-variance")

    status, history = call(f"/products/{product['ID']}/history")
    assert status == 200, history
    corrections = [row for row in history if row.get("ReasonCode") == "STOCK_TAKE_CORRECTION"]
    assert corrections, history
    assert corrections[0]["Type"] == "STOCK_OUT", corrections[0]
    assert corrections[0]["Quantity"] == 5, corrections[0]
    print("PASS stocktake-adjustment-audit")
finally:
    request(f"{kc}/admin/realms/{realm}/users/{admin_id}", "DELETE", headers=admin_headers)

print("INVENTORY_DEPTH_ACCEPTANCE=PASS")
PY
