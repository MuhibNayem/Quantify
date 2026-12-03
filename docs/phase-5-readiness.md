# Phase 5 Readiness

- Status: Complete for local Docker/runtime and repository acceptance
- Date: 2026-10-31
- Scope: [phase-5-scope.md](./phase-5-scope.md)
- Evidence: [phase-5-evidence/](./phase-5-evidence/)
- Production change: none. Local Compose and disposable databases were used.

## Delivered

- Deleted `internal/auth/jwt.go` and all local access/refresh token helpers.
- Deleted legacy `/users/login`, `/users/register`, refresh, logout handlers and
  their route wiring.
- Removed `JWT_SECRET`, `REFRESH_TOKEN_SECRET`, `REFRESH_TOKEN_TTL`, and
  `AUTH_PROVIDER` from configuration, Compose, Helm, and active env examples.
- Removed `users.password` through migration `0014_drop_local_password`.
- Middleware now accepts only the opaque session or a verified Keycloak Bearer
  token; there is no local JWT fallback.
- WebSocket authentication uses only the opaque session cookie.
- Admin/Manager MFA is enforced by `MFA_ENFORCED_ROLES`; password login creates
  a restricted session when enrollment is missing.
- Enforced roles cannot disable MFA.
- Keycloak user/admin events are enabled with details; user events retain for 90
  days. Failed-login and admin-write Prometheus alerts were added.
- Keycloak backup/restore was rehearsed into a disposable database.
- The integration harness now seeds the ledger chart of accounts. PO creation no
  longer double-inserts associated items, and the receiving path accepts a
  second receipt in `PARTIALLY_RECEIVED`; the complete integration suite passes.

## Live evidence

`docs/phase-5-evidence/mfa-live.log`:

```text
PASS privileged-login-requires-mfa-setup
PASS pending-session-identity-allowed
PASS pending-session-business-denied
PASS app-owned-mfa-setup
PASS app-owned-mfa-enrollment
PASS privileged-session-unlocked
MFA_ACCEPTANCE=PASS
```

This proves the Admin session could read `/users/me` but received 403 on
`/products` until app-owned TOTP enrollment completed; afterward `/products`
returned 200.

`docs/phase-5-evidence/keycloak-backup-restore.log`:

```text
keycloak-source-realms=2 keycloak-restored-realms=2
keycloak-source-users=6 keycloak-restored-users=6
KEYCLOAK_BACKUP_RESTORE=PASS
```

`docs/phase-5-evidence/acceptance.log` records `scripts/phase5-acceptance.sh`
running the live MFA and Keycloak backup/restore checks with
`PHASE5_ACCEPTANCE=PASS` and `EXIT_PHASE5_ACCEPTANCE=0`. `integration-tests.log` records the full integration
suite passing with `EXIT_INTEGRATION=0`. `legacy-grep.log` records the
reproducible `scripts/phase5-legacy-grep.sh` check: no JWT/config/login symbols,
migration 14 applied, no password column, and Keycloak events enabled.
`checks.log` records backend build, frontend production build, Helm lint, and
Compose config; `make-check.log` records tests, Svelte check, OpenAPI sync, and
the secret scan with `EXIT_MAKE_CHECK=0`.

## Security checklist

- [x] No local JWT generation/validation code remains.
- [x] No local password column or password-verification handler remains.
- [x] No public local login route exists.
- [x] Session cookie is HttpOnly; no token is stored in browser JavaScript.
- [x] Keycloak password policy: 12+, not username/email, history 5.
- [x] Brute-force protection enabled.
- [x] TOTP policy: 6 digits, 30 seconds, look-ahead 1.
- [x] SSO idle/max lifespan 8 hours; refresh rotation, reuse disabled.
- [x] Admin/Manager MFA enforced through app-owned enrollment.
- [x] Keycloak admin/user events enabled with details and admin-write alert.
- [x] Keycloak DB backup/restore verified.
- [x] AI service has no local password or CSRF path.

## Residual risks

- Staging/production infrastructure, real SMTP reset delivery, and the
  production maintenance window remain deferred by the owner.
- Admin events do not have a Keycloak TTL field in this version; they remain
  governed by Keycloak DB retention/backup policy and the admin-write alert.
- MFA recovery-code support is app-owned; operators should test one recovery
  code during staging acceptance.
- The local pending-session guard allows only the documented identity/MFA paths;
  add new privileged endpoints to that allowlist only after review.
