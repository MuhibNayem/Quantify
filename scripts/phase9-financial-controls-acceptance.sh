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
import datetime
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
admin_username = "phase9-admin-" + secrets.token_hex(3)
admin_password = "Phase9-Admin-Pass-123!"
status, body = request(
    f"{kc}/admin/realms/{realm}/users",
    "POST",
    {
        "username": admin_username,
        "email": admin_username + "@example.test",
        "firstName": "Phase",
        "lastName": "Nine",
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

    status, accounts = call("/finance/accounts")
    assert status == 200, accounts
    by_code = {account["Code"]: account for account in accounts["accounts"]}
    cash = by_code.get("1000")
    revenue = by_code.get("4000")
    assert cash and revenue, by_code
    today = datetime.date.today()
    period_name = "Phase9 " + secrets.token_hex(2)

    status, period = call(
        "/finance/periods",
        {
            "name": period_name,
            "startDate": today.isoformat() + "T00:00:00Z",
            "endDate": today.isoformat() + "T00:00:00Z",
            "notes": "acceptance period",
        },
        "POST",
        csrf,
    )
    assert status == 201, period
    print("PASS accounting-period-created")

    def journal(reference):
        return call(
            "/finance/journal-entries",
            {
                "date": today.isoformat() + "T12:00:00Z",
                "reference": reference,
                "description": "Phase 9 control entry",
                "lines": [
                    {"accountId": cash["ID"], "debit": 10, "description": "Cash"},
                    {"accountId": revenue["ID"], "credit": 10, "description": "Revenue"},
                ],
            },
            "POST",
            csrf,
        )

    status, entry = journal("P9-OPEN-" + secrets.token_hex(2))
    assert status == 201, entry
    assert entry["SourceType"] == "MANUAL", entry
    print("PASS manual-journal-posted")

    status, closed = call(f"/finance/periods/{period['ID']}/close", {}, "POST", csrf)
    assert status == 200 and closed["Status"] == "CLOSED", closed
    print("PASS accounting-period-closed")

    status, blocked = journal("P9-BLOCKED-" + secrets.token_hex(2))
    assert status == 400, (status, blocked)
    assert "closed" in json.dumps(blocked).lower(), blocked
    print("PASS posting-blocked-in-closed-period")

    status, reopened = call(f"/finance/periods/{period['ID']}/reopen", {}, "POST", csrf)
    assert status == 200 and reopened["Status"] == "OPEN", reopened
    status, entry2 = journal("P9-REOPEN-" + secrets.token_hex(2))
    assert status == 201, entry2
    print("PASS posting-restored-after-reopen")

    status, feed = call("/finance/journal-entries?sourceType=MANUAL&limit=50")
    assert status == 200, feed
    assert feed["total"] >= 2, feed
    print("PASS journal-audit-feed")
finally:
    request(f"{kc}/admin/realms/{realm}/users/{admin_id}", "DELETE", headers=admin_headers)

print("FINANCIAL_CONTROLS_ACCEPTANCE=PASS")
PY
