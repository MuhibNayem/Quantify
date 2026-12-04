# Phase 5 Scope and Acceptance

- Phase: 5 — Remove legacy auth and harden identity
- Status: local Docker/runtime and repository acceptance complete
- Evidence: [phase-5-evidence/](./phase-5-evidence/)
- Production infrastructure/cutover: deferred by the owner until after all phases

## In scope

| Requirement | Implementation | Acceptance |
| :--- | :--- | :--- |
| Delete local JWT auth | `auth/jwt.go`, access/refresh cookie helpers, JWT middleware fallback, and route wiring removed | legacy grep transcript; backend tests |
| Delete local password auth | Legacy user register/login/refresh/logout handlers and `users.password` removed | migration 0014; grep/tests |
| Remove auth provider flag | `AUTH_PROVIDER` removed from config, feature endpoint, Compose, Helm, and env examples | `make check`; grep |
| Session-only WebSocket | WebSocket authenticates from the opaque session cookie; query/first-message JWTs ignored | websocket handler/tests |
| Privileged MFA | Admin/Manager roles require app-owned TOTP enrollment; password login creates a restricted pending session | `scripts/phase5-mfa-acceptance.sh` |
| MFA setup flow | Restricted session can only access identity, MFA setup/status/enable, refresh, logout, and public settings until enrollment completes | live pending-session checks |
| Disable protection | Enforced roles cannot remove MFA | `MFADisable` role check |
| Keycloak policy | Password policy, brute-force protection, TOTP policy, 8h SSO idle/max, refresh rotation | realm JSON and backup |
| Events and monitoring | User/admin events enabled, details on, user-event retention 90 days, failed-login and admin-write alerts | realm/bootstrap and PrometheusRule |
| Backup/restore | Keycloak DB dump restored into a disposable database and counts verified | `scripts/phase5-keycloak-restore.sh` |

## Out of scope

- Staging/production deployment, infrastructure maintenance, and production SMTP.
- Keycloak-hosted pages; the browser auth surface remains the SvelteKit app.
- Full audit-log UI; Event data remains in Keycloak DB and Loki/log pipeline.

## Reproduce

```bash
cd backend && go test ./... && go build ./...
cd backend && go test -tags=integration ./test/integration -count=1
cd client && pnpm run check && pnpm run build
```

With the local stack and `MFA_ENFORCED_ROLES=Admin`:

```bash
export KEYCLOAK_DB_PASSWORD=...
export KEYCLOAK_ADMIN_PASSWORD=...
bash scripts/phase5-acceptance.sh
```

The wrapper runs both live checks and prints `PHASE5_ACCEPTANCE=PASS`; each
individual script also exits non-zero on failure.
