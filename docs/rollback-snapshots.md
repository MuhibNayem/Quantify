# Rollback Snapshots

These snapshots are required before a Phase 3 cutover, a Keycloak upgrade, or
any migration that is not purely additive. Take them during a write freeze.

## Compose

```bash
SNAP="snapshots/$(date +%Y%m%dT%H%M%S)"
mkdir -p "$SNAP"

docker compose exec -T db pg_dump -U user -d inventory_db -Fc \
  > "$SNAP/business.dump"

docker compose exec -T keycloak-db pg_dump -U keycloak -d keycloak -Fc \
  > "$SNAP/keycloak.dump"

for node in redis1 redis2 redis3; do
  docker compose exec -T "$node" redis-cli -a "${REDIS_PASS:-redispass}" \
    --rdb "/data/${node}.rdb"
  docker compose cp "${node}:/data/${node}.rdb" "$SNAP/${node}.rdb"
done

docker run --rm --network quantify_backend \
  -e MC_HOST_quantify="http://${MINIO_ACCESS_KEY_ID}:${MINIO_SECRET_ACCESS_KEY}@minio:9000" \
  -v "$PWD/$SNAP:/backup" minio/mc mirror --preserve quantify /backup/minio

sha256sum "$SNAP"/* > "$SNAP/SHA256SUMS"
```

Redis sessions are expendable: restoring an older Redis snapshot logs users out
and is not required for data integrity. Restore it only when preserving exact
session state is part of the rollback requirement.

## Kubernetes

```bash
SNAP="snapshots/$(date +%Y%m%dT%H%M%S)"
mkdir -p "$SNAP"

kubectl -n quantify exec deploy/quantify-backend -- \
  sh -c 'pg_dump -h "$DB_HOST" -U "$DB_USER" -d "$DB_NAME" -Fc' \
  > "$SNAP/business.dump"

kubectl -n quantify exec statefulset/quantify-infrastructure-postgresql -- \
  sh -c 'pg_dump -U keycloak -d keycloak -Fc' \
  > "$SNAP/keycloak.dump"

kubectl -n quantify exec deploy/quantify-backend -- \
  sh -c 'mc mirror --preserve ... /backup/minio'
```

For Kubernetes, also export the realm after configuration changes:

```bash
kubectl -n quantify exec deploy/quantify-identity -- \
  /opt/keycloak/bin/kcadm.sh get realms/quantify > "$SNAP/realm-export.json"
```

## Restore order

1. Announce the maintenance window and stop the backend.
2. Restore the business database from `business.dump`.
3. Restore the Keycloak database from `keycloak.dump`.
4. Start Keycloak, wait for management `/health/ready`, and run the bootstrap.
5. Start the backend and apply any pending migrations.
6. Verify `/ready`, a login, MFA, password reset, and one permission-gated API.
7. Confirm backup checksums and record the restore duration and outcome.

## Rules

- Backups are encrypted at rest and copied off the application host.
- A snapshot is not a backup until a restore has been tested in staging.
- Never delete the pre-cutover business or Keycloak snapshot until the new
  release has passed its monitoring window.
- The Keycloak realm export is a portable configuration copy, not a substitute
  for the database backup.
