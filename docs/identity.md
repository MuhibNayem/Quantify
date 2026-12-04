# Identity Platform

Quantify uses Keycloak as the identity provider for every installation. The
product owns the visible authentication experience; Keycloak owns credentials,
password policy, brute-force detection, account state, and the identity
database.

## Components

| Component | Responsibility |
| :--- | :--- |
| SvelteKit auth pages | `/login`, `/register`, `/forgot-password`, `/reset-password`, `/mfa`, `/mfa/setup` |
| Go backend | Local user sync, encrypted opaque session, OIDC/JWKS Bearer validation, Keycloak Admin API, restricted-session MFA enforcement |
| Keycloak | Password storage, verified registration, password recovery, TOTP credentials, realm-role catalog, brute-force detection, SMTP, events |
| Keycloak PostgreSQL | Dedicated identity database (`keycloak`) isolated from business data |
| Redis | Opaque session store, CSRF tokens, short-lived MFA enrollment and legacy challenge state |

## Authentication flow

1. The user submits the app-owned `/login` form.
2. `POST /api/v1/auth/login` calls Keycloak's token endpoint server-side with the
   confidential `quantify-backend` client.
3. The backend resolves the subject with the OIDC userinfo endpoint, links or
   creates the local user by `keycloak_sub`, and checks local approval state.
4. The backend asks Keycloak's Admin API whether the identity has an `otp`
   credential. If it does, the password grant is deferred until the browser
   supplies the authenticator code; Keycloak validates the code. A legacy
   app-owned TOTP challenge remains only as a migration fallback and moves the
   credential to Keycloak after the next successful code check.
5. The backend stores a 256-bit opaque session in Redis (keyed by SHA-256) and
   sets `__Host-quantify_session` as HttpOnly, SameSite=Lax, Secure
   (`quantify_session` in development). The Redis value is the complete session
   payload encrypted with AES-GCM (`v1:` envelope), not readable JSON. Only the
   CSRF token is readable by the browser.
6. `POST /auth/refresh` rotates the session handle and refreshes the Keycloak
   token. `POST /auth/logout` revokes the local session and calls Keycloak
   logout.

The SvelteKit pages own the visible sign-in experience, but Keycloak hosts the
verification, password-creation, and password-reset action pages reached from
email links. The legacy `/users/login` and `/users/register` handlers were
deleted in Phase 5 along with the local JWT and password path.

## Registration

`POST /auth/register` follows the Keycloak-owned sign-up pattern. It creates a
Keycloak user with **no password** and required actions `VERIFY_EMAIL` and
`UPDATE_PASSWORD`, then asks Keycloak to email the verification link. The local
profile is created with `email_verified=false` so product roles and approval
state can be attached; it cannot authenticate until Keycloak completes both
actions. The first human account becomes an active Admin. Later self-registration
is limited to Staff and Customer and stays inactive until an administrator
approves it. Customer creation in CRM uses the same verified-email flow.

## OIDC and Bearer API clients

API clients can present a Keycloak access token as
`Authorization: Bearer <token>`. The backend discovers the issuer metadata,
validates the signature through JWKS, checks issuer, expiry, and the configured
audience (`OIDC_AUDIENCE`, default `quantify-api`), then resolves the subject
through userinfo when Keycloak emits a lightweight access token without `sub`.
ID tokens are accepted only by the PKCE exchange path and are rejected as Bearer
API credentials. The local user is linked or created by `keycloak_sub`; missing
profile claims are fetched through the Admin API before provisioning. Active
users receive the local role mapped from the Keycloak realm role. The mapping
supports the built-in roles (Admin, Manager, Staff, Customer, AIService) and
custom local roles; `permission.*` composite roles are ignored when selecting
the app role. Inactive users receive 403 and invalid/expired tokens receive 401.

`POST /api/v1/auth/oidc/exchange` supports an Authorization Code + PKCE flow for
native or service clients that complete authorization out of band. It exchanges
the code server-side, verifies the ID token, applies the same identity and MFA
policy, and issues the normal app session. The caller supplies its `redirectUri`
with the code and verifier; `OIDC_REDIRECT_URL` is only a fallback for a fixed
client. It is not used by the SvelteKit SPA; the SPA's only Keycloak-hosted
pages are the action links reached from verification and recovery email.

Keycloak's lightweight access tokens may not carry the realm roles. The identity
service retrieves them through the least-privilege `quantify-provisioner`
service account and refreshes the local role when a known app role changes.

## Role and permission synchronization

The local RBAC tables remain the authorization source of truth. Keycloak is
kept as a mirror of the complete role catalogue:

- Every local role is a realm role.
- Every local permission is a managed realm role named
  `permission.<permission-name>`.
