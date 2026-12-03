#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

required=(KEYCLOAK_DB_PASSWORD KEYCLOAK_ADMIN_PASSWORD)
for name in "${required[@]}"; do
	if [ -z "${!name:-}" ]; then
		echo "missing required environment variable: $name" >&2
		exit 2
	fi
done

DB_USER="${KEYCLOAK_DB_USER:-keycloak}"
SOURCE_DB="${KEYCLOAK_DB_NAME:-keycloak}"
RESTORE_DB="keycloak_restore_check"
DUMP_FILE="$(mktemp -t quantify-keycloak.XXXXXX.dump)"

cleanup() {
	docker compose exec -T keycloak-db psql -U "$DB_USER" -d postgres -c "DROP DATABASE IF EXISTS $RESTORE_DB;" >/dev/null 2>&1 || true
	rm -f "$DUMP_FILE"
	docker compose stop keycloak-db >/dev/null 2>&1 || true
}
trap cleanup EXIT

docker compose up -d keycloak-db >/dev/null
for _ in $(seq 1 60); do
	docker compose exec -T keycloak-db pg_isready -U "$DB_USER" -d "$SOURCE_DB" >/dev/null 2>&1 && break
	sleep 1
done

SOURCE_REALMS="$(docker compose exec -T keycloak-db psql -U "$DB_USER" -d "$SOURCE_DB" -tAc 'SELECT count(*) FROM realm;')"
SOURCE_USERS="$(docker compose exec -T keycloak-db psql -U "$DB_USER" -d "$SOURCE_DB" -tAc 'SELECT count(*) FROM user_entity;')"

docker compose exec -T keycloak-db pg_dump -U "$DB_USER" -d "$SOURCE_DB" -Fc > "$DUMP_FILE"
docker compose exec -T keycloak-db psql -U "$DB_USER" -d postgres -c "DROP DATABASE IF EXISTS $RESTORE_DB;" >/dev/null
docker compose exec -T keycloak-db psql -U "$DB_USER" -d postgres -c "CREATE DATABASE $RESTORE_DB;" >/dev/null
docker compose exec -T keycloak-db pg_restore -U "$DB_USER" -d "$RESTORE_DB" --no-owner --no-privileges < "$DUMP_FILE"

RESTORED_REALMS="$(docker compose exec -T keycloak-db psql -U "$DB_USER" -d "$RESTORE_DB" -tAc 'SELECT count(*) FROM realm;')"
RESTORED_USERS="$(docker compose exec -T keycloak-db psql -U "$DB_USER" -d "$RESTORE_DB" -tAc 'SELECT count(*) FROM user_entity;')"

printf 'keycloak-source-realms=%s keycloak-restored-realms=%s\n' "$SOURCE_REALMS" "$RESTORED_REALMS"
printf 'keycloak-source-users=%s keycloak-restored-users=%s\n' "$SOURCE_USERS" "$RESTORED_USERS"
if [ "$SOURCE_REALMS" != "$RESTORED_REALMS" ] || [ "$SOURCE_USERS" != "$RESTORED_USERS" ]; then
	echo "Keycloak backup/restore verification failed" >&2
	exit 1
fi
echo "KEYCLOAK_BACKUP_RESTORE=PASS"
