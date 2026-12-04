#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
export ROOT_DIR
cd "$ROOT_DIR"

for required in KEYCLOAK_DB_PASSWORD KEYCLOAK_ADMIN_PASSWORD KEYCLOAK_BACKEND_CLIENT_SECRET KEYCLOAK_PROVISIONER_CLIENT_SECRET KEYCLOAK_AI_CLIENT_SECRET; do
	if [ -z "${!required:-}" ]; then
		echo "missing required environment variable: $required" >&2
		exit 2
	fi
done

APP_DB="${APP_DB:-inventory_db_phase3_acc}"
RESTORE_DB="${RESTORE_DB:-inventory_db_phase3_restore}"
DB_USER="${POSTGRES_USER:-user}"
DB_PASSWORD="${POSTGRES_PASSWORD:-password}"
DB_HOST="${POSTGRES_HOST:-localhost}"
DB_PORT="${POSTGRES_PORT:-5432}"
DSN="postgres://${DB_USER}:${DB_PASSWORD}@${DB_HOST}:${DB_PORT}/${APP_DB}?sslmode=disable"
DUMP_FILE="$(mktemp -t quantify-phase3-pre-cutover.XXXXXX.dump)"
MOCK_RESET_LOG="$(mktemp -t quantify-phase3-reset.XXXXXX.log)"
EVIDENCE_DIR="$ROOT_DIR/docs/phase-3-evidence"
mkdir -p "$EVIDENCE_DIR"

