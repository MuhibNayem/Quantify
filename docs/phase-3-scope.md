# Phase 3 Scope and Acceptance

- Phase: 3 — Migration and hard cutover
- Status: implementation and local cutover rehearsal complete
- Evidence: [phase-3-evidence/](./phase-3-evidence/)
- Runbook: [phase-3-cutover.md](./phase-3-cutover.md)
- Reproducer: `scripts/phase3-acceptance.sh` or `make check-phase3`
- Production change: none. The acceptance run uses a disposable database and
  local Keycloak.

## In scope

| Requirement | Implementation | Acceptance check |
| :--- | :--- | :--- |
| Identity schema | `0012_keycloak_identity` plus `0013_identity_cutover_fields` add `keycloak_sub`, `email_verified`, `last_login_at`, and `identity_provider` | Migration up/down/up; restore-version check |
| Idempotent bulk migration | `cmd/keycloak-migrate` + `internal/identitymigration` | Dry-run classification, live create/link, rerun reports only `already_linked` |
| Dry-run | `-dry-run` performs no Keycloak or database writes and emits the planned CSV | `dry-run.csv`; 3 `would_create`, 1 `would_link` |
| CSV report | `-report` writes user, role, status, subject, and detail for every local user | `dry-run.csv`, `live.csv`, `rerun.csv` |
| Email readiness | Users without a valid unique email are skipped and reported; missing emails are visible before cutover | `missing_email=1`, `invalid_email=1` in the report |
| No hosted auth UI | Password recovery uses the SvelteKit `/reset-password` page, never a Keycloak action page | reset mock request path; cutover smoke test |
| Forced-reset emails | `-send-app-resets` requests the app-owned `/auth/forgot-password` flow; linked users get a random Keycloak password invalidated before reset | 4 `app_reset_requested` rows; pre-link password 200, post-link password 400 |
| No Keycloak-hosted reset | Password recovery terminates on the SvelteKit `/reset-password` page | mock request path; acceptance log |
| Role mapping | Local `Admin`, `Manager`, `Staff`, `Customer` map to the same realm role; unsupported roles are blocked and reported | `unsupported_role=1`; Keycloak role assignment in live run |
| Existing identity linking | Match by username or verified email, reject unverified/conflicting identities, write the Keycloak subject back to the local row | `linked=1`; `TestFindExistingRejectsUnverifiedEmailFallback`; subject persisted |
| Active-user gate | `-require-complete` exits non-zero while an active non-AI user lacks a Keycloak subject | `active_incomplete=0` after live |
| No public legacy login | Keycloak mode does not register `/users/login` or `/users/register` | `TestLegacyAuthRoutesAreNotRoutedInKeycloakMode` |
| Rollback rehearsal | Pre-cutover app database snapshot restored into a separate database | 8 users restored, 0 subjects, migration version 13 |
| AI service exception | `ai-agent` is explicitly reported as `skipped_ai_phase4`; Phase 4 has since moved it to client credentials and the AIService role | Phase 3 `ai-subject` empty; Phase 4 evidence in [phase-4-readiness.md](./phase-4-readiness.md) |

## Out of scope

- Executing a production maintenance window or production data migration. The
  owner explicitly deferred infrastructure and production cutover until after
  all phases; local Docker acceptance is the Phase 3 boundary.
- Phase 4 frontend redirect/invite UI and AI-service client-credentials rewrite.
- Dropping the local `password` column. That is Phase 5, after the validation
  release.
- Phase 12 disaster-recovery drill beyond the Phase 3 snapshot restore
  rehearsal.

## Reproduction

```bash
export KEYCLOAK_DB_PASSWORD=...
export KEYCLOAK_ADMIN_PASSWORD=...
export KEYCLOAK_PROVISIONER_CLIENT_SECRET=...
export KEYCLOAK_AI_CLIENT_SECRET=...
make check-phase3
```

The script starts local PostgreSQL and Keycloak, applies migrations to a
disposable database, seeds legacy users, runs dry-run, takes a pre-cutover
snapshot, restores it, runs the live migration, verifies app-owned reset
requests against a local mock, checks the active-user gate, reruns for
idempotency, checks the legacy-route gate, and removes the disposable databases
and Keycloak users.

## Cutover gate

A production cutover is approved only when:

- the dry-run report has no unexpected `missing_email`, `invalid_email`,
  `duplicate_email`, `unsupported_role`, `identity_conflict`, or `failed` rows;
- the live migration reports `active_incomplete=0`;
- the app-owned reset endpoint accepts the batch and the deployment SMTP relay confirms delivery;
- the rollback snapshot has been restored and verified in staging;
- the legacy-route and smoke tests pass;
- the maintenance-window owner signs the runbook.

The local acceptance run proves the mechanism, not a production cutover.
