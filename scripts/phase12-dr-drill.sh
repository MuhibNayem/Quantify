#!/usr/bin/env bash
# Local disaster-recovery drill: dump and restore the application DB, Keycloak
# DB, and MinIO bucket into disposable targets, then verify content and record
# RTO/RPO. It never touches a customer or production environment.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

required=(
	KEYCLOAK_DB_PASSWORD KEYCLOAK_ADMIN_PASSWORD
	KEYCLOAK_BACKEND_CLIENT_SECRET KEYCLOAK_PROVISIONER_CLIENT_SECRET
	KEYCLOAK_AI_CLIENT_SECRET
)
for name in "${required[@]}"; do
	if [ -z "${!name:-}" ]; then
		echo "missing required environment variable: $name" >&2
		exit 2
	fi
done

DB_USER="${POSTGRES_USER:-user}"
DB_NAME="${POSTGRES_DB:-inventory_db}"
KC_USER="${KEYCLOAK_DB_USER:-keycloak}"
KC_NAME="${KEYCLOAK_DB_NAME:-keycloak}"
APP_RESTORE_DB="inventory_db_dr_restore"
KC_RESTORE_DB="keycloak_dr_restore"
MINIO_BUCKET="${MINIO_BUCKET_NAME:-reports}"
MINIO_ACCESS="${MINIO_ACCESS_KEY_ID:-minioadmin4321}"
MINIO_SECRET="${MINIO_SECRET_ACCESS_KEY:-minioadmin4321}"
MARKER="dr-drill-$(date +%s)-$$"
TMP_DIR="$(mktemp -d -t quantify-phase12-dr.XXXXXX)"
APP_DUMP="$TMP_DIR/app.dump"
KC_DUMP="$TMP_DIR/keycloak.dump"
START="$(date +%s)"

cleanup() {
	docker compose exec -T db psql -U "$DB_USER" -d postgres -c "DROP DATABASE IF EXISTS $APP_RESTORE_DB;" >/dev/null 2>&1 || true
	docker compose exec -T db psql -U "$DB_USER" -d "$DB_NAME" -c "DROP TABLE IF EXISTS dr_drill_markers;" >/dev/null 2>&1 || true
	docker compose exec -T keycloak-db psql -U "$KC_USER" -d postgres -c "DROP DATABASE IF EXISTS $KC_RESTORE_DB;" >/dev/null 2>&1 || true
	docker compose exec -T minio sh -c "mc rm --recursive --force dr/${MINIO_BUCKET}/${MARKER} >/dev/null 2>&1 || true; mc rb --force dr/inventory-db-dr-restore-$$ >/dev/null 2>&1 || true; rm -rf /tmp/inventory-db-dr-restore-$$" >/dev/null 2>&1 || true
	rm -rf "$TMP_DIR"
}
trap cleanup EXIT

wait_for() {
	local service="$1" check="$2"
	for _ in $(seq 1 60); do
		if docker compose exec -T "$service" sh -c "$check" >/dev/null 2>&1; then
			return 0
		fi
		sleep 1
	done
	echo "timed out waiting for $service" >&2
	return 1
}

docker compose up -d db keycloak-db minio >/dev/null
wait_for db 'pg_isready -U "$POSTGRES_USER" -d "$POSTGRES_DB"'
wait_for keycloak-db 'pg_isready -U "$KEYCLOAK_DB_USER" -d "$KEYCLOAK_DB_NAME"'
for _ in $(seq 1 30); do
	if docker compose exec -T minio sh -c 'mc ready local' >/dev/null 2>&1; then break; fi
	sleep 1
done

