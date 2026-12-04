#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export ROOT_DIR
cd "$ROOT_DIR"

for required in KEYCLOAK_DB_PASSWORD KEYCLOAK_ADMIN_PASSWORD KEYCLOAK_BACKEND_CLIENT_SECRET KEYCLOAK_PROVISIONER_CLIENT_SECRET KEYCLOAK_AI_CLIENT_SECRET SESSION_SECRET; do
	if [ -z "${!required:-}" ]; then
		echo "missing required environment variable: $required" >&2
		exit 2
	fi
done

export KEYCLOAK_HOSTNAME="${KEYCLOAK_HOSTNAME:-http://keycloak:8080}"
export OIDC_ISSUER_URL="${OIDC_ISSUER_URL:-http://keycloak:8080/realms/quantify}"
export OIDC_AUDIENCE="${OIDC_AUDIENCE:-quantify-api}"
export OIDC_CLIENT_ID="${OIDC_CLIENT_ID:-quantify-backend}"
export REDIS_PASSWORD="${REDIS_PASSWORD:-redispass}"
export POSTGRES_USER="${POSTGRES_USER:-user}"
export POSTGRES_DB="${POSTGRES_DB:-inventory_db}"

cleanup_data() {
	docker compose exec -T db psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" \
		-c "DELETE FROM loyalty_accounts WHERE user_id IN (SELECT id FROM users WHERE username LIKE 'phase2acc-%'); DELETE FROM users WHERE username LIKE 'phase2acc-%';" \
		>/dev/null 2>&1 || true
	python3 - <<'PY' 2>/dev/null || true
import json
import os
import urllib.error
import urllib.parse
import urllib.request

realm = "quantify"
request = urllib.request.Request(
    f"http://localhost:8081/realms/master/protocol/openid-connect/token",
    data=urllib.parse.urlencode({
        "client_id": "admin-cli",
        "username": "admin",
        "password": os.environ["KEYCLOAK_ADMIN_PASSWORD"],
        "grant_type": "password",
    }).encode(),
    method="POST",
)
request.add_header("Content-Type", "application/x-www-form-urlencoded")
with urllib.request.urlopen(request) as response:
    admin = json.loads(response.read())["access_token"]
headers = {"Authorization": "Bearer " + admin}
listing = urllib.request.Request(
    f"http://localhost:8081/admin/realms/{realm}/users?search=phase2acc-&max=100",
    headers=headers,
)
with urllib.request.urlopen(listing) as response:
    users = json.loads(response.read())
for user in users:
    if user["username"].startswith("phase2acc-"):
        delete = urllib.request.Request(
            f"http://localhost:8081/admin/realms/{realm}/users/{user['id']}",
            method="DELETE",
            headers=headers,
        )
        try:
            urllib.request.urlopen(delete)
        except urllib.error.HTTPError:
            pass
PY
}

cleanup() {
	local rc=$?
	cleanup_data
	if [ "${KEEP_STACK:-0}" != "1" ]; then
		docker compose down --remove-orphans >/dev/null 2>&1 || true
	fi
	exit "$rc"
}
trap cleanup EXIT

wait_url() {
	local url="$1" expected="$2" deadline=$((SECONDS + 240))
	while [ "$SECONDS" -lt "$deadline" ]; do
		local code
		code="$(curl -sS -o /dev/null -w '%{http_code}' "$url" 2>/dev/null || true)"
		if [ "$code" = "$expected" ]; then
			return 0
		fi
		sleep 2
	done
	echo "timed out waiting for $url" >&2
	return 1
}

wait_exit_zero() {
	local service="$1" deadline=$((SECONDS + 240))
	while [ "$SECONDS" -lt "$deadline" ]; do
		local container state
		container="$(docker compose ps -a -q "$service" 2>/dev/null || true)"
		if [ -n "$container" ]; then
			state="$(docker inspect -f '{{.State.Status}}:{{.State.ExitCode}}' "$container" 2>/dev/null || true)"
			if [ "$state" = "exited:0" ]; then
				return 0
			fi
			if [[ "$state" == exited:* ]]; then
				echo "$service failed with state $state" >&2
				docker compose logs --tail=80 "$service" >&2 || true
				return 1
			fi
		fi
		sleep 2
	done
	echo "timed out waiting for $service" >&2
	return 1
}

echo "=== starting Phase 2 acceptance stack ==="
docker compose up -d db keycloak-db redis1 redis2 redis3 rabbitmq minio >/dev/null
docker compose up -d redis-init migrator >/dev/null
wait_exit_zero redis-init
wait_exit_zero migrator
docker compose up -d --force-recreate keycloak >/dev/null
wait_url "http://localhost:9005/health/ready" 200
docker compose up -d --force-recreate keycloak-bootstrap >/dev/null
wait_exit_zero keycloak-bootstrap
docker compose up -d --force-recreate backend >/dev/null
wait_url "http://localhost:8080/ready" 200

