# Phase 2 Scope and Acceptance

- Phase: 2 — Backend OIDC and session layer
- Status: implementation complete; evidence in
  [phase-2-readiness.md](./phase-2-readiness.md)
- Constraint: the app-owned SvelteKit form is the only browser login UI; no
  Keycloak-hosted page and no Keycloak token in browser JavaScript.

## In scope

| Requirement | Implementation | Acceptance check |
| :--- | :--- | :--- |
| OIDC provider integration | `internal/oidc/provider.go` discovers the issuer and validates JWKS signatures | `TestVerifyAccessToken`, `TestExchangeCodeVerifiesIDToken` |
| Authorization Code + PKCE | `POST /api/v1/auth/oidc/exchange` and `Provider.ExchangeCode` | `TestExchangeCodeVerifiesIDToken`, `TestAuthorizationURLUsesPKCEAndNonce` |
| Access-token validation | Signature, issuer, expiry, and `OIDC_AUDIENCE`; ID-token audience is separate | `TestVerifyAccessTokenRejectsWrongAudience`, `TestVerifyAccessTokenRejectsIDTokenAudience` |
| Lightweight tokens | Userinfo fallback for missing `sub`; profile enrichment through the Admin API before JIT provisioning | `TestVerifyAccessTokenUsesUserInfoWhenSubjectIsLightweight`, live acceptance |
| Bearer middleware | Opaque session, Keycloak Bearer, and legacy fallback paths | `internal/middleware/auth_test.go` |
| 401/403 behavior | Invalid/expired tokens return 401; inactive local users return 403 | `TestAuthMiddlewareRejectsInvalidBearer`, `TestAuthMiddlewareRejectsInactiveKeycloakUser` |
| Encrypted session store | Complete Redis payload encrypted with AES-GCM under `v1:` | `TestOpaqueSessionRoundTripAndRotation`, live Redis check |
| User sync and role mapping | `IdentityService.Resolve`, link by subject/email/username, Keycloak realm roles, local role refresh | `internal/services/identity_test.go`, live Admin role check |
| Explicit provisioning | `IdentityService.CreateManagedUser`, `ResetPassword`, `DeleteManagedUser` | Live registration/reset/customer checks |
| Remove active password writes | User update and customer creation no longer hash or store a local password | Live admin reset and customer creation |
| Legacy route cutover | `/users/login` and `/users/register` are not routed in keycloak mode; both were deleted in Phase 5 | `TestLegacyAuthRoutesAreNotRouted` |
| Backend/frontend integration | User edit uses the Keycloak reset endpoint; POS/CRM no longer send temporary passwords | `pnpm run check`, `pnpm run build` |

## Out of scope

- Keycloak-hosted login, registration, recovery, or theme pages. The browser
  flow remains app-owned and server-side.
- A live browser authorization-code round trip. The product deliberately does
  not redirect browsers to Keycloak; the PKCE exchange endpoint is for
  native/service clients and is covered by a mock OIDC provider test.
- Production deployment, production migration, or secret rotation.
- Phase 12 restore-drill execution.

## Reproduction

Fast checks:

```bash
make check
cd backend && go build ./... && go test ./...
cd client && pnpm run check && pnpm run build
```

Live Compose acceptance:

```bash
export KEYCLOAK_DB_PASSWORD=...
export KEYCLOAK_ADMIN_PASSWORD=...
export KEYCLOAK_BACKEND_CLIENT_SECRET=...
export KEYCLOAK_PROVISIONER_CLIENT_SECRET=...
export KEYCLOAK_AI_CLIENT_SECRET=...
export SESSION_SECRET=...
bash scripts/phase2-acceptance.sh
```

The live script starts the local stack, creates isolated `phase2acc-*` users,
runs the login/session/reset/Bearer/CRM checks, verifies encrypted Redis
payloads, and removes the test identities and stack unless `KEEP_STACK=1`.
