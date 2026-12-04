# Phase 2 Readiness

- Status: Complete
- Date: 2026-10-31
- Owner: Platform engineering
- Goal: `complete phase 2 for enterprise production quality`
- Scope and requirement-to-test mapping: [phase-2-scope.md](./phase-2-scope.md)
- Raw command transcripts: [phase-2-evidence/](./phase-2-evidence/)
- Reproducer: `scripts/phase2-acceptance.sh`
- Production change: none. Verification ran against the local Compose stack.
- Constraint: the SvelteKit pages remain the only browser login UI; no
  Keycloak-hosted page and no Keycloak token in browser JavaScript.

## Scope delivered

- OIDC discovery/JWKS verification for Keycloak Bearer access tokens, including
  issuer, signature, expiry, and audience checks.
- Userinfo fallback for Keycloak lightweight access tokens that omit `sub`.
- Access-token verification requires the API audience; ID tokens are accepted
  only by the PKCE exchange path, not as Bearer API credentials.
- Missing profile claims are enriched through the Keycloak Admin API before
  just-in-time local provisioning, so `openid`-only tokens do not create
  synthetic local usernames without an email.
- Authorization Code + PKCE exchange endpoint for native/service clients:
  `POST /api/v1/auth/oidc/exchange` with the client's redirect URI.
- Explicit `IdentityService` for subject lookup, local linking, provisioning,
  role mapping, administrator password reset, and Keycloak deletion.
- Realm-role synchronization from Keycloak through the least-privilege
  provisioner service account. Lightweight tokens and tokens without roles no
  longer collapse every provisioned account to Staff.
- Complete AES-GCM encryption of the Redis session payload (`v1:` envelope),
  not just the refresh token. Legacy plaintext handles are treated as expired.
- Keycloak Bearer authentication in the shared auth middleware, with 401 for
  invalid/expired tokens and 403 for inactive local users.
- Public legacy `/users/login` and `/users/register` routes are no longer
  registered in the cutover release; Phase 5 deleted the legacy code entirely.
- Removed password writes from `PUT /users/{id}` and CRM customer creation.
  Added `PUT /users/{id}/password`, which resets through Keycloak and revokes the
  user's app sessions.
- Customer creation now provisions Keycloak with a server-generated credential
  and no client-supplied password; deletion removes the Keycloak identity,
  soft-deletes the local row, and revokes its sessions.

## Acceptance evidence

The exact transcripts are committed in [phase-2-evidence/](./phase-2-evidence/).
The live acceptance script exited 0 with every check marked `PASS`, including
`app-owned-admin-login`, `session-users-me`, `admin-password-reset`,
`reset-revokes-old-password`, `bearer-access-token`,
`bearer-only-jit-profile-and-role`, `id-token-not-api-credential`,
`legacy-route-absent`, `customer-provisioning-without-password`, and
`session-encrypted-at-rest`.

### Unit and build gates

```text
go build ./...                         pass
go test ./...                          pass
pnpm run check                         0 errors (24 pre-existing warnings)
bash scripts/check-openapi.sh          OpenAPI artifacts are in sync
```

New focused tests:

```text
internal/oidc/provider_test.go         JWKS, audience, expiry, userinfo fallback, PKCE exchange
internal/services/identity_test.go     subject linking, bootstrap Admin, role sync, promotion
internal/middleware/auth_test.go       valid Bearer, invalid Bearer, inactive user, missing credential
internal/auth/opaque_session_test.go   encrypted-at-rest payload, rotation, revocation
internal/router/router_test.go         legacy routes absent in keycloak mode
```

### Live Compose acceptance

The local stack used Keycloak with its dedicated database, MailHog, Redis
Cluster, the backend, and the migrator.

```text
app-owned admin login                 200; local role Admin
GET /api/v1/users/me (session)        200
Keycloak direct-grant Bearer token    200
GET /api/v1/users/me (Bearer)         200; role Admin
GET /api/v1/users/me (ID token)       401; ID tokens are not API credentials
POST /api/v1/auth/login               no hosted Keycloak page
PUT /users/{id}/password             200; old password 401, new password 200
POST /api/v1/users/login              404 (legacy route not registered)
POST /crm/customers                   201 (Keycloak + local customer, no password field)
DELETE /crm/customers/id/{id}         200 (Keycloak user removed, local row soft-deleted)
```

Session-at-rest check after the live login:

```text
opaque_session:<sha256>               v1:<AES-GCM ciphertext>
```

Previously issued plaintext session keys are ignored by the new reader and
expire naturally; they contain no plaintext Keycloak token.

## Residual risks

- `POST /auth/oidc/exchange` is covered by a mock OIDC provider test, not a live
  browser authorization-code round trip, because the product intentionally does
  not route browsers to Keycloak. The app-owned direct-grant flow is the live
  tested browser path.
- Local role changes are promoted when a known Keycloak role is present. Removing
  all known Keycloak roles does not demote an existing local role automatically;
  administrator review remains required.
- The legacy local-password handlers remain compiled for the one-release
  rollback switch. They are not routed in keycloak mode and must be removed with
  the legacy provider.
- The restore drill remains a Phase 12 DR gate, not a Phase 2 deliverable.

## Files changed

Backend:

```text
internal/oidc/provider.go
internal/oidc/provider_test.go
internal/services/identity.go
internal/services/identity_test.go
internal/services/crm_service.go
internal/middleware/auth.go
internal/middleware/auth_test.go
internal/handlers/auth.go
internal/handlers/user.go
internal/handlers/crm.go
internal/handlers/websocket.go
internal/auth/opaque_session.go
internal/auth/opaque_session_test.go
internal/keycloak/client.go
internal/router/router.go
internal/router/groups/public.go
internal/router/groups/users.go
internal/router/router_test.go
internal/config/config.go
internal/app/container.go
internal/bootstrap/app.go
internal/requests/user_request.go
api/docs.go, api/swagger.json, api/swagger.yaml
go.mod, go.sum
```

Client, deployment, and operations:

```text
client/src/lib/api/resources.ts
client/src/routes/users/+page.svelte
client/src/routes/pos/+page.svelte
client/src/routes/crm/+page.svelte
.env.example
backend/.env.example
docker-compose.yml
deploy/helm/quantify-backend/values.yaml
deploy/environments/dev.env
deploy/environments/staging.env
deploy/environments/prod.env
docs/identity.md
docs/architecture.md
docs/security.md
```

## Exit checklist

- [x] OIDC discovery/JWKS Bearer validation implemented and tested.
- [x] Lightweight-token `sub` fallback through userinfo implemented and tested.
- [x] PKCE exchange endpoint implemented and covered by a mock IdP test.
- [x] Encrypted Redis session payload implemented and verified live.
- [x] Identity lookup/provisioning and role mapping centralized.
- [x] Keycloak realm roles resolved through the provisioner client.
- [x] Active local-password writes removed from user update and customer creation.
- [x] Administrator password reset uses Keycloak and revokes sessions.
- [x] Legacy public auth routes gated out of keycloak mode.
- [x] 401/403 behavior covered by middleware tests and live Bearer checks.
- [x] Frontend, OpenAPI, build, and backend test gates pass.
- [x] No production deployment or data change performed.
