#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

fail() {
	echo "FAIL: $*" >&2
	exit 1
}

matches="$(grep -RInE 'JWT_SECRET|REFRESH_TOKEN_SECRET|REFRESH_TOKEN_TTL|AUTH_PROVIDER|ValidateJWT|GenerateTokens|InitializeJWT' backend/internal backend/cmd --include='*.go' || true)"
if [ -n "$matches" ]; then
	echo "$matches" >&2
	fail "legacy auth symbols still exist"
fi
echo "PASS no legacy auth symbols in backend Go code"

[ ! -e backend/internal/auth/jwt.go ] || fail "backend/internal/auth/jwt.go still exists"
echo "PASS backend/internal/auth/jwt.go is absent"

if grep -q 'Password' backend/internal/domain/models.go; then
	fail "domain user still has a password field"
fi
echo "PASS domain models have no password field"

if ! grep -q '0014_drop_local_password' <(ls backend/internal/migrations/sql/0014_* 2>/dev/null); then
	fail "migration 0014 is missing"
fi
echo "PASS migration 0014 exists"

if docker inspect -f '{{.State.Running}}' quantify-db-1 2>/dev/null | grep -qx true; then
	version="$(docker exec quantify-db-1 psql -U user -d inventory_db -tAc 'SELECT version FROM schema_migrations;' | tr -d '[:space:]')"
	[ "$version" = "14" ] || fail "schema_migrations is $version, expected 14"
	echo "PASS schema_migrations=14"
	password_columns="$(docker exec quantify-db-1 psql -U user -d inventory_db -tAc "SELECT count(*) FROM information_schema.columns WHERE table_name='users' AND column_name='password';" | tr -d '[:space:]')"
	[ "$password_columns" = "0" ] || fail "users.password still exists"
	echo "PASS users.password column is absent"
fi

if docker inspect -f '{{.State.Running}}' quantify-keycloak-db-1 2>/dev/null | grep -qx true; then
	events="$(docker exec quantify-keycloak-db-1 psql -U keycloak -d keycloak -tAc "SELECT events_enabled, events_expiration, admin_events_enabled, admin_events_details_enabled FROM realm WHERE name='quantify';" | tr -d '[:space:]')"
	[ "$events" = "t|7776000|t|t" ] || fail "unexpected Keycloak event settings: $events"
	echo "PASS Keycloak user/admin events enabled with 90-day user retention"
fi

echo "PHASE5_LEGACY_GREP=PASS"
