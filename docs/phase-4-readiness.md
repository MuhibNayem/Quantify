# Phase 4 Readiness

- Status: Complete for local Docker/runtime and repository acceptance
- Date: 2026-10-31
- Scope: [phase-4-scope.md](./phase-4-scope.md)
- Evidence: [phase-4-evidence/](./phase-4-evidence/)
- Production change: none. Local Compose, a disposable test identity set, and a
  local AI service were used.
- Infrastructure boundary: staging/production deployment is deferred by the
  owner until after all phases.

## Delivered

- App-owned SvelteKit login/register flow retained; no hosted auth redirect.
- 401/session-expiry handling redirects to `/login?returnTo=...`; successful
  login honors the return path.
- Auth store keeps only identity and permissions; no access, refresh, or ID
  tokens in localStorage.
- Logout clears the session and returns to login.
- User administration has an app-owned "Send reset link" action.
- AI service uses Keycloak `client_credentials`; local password and CSRF code
  removed.
- AI client has audience and realm-role mappers; `AIService` role has only the
  configured least-privilege permissions.
- `SeedAIUser` migrates `ai-agent` to `AIService`, clears the local password,
  and keeps it enabled for service-account access.
- `IdentityService` maps AIService tokens to the dedicated local `ai-agent`
  identity and never promotes it to Admin.
- Docker Compose, Helm values, env examples, and bootstrap are aligned with
  `AI_CLIENT_SECRET` and the internal Keycloak URL.

## Live evidence

`docs/phase-4-evidence/playwright.log`:

```text
21 passed (26.0s)
```

Covers login, validation, invalid credentials, dashboard redirect, returnTo,
no bearer tokens, expired session, logout, register, admin navigation, and
Staff role denial.

`docs/phase-4-evidence/ai-live.log`:

```text
PASS ai-password-env-absent
PASS ai-client-credentials-token
PASS ai-api-audience
PASS ai-realm-role
PASS ai-no-csrf
PASS ai-products-read
PASS ai-users-denied
PASS ai-settings-read
PASS ai-local-user-least-privilege
AI_ACCEPTANCE=PASS
```

`docs/phase-4-evidence/ai-unit.log`:

```text
AI_CLIENT_CREDENTIALS=PASS
AI_TOKEN_REFRESH=PASS
AI_BEARER_HEADER=PASS
AI_CSRF_HEADER=ABSENT
AI_PASSWORD_ENV=NOT_REQUIRED
```

The live token had `aud=quantify-api`, `realm_access.roles` including
`AIService`, and the local `ai-agent` row had `AIService`, an empty password,
active state, and a linked Keycloak subject. `/api/v1/users` returned 403 while
products and settings reads returned 200.

`docs/phase-4-evidence/docker-build.log` records successful Compose image builds,
a full production backend image build, and `/app/inventory-keycloak-migrate -h`
inside that image. `checks.log` records backend tests, frontend check/build, AI
unit checks, Helm lint, and Compose config.

## Exit checklist

- [x] App-owned login/register remains the only browser auth UI.
- [x] No bearer tokens in browser storage.
- [x] 401 expiry redirect and returnTo tested.
- [x] Logout tested.
- [x] Admin and Staff navigation role tests pass.
- [x] Admin reset-link action added.
- [x] AI service uses client credentials and no password/CSRF.
- [x] AI token audience and realm roles verified.
- [x] AIService least-privilege local role/identity verified.
- [x] Local backend/Keycloak/AI/Playwright tests pass.
- [x] No production deployment or data change.
- [x] Local Docker runtime, backend tests, frontend build, Helm/Compose, Playwright, and AI live checks pass.
- [x] Final Compose images and the full production backend image rebuilt; `/app/inventory-keycloak-migrate -h` passes inside the image.

## Residual risks

- Staging/production infrastructure, real SMTP reset delivery, and the
  production cutover remain deferred by the owner.
- The app-owned reset request is tested against a local mock; the real
  `/auth/forgot-password` delivery and `/reset-password` completion are
  deployment smoke tests.
- The browser flow intentionally remains app-owned rather than the roadmap's
  Keycloak redirect because hosted UI is prohibited.
- Phase 5 still owns removal of the legacy local-password columns/code and
  legacy JWT configuration.