for node in redis1 redis2 redis3; do
	keys="$(docker compose exec -T "$node" redis-cli -a "$REDIS_PASSWORD" --no-auth-warning --scan --pattern 'ratelimit:auth:*' 2>/dev/null || true)"
	for key in $keys; do
		docker compose exec -T "$node" redis-cli -a "$REDIS_PASSWORD" --no-auth-warning DEL "$key" </dev/null >/dev/null 2>&1 || true
	done
done

echo "=== running HTTP and session checks ==="
python3 - <<'PY'
import hashlib
import http.cookiejar
import json
import os
import secrets
import subprocess
import urllib.error
import urllib.parse
import urllib.request

api = "http://localhost:8080/api/v1"
kc = "http://localhost:8081"
realm = "quantify"
prefix = "phase2acc-"
failures = []
created_ids = []


def check(name, condition, detail=""):
    if condition:
        print(f"PASS {name}")
    else:
        print(f"FAIL {name}: {detail}")
        failures.append(name)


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
            return response.status, response.read()
    except urllib.error.HTTPError as exc:
        return exc.code, exc.read()


def json_request(*args, **kwargs):
    status, body = request(*args, **kwargs)
    try:
        return status, json.loads(body or b"{}")
    except json.JSONDecodeError:
        return status, body.decode(errors="replace")


def admin_token():
    status, body = json_request(
        f"{kc}/realms/master/protocol/openid-connect/token",
        "POST",
        {"client_id": "admin-cli", "username": "admin", "password": os.environ["KEYCLOAK_ADMIN_PASSWORD"], "grant_type": "password"},
        form=True,
    )
    check("keycloak-admin-token", status == 200, body)
    return body["access_token"]


def create_user(admin_headers, label, role):
    username = prefix + label + "-" + secrets.token_hex(3)
    email = username + "@example.test"
    password = "Phase2-Passw0rd-123!"
    status, body = json_request(
        f"{kc}/admin/realms/{realm}/users",
        "POST",
        {
            "username": username,
            "email": email,
            "firstName": "Phase",
            "lastName": "Two",
            "enabled": True,
            "emailVerified": True,
            "requiredActions": [],
            "credentials": [{"type": "password", "value": password, "temporary": False}],
        },
        admin_headers,
    )
    check(f"keycloak-create-{label}", status == 201, body)
    status, users = json_request(f"{kc}/admin/realms/{realm}/users?username={urllib.parse.quote(username)}&exact=true", headers=admin_headers)
    user_id = users[0]["id"]
    created_ids.append(user_id)
    status, role_body = json_request(f"{kc}/admin/realms/{realm}/roles/{role}", headers=admin_headers)
    check(f"keycloak-role-lookup-{label}", status == 200, role_body)
    status, body = request(
        f"{kc}/admin/realms/{realm}/users/{user_id}/role-mappings/realm",
        "POST",
        [{"id": role_body["id"], "name": role_body["name"]}],
        admin_headers,
    )
    check(f"keycloak-assign-{label}", status == 204, body)
    return username, email, password, user_id


def login(email, password):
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
        except urllib.error.HTTPError as exc:
            return exc.code, exc.read().decode(errors="replace")

    status, body = call("/auth/login", {"identifier": email, "password": password}, "POST")
    return status, body, call, jar


admin_headers = {"Authorization": "Bearer " + admin_token()}
admin_name, admin_email, admin_password, admin_id = create_user(admin_headers, "admin", "Admin")
staff_name, staff_email, staff_password, staff_id = create_user(admin_headers, "staff", "Staff")
bearer_name, bearer_email, bearer_password, bearer_id = create_user(admin_headers, "bearer", "Admin")

status, admin_login, admin_call, admin_jar = login(admin_email, admin_password)
check("app-owned-admin-login", status == 200, admin_login)
check("admin-role-mapping", status == 200 and admin_login.get("user", {}).get("Role", {}).get("Name") == "Admin", admin_login)
csrf = admin_login.get("csrfToken") if isinstance(admin_login, dict) else None
status, me = admin_call("/users/me")
check("session-users-me", status == 200 and me.get("user", {}).get("Username") == admin_name, me)

status, staff_login, _, _ = login(staff_email, staff_password)
check("app-owned-staff-login", status == 200, staff_login)
staff_local_id = staff_login.get("user", {}).get("ID") if isinstance(staff_login, dict) else None
check("staff-role-mapping", status == 200 and staff_login.get("user", {}).get("Role", {}).get("Name") == "Staff", staff_login)

