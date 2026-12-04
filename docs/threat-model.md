# Threat Model

- Version: 1.0
- Frozen: 2026-10-30
- Review cadence: every phase boundary and after any identity-boundary change
- Controls detail: [security.md](./security.md)

## Assets

| Asset | Why it matters |
| :--- | :--- |
| Business database | Orders, stock, payments, customer PII, ledger entries |
| Keycloak database | Password hashes, realm clients, roles, session and event data |
| Opaque sessions in Redis | Bearer-equivalent handles for authenticated users |
| Keycloak client secrets | Server-side credential verification and provisioning |
| Keycloak OTP credentials | Second-factor material |
| Backups and exports | Offline copies of all of the above |

## Trust boundaries

1. Browser → SvelteKit/Go API over TLS. The browser is untrusted; it holds only
   the opaque session handle and the non-secret CSRF token.
2. Go API → Keycloak over the internal network. Confidential client secrets and
   Keycloak tokens stay on the server.
3. Go API → PostgreSQL, Redis, RabbitMQ, and MinIO. These are private
   installation services, not shared across customers.
4. Operators → Keycloak admin console. The console is internal-only; break-glass
   access uses port-forward or an internal ingress.
5. Webhooks/payment callbacks → Go API. Requests are authenticated by signature
   or shared secret and are rate-limited.

## STRIDE review

| Category | Threat | Primary controls |
| :--- | :--- | :--- |
| Spoofing | Stolen password or session handle | Keycloak brute-force policy, opaque 256-bit sessions, HttpOnly/Secure cookie, immediate rotation/revocation |
| Spoofing | Forged payment callback | Provider signature verification before persistence |
| Spoofing | Forged API identity | Opaque session lookup; legacy Bearer JWT only during cutover; WebSocket origin allowlist |
| Tampering | CSRF on state-changing requests | Double-submit CSRF bound to the user; SameSite=Lax |
| Tampering | Stock/financial race conditions | Transactions and row locks in checkout, transfers, adjustments, returns |
| Tampering | SQL/query injection | Bound parameters; validated timezone/query fragments |
| Repudiation | Denied discount, permission, or settings change | Audit records for discounts, settings, role grants, and void/discount events |
| Information disclosure | Account/customer enumeration | Uniform login and recovery responses; natural-identifier CRM lookups; no numeric-ID magic |
| Information disclosure | Tokens readable by JavaScript | Keycloak tokens never leave the server; only opaque session and CSRF cookies reach the browser |
| Information disclosure | Secret leakage | Secret scan CI gate, git-ignored env files, ExternalSecrets in Helm |
| Denial of service | Credential stuffing or auth flooding | Per-IP rate limits, stricter auth budget, Keycloak brute-force lockout |
| Denial of service | Unbounded reports/lists | Pagination and cached report responses |
| Elevation of privilege | Role escalation | Local RBAC permissions; first-user Admin bootstrap; later self-registration limited and inactive until approval |
| Elevation of privilege | AI service over-privilege | Known residual risk until Phase 4 moves it to the least-privilege AIService client |
| Elevation of privilege | Admin console exposure | Public ingress excludes `/admin`; internal-only access |

## Residual risks and owners

| Risk | Phase to close | Owner |
| :--- | :--- | :--- |
| AI service still uses a legacy Admin agent credential | Phase 4 | Platform |
| MFA is available but not enforced for Admin/Manager | Phase 5 | Platform |
| Email verification is marked at registration rather than proven by link | Phase 4 | Platform |
| Legacy JWT/password routes remain routable during cutover | Phase 5 | Platform |
| Backup restore has not been drilled in production | Phase 12 DR gate: local full-stack drill passes; production drill remains an installation handoff | Operations |
| PII field-level encryption is not implemented | Closed in Phase 12 for business DB user/customer/supplier fields; Keycloak identity PII at rest depends on its database/volume encryption | Platform |
| Keycloak admin events are not yet shipped to Loki/audit | Phase 5 | Platform |

## Assumptions

- TLS terminates at the ingress; HSTS is set by the backend.
- The installation network is private; Keycloak, PostgreSQL, Redis, RabbitMQ,
  and MinIO are not exposed directly to the public internet.
- The customer controls the host, backups, and the Keycloak admin credential.
- No untrusted template or theme code is installed into Keycloak.
