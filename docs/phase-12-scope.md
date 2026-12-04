# Phase 12 — Enterprise Security & Operations

## Objective

Close the remaining enterprise security/operations risks in the frozen threat
model and data-retention policy:

1. Field-level protection for customer/user/supplier PII.
2. Automated retention enforcement for deactivated users.
3. Tested backup and disaster-recovery procedures for the business database,
   Keycloak database, and MinIO objects.
4. Production-grade operations controls: scheduled backups, restoration
   runbook, metrics/audit visibility, and local acceptance evidence.

## In scope

- AES-256-GCM PII encryption at the GORM model boundary for user/customer names,
  email, phone, address, supplier contact fields, and notification addresses.
- Deterministic email/phone encryption plus exact-match lookups, while removing
  PII from the global search index.
- Migration `0021_pii_retention` with `users.deactivated_at` and a partial index.
- Deactivation API, daily retention job, and manual retention endpoints.
- Keycloak identity deletion, session revocation, MFA/notification PII removal,
  local anonymization, and `PII_PURGE` audit records.
- Application database backup CronJob in the backend Helm chart.
- `scripts/phase12-dr-drill.sh` restoring app DB, Keycloak DB, and MinIO into
  disposable targets with count/marker checks and RTO/RPO reporting.
- Security/operations documentation and the Phase 12 evidence bundle.

## Out of scope

- Staging or production deployment changes; each installation performs its own
  production DR drill and backup retention.
- Keycloak field-level encryption; Keycloak owns identity data and relies on
  database/volume encryption plus its own backups.
- Automatic seven-year archival of business/audit records; they remain retained
  and the policy is documented.
- Automated PII key rotation. The key must be backed up; rotation requires an
  offline decrypt/re-encrypt procedure.

## Acceptance targets

| Gate | Target |
|---|---|
| Migration up/down/up | Version 21, clean |
| Backend unit suite | Exit 0 |
| Tagged integration suite | Exit 0 |
| `make check` | Exit 0 (backend, Svelte, OpenAPI, secret scan) |
| PII at rest | API-created user fields show `v1:` ciphertext; reads decrypt |
| Exact PII lookup | Customer email lookup succeeds through encrypted index |
| Retention | Expired deactivated user anonymized, Keycloak identity removed, audit written |
| DR drill | `DR_RESTORE=PASS`; app/Keycloak counts and MinIO marker match |
| Helm lint / Compose config | Exit 0 |
| Docker images | Build exit 0 |
