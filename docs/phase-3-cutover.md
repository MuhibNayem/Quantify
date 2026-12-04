# Phase 3 Cutover Runbook

This is the hard-cutover procedure for moving local identities to Keycloak.
There is no dual login path in the cutover release. Rollback is the previous
image plus the pre-cutover database snapshot, not the legacy login route.

## 1. Preconditions

- Keycloak is healthy and discovery/JWKS/SMTP are verified.
- `quantify-provisioner` has `manage-users`, `view-users`, `query-users`, and
  `view-realm`.
- The cutover image contains migration `0013_identity_cutover_fields` and
  `cmd/keycloak-migrate`.
- A maintenance-window owner and a rollback owner are named.
- `docs/rollback-snapshots.md` is followed.

## 2. Freeze and snapshot

1. Stop POS writes and background consumers.
2. Back up the application PostgreSQL database.
3. Back up the Keycloak database.
4. Snapshot Redis only if session continuity is required; forced re-login is
   acceptable for this cutover.
5. Record the migration version and user counts.

The local rehearsal snapshot is taken after migrations and before the live
identity migration. The restored snapshot must show `keycloak_sub` empty for
every user and the expected migration version.

## 3. Apply schema

```bash
cd backend
DATABASE_URL="postgres://..." go run ./cmd/migrator -cmd version
DATABASE_URL="postgres://..." go run ./cmd/migrator -cmd up
DATABASE_URL="postgres://..." go run ./cmd/migrator -cmd version
```

Expected version: 13.

## 4. Dry run

Use an operator-held provisioner secret, not a command-line secret:

```bash
export KEYCLOAK_URL="https://auth.example.com"
export KEYCLOAK_REALM="quantify"
export KEYCLOAK_PROVISIONER_CLIENT_ID="quantify-provisioner"
export KEYCLOAK_PROVISIONER_CLIENT_SECRET="..."

cd backend
go run ./cmd/keycloak-migrate \
  -dsn "postgres://..." \
  -dry-run \
  -report /secure/cutover-dry-run.csv
```

Review every row:

- `would_create`: Keycloak user will be created and the local subject written back.
- `would_link`: an existing Keycloak username or verified email will be linked.
  An unverified email-only match is rejected as an identity conflict.
- `already_linked`: no action.
- `missing_email`, `invalid_email`, `duplicate_email`: fix the local record or
  record an approved exception.
- `unsupported_role`: map the role or block the user.
- `identity_conflict`: two Keycloak identities match one local user; stop.
- `skipped_ai_phase4`: approved exception until Phase 4.

Do not proceed with unexpected rows.

## 5. Live migration

```bash
cd backend
go run ./cmd/keycloak-migrate \
  -dsn "postgres://..." \
  -require-complete \
  -report /secure/cutover-live.csv
```

The command creates Keycloak users without a password or hosted required
actions, assigns the mapped realm role, writes `keycloak_sub`,
`identity_provider`, and `email_verified`, and leaves password creation to a
Keycloak `UPDATE_PASSWORD` action email. Existing Keycloak users are linked only by username or
verified email, and their old password is replaced with a random value so the
cutover cannot be bypassed. `-require-complete` exits non-zero if any active non-AI
local user still lacks a subject. The release image includes the same binary at
`/app/inventory-keycloak-migrate`; mount a writable report directory or write
the CSV under `/tmp`.

Rerun the command to verify idempotency. Every migrated human row must report
`already_linked`, and no new Keycloak users may be created.

After the backend is deployed, request Keycloak action-email links:

```bash
cd backend
go run ./cmd/keycloak-migrate \
  -dsn "postgres://..." \
  -send-app-resets \
  -app-api-url "https://api.example.com/api/v1" \
  -reset-delay 7s \
  -require-complete \
  -report /secure/cutover-resets.csv
```

`-reset-delay` defaults to 7 seconds so the batch respects the public auth rate
limit. Lower it only behind a trusted internal endpoint. This posts each active
user's email to `/auth/forgot-password`; the backend asks Keycloak to send a
single-use `UPDATE_PASSWORD` link. The user completes the change on Keycloak's
hosted action page and returns to `/login`. If the endpoint or SMTP fails,
`-require-complete` exits non-zero and the operation can be rerun after the fix.

## 6. Deploy and smoke test

1. Deploy the backend and frontend cutover images.
2. Confirm `POST /api/v1/users/login` returns 404.
3. Confirm `/auth/login` uses the app-owned flow.
4. Run the `-send-app-resets` command above and confirm the Keycloak reset email
   arrives.
5. Complete one reset on Keycloak's hosted page, then log in as Admin, Manager,
   Staff, and Customer.
6. Verify role-gated pages and `/api/v1/users/me`.
7. Verify logout, session refresh, 401 behavior, and a Keycloak Bearer API call.
8. Check the migration reports and SMTP delivery counts.

## 7. Monitor

Watch for 24–48 hours:

- login failures and 401/403 rates;
- Keycloak errors, SMTP failures, and reset-email bounces;
- active users without a subject;
- support tickets for locked-out users;
- session-store errors and Redis health.

Keep the previous image and pre-cutover snapshot available for the rollback
window.

## 8. Rollback

1. Stop the cutover release.
2. Restore the pre-cutover application database snapshot.
3. Restore the previous backend/frontend image.
4. Keep Keycloak deployed but unused; do not re-enable a public legacy login in
   the new image.
5. Verify user counts, order counts, migration version, health endpoints, and
   the legacy image smoke test.
6. Record the restore duration and any data written during the freeze.

The local Phase 3 acceptance run performs steps 2–5 against a disposable
database: it restores the pre-cutover snapshot into a separate database and
verifies 8 users, 0 Keycloak subjects, and migration version 13. Production
rollback still requires a signed maintenance-window rehearsal.

## 9. Exceptions

`ai-agent` was an approved Phase 3 exception. Phase 4 has replaced its password
login with Keycloak client credentials and the least-privilege `AIService` local
role; see [phase-4-readiness.md](./phase-4-readiness.md). Do not use the AI
exception to waive a human account without an approved record.