- A role's permissions are Keycloak composites of those permission roles.
- Managed roles carry `quantify_managed=true`. Reconciliation only deletes
  stale roles carrying that marker or the `permission.` prefix.
- User role changes remove the old managed realm role and assign the new one;
  permission roles are never direct user mappings.
- Sync runs at startup and every `ROLE_SYNC_INTERVAL` (default 5 minutes), and
  is also exposed as `POST /api/v1/roles/sync` (requires `roles.manage`).
  `GET /api/v1/roles/sync/status` reports missing roles, missing permission
  roles, composite drift, and orphaned managed roles (requires `roles.view`).
- Sync results are logged and exported as `role_sync_runs_total` and
  `role_sync_in_sync` Prometheus metrics. When `ROLE_SYNC_ENABLED=true`,
  `/ready` returns 503 with `role_sync` until the initial reconciliation
  succeeds and whenever the last validation reports drift.

Role names must be 1–64 characters, start with a letter, and contain only
letters, digits, `.`, `_`, or `-`; the `permission.` prefix is reserved. Role
permission updates validate every permission ID before committing. A role
mutation is saved locally first and then reconciled; if Keycloak is unavailable
the API returns 502 and the recurring sync/status endpoint makes the drift
visible. See [ADR 0003](./adr/0003-keycloak-role-sync.md).

## User and customer provisioning

User creation and customer creation no longer write a local password hash.
`POST /auth/register` and `POST /crm/customers` provision the Keycloak user
first, then create the local profile with an empty password column. Customer
creation uses the same verified-email action flow and leaves the local account
inactive until approval. `PUT /users/{id}/password` is the administrator reset
path and calls Keycloak's Admin API; it never writes `users.password`.

## Password recovery

`POST /auth/forgot-password` always returns the same 202 response. For an
existing account it asks Keycloak to send a single-use `UPDATE_PASSWORD` action
link (15-minute lifespan); unverified identities receive the verification and
password-creation link instead. The link opens Keycloak's hosted action page,
and the password never reaches Quantify. `POST /auth/reset-password` is retained
only as a `410 Gone` compatibility response; no app reset token is issued.

## MFA

TOTP enrollment is Keycloak-owned. Quantify generates a 20-character ASCII
shared key, verifies one code, then writes an `otp` credential through the
Keycloak Admin API using Keycloak's credential format. The QR/manual key is the
base32 encoding of that same key. Login calls Keycloak's password grant with the
`totp` parameter; disabling requires the current password and a valid code.
Keycloak does not provide recovery codes, so Quantify does not issue app-owned
ones. A legacy app-owned credential is migrated to Keycloak after its next
successful code check.

`MFA_ENFORCED_ROLES` (default `Admin,Manager` outside the local dev override)
requires those roles to enroll before full access. A password login without
enrollment creates a restricted opaque session that can only read its identity,
use MFA setup/status/enable, refresh, log out, and read public settings. All
business endpoints return 403 until enrollment completes. Enforced roles cannot disable MFA. Enrollment writes the credential to
Keycloak; the restricted session exists only to let the member complete that
one-time setup.

## Keycloak realm

- Realm: `quantify`.
- Roles: `Admin`, `Manager`, `Staff`, `Customer`, `AIService`, every custom
  app role, and the managed `permission.*` catalogue.
- Clients: `quantify-backend` (confidential, direct grant server-side),
  `quantify-provisioner` (service account: manage-users, view-users,
  query-users, view-realm, manage-realm for role reconciliation),
  `quantify-ai-service` (client credentials,
  `AIService`, `quantify-api` audience mapper), `quantify-api` (bearer-only
  audience).
- Password policy: minimum 12, not username/email, history 5.
- Brute force: enabled, failure factor 5, permanent lockout off.
- OTP policy: TOTP, 6 digits, 30 seconds, look-ahead 1.
- Hosted registration and hosted password-reset entry points: disabled, but
  Keycloak action emails (`VERIFY_EMAIL`, `UPDATE_PASSWORD`) are enabled and
  redirect back to `/login` after completion.
- Session: SSO idle/max 8 hours, refresh rotation, no remember-me.
- SMTP: MailHog in development, deployment SMTP in production.
- Events and admin events: enabled with details; user events retain 90 days.
  Keycloak emits event logs to stdout for the Loki pipeline and stores admin
  events in its database. `KeycloakLoginFailureSpike` and `KeycloakAdminChange`
  alert on token failures and administrative writes.

## Hard cutover

The Phase 3 cutover adds `users.email_verified`, `last_login_at`, and
`identity_provider`, and uses `cmd/keycloak-migrate` to create or link every
human local user in Keycloak. The tool supports `-dry-run`, CSV reporting,
Keycloak action-email requests (`-send-app-resets`), and `-require-complete`.
Existing Keycloak users are linked
by username/email; missing or ambiguous emails block the cutover unless the
operator records an approved exception. The AI service remains an explicit
Phase 4 exception.

