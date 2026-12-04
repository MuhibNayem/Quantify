# Phase 4 Scope and Acceptance

- Phase: 4 — Frontend and AI service
- Status: local Docker runtime, repository, and image-build acceptance complete
- Evidence: [phase-4-evidence/](./phase-4-evidence/)
- Production infrastructure/cutover: deferred by the owner until after all phases
- Constraint: the SvelteKit pages remain the only browser auth UI; Keycloak-hosted
  login/registration pages are not used.

## In scope

| Requirement | Implementation | Acceptance |
| :--- | :--- | :--- |
| App-owned login/register | `/login` and `/register` remain SvelteKit forms calling `/api/v1/auth/*`; no hosted Keycloak redirect | Playwright auth tests |
| No token handling in JS | Auth store persists only identity/permissions; access, refresh, and ID tokens never enter browser storage | `browser storage contains no bearer tokens` |
| 401/expiry behavior | 401 attempts session rotation, clears the local identity, and redirects to `/login?returnTo=...` | `expired session redirects to login` |
| Return-to-login | Protected routes redirect with `returnTo`; successful login returns there | `protected route redirects with returnTo`, `login honors returnTo` |
| Logout | Session endpoint clears cookies and local auth state, then redirects to `/login` | `logout clears session and redirects to login` |
| Role-gated navigation | Staff session does not see Admin-only Users/Settings navigation | `staff does not see admin navigation` |
| Admin reset action | User admin can request an app-owned reset link for an existing email | `usersApi.requestPasswordReset` + user action |
| AI client credentials | Python service obtains a Keycloak access token with `client_credentials`; no local AI password and no CSRF | `ai-live.log`, `ai-unit.log` |
| AI audience/roles | AI client has `quantify-api` audience and realm-roles mappers; service account has `AIService` | live token check |
| Least privilege | `ai-agent` maps to local `AIService` role with only product/inventory/replenishment/report/alert/notification/settings-read permissions | live `products` 200, `users` 403, `settings/configurations` 200 |
| No password seed | `SeedAIUser` uses `AIService`, empty local password, no admin role | Go test + live DB query |

## Out of scope

- Production Kubernetes/Compose infrastructure and the Phase 3 maintenance cutover.
- Keycloak-hosted login, registration, recovery, or action pages.
- Real production SMTP delivery; the app-owned reset request path is exercised
  against a local mock and must be smoke-tested in the deployment window.
- Phase 5 removal of the legacy local-password code and columns.

## Reproduction

```bash
cd backend && go test ./... && go build ./...
cd client && pnpm run check && pnpm run build
cd ai-service && .venv/bin/python tests/check_backend_client.py
```

With the local Compose stack and test identities running:

```bash
export E2E_USERNAME=phase4-e2e
export E2E_PASSWORD=...
export E2E_STAFF_USERNAME=phase4-staff
export E2E_STAFF_PASSWORD=...
cd client && pnpm exec playwright test e2e/auth.spec.ts e2e/navigation.spec.ts e2e/roles.spec.ts --workers=1
```

```bash
export KEYCLOAK_DB_PASSWORD=...
export KEYCLOAK_ADMIN_PASSWORD=...
export KEYCLOAK_BACKEND_CLIENT_SECRET=...
export KEYCLOAK_PROVISIONER_CLIENT_SECRET=...
export KEYCLOAK_AI_CLIENT_SECRET=...
bash scripts/phase4-ai-acceptance.sh
```
