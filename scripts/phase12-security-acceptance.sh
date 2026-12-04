#!/usr/bin/env bash
# Local Phase 12 acceptance for encrypted PII, encrypted exact lookup, and the
# deactivated-user retention boundary. Requires a running local Keycloak and
# backend; all fixtures are removed on exit.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

required=(KEYCLOAK_ADMIN_PASSWORD KEYCLOAK_DB_PASSWORD KEYCLOAK_BACKEND_CLIENT_SECRET KEYCLOAK_PROVISIONER_CLIENT_SECRET KEYCLOAK_AI_CLIENT_SECRET)
for name in "${required[@]}"; do
	if [ -z "${!name:-}" ]; then
		echo "missing required environment variable: $name" >&2
		exit 2
	fi
done

python3 - <<'PY'
import http.cookiejar
import json
import os
import secrets
import subprocess
import urllib.error
import urllib.parse
import urllib.request

KC = "http://localhost:8081"
API = "http://localhost:8080/api/v1"
REALM = "quantify"
PREFIX = "phase12-acceptance-"
admin_name = PREFIX + "admin-" + secrets.token_hex(3)
target_name = PREFIX + "target-" + secrets.token_hex(3)
customer_name = PREFIX + "customer-" + secrets.token_hex(3)
admin_password = secrets.token_urlsafe(24)


def call(url, method="GET", payload=None, headers=None, opener=None, form=False):
    data = None
    if payload is not None:
        data = urllib.parse.urlencode(payload).encode() if form else json.dumps(payload).encode()
    req = urllib.request.Request(url, data=data, method=method)
    if payload is not None:
        req.add_header("Content-Type", "application/x-www-form-urlencoded" if form else "application/json")
    for key, value in (headers or {}).items():
        req.add_header(key, value)
    try:
        fn = opener.open if opener else urllib.request.urlopen
        with fn(req) as response:
            body = response.read().decode()
            try:
                return response.status, json.loads(body) if body else None
            except json.JSONDecodeError:
                return response.status, body
    except urllib.error.HTTPError as error:
        body = error.read().decode()
        try:
            body = json.loads(body)
        except json.JSONDecodeError:
            pass
        return error.code, body


def sql(query, db="inventory_db"):
    result = subprocess.run(
        ["docker", "compose", "exec", "-T", "db", "psql", "-U", "user", "-d", db, "-tAc", query],
        capture_output=True, text=True,
    )
    if result.returncode != 0:
        raise RuntimeError(result.stderr)
    return result.stdout.strip()


def cleanup():
    sql(f"DELETE FROM audit_logs WHERE user_id IN (SELECT id FROM users WHERE username LIKE '{PREFIX}%' OR username LIKE 'deleted-user-%');")
    sql(f"DELETE FROM loyalty_accounts WHERE user_id IN (SELECT id FROM users WHERE username LIKE '{PREFIX}%' OR username LIKE 'deleted-user-%');")
    sql(f"DELETE FROM user_mfa WHERE user_id IN (SELECT id FROM users WHERE username LIKE '{PREFIX}%' OR username LIKE 'deleted-user-%');")
    sql(f"DELETE FROM user_notification_settings WHERE user_id IN (SELECT id FROM users WHERE username LIKE '{PREFIX}%' OR username LIKE 'deleted-user-%');")
    sql(f"DELETE FROM global_search_entries WHERE entity_type='user' AND entity_id IN (SELECT id FROM users WHERE username LIKE '{PREFIX}%' OR username LIKE 'deleted-user-%');")
    sql(f"DELETE FROM users WHERE username LIKE '{PREFIX}%' OR username LIKE 'deleted-user-%';")


def kc_admin_headers():
    status, body = call(
        f"{KC}/realms/master/protocol/openid-connect/token", "POST",
        {"client_id": "admin-cli", "username": "admin", "password": os.environ["KEYCLOAK_ADMIN_PASSWORD"], "grant_type": "password"},
        form=True,
    )
    assert status == 200, (status, body)
    return {"Authorization": "Bearer " + body["access_token"], "Content-Type": "application/json"}


def kc_delete_users(headers, prefix):
    with urllib.request.urlopen(urllib.request.Request(f"{KC}/admin/realms/{REALM}/users?search={urllib.parse.quote(prefix)}&max=100", headers=headers)) as response:
        users = json.load(response)
    for user in users:
        with urllib.request.urlopen(urllib.request.Request(f"{KC}/admin/realms/{REALM}/users/{user['id']}", method="DELETE", headers=headers)):
            pass


