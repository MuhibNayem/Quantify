# ADR 0001: Keycloak Authentication Architecture

- Status: Superseded for registration, recovery, and MFA by ADR 0004
- Date: 2026-10-30
- Owners: Platform engineering
- Supersedes: local bcrypt/JWT/refresh-token authentication

## Context

Quantify is a single-tenant product installed per customer. Each installation
owns its business database and must not share identity data with another
installation. The previous implementation stored bcrypt passwords and issued
local JWTs; it had no SSO, no central brute-force policy, and duplicated
credential handling across staff, customers, and the AI service.

The product also requires an app-owned sign-in experience. Hosted Keycloak pages
are explicitly out of scope: the login, registration, recovery, and MFA screens
must use the product's own UI.

## Decision

1. Keycloak is bundled with each installation and uses a dedicated PostgreSQL
   database. There is no shared realm or shared identity database across
   customers.
2. Keycloak owns credentials, password policy, brute-force lockout, account
   enabled/disabled state, and identity events.
3. The SvelteKit application owns the visible auth screens. It calls the Go
   backend's `/api/v1/auth/*` endpoints; the backend calls Keycloak server-side
   through confidential clients. No Keycloak page is shown and no Keycloak
   token is exposed to JavaScript.
4. The backend issues a 256-bit opaque session handle. Redis stores the session
   under `sha256(handle)`; the Keycloak refresh token is AES-GCM encrypted with
   `SESSION_SECRET`. The production cookie is `__Host-quantify_session`
   (`quantify_session` in development), HttpOnly, SameSite=Lax, Secure, Path=/.
5. Local RBAC remains the permission authority. Keycloak realm roles map onto
   local roles: `Admin`, `Manager`, `Staff`, `Customer`, `AIService`.
6. The first human account bootstraps as an active Admin. Later self-registration
   is limited to Staff/Customer and stays inactive until an administrator
   approves it.
7. TOTP MFA is app-owned until Keycloak exposes a supported Admin API for
   enrolling an OTP credential on an existing user. Secrets are AES-GCM
   encrypted; recovery codes are bcrypt hashes.
8. Password recovery uses a single-use, 30-minute, SHA-256-hashed token in Redis
   and an app link. The backend sets the password through the Keycloak Admin API
   and revokes all local sessions for the user.
9. The AI service will move to a least-privilege Keycloak client-credentials
   identity in Phase 4. Until then its legacy agent credential remains a known
   residual risk and is not exposed externally.

## Consequences

- Authentication state is revocable immediately by deleting the Redis session.
- Keycloak downtime blocks new logins, registrations, password resets, and MFA
  challenges, but existing opaque sessions remain usable.
- The browser never holds a Keycloak access or refresh token.
- Operators must back up both the business database and the Keycloak database.
- The admin console is not routed by the public ingress; break-glass access is
  through an internal port-forward.
- The hosted login theme is not part of the product path and must not be
  reintroduced without superseding this ADR.

## Change control

Changing any of the following requires a superseding ADR: identity provider,
session storage, token exposure boundary, MFA ownership, role source, or
single-tenant database isolation. A change that exposes Keycloak tokens to the
browser, or makes the browser call Keycloak with administrative credentials, is
rejected.
