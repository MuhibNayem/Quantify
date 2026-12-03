# Phase 3 Readiness

- Status: Complete for the local cutover rehearsal
- Date: 2026-10-31
- Scope: [phase-3-scope.md](./phase-3-scope.md)
- Runbook: [phase-3-cutover.md](./phase-3-cutover.md)
- Raw evidence: [phase-3-evidence/](./phase-3-evidence/)
- Reproducer: `make check-phase3`
- Production change: none. A disposable database, local Keycloak, and an
  app-owned reset mock were used and removed.
- Acceptance boundary: local Docker and repository checks. The owner explicitly
  deferred staging/production infrastructure and the production maintenance
  window until after all phases.

## Delivered

- `0013_identity_cutover_fields` adds `email_verified`, `last_login_at`, and
  `identity_provider` to the identity schema.
- `cmd/keycloak-migrate` performs idempotent local-user migration with
  `-dry-run`, `-report`, `-send-app-resets`, and `-require-complete`. The release
  image ships it at `/app/inventory-keycloak-migrate`.
- `internal/identitymigration` classifies missing/invalid/duplicate email,
  unsupported roles, identity conflicts, existing Keycloak users, AI exception,
  and already-linked users.
- Existing Keycloak users are linked by username/email; conflicting identities
  are rejected.
- New users are created without a password or hosted required actions. Password
  creation is delegated to the app-owned `/auth/forgot-password` and
  `/reset-password` flow.
- Local rows receive `keycloak_sub`, `identity_provider=keycloak`, and
  `email_verified` from Keycloak.
- Successful app login records `last_login_at` and `identity_provider=keycloak`.
- The cutover runbook covers freeze, snapshot, dry-run, live migration, forced
  resets, smoke tests, monitoring, and rollback.
- The local rollback rehearsal takes a pre-cutover snapshot and restores it into
  a separate database.

## Live acceptance evidence

The transcript in [acceptance.log](./phase-3-evidence/acceptance.log) shows:

```text
scanned=8 would_create=3 would_link=1 missing_email=1 invalid_email=1 unsupported_role=1 skipped_ai=1
rollback-restore-users=8 rollback-restore-subjects=0 rollback-version=13
scanned=8 created=3 linked=1 reset_requests=4 reset_failures=0 active_incomplete=0
active-incomplete=0 active-linked=4 ai-subject=
app-reset-requests=4
pre-link-password=200
post-link-password=400
rerun: created=0 linked=0 already_linked=4
no-public-legacy-login gate: ok
acceptance-exit=0
```

Supporting transcripts:

- [migration-check.log](./phase-3-evidence/migration-check.log) — up/down/up at version 13.
- [unit-tests.log](./phase-3-evidence/unit-tests.log) — 100 focused PASS entries.
- [make-check.log](./phase-3-evidence/make-check.log) — `make check` exit 0.
- [build-and-gates.log](./phase-3-evidence/build-and-gates.log) — build, frontend, Helm, Compose exit 0.
- The production backend image was built and `/app/inventory-keycloak-migrate -h`
  rendered successfully.

The CSV reports are committed:

- [dry-run.csv](./phase-3-evidence/dry-run.csv) — 3 `would_create`, 1 `would_link`,
  1 `already_linked`, 1 `missing_email`, 1 `invalid_email`, 1
  `unsupported_role`, 1 `skipped_ai_phase4`.
- [live.csv](./phase-3-evidence/live.csv) — 3 `created`, 1 `linked`, all
  `app_reset_requested`, 0 `failed`.
- [rerun.csv](./phase-3-evidence/rerun.csv) — 4 `already_linked`, 0 creates,
  proving idempotency.

## Exit checklist

- [x] Migration 0012 plus cutover fields applied and verified at version 13.
- [x] Migration CLI implemented with dry-run, CSV report, and summary.
- [x] Email readiness verified; app-owned reset requests accepted for every
  active human user via the mock endpoint. Production SMTP delivery remains a
  cutover smoke test.
- [x] Every active human user in the disposable cutover DB has a
  `keycloak_sub`; `active_incomplete=0`.
- [x] `ai-agent` is an explicit Phase 4 exception, not a silent gap.
- [x] No public legacy login route in keycloak mode.
- [x] Rerun is idempotent.
- [x] Pre-cutover snapshot restored with 8 users, 0 subjects, version 13.
- [x] Runbook and scope documented.
- [x] No production deployment or production data change.

## Residual risks

- The production maintenance window and production rollback rehearsal are not
  executed by this local run. A named operator must sign the runbook before a
  production cutover.
- Active users with missing/invalid email or unsupported local roles block the
  `-require-complete` gate until corrected or approved as exceptions.
- `ai-agent` was a Phase 3 exception; Phase 4 moved it to Keycloak client
  credentials and the AIService role. See
  [phase-4-readiness.md](./phase-4-readiness.md).
- The local skip paths for missing/invalid email and unsupported roles were
  tested with inactive users; production dry-run data must be reviewed rather
  than assumed clean.
- The app-owned reset requester was exercised against a local mock of
  `/auth/forgot-password`; the real endpoint, SMTP delivery, and `/reset-password`
  completion are cutover smoke tests and must be verified in staging before the
  production window.