cleanup_data() {
	docker compose exec -T db psql -U "$DB_USER" -d postgres -c "DROP DATABASE IF EXISTS $APP_DB;" >/dev/null 2>&1 || true
	docker compose exec -T db psql -U "$DB_USER" -d postgres -c "DROP DATABASE IF EXISTS $RESTORE_DB;" >/dev/null 2>&1 || true
	python3 - <<'PY' 2>/dev/null || true
import json
import os
import urllib.error
import urllib.parse
import urllib.request

realm = "quantify"
request = urllib.request.Request(
    "http://localhost:8081/realms/master/protocol/openid-connect/token",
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
    token = json.loads(response.read())["access_token"]
headers = {"Authorization": "Bearer " + token}
listing = urllib.request.Request(
    f"http://localhost:8081/admin/realms/{realm}/users?search=phase3-&max=100",
    headers=headers,
)
with urllib.request.urlopen(listing) as response:
    users = json.loads(response.read())
for user in users:
    if user["username"].startswith("phase3-"):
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
	if [ -n "${MOCK_PID:-}" ]; then
		kill "$MOCK_PID" >/dev/null 2>&1 || true
	fi
	cleanup_data
	rm -f "$DUMP_FILE" "$MOCK_RESET_LOG"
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

echo "=== starting Phase 3 acceptance stack ==="
docker compose up -d db keycloak-db >/dev/null
for _ in $(seq 1 60); do
	docker compose exec -T db pg_isready -U "$DB_USER" >/dev/null 2>&1 && break
	sleep 1
done
docker compose up -d --force-recreate keycloak >/dev/null
wait_url "http://localhost:9005/health/ready" 200
docker compose up -d --force-recreate keycloak-bootstrap >/dev/null
wait_exit_zero keycloak-bootstrap
cleanup_data

echo "=== creating disposable database and applying migrations ==="
docker compose exec -T db psql -U "$DB_USER" -d postgres -c "DROP DATABASE IF EXISTS $APP_DB;" >/dev/null
docker compose exec -T db psql -U "$DB_USER" -d postgres -c "CREATE DATABASE $APP_DB;" >/dev/null
(
	cd backend
	DATABASE_URL="$DSN" go run ./cmd/migrator -cmd up
)

echo "=== seeding legacy local users ==="
docker compose exec -T db psql -U "$DB_USER" -d "$APP_DB" -v ON_ERROR_STOP=1 >/dev/null <<'SQL'
INSERT INTO roles (created_at, updated_at, name, is_system)
VALUES (NOW(), NOW(), 'Custom', false)
ON CONFLICT (name) DO NOTHING;
INSERT INTO users (created_at, updated_at, username, password, role_id, is_active, email, phone_number, first_name, last_name, role, identity_provider, email_verified)
SELECT NOW(), NOW(), 'phase3-admin', 'legacy-disabled', id, true, 'phase3-admin@example.test', '3100000001', 'Phase', 'Admin', 'Admin', 'keycloak', false FROM roles WHERE name = 'Admin';
INSERT INTO users (created_at, updated_at, username, password, role_id, is_active, email, phone_number, first_name, last_name, role, identity_provider, email_verified)
SELECT NOW(), NOW(), 'phase3-staff', 'legacy-disabled', id, true, 'phase3-staff@example.test', '3100000002', 'Phase', 'Staff', 'Staff', 'keycloak', false FROM roles WHERE name = 'Staff';
INSERT INTO users (created_at, updated_at, username, password, role_id, is_active, email, phone_number, first_name, last_name, role, identity_provider, email_verified)
SELECT NOW(), NOW(), 'phase3-customer', 'legacy-disabled', id, true, 'phase3-customer@example.test', '3100000003', 'Phase', 'Customer', 'Customer', 'keycloak', false FROM roles WHERE name = 'Customer';
INSERT INTO users (created_at, updated_at, username, password, role_id, is_active, email, phone_number, first_name, last_name, role, identity_provider, email_verified)
SELECT NOW(), NOW(), 'phase3-linked', 'legacy-disabled', id, true, 'phase3-linked@example.test', '3100000004', 'Phase', 'Linked', 'Staff', 'keycloak', false FROM roles WHERE name = 'Staff';
INSERT INTO users (created_at, updated_at, username, password, role_id, is_active, email, phone_number, first_name, last_name, role, identity_provider, email_verified)
SELECT NOW(), NOW(), 'phase3-missing-email', 'legacy-disabled', id, false, '', '3100000005', 'Phase', 'Missing', 'Staff', 'keycloak', false FROM roles WHERE name = 'Staff';
INSERT INTO users (created_at, updated_at, username, password, role_id, is_active, email, phone_number, first_name, last_name, role, identity_provider, email_verified)
SELECT NOW(), NOW(), 'phase3-invalid-email', 'legacy-disabled', id, false, 'not-an-email', '3100000006', 'Phase', 'Invalid', 'Staff', 'keycloak', false FROM roles WHERE name = 'Staff';
INSERT INTO users (created_at, updated_at, username, password, role_id, is_active, email, phone_number, first_name, last_name, role, identity_provider, email_verified)
SELECT NOW(), NOW(), 'phase3-custom-role', 'legacy-disabled', id, false, 'phase3-custom@example.test', '3100000007', 'Phase', 'Custom', 'Custom', 'keycloak', false FROM roles WHERE name = 'Custom';
INSERT INTO users (created_at, updated_at, username, password, role_id, is_active, email, phone_number, first_name, last_name, role, identity_provider, email_verified)
SELECT NOW(), NOW(), 'ai-agent', 'legacy-disabled', id, true, 'ai-agent@quantify.com', '3100000008', 'AI', 'Agent', 'Admin', 'keycloak', false FROM roles WHERE name = 'Admin';
SQL

echo "=== creating pre-existing Keycloak identity for link path ==="
python3 - <<'PY'
import json
import os
import urllib.parse
import urllib.request

req = urllib.request.Request(
    "http://localhost:8081/realms/master/protocol/openid-connect/token",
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
    token = json.loads(response.read())["access_token"]
body = json.dumps({
    "username": "phase3-linked",
    "email": "phase3-linked@example.test",
    "firstName": "Phase",
    "lastName": "Linked",
    "enabled": True,
    "emailVerified": True,
    "requiredActions": [],
    "credentials": [{"type": "password", "value": "Phase3-OldPass-123!", "temporary": False}],
}).encode()
create = urllib.request.Request(
    "http://localhost:8081/admin/realms/quantify/users",
    data=body,
    method="POST",
    headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"},
)
with urllib.request.urlopen(create) as response:
    print(f"keycloak-linked-user={response.status}")

token_request = urllib.request.Request(
    "http://localhost:8081/realms/quantify/protocol/openid-connect/token",
    data=urllib.parse.urlencode({
        "grant_type": "password",
        "client_id": "quantify-backend",
        "client_secret": os.environ["KEYCLOAK_BACKEND_CLIENT_SECRET"],
        "username": "phase3-linked",
        "password": "Phase3-OldPass-123!",
        "scope": "openid",
    }).encode(),
    method="POST",
)
token_request.add_header("Content-Type", "application/x-www-form-urlencoded")
with urllib.request.urlopen(token_request) as response:
    print(f"pre-link-password={response.status}")
PY

echo "=== dry-run report ==="
(
	cd backend
	DATABASE_URL="$DSN" KEYCLOAK_URL=http://localhost:8081 KEYCLOAK_REALM=quantify \
		KEYCLOAK_PROVISIONER_CLIENT_ID=quantify-provisioner \
		KEYCLOAK_PROVISIONER_CLIENT_SECRET="$KEYCLOAK_PROVISIONER_CLIENT_SECRET" \
		go run ./cmd/keycloak-migrate -dry-run -report "$EVIDENCE_DIR/dry-run.csv"
)

echo "=== rollback snapshot and restore rehearsal ==="
docker compose exec -T db pg_dump -U "$DB_USER" -Fc "$APP_DB" > "$DUMP_FILE"
docker compose exec -T db psql -U "$DB_USER" -d postgres -c "DROP DATABASE IF EXISTS $RESTORE_DB;" >/dev/null
docker compose exec -T db psql -U "$DB_USER" -d postgres -c "CREATE DATABASE $RESTORE_DB;" >/dev/null
docker compose exec -T db pg_restore -U "$DB_USER" -d "$RESTORE_DB" --no-owner --no-privileges < "$DUMP_FILE"
RESTORED_USERS="$(docker compose exec -T db psql -U "$DB_USER" -d "$RESTORE_DB" -tAc 'SELECT count(*) FROM users;')"
RESTORED_SUBJECTS="$(docker compose exec -T db psql -U "$DB_USER" -d "$RESTORE_DB" -tAc "SELECT count(*) FROM users WHERE keycloak_sub IS NOT NULL AND keycloak_sub <> '';")"
RESTORED_VERSION="$(docker compose exec -T db psql -U "$DB_USER" -d "$RESTORE_DB" -tAc 'SELECT version FROM schema_migrations;')"
printf 'rollback-restore-users=%s rollback-restore-subjects=%s rollback-version=%s\n' "$RESTORED_USERS" "$RESTORED_SUBJECTS" "$RESTORED_VERSION"
if [ "$RESTORED_USERS" -ne 8 ] || [ "$RESTORED_SUBJECTS" -ne 0 ] || [ "$RESTORED_VERSION" != "13" ]; then
	echo "rollback rehearsal failed" >&2
	exit 1
fi

echo "=== starting app-owned reset mock ==="
python3 - "$MOCK_RESET_LOG" <<'PY' &
import http.server
import sys

log_path = sys.argv[1]


class Handler(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        length = int(self.headers.get("Content-Length", "0"))
        self.rfile.read(length)
        with open(log_path, "a", encoding="utf-8") as log:
            log.write(self.path + "\n")
        self.send_response(202)
        self.end_headers()
        self.wfile.write(b"{}")

    def do_GET(self):
        self.send_response(200)
        self.end_headers()

    def log_message(self, *args):
        pass


http.server.HTTPServer(("127.0.0.1", 8099), Handler).serve_forever()
PY
MOCK_PID=$!
wait_url "http://localhost:8099/health" 200

echo "=== live migration with app-owned reset requests ==="
LIVE_OUTPUT="$(
	cd backend
	DATABASE_URL="$DSN" KEYCLOAK_URL=http://localhost:8081 KEYCLOAK_REALM=quantify \
		KEYCLOAK_PROVISIONER_CLIENT_ID=quantify-provisioner \
		KEYCLOAK_PROVISIONER_CLIENT_SECRET="$KEYCLOAK_PROVISIONER_CLIENT_SECRET" \
		go run ./cmd/keycloak-migrate -send-app-resets -app-api-url http://localhost:8099/api/v1 -reset-delay 0 -require-complete -report "$EVIDENCE_DIR/live.csv" 2>&1
)"
printf '%s\n' "$LIVE_OUTPUT"
if ! grep -q 'reset_requests=4 reset_failures=0' <<<"$LIVE_OUTPUT"; then
	echo "app-owned reset request count failed" >&2
	exit 1
fi

echo "=== verifying migrated state ==="
ACTIVE_INCOMPLETE="$(docker compose exec -T db psql -U "$DB_USER" -d "$APP_DB" -tAc "SELECT count(*) FROM users WHERE deleted_at IS NULL AND is_active = true AND username <> 'ai-agent' AND (keycloak_sub IS NULL OR keycloak_sub = '');")"
LINKED_ACTIVE="$(docker compose exec -T db psql -U "$DB_USER" -d "$APP_DB" -tAc "SELECT count(*) FROM users WHERE deleted_at IS NULL AND is_active = true AND username <> 'ai-agent' AND keycloak_sub IS NOT NULL AND keycloak_sub <> '';")"
AI_SUBJECT="$(docker compose exec -T db psql -U "$DB_USER" -d "$APP_DB" -tAc "SELECT coalesce(keycloak_sub, '') FROM users WHERE username = 'ai-agent';")"
printf 'active-incomplete=%s active-linked=%s ai-subject=%s\n' "$ACTIVE_INCOMPLETE" "$LINKED_ACTIVE" "$AI_SUBJECT"
if [ "$ACTIVE_INCOMPLETE" -ne 0 ] || [ "$LINKED_ACTIVE" -ne 4 ] || [ -n "$AI_SUBJECT" ]; then
	echo "migrated state verification failed" >&2
	exit 1
fi

RESET_REQUESTS="$(wc -l < "$MOCK_RESET_LOG" | tr -d ' ')"
printf 'app-reset-requests=%s\n' "$RESET_REQUESTS"
if [ "$RESET_REQUESTS" -ne 4 ]; then
	echo "expected four app-owned reset requests" >&2
	exit 1
fi

python3 - <<'PY'
import os
import sys
import urllib.error
import urllib.parse
import urllib.request

request = urllib.request.Request(
    "http://localhost:8081/realms/quantify/protocol/openid-connect/token",
    data=urllib.parse.urlencode({
        "grant_type": "password",
        "client_id": "quantify-backend",
        "client_secret": os.environ["KEYCLOAK_BACKEND_CLIENT_SECRET"],
        "username": "phase3-linked",
        "password": "Phase3-OldPass-123!",
        "scope": "openid",
    }).encode(),
    method="POST",
)
request.add_header("Content-Type", "application/x-www-form-urlencoded")
try:
    with urllib.request.urlopen(request) as response:
        print(f"post-link-password={response.status}")
        sys.exit(1)
except urllib.error.HTTPError as error:
    print(f"post-link-password={error.code}")
    if error.code < 400 or error.code >= 500:
        sys.exit(1)
PY

echo "=== idempotency rerun ==="
(
	cd backend
	DATABASE_URL="$DSN" KEYCLOAK_URL=http://localhost:8081 KEYCLOAK_REALM=quantify \
		KEYCLOAK_PROVISIONER_CLIENT_ID=quantify-provisioner \
		KEYCLOAK_PROVISIONER_CLIENT_SECRET="$KEYCLOAK_PROVISIONER_CLIENT_SECRET" \
		go run ./cmd/keycloak-migrate -report "$EVIDENCE_DIR/rerun.csv"
)

echo "=== no-public-legacy-login gate ==="
(
	cd backend
	go test ./internal/router -run TestLegacyAuthRoutesAreNotRoutedInKeycloakMode -count=1
)

echo "=== Phase 3 acceptance passed ==="
echo "acceptance-exit=0"
