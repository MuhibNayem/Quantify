#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

for name in KEYCLOAK_DB_PASSWORD KEYCLOAK_ADMIN_PASSWORD; do
	if [ -z "${!name:-}" ]; then
		echo "missing required environment variable: $name" >&2
		exit 2
	fi
done

curl -fsS http://localhost:8080/ready >/dev/null
curl -fsS "${KEYCLOAK_HEALTH_URL:-http://localhost:9005/health/ready}" >/dev/null

python3 - <<'PY'
import base64
import hashlib
import hmac
import http.cookiejar
import json
import os
import secrets
import struct
import time
import urllib.error
import urllib.parse
import urllib.request

api = "http://localhost:8080/api/v1"
kc = "http://localhost:8081"
realm = "quantify"
username = "phase5-mfa-" + secrets.token_hex(3)
password = "Phase5-MFA-Pass-123!"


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
status, body = request(
    f"{kc}/admin/realms/{realm}/users",
    "POST",
    {
        "username": username,
        "email": username + "@example.test",
        "firstName": "Phase",
        "lastName": "Five",
        "enabled": True,
        "emailVerified": True,
        "requiredActions": [],
        "credentials": [{"type": "password", "value": password, "temporary": False}],
    },
    admin_headers,
)
assert status == 201, body
status, body = request(f"{kc}/admin/realms/{realm}/users?username={urllib.parse.quote(username)}&exact=true", headers=admin_headers)
user_id = json.loads(body)[0]["id"]
status, body = request(f"{kc}/admin/realms/{realm}/roles/Admin", headers=admin_headers)
role = json.loads(body)
status, body = request(
    f"{kc}/admin/realms/{realm}/users/{user_id}/role-mappings/realm",
    "POST",
    [{"id": role["id"], "name": role["name"]}],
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
    status, login = call("/auth/login", {"identifier": username, "password": password}, "POST")
    assert status == 200 and login.get("mfaSetupRequired") is True, login
    print("PASS privileged-login-requires-mfa-setup")
    csrf = login["csrfToken"]

    status, _ = call("/users/me")
    assert status == 200, status
    print("PASS pending-session-identity-allowed")

    status, _ = call("/products")
    assert status == 403, status
    print("PASS pending-session-business-denied")

    status, setup = call("/auth/mfa/setup", {}, "POST", csrf)
    assert status == 200 and setup.get("secret"), setup
    print("PASS app-owned-mfa-setup")

    secret = setup["secret"]
    key = base64.b32decode(secret + "=" * (-len(secret) % 8))
    counter = int(time.time()) // 30
    digest = hmac.new(key, struct.pack(">Q", counter), hashlib.sha1).digest()
    offset = digest[-1] & 15
    code = str((struct.unpack(">I", digest[offset:offset + 4])[0] & 0x7FFFFFFF) % 1000000).zfill(6)
    status, enabled = call("/auth/mfa/enable", {"code": code}, "POST", csrf)
    assert status == 200 and enabled.get("enabled") is True, enabled
    print("PASS app-owned-mfa-enrollment")

    status, _ = call("/products")
    assert status == 200, status
    print("PASS privileged-session-unlocked")
finally:
    request(f"{kc}/admin/realms/{realm}/users/{user_id}", "DELETE", headers=admin_headers)

print("MFA_ACCEPTANCE=PASS")
PY

docker compose exec -T db psql -U user -d inventory_db -c "DELETE FROM user_mfa WHERE user_id IN (SELECT id FROM users WHERE username LIKE 'phase5-mfa-%'); DELETE FROM loyalty_accounts WHERE user_id IN (SELECT id FROM users WHERE username LIKE 'phase5-mfa-%'); DELETE FROM users WHERE username LIKE 'phase5-mfa-%';" >/dev/null