echo "=== creating DR marker in source ==="
docker compose exec -T db psql -U "$DB_USER" -d "$DB_NAME" -v ON_ERROR_STOP=1 <<SQL
CREATE TABLE IF NOT EXISTS dr_drill_markers (
  marker text PRIMARY KEY,
  created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO dr_drill_markers (marker) VALUES ('$MARKER');
SQL
docker compose exec -T minio sh -c "mc alias set dr http://localhost:9000 '$MINIO_ACCESS' '$MINIO_SECRET' >/dev/null && mc mb --ignore-existing dr/$MINIO_BUCKET >/dev/null && printf '%s' '$MARKER' | mc pipe dr/$MINIO_BUCKET/$MARKER >/dev/null"

APP_SOURCE_COUNTS="$(docker compose exec -T db psql -U "$DB_USER" -d "$DB_NAME" -tAc "SELECT (SELECT count(*) FROM users) || '|' || (SELECT count(*) FROM orders) || '|' || (SELECT count(*) FROM audit_logs);")"
KC_SOURCE_COUNTS="$(docker compose exec -T keycloak-db psql -U "$KC_USER" -d "$KC_NAME" -tAc "SELECT (SELECT count(*) FROM realm) || '|' || (SELECT count(*) FROM user_entity);")"
MINIO_SOURCE_COUNT="$(docker compose exec -T minio sh -c "mc ls --recursive dr/$MINIO_BUCKET | wc -l" | tr -d ' ')"
MARKER_AGE="$(docker compose exec -T db psql -U "$DB_USER" -d "$DB_NAME" -tAc "SELECT extract(epoch FROM (now() - created_at))::int FROM dr_drill_markers WHERE marker='$MARKER';")"

echo "=== dumping source databases ==="
docker compose exec -T db pg_dump -U "$DB_USER" -d "$DB_NAME" -Fc > "$APP_DUMP"
docker compose exec -T keycloak-db pg_dump -U "$KC_USER" -d "$KC_NAME" -Fc > "$KC_DUMP"
APP_SHA="$(shasum -a 256 "$APP_DUMP" | awk '{print $1}')"
KC_SHA="$(shasum -a 256 "$KC_DUMP" | awk '{print $1}')"
printf 'dr_app_backup_sha256=%s\ndr_keycloak_backup_sha256=%s\n' "$APP_SHA" "$KC_SHA"

echo "=== restoring into disposable databases ==="
docker compose exec -T db psql -U "$DB_USER" -d postgres -c "DROP DATABASE IF EXISTS $APP_RESTORE_DB;" >/dev/null
docker compose exec -T db psql -U "$DB_USER" -d postgres -c "CREATE DATABASE $APP_RESTORE_DB;" >/dev/null
docker compose exec -T db pg_restore -U "$DB_USER" -d "$APP_RESTORE_DB" --no-owner --no-privileges < "$APP_DUMP"

docker compose exec -T keycloak-db psql -U "$KC_USER" -d postgres -c "DROP DATABASE IF EXISTS $KC_RESTORE_DB;" >/dev/null
docker compose exec -T keycloak-db psql -U "$KC_USER" -d postgres -c "CREATE DATABASE $KC_RESTORE_DB;" >/dev/null
docker compose exec -T keycloak-db pg_restore -U "$KC_USER" -d "$KC_RESTORE_DB" --no-owner --no-privileges < "$KC_DUMP"

echo "=== restoring MinIO bucket ==="
RESTORE_BUCKET="inventory-db-dr-restore-$$"
docker compose exec -T minio sh -c "rm -rf /tmp/$RESTORE_BUCKET && mkdir -p /tmp/$RESTORE_BUCKET && mc mirror --quiet dr/$MINIO_BUCKET /tmp/$RESTORE_BUCKET && mc mb --ignore-existing dr/$RESTORE_BUCKET >/dev/null && mc mirror --quiet /tmp/$RESTORE_BUCKET dr/$RESTORE_BUCKET"

APP_RESTORE_COUNTS="$(docker compose exec -T db psql -U "$DB_USER" -d "$APP_RESTORE_DB" -tAc "SELECT (SELECT count(*) FROM users) || '|' || (SELECT count(*) FROM orders) || '|' || (SELECT count(*) FROM audit_logs);")"
KC_RESTORE_COUNTS="$(docker compose exec -T keycloak-db psql -U "$KC_USER" -d "$KC_RESTORE_DB" -tAc "SELECT (SELECT count(*) FROM realm) || '|' || (SELECT count(*) FROM user_entity);")"
MINIO_RESTORE_COUNT="$(docker compose exec -T minio sh -c "mc ls --recursive dr/$RESTORE_BUCKET | wc -l" | tr -d ' ')"
RESTORED_MARKER="$(docker compose exec -T db psql -U "$DB_USER" -d "$APP_RESTORE_DB" -tAc "SELECT marker FROM dr_drill_markers WHERE marker='$MARKER';")"
RESTORED_OBJECT="$(docker compose exec -T minio sh -c "mc cat dr/$RESTORE_BUCKET/$MARKER")"
END="$(date +%s)"
RTO="$((END - START))"

printf 'dr_app_source=%s dr_app_restored=%s\n' "$APP_SOURCE_COUNTS" "$APP_RESTORE_COUNTS"
printf 'dr_keycloak_source=%s dr_keycloak_restored=%s\n' "$KC_SOURCE_COUNTS" "$KC_RESTORE_COUNTS"
printf 'dr_minio_source_objects=%s dr_minio_restored_objects=%s\n' "$MINIO_SOURCE_COUNT" "$MINIO_RESTORE_COUNT"
printf 'dr_marker=%s restored_marker=%s restored_object=%s\n' "$MARKER" "$RESTORED_MARKER" "$RESTORED_OBJECT"
printf 'dr_rto_seconds=%s dr_rpo_seconds=%s\n' "$RTO" "$MARKER_AGE"

test "$APP_SOURCE_COUNTS" = "$APP_RESTORE_COUNTS"
test "$KC_SOURCE_COUNTS" = "$KC_RESTORE_COUNTS"
test "$MINIO_SOURCE_COUNT" = "$MINIO_RESTORE_COUNT"
test "$RESTORED_MARKER" = "$MARKER"
test "$RESTORED_OBJECT" = "$MARKER"
echo "DR_RESTORE=PASS"
