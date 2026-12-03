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
admin_username = "phase6-admin-" + secrets.token_hex(3)
admin_password = "Phase6-Admin-Pass-123!"
status, body = request(
    f"{kc}/admin/realms/{realm}/users",
    "POST",
    {
        "username": admin_username,
        "email": admin_username + "@example.test",
        "firstName": "Phase",
        "lastName": "Six",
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
    status, category = call("/categories", {"name": "Phase6 Category " + suffix}, "POST", csrf)
    assert status == 201, category
    status, subcategory = call(f"/categories/{category['ID']}/sub-categories", {"name": "Phase6 Sub " + suffix}, "POST", csrf)
    assert status == 201, subcategory
    status, supplier = call("/suppliers", {"name": "Phase6 Supplier " + suffix}, "POST", csrf)
    assert status == 201, supplier
    status, location = call("/locations", {"name": "Phase6 Location " + suffix}, "POST", csrf)
    assert status == 201, location
    status, product = call(
        "/products",
        {
            "sku": "PHASE6-" + suffix,
            "name": "Phase6 Product",
            "categoryId": category["ID"],
            "subCategoryId": subcategory["ID"],
            "supplierId": supplier["ID"],
            "locationId": location["ID"],
            "purchasePrice": 5,
            "sellingPrice": 20,
        },
        "POST",
        csrf,
    )
    assert status == 201, product
    status, batch = call(f"/products/{product['ID']}/stock/batches", {"quantity": 100, "batchNumber": "PHASE6-" + suffix}, "POST", csrf)
    assert status == 201, batch
    status, customer = call(
        "/crm/customers",
        {
            "username": "phase6-customer-" + suffix,
            "firstName": "Phase",
            "lastName": "Customer",
            "email": "phase6-" + suffix + "@example.test",
            "phoneNumber": "3300" + suffix,
        },
        "POST",
        csrf,
    )
    assert status == 201, customer
    status, customer = call(f"/users/{customer['ID']}/approve", {}, "PUT", csrf)
    assert status == 200, customer

    status, book = call(
        "/pricing/books",
        {"code": "PHASE6-" + suffix, "name": "Phase6 Contract", "currency": "USD", "priority": 10, "isActive": True},
        "POST",
        csrf,
    )
    assert status == 201, book
    for minimum, price in ((1, 7.5), (3, 6.0)):
        status, rule = call(
            f"/pricing/books/{book['ID']}/rules",
            {"productId": product["ID"], "minQuantity": minimum, "price": price, "priority": 10, "isActive": True},
            "POST",
            csrf,
        )
        assert status == 201, rule
    status, assignment = call(
        f"/pricing/customers/{customer['ID']}/books",
        {"priceBookId": book["ID"], "priority": 10, "isActive": True},
        "POST",
        csrf,
    )
    assert status == 201, assignment

    status, quote = call(
        "/pricing/quote",
        {"customerId": customer["ID"], "currency": "USD", "items": [{"productId": product["ID"], "quantity": 3}]},
        "POST",
        csrf,
    )
    assert status == 200, quote
    line = quote["items"][0]
    assert line["unitPrice"] == 6.0, line
    assert line["catalogUnitPrice"] == 20.0, line
    assert line["source"] == "price_book", line
    print("PASS quantity-tier-price-quote")
    print("PASS catalog-price-preserved")

    status, direct = call(
        f"/pricing/customers/{customer['ID']}/prices",
        {"productId": product["ID"], "minQuantity": 5, "price": 5.0, "priority": 20, "isActive": True},
        "POST",
        csrf,
    )
    assert status == 201, direct
    status, direct_quote = call(
        "/pricing/quote",
        {"customerId": customer["ID"], "currency": "USD", "items": [{"productId": product["ID"], "quantity": 5}]},
        "POST",
        csrf,
    )
    assert status == 200, direct_quote
    direct_line = direct_quote["items"][0]
    assert direct_line["unitPrice"] == 5.0, direct_line
    assert direct_line["source"] == "customer_price", direct_line
    print("PASS negotiated-customer-price")

    status, checkout = call(
        "/sales/checkout",
        {"items": [{"productId": product["ID"], "quantity": 3}], "customerId": customer["ID"], "paymentMethod": "cash"},
        "POST",
        csrf,
    )
    assert status == 201, checkout
    status, orders = call("/sales/orders")
    assert status == 200, orders
    matching = [order for order in orders.get("orders", []) if order.get("CustomerID") == customer["ID"]]
    assert matching, orders
    order = matching[0]
    item = order["OrderItems"][0]
    assert item["UnitPrice"] == 6.0, item
    assert item["CatalogUnitPrice"] == 20.0, item
    assert item["PriceSource"] == "price_book", item
    assert order["Subtotal"] == 18.0, order
    print("PASS contract-price-at-checkout")
    print("PASS order-item-price-provenance")
finally:
    request(f"{kc}/admin/realms/{realm}/users/{admin_id}", "DELETE", headers=admin_headers)

print("PRICING_ACCEPTANCE=PASS")
PY