The full freeze, migration, smoke-test, monitoring, and rollback procedure is in
[phase-3-cutover.md](./phase-3-cutover.md). The local rehearsal evidence is in
[phase-3-readiness.md](./phase-3-readiness.md).

## AI service identity

The Python AI service uses Keycloak client credentials with the confidential
`quantify-ai-service` client. The service account has only the `AIService` realm
role; the client carries an audience mapper for `quantify-api` and a realm-roles
mapper. The backend resolves the AI token to the local `ai-agent` user and the
least-privilege `AIService` role. The AI service no longer reads
`AI_AGENT_PASSWORD` and never sends CSRF headers.

## Configuration

Non-secret backend values:

```text
KEYCLOAK_URL=http://keycloak:8080
KEYCLOAK_REALM=quantify
KEYCLOAK_BACKEND_CLIENT_ID=quantify-backend
KEYCLOAK_PROVISIONER_CLIENT_ID=quantify-provisioner
KEYCLOAK_TIMEOUT=10s
ROLE_SYNC_ENABLED=true
ROLE_SYNC_INTERVAL=5m
OIDC_ISSUER_URL=https://auth.example.com/realms/quantify
OIDC_AUDIENCE=quantify-api
OIDC_CLIENT_ID=quantify-backend
OIDC_REDIRECT_URL=
OIDC_SCOPES=openid profile email
APP_PUBLIC_URL=https://app.example.com
```

`OIDC_ISSUER_URL` must be reachable from the backend and must match the issuer
inside tokens. In Compose, set it only when Keycloak's hostname is configured to
an address the backend can resolve; leave it empty to disable Bearer/JWKS
validation while using the app-owned session flow.

Secrets:

```text
KEYCLOAK_BACKEND_CLIENT_SECRET
KEYCLOAK_PROVISIONER_CLIENT_SECRET
OIDC_CLIENT_SECRET
KEYCLOAK_ADMIN_PASSWORD
KEYCLOAK_DB_PASSWORD
SESSION_SECRET
SMTP_USER
SMTP_PASS
```

## Compose

`docker compose up -d --build keycloak-db keycloak keycloak-bootstrap` starts
Keycloak with its dedicated database and applies the idempotent bootstrap:
client secrets, backend direct grant, action-email redirect URIs, provisioner
roles, and the AI service role.

## Helm

`deploy/helm/quantify-identity` renders:

- Deployment (2+ replicas), Service, public Ingress (only `/realms`,
  `/resources`, `/health`), HPA, PDB, topology spread.
- Realm Secret rendered from `files/realm-quantify.json` with SMTP values.
- ExternalSecret or in-chart Secret for admin/database/client/SMTP credentials.
- Post-install/post-upgrade bootstrap Job.
- NetworkPolicy, ServiceMonitor, PrometheusRule.
- Daily `pg_dump` CronJob with retention and a dedicated PVC.

The infrastructure chart's PostgreSQL init script creates the `keycloak`
database and role on first initialization. Set its password to the same value
as the identity chart's `secrets.dbPassword` (or point `keycloak.db.host` at an
external PostgreSQL with the database and role pre-created). Init scripts only
run on a fresh data directory; existing clusters need the database created
out-of-band.

The realm Secret templates SMTP values from `smtp.*` and
`secrets.smtpUser`/`secrets.smtpPassword`. Set `smtp.auth: "true"` and provide
both credentials when the relay requires authentication; the shipped
staging/production values default to an unauthenticated internal relay. When
`externalSecrets.enabled` is true, the admin/database/client secrets come from
the external store, but the SMTP values must still be supplied through a sealed
values file or `--set-string` so the realm can be rendered; the
`smtp-user`/`smtp-password` keys in the external store are available to the
bootstrap Job for future use.

The admin console is not routed by the public ingress. Use port-forward for
break-glass access.

## Verification

```bash
curl -fsS http://localhost:9005/health/ready
curl -fsS http://localhost:8081/realms/quantify/.well-known/openid-configuration
curl -fsS http://localhost:8081/realms/quantify/protocol/openid-connect/certs
curl -fsS -H "Authorization: Bearer $KEYCLOAK_ACCESS_TOKEN" \
  http://localhost:8080/api/v1/users/me
helm lint deploy/helm/quantify-identity
helm template quantify-identity deploy/helm/quantify-identity
```

## Backup and restore

The identity database is backed up separately from the business database. Helm
runs a daily `pg_dump -Fc` CronJob into a PVC and prunes old dumps. Restore into
a fresh `keycloak` database, start Keycloak, wait for readiness, run the
bootstrap Job, then verify discovery, JWKS, login, MFA, and password reset.