try:
    cleanup()
    adm = kc_admin_headers()
    kc_delete_users(adm, PREFIX)

    status, body = call(f"{KC}/admin/realms/{REALM}/users", "POST", {
        "username": admin_name,
        "email": admin_name + "@example.test",
        "firstName": "Phase", "lastName": "Twelve",
        "enabled": True, "emailVerified": True, "requiredActions": [],
        "credentials": [{"type": "password", "value": admin_password, "temporary": False}],
    }, adm)
    assert status in (201, 409), (status, body)
    status, users = call(f"{KC}/admin/realms/{REALM}/users?username={admin_name}&exact=true", headers=adm)
    admin_kc = users[0]["id"]
    status, role = call(f"{KC}/admin/realms/{REALM}/roles/Admin", headers=adm)
    call(f"{KC}/admin/realms/{REALM}/users/{admin_kc}/role-mappings/realm", "POST", [{"id": role["id"], "name": "Admin"}], adm)

    jar = http.cookiejar.CookieJar()
    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
    status, login = call(f"{API}/auth/login", "POST", {"identifier": admin_name, "password": admin_password}, opener=opener)
    assert status == 200, (status, login)
    print(f"admin_login status={status} email_plaintext={login['user']['Email']}")
    csrf = login["csrfToken"]
    auth = {"X-CSRF-Token": csrf}
    admin_id = login["user"]["ID"]

    status, reg = call(f"{API}/auth/register", "POST", {
        "username": target_name,
        "email": target_name + "@example.test",
        "password": "Phase12-Target-Pass-123!",
        "firstName": "Retention", "lastName": "Target",
        "phoneNumber": "555-0177", "address": "7 Retention Road", "role": "Staff",
    })
    assert status == 201, (status, reg)
    target_id = reg["user"]["ID"]
    raw = sql(f"SELECT (email LIKE 'v1:%')::text || '|' || (first_name LIKE 'v1:%')::text || '|' || (phone_number LIKE 'v1:%')::text FROM users WHERE id={target_id};")
    print(f"pii_at_rest user={target_id} email|name|phone={raw}")
    assert raw == "true|true|true"

    status, me = call(f"{API}/users/{target_id}", opener=opener)
    assert status == 200, (status, me)
    print(f"pii_read_back email={me['Email']} name={me['FirstName']} phone={me['PhoneNumber']}")
    assert me["Email"] == target_name + "@example.test"

    sql(f"UPDATE users SET is_active=false, deactivated_at=now()-interval '45 days' WHERE id={target_id};")
    status, retention_status = call(f"{API}/operations/retention/status", opener=opener)
    assert status == 200, (status, retention_status)
    print(f"retention_status={retention_status}")
    status, retention = call(f"{API}/operations/retention/run", "POST", headers=auth, opener=opener)
    assert status == 200 and retention["purged"] == 1, (status, retention)
    print(f"retention_run={retention}")
    post = sql(f"SELECT username || '|' || (email LIKE 'v1:%')::text || '|' || keycloak_sub || '|' || identity_provider || '|' || is_active::text FROM users WHERE id={target_id};")
    audit = sql(f"SELECT count(*) FROM audit_logs WHERE action='PII_PURGE' AND entity_id='{target_id}';")
    print(f"retention_result user={post} audit_rows={audit}")
    assert post == f"deleted-user-{target_id}|true||deleted|false", post
    assert audit == "1"

    email = customer_name + "@example.test"
    status, created = call(f"{API}/crm/customers", "POST", {
        "username": customer_name, "firstName": "Phase", "lastName": "Customer",
        "email": email, "phoneNumber": "555-0166",
    }, auth, opener)
    assert status in (200, 201), (status, created)
    customer_id = created["ID"]
    status, found = call(f"{API}/crm/customers/email/" + urllib.parse.quote(email), opener=opener)
    assert status == 200, (status, found)
    print(f"encrypted_email_lookup status={status} id={found['ID']} email={found['Email']}")
    assert found["ID"] == customer_id

    call(f"{API}/crm/customers/id/{customer_id}", "DELETE", headers=auth, opener=opener)
    call(f"{API}/users/{admin_id}", "DELETE", headers=auth, opener=opener)
    print("PII_RETENTION_ACCEPTANCE=PASS")
finally:
    try:
        cleanup()
        kc_delete_users(kc_admin_headers(), PREFIX)
    except Exception as cleanup_error:
        print(f"cleanup_warning={cleanup_error}")
PY
