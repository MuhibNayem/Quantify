# Data Retention Policy

- Version: 1.0
- Effective: 2026-10-30
- Owner: Platform engineering
- Scope: one Quantify installation and its dedicated Keycloak database

## Policy

| Data class | Retention | Storage | Enforcement |
| :--- | :--- | :--- | :--- |
| Active user and customer records | While the account is active | PostgreSQL | Account lifecycle |
| Deactivated user records | 30 days after deactivation, then purge or anonymize | PostgreSQL | Daily `RETENTION_ENABLED` job; `deactivated_at` starts the clock; Keycloak identity is deleted and local PII is anonymized |
| Business orders, inventory movements, ledger entries | 7 years | PostgreSQL | Retained; archival is Phase 9/12 |
| Audit records (discounts, permissions, settings, voids) | 7 years | PostgreSQL | No automatic deletion; archival is Phase 9/12 |
| Keycloak user events | 90 days | Keycloak database | Realm `eventsExpiration` |
| Keycloak admin events | Export to audit/Loki, then purge in Phase 5 | Keycloak database | Phase 5 event export |
| Opaque sessions | 8 hours | Redis | Session TTL and rotation |
| CSRF tokens | 24 hours | Redis | Token TTL and rotation |
| MFA enrollment / legacy challenges | 10 minutes / 5 minutes | Redis | TTL |
| Keycloak action tokens | 15 minutes (password), 24 hours (verification) | Keycloak | Single-use action token TTL |
| Keycloak OTP credentials | Until MFA is removed or the account is purged | Keycloak | Account lifecycle |
| Application logs | 30 days | Loki | Loki retention |
| Prometheus metrics | 15 days | Prometheus | TSDB retention |
| Database backups | 30 daily copies | Backup PVC / offsite | Backup CronJob retention |
| MinIO import/export/report files | 30 days | MinIO | Lifecycle policy per deployment |
| Support bundles | 30 days | Operator-controlled | Manual deletion |

## Rules

- No card numbers, CVVs, or raw payment credentials are stored.
- Password hashes live only in Keycloak; the local password column was removed
  in Phase 5.
- User/customer names, email, phone, address, and supplier contact fields are
  AES-256-GCM encrypted in the business database. Email and phone use
  deterministic encryption so existing uniqueness and lookup contracts remain
  intact; published search content excludes PII.
- Deactivation starts a `users.deactivated_at` clock. The daily retention pass
  deletes the Keycloak user, revokes sessions, removes MFA/notification PII,
  anonymizes the local user row, and writes a `PII_PURGE` audit record.
- `POST /api/v1/operations/retention/run` (requires `settings.manage`) can run
  the pass on demand; `GET /api/v1/operations/retention/status` reports
  eligibility.
- Backups inherit the retention of the data they contain. They must be encrypted
  at rest and stored off the application host.
- Deletion requests are handled by deactivating the user and letting the
  retention boundary run; an administrator may use the operations endpoint for
  immediate execution.
- Retention changes require an ADR update and a migration or scheduled job that
  implements the new deletion boundary.

## Verification

```bash
curl -fsS http://localhost:9005/health/ready
docker compose exec keycloak /opt/keycloak/bin/kcadm.sh get realms/quantify \
  --fields eventsExpiration,adminEventsExpiration
docker compose exec -T keycloak-db psql -U keycloak -d keycloak \
  -c "select count(*) from event_entity;"

# Verify PII is ciphertext at rest and retention eligibility is visible.
docker compose exec -T db psql -U user -d inventory_db \
  -c "select count(*) filter (where email like 'v1:%') as encrypted_users,
             count(*) filter (where deactivated_at is not null) as deactivated_users
      from users;"
curl -fsS -b cookies.txt http://localhost:8080/api/v1/operations/retention/status

# Full local app/Keycloak/MinIO restore drill.
bash scripts/phase12-dr-drill.sh
```
