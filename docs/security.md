# Security

This document describes the Quantify backend's threat model, the controls that
mitigate each threat, and operational procedures for secrets and key rotation.
For how these controls are wired into the request path, see
[architecture.md §5](./architecture.md).

> Most of the controls below were introduced in the Phase 1 security hardening.
> The authoritative record is `backend/CHANGELOG.md` (Phase 1 section).

---

## 1. Threat model (STRIDE-lite)

The system is a single-tenant inventory/POS backend exposing a JSON API, a
WebSocket channel, payment-gateway callbacks, and webhook integrations. The
table maps each STRIDE category to the most relevant threats and the controls
in place.

| # | STRIDE | Threat | Control(s) | Reference |
| :-- | :----- | :----- | :--------- | :-------- |
| T1 | **Spoofing** | Forged/stolen credential used to impersonate a user. | Keycloak verifies the password and brute-force policy; the browser receives only a 256-bit opaque session handle (no JWT). Redis stores the session keyed by `sha256(handle)` under the single-tenant installation. | `handlers/auth.go`, `auth/opaque_session.go` |
| T2 | Spoofing | Weak/guessed secrets allow session forgery. | Boot fails fast if `SESSION_SECRET` or MinIO keys are empty or match known defaults. Keycloak client secrets come from the deployment secret store. | `config/config.go` `validateCriticalConfig` |
| T3 | Spoofing | Cross-Site WebSocket hijacking. | WS requires an `Origin` header matching `WS_ALLOWED_ORIGINS`; empty origins rejected. | `handlers/websocket.go` |
| T4 | Spoofing | Forged payment gateway callback. | SSLCommerz IPN verifies the gateway **MD5 signature** using `SSLCOMMERZ_STORE_PASSWORD` before persisting any transaction. | `services/payment_service.go` |
| T5 | **Tampering** | CSRF: forged state-changing request from a victim's browser. | Per-user CSRF token required on `POST/PUT/PATCH/DELETE` (`X-CSRF-Token`); validated against the authenticated user. | `middleware/csrf.go` |
| T6 | Tampering | Privilege change leaves stale CSRF tokens valid. | All CSRF tokens for affected users are revoked on `AssignPermissions` / `UpdateRole`. | `auth/csrf.go`, `repository/role_repository*.go` |
| T7 | Tampering | SQL/TSQuery injection via search input. | Global search uses `websearch_to_tsquery('english', ?)` with bound parameters; report timezones are validated (`[A-Za-z0-9/_+-]`) and bound, not interpolated. | `repository/search.go`, `repository/reporting_repository.go` |
| T8 | Tampering | Race conditions corrupt stock/financial state. | Checkout, transfers, adjustments, and returns run in transactions with `SELECT … FOR UPDATE` row locks (FEFO batch allocation). | `services/checkout.go`, `stock_allocator.go`, `handlers/stock.go` |
| T9 | **Repudiation** | User denies a discount, settings change, or permission grant. | Best-effort `AuditLog` rows for discounts ≥ 10%, settings updates (`{old,new}`), and role permission grants; surfaced via `/reports/audit/voids`. | `repository/audit_log.go` |
| T10 | **Information Disclosure** | Account enumeration via CRM lookups. | `GetCustomer` resolves natural identifiers only (email/phone/username) and returns a uniform `404 {"error":"customer not found"}`; internal IDs use the explicit `/crm/customers/id/:id` route and CRM lookups are restricted to the Customer role. | `handlers/crm.go`, `repository/crm.go` |
| T11 | Information Disclosure | Notification endpoints leak other users' data. | Notification handlers reject requests with no `user_id` in context (401); ownership-checked routes cannot be bypassed. | `handlers/notifications.go` |
| T12 | Information Disclosure | Committed secrets / default credentials. | `.gitignore` covers `.env`, `.env.local`, `.env.*.local`; `.env.example` is a template only; no hard-coded password hashes in source. | `backend/.gitignore`, P1.T1/T7/T8 |
| T13 | Information Disclosure | Clickjacking / MIME sniffing / data exfil via browser. | `SecurityHeaders()` sets HSTS, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy`, CSP `default-src 'self'`, `Permissions-Policy`. | `middleware/security_headers.go` |
| T14 | **Denial of Service** | Unbounded report/list queries exhaust memory. | Pagination on heavy endpoints (e.g. `ListAllOrders`, basket analysis); report responses cached in Redis with configurable TTLs. | `handlers/sales.go`, `repository/reporting_repository.go` |
| T15 | DoS | A panicking product blocks the alert sweep. | Cron alert scan wraps each product in `recover()`; failures are logged per product. | `handlers/alerts.go` |
| T16 | DoS | Open WebSocket to arbitrary origins floods the hub. | Origin allowlist (T3) + first-message auth within 5s or the connection is closed. | `handlers/websocket.go` |
| T17 | **Elevation of Privilege** | User accesses routes beyond their role. | `RequirePermission` per route; permissions cached 60s and invalidated on mutation. Admin bypass is explicit and intentional. | `middleware/permission.go` |
| T18 | Elevation of Privilege | Long-lived browser sessions widen the attack window. | Opaque sessions use an 8-hour TTL, rotate the handle on refresh, and encrypt the complete Redis payload with AES-GCM; logout, password reset, and administrator reset revoke immediately. Legacy refresh-token TTL remains only for API clients. | `handlers/auth.go`, `auth/opaque_session.go`, `services/identity.go`, `config/config.go` |
| T19 | Elevation of Privilege | AI agent could retain Admin privileges. | Phase 4 moved the AI service to Keycloak client credentials and the local `AIService` role; `ai-agent` has no local password and the token is restricted to the configured read/write permissions. | `migrations/seed_ai_user.go`, `services/identity.go`, realm `AIService` |
| T20 | Elevation of Privilege | Stale permissions served from cache after a demotion. | Permission cache TTL is 60s (down from 1h) and `InvalidateRoleCache` runs on every role mutation. | `repository/role_repository*.go` |

---

## 2. Authentication & authorization model

- **Transport**: assume TLS termination in front of the backend; HSTS is set
  unconditionally. CORS is restricted to `CORS_ALLOWED_ORIGINS` with
  credentials enabled.
- **Identity provider**: Keycloak is bundled per installation with its own
  PostgreSQL database. Realm roles are `Admin`, `Manager`, `Staff`, `Customer`,
  `AIService`, all custom app roles, and the managed `permission.*` catalogue;
  local RBAC remains the source of authorization.
- **Login**: the SvelteKit pages own the visible forms and call
  `POST /api/v1/auth/login`. The backend verifies the password through a
  confidential Keycloak direct-grant client, resolves the subject through the
  userinfo endpoint, and creates an encrypted application session. No Keycloak
  page is displayed and no Keycloak token reaches JavaScript.
- **API clients**: a Keycloak Bearer access token is validated against OIDC
  discovery/JWKS, issuer, expiry, and audience. Lightweight tokens without
  `sub` use the userinfo endpoint. The local user is resolved by
  `keycloak_sub`; inactive users receive 403. There is no legacy Bearer JWT
  path.
- **Session**: a 256-bit random handle is stored in an `HttpOnly`,
  `SameSite=Lax`, `Secure` cookie. Redis stores the complete payload encrypted
  with AES-GCM (`v1:` envelope) under `opaque_session:<sha256(handle)>`. A
  per-user index supports immediate revocation on password reset.
- **Second factor**: TOTP is stored as a Keycloak `otp` credential. The backend
  verifies one code before writing the credential through the Admin API, and
  login passes the code to Keycloak's password grant as `totp`. Keycloak does not
  issue recovery codes, so Quantify does not create app-owned ones. A legacy
  app-owned credential is migrated on its next successful use.
- **Recovery**: `POST /auth/forgot-password` always returns the same response.
  For verified identities the backend asks Keycloak to send a single-use
  15-minute `UPDATE_PASSWORD` action email; unverified identities receive the
  verification and password-creation link. The password never reaches Quantify.
  `POST /auth/reset-password` returns `410 Gone`.
- **Registration and provisioning**: `POST /auth/register` and customer creation
  create a Keycloak user with no password and required actions `VERIFY_EMAIL`
  and `UPDATE_PASSWORD`, then create the local business row without a local
  password hash. The first human account becomes an active Admin; later
  self-registration is limited to Staff/Customer and remains pending until an
  administrator approves it. `PUT /users/{id}/password` is the only active
  administrator password-write path and calls Keycloak's Admin API.
- **CSRF tokens**: a non-HttpOnly `csrf_token` cookie is issued at login and
  refresh and must be echoed in `X-CSRF-Token` on unsafe methods (double-submit);
  rotated on refresh; invalidated on logout and on role/permission changes.
- **Rate limiting**: Redis-backed per client IP, with a stricter budget for
  login/register/recovery/MFA. The limiter fails open if Redis is unavailable.
- **Authorization**: permission-based RBAC with an explicit Admin bypass. See
  [business_logic.md §1](./business_logic.md) and
  [access_control.md](./access_control.md).
- **WebSocket auth**: browsers authenticate from the session cookie sent on the
  handshake, then send `{"type":"auth"}` as the first message within 5 seconds.
  The legacy `?token=` query parameter is ignored.
- **Keycloak administration**: the admin console is not exposed through the
  public ingress. Operators port-forward the service or use an internal-only
  ingress. The backend uses the least-privilege `quantify-provisioner` client
  for user creation, role assignment, password resets, and the scoped
  `manage-realm` capability required to mirror custom roles and permission
  composites into the realm. The role-sync endpoint is gated by
  `roles.manage`; see ADR 0003.

---

## 3. Secret handling

### 3.1 Storage and injection

- Secrets are provided via **environment variables** (or an optional TOML file),
  never committed. Precedence: defaults → TOML → env (`config.LoadConfig`).
- `.env` and variants are git-ignored. `backend/.env.example` documents keys
  with placeholder values only.
- In Docker Compose the backend reads `backend/.env` via `env_file`.

### 3.2 Required secrets

The backend **refuses to start** if any of these is missing or set to a known
default (`my_secret_key`, `my_refresh_secret_key`, `minioadmin`,
`minioadmin4321`, `secret`, `changeme`, `password`, `12345`, empty):

| Variable | Purpose |
| :--- | :--- |
| `SESSION_SECRET` | AES-GCM key derivation for the complete Redis session payload and refresh token. |
| `PII_ENCRYPTION_KEY` | AES-256-GCM key for user/customer/supplier PII. Back it up separately; changing it requires re-encryption. |
| `KEYCLOAK_BACKEND_CLIENT_SECRET` | Confidential direct-grant client used server-side to verify passwords. |
| `KEYCLOAK_PROVISIONER_CLIENT_SECRET` | Service account for user creation, role assignment, password resets, and managed role/permission reconciliation. |
| `KEYCLOAK_ADMIN_PASSWORD` | Initial Keycloak administrator; rotate after bootstrap. |
| `KEYCLOAK_DB_PASSWORD` | Dedicated Keycloak database password. |
| `MINIO_ACCESS_KEY_ID` / `MINIO_SECRET_ACCESS_KEY` | Object storage credentials. |
| `SSLCOMMERZ_STORE_PASSWORD` | Gateway auth + IPN signature verification (required, validated). |
| `RABBITMQ_URL` | Broker connection (required). |

### 3.3 AI service identity and MFA secrets

The realm includes an `AIService` client-credentials account with the
`AIService` realm role. The AI service still uses its legacy agent credential
until the Phase 4 cutover; do not treat the realm role alone as the completed
AI migration. TOTP credentials are stored in Keycloak's credential store. The
legacy `user_mfa` table is retained only for migration and is deleted after the
credential is written to Keycloak.

### 3.4 Field-level PII protection

Customer/user names, email, phone, and address are encrypted with AES-256-GCM
at the GORM model boundary (`internal/pii`, domain hooks). Supplier contact
fields and notification addresses use the same boundary. Email and phone use
deterministic encryption so uniqueness constraints and exact lookups continue
to work; names/addresses use random nonces. The global search index excludes
PII. Exact email/phone and username lookups remain available; fuzzy search over
encrypted names/addresses is intentionally not performed. `PII_ENCRYPTION_KEY`
is the dedicated key; if unset it falls back to `SESSION_SECRET` for migration
compatibility.

The encryption key must be backed up separately from database dumps. Changing
the key requires an offline decrypt-and-re-encrypt migration; it is not
automated in this release, and changing it without re-encryption makes PII
unreadable and fails closed. Keycloak owns the identity copy of email/name/phone;
protect its database and volume with storage encryption and backups.

### 3.5 General rules

- Generate secrets with a CSPRNG (e.g. `openssl rand -base64 48`).
- Never log secrets. The retired AI agent password is no longer used; the AI
  service authenticates with Keycloak client credentials.
- Rebuild binaries (`go build ./cmd/server`) before deploy; do not ship
  committed binaries, which may embed stale hashes.

---

## 4. Key rotation runbook

Rotating `SESSION_SECRET` invalidates every encrypted session payload and
therefore every existing session. Plan for a forced re-login.

### 4.1 Prepare

1. Generate new secrets:
   ```bash
   openssl rand -base64 48   # SESSION_SECRET
   ```
2. Update the secret store / `backend/.env` (or orchestrator secrets). Do **not**
   commit them.

### 4.2 Rotate (rolling)

1. Apply the new env to the backend deployment.
2. Restart/redeploy the backend. Existing opaque sessions fail to decrypt and
   are rejected; clients must sign in again.
3. All existing application sessions and CSRF tokens are invalid; clients
   receive 401 and must log in again.
4. Verify: `GET /ready` returns healthy; a fresh login succeeds; an old session
   returns 401.

### 4.3 Zero-downtime (optional)

The session secret is a single AES-GCM key. A dual-key window is not built in;
the supported procedure is the rolling rotation in §4.2, accepting one forced
re-login.

### 4.4 MinIO / gateway credentials

- **MinIO**: rotate the access key in MinIO, update `MINIO_ACCESS_KEY_ID` /
  `MINIO_SECRET_ACCESS_KEY`, redeploy. Confirm `/ready` (which pings MinIO) is
  healthy.
- **SSLCommerz / bKash**: rotate via the provider console, update the env vars,
  redeploy. For SSLCommerz, the same `SSLCOMMERZ_STORE_PASSWORD` is used for
  outgoing auth and IPN verification, so both update together.

### 4.5 Keycloak client secrets

The backend, provisioner, and AI service each have a confidential client. To
rotate one:

1. Generate a new secret and update the Keycloak client through the Admin API
   or `kcadm.sh`.
2. Update the matching secret in the deployment secret store in the same
   maintenance window.
3. Restart the backend and AI service; verify a login, a registration, and an
   AI-service client-credentials call.

Rotating the Keycloak administrator password does not invalidate user sessions;
use it only for break-glass access and keep the admin console internal.

### 4.6 Post-rotation checklist

- [ ] Old sessions return 401.
- [ ] Fresh login, Keycloak OTP prompt, refresh, and logout work.
- [ ] Password reset revokes the existing session.
- [ ] `/ready` healthy (DB, Redis, AMQP, MinIO).
- [ ] AI service obtains a Keycloak client-credentials token.
- [ ] No secrets appear in logs or VCS history.

---

## 5. CI security gates

`/.github/workflows/ci.yml` runs on every PR:

- `go vet ./...`, `golangci-lint`, `go test -race ./...`
- `pnpm run check` and `pnpm run build`
- migration up/down/up against an empty PostgreSQL database
- OpenAPI generated-file drift
- gitleaks secret scan
- `gosec ./...` (static security analysis), `govulncheck`, Trivy, SBOM, and
  cosign image signing

### 5.1 Historical exposure (resolved)

A committed `ZAI_API_KEY` in `ai-service/.env` at commit `c15d24d` was revoked
at the provider. The dead fingerprint is recorded in `.gitleaksignore` so the
full-history scan stays green; no live credential remains. Do not reuse the old
key or remove the ignore entry without recording the rotation.

---

## 6. Related documents

- [architecture.md](./architecture.md)
- [business_logic.md](./business_logic.md)
- [runbook.md](./runbook.md)
- `backend/CHANGELOG.md` (Phase 1 security hardening)