status, body = admin_call(f"/users/{staff_local_id}/password", {"password": "Phase2-NewPassw0rd-456!"}, "PUT", csrf)
check("admin-password-reset", status == 200, body)
status, old_login, _, _ = login(staff_email, staff_password)
check("reset-revokes-old-password", status == 401, old_login)
status, new_login, _, _ = login(staff_email, "Phase2-NewPassw0rd-456!")
check("reset-accepts-new-password", status == 200, new_login)

status, token_body = json_request(
    f"{kc}/realms/{realm}/protocol/openid-connect/token",
    "POST",
    {"grant_type": "password", "client_id": "quantify-backend", "client_secret": os.environ["KEYCLOAK_BACKEND_CLIENT_SECRET"], "username": admin_email, "password": admin_password, "scope": "openid"},
    form=True,
)
check("keycloak-bearer-token", status == 200, token_body)
access_token = token_body.get("access_token") if isinstance(token_body, dict) else None
id_token = token_body.get("id_token") if isinstance(token_body, dict) else None
status, bearer_me = json_request(f"{api}/users/me", headers={"Authorization": "Bearer " + (access_token or "")})
check("bearer-access-token", status == 200 and bearer_me.get("user", {}).get("Role", {}).get("Name") == "Admin", bearer_me)
status, body = json_request(f"{api}/users/me", headers={"Authorization": "Bearer " + (id_token or "")})
check("id-token-not-api-credential", status == 401, body)

status, bearer_token_body = json_request(
    f"{kc}/realms/{realm}/protocol/openid-connect/token",
    "POST",
    {"grant_type": "password", "client_id": "quantify-backend", "client_secret": os.environ["KEYCLOAK_BACKEND_CLIENT_SECRET"], "username": bearer_email, "password": bearer_password, "scope": "openid"},
    form=True,
)
check("bearer-only-keycloak-token", status == 200, bearer_token_body)
status, bearer_only_me = json_request(f"{api}/users/me", headers={"Authorization": "Bearer " + (bearer_token_body.get("access_token", "") if isinstance(bearer_token_body, dict) else "")})
check(
    "bearer-only-jit-profile-and-role",
    status == 200
    and bearer_only_me.get("user", {}).get("Username") == bearer_name
    and bearer_only_me.get("user", {}).get("Email") == bearer_email
    and bearer_only_me.get("user", {}).get("Role", {}).get("Name") == "Admin",
    bearer_only_me,
)

status, body = json_request(f"{api}/users/login", "POST", {"username": admin_email, "password": admin_password})
check("legacy-route-absent", status == 404, body)

customer_name = prefix + "customer-" + secrets.token_hex(3)
status, customer = admin_call(
    "/crm/customers",
    {
        "username": customer_name,
        "email": customer_name + "@example.test",
        "firstName": "Phase",
        "lastName": "Customer",
        "phoneNumber": "017" + str(secrets.randbelow(100000000)).zfill(8),
    },
    "POST",
    csrf,
)
check("customer-provisioning-without-password", status == 201 and customer.get("Role", {}).get("Name") == "Customer", customer)
if status == 201:
    status, body = admin_call(f"/crm/customers/id/{customer['ID']}", method="DELETE", csrf=csrf)
    check("customer-deletion", status == 200, body)

session_cookie = None
for cookie in admin_jar:
    if cookie.name in ("quantify_session", "__Host-quantify_session"):
        session_cookie = cookie.value
check("session-cookie-present", session_cookie is not None, "no session cookie")
if session_cookie:
    session_key = "opaque_session:" + hashlib.sha256(session_cookie.encode()).hexdigest()
    encrypted = subprocess.run(
        ["docker", "compose", "exec", "-T", "redis1", "redis-cli", "-c", "-a", os.environ["REDIS_PASSWORD"], "--no-auth-warning", "GET", session_key],
        cwd=os.environ["ROOT_DIR"],
        capture_output=True,
        text=True,
        check=False,
    ).stdout.strip()
    check("session-encrypted-at-rest", encrypted.startswith("v1:") and "userId" not in encrypted and "role" not in encrypted, encrypted[:16])

for user_id in created_ids:
    request(f"{kc}/admin/realms/{realm}/users/{user_id}", "DELETE", headers=admin_headers)

if failures:
    print("SUMMARY FAIL " + ",".join(failures))
    raise SystemExit(1)
print("SUMMARY PASS phase2-live-acceptance")
PY

echo "=== Phase 2 acceptance passed ==="
