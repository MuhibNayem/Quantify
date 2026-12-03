# Phase 12 Readiness — Enterprise Security & Operations

## Status

Complete on the local Docker boundary. No staging or production infrastructure
was changed.

## Implemented controls

### PII protection

- `internal/pii` provides AES-256-GCM encryption, deterministic email/phone
  encryption, authenticated decryption, and fail-closed behavior on a wrong key.
- GORM hooks in `domain` encrypt/decrypt user, customer, supplier, and
  notification-settings PII at every Save/Find boundary.
- Existing rows are backfilled once at startup by `migrations.BackfillPII`.
- Customer email/phone lookups use the encrypted equality values; exact CRM
  lookup and Keycloak identity linking remain functional.
- Global-search content excludes PII; migration 0021 removes legacy PII-bearing
  user/supplier search documents.
- `PII_ENCRYPTION_KEY` is injected as a secret; it falls back to
  `SESSION_SECRET` only for migration compatibility.

### Retention

- `users.deactivated_at` starts when an existing user becomes inactive.
- Daily retention job (`RETENTION_ENABLED`, `RETENTION_DAYS=30`) deletes the
  Keycloak identity, revokes sessions, removes MFA/notification PII, anonymizes
  the local user row, and writes a `PII_PURGE` audit record.
- `PUT /api/v1/users/{id}/deactivate` starts the clock.
- `GET /api/v1/operations/retention/status` and
  `POST /api/v1/operations/retention/run` expose operations (settings
  permission).

### Backup and disaster recovery

- Backend Helm chart adds a daily application-database `pg_dump` CronJob with
  a 30-day default retention and dedicated PVC.
- Keycloak already has its own backup CronJob.
- `scripts/phase12-dr-drill.sh` verifies app DB, Keycloak DB, and MinIO restores
  into disposable targets and reports RTO/RPO.

## Verification

| Gate | Result | Evidence |
|---|---|---|
| Migration up/down/up | PASS, version 21 | `docs/phase-12-evidence/migration-check.log` |
| Backend unit tests | PASS | `docs/phase-12-evidence/unit.log` |
| Tagged integration tests | PASS | `docs/phase-12-evidence/integration.log` |
| `make check` | PASS | `docs/phase-12-evidence/make-check.log` |
| PII live at rest/read | PASS | `docs/phase-12-evidence/pii-retention.log` |
| Retention live purge | PASS (1 candidate, 1 purged, 0 failed) | `docs/phase-12-evidence/pii-retention.log` |
| Exact encrypted CRM email lookup | PASS | `docs/phase-12-evidence/pii-retention.log` |
| DR drill | PASS, RTO 11s, RPO 1s | `docs/phase-12-evidence/dr-drill.log` |
| Helm lint / Compose config | PASS | `docs/phase-12-evidence/deploy.log` |
| Docker build | PASS | `docs/phase-12-evidence/docker-build.log` |

## Residual risks

- Keycloak identity PII (name, email, phone) is not field-encrypted; it depends
  on Keycloak database/volume encryption and its backup policy.
- PII key rotation is an offline re-encryption procedure, not automated.
- The production DR drill remains an installation/customer operation; the local
  drill proves the procedure and tooling.
- Seven-year business/audit archival remains policy-retained and is not
  implemented as an automated cold-storage job.

## Rollback

- Revert the backend image first; encryption and retention are application
  behavior, not destructive schema changes.
- Migration 0021 adds `deactivated_at` and removes legacy PII search documents.
  Its down migration removes the column/index; restoring a pre-Phase-12 database
  snapshot is required if encrypted data must be returned to plaintext.
