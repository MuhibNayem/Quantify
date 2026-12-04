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

command -v ab >/dev/null || { echo "apachebench (ab) is required" >&2; exit 2; }

BASE_URL="${BASE_URL:-http://localhost:8080}"
COOKIE_FILE="$(mktemp -t quantify-load-cookie.XXXXXX)"
LOAD_USERNAME="${LOAD_USERNAME:-phase11-load-$(date +%s)-$$}"
export LOAD_USERNAME

cleanup() {
	rm -f "$COOKIE_FILE"
	if command -v docker >/dev/null && docker compose ps db >/dev/null 2>&1; then
		docker compose exec -T db psql -U "${POSTGRES_USER:-user}" -d "${POSTGRES_DB:-inventory_db}" \
			-c "DELETE FROM users WHERE username = '$LOAD_USERNAME';" >/dev/null 2>&1 || true
	fi
	KEYCLOAK_ADMIN_PASSWORD="$KEYCLOAK_ADMIN_PASSWORD" LOAD_USERNAME="$LOAD_USERNAME" python3 - <<'PY' >/dev/null 2>&1 || true
import json, os, urllib.parse, urllib.request

kc = "http://localhost:8081"
realm = "quantify"
username = os.environ["LOAD_USERNAME"]
req = urllib.request.Request(
    f"{kc}/realms/master/protocol/openid-connect/token",
    data=urllib.parse.urlencode({
        "client_id": "admin-cli",
        "username": "admin",
        "password": os.environ["KEYCLOAK_ADMIN_PASSWORD"],
        "grant_type": "password",
    }).encode(),
    method="POST",
)
req.add_header("Content-Type", "application/x-www-form-urlencoded")
with urllib.request.urlopen(req) as response:
    token = json.load(response)["access_token"]
headers = {"Authorization": "Bearer " + token}
with urllib.request.urlopen(urllib.request.Request(
    f"{kc}/admin/realms/{realm}/users?username={urllib.parse.quote(username)}&exact=true",
    headers=headers,
)) as response:
    users = json.load(response)
for user in users:
    with urllib.request.urlopen(urllib.request.Request(
        f"{kc}/admin/realms/{realm}/users/{user['id']}", method="DELETE", headers=headers
    )):
        pass
PY
}
trap cleanup EXIT

curl -fsS "${BASE_URL}/ready" >/dev/null
curl -fsS "${KEYCLOAK_HEALTH_URL:-http://localhost:9005}/health/ready" >/dev/null

COOKIE="$(python3 - <<'PY'
import http.cookiejar
import json
import os
import urllib.error
import urllib.parse
import urllib.request

kc = "http://localhost:8081"
realm = "quantify"
api = "http://localhost:8080/api/v1"
username = os.environ["LOAD_USERNAME"]
password = "Phase11-Load-Pass-123!"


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
        "lastName": "Eleven",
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
login_body = json.dumps({"identifier": username, "password": password}).encode()
login_req = urllib.request.Request(f"{api}/auth/login", data=login_body, method="POST")
login_req.add_header("Content-Type", "application/json")
with opener.open(login_req) as response:
    assert response.status == 200
print("; ".join(f"{cookie.name}={cookie.value}" for cookie in jar))
PY
)"

printf '%s' "$COOKIE" > "$COOKIE_FILE"

run_ab() {
	local name="$1" url="$2" requests="$3" concurrency="$4"
	local out="docs/phase-11-evidence/ab-${name}.log"
	ab -q -k -n "$requests" -c "$concurrency" -H "Cookie: $COOKIE" "$BASE_URL$url" > "$out"
	local p95 failed rps
	p95="$(awk '$1=="95%" {print $2; exit}' "$out")"
	failed="$(awk '/Failed requests:/ {print $3; exit}' "$out")"
	rps="$(awk '/Requests per second:/ {print $4; exit}' "$out")"
	printf 'LOAD name=%s p95_ms=%s failed=%s rps=%s\n' "$name" "$p95" "$failed" "$rps"
	if [ -z "$p95" ] || [ "${failed:-1}" != "0" ]; then
		return 1
	fi
	awk -v value="$p95" 'BEGIN { exit !(value < 500) }'
}

run_ab ready /ready 5000 50
run_ab pos-products '/api/v1/sales/products?limit=50&status=IN_STOCK' 1000 25
echo "LOAD_TEST=PASS"
