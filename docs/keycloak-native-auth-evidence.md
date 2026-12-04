# Keycloak-Native Auth Evidence

- Date: 2026-10-31
- Environment: local Docker Compose, Keycloak `quantify` realm, MailHog
- Boundary: browser-facing Go API + Keycloak Admin API; no paid identity service

## Registration

`POST /api/v1/auth/register` without a password returned `201` and created a
Keycloak identity with:

```json
{
  "emailVerified": false,
  "enabled": true,
  "requiredActions": ["VERIFY_EMAIL", "UPDATE_PASSWORD"]
}
```

MailHog received the Keycloak `Verify email` message. The local profile was
created inactive (non-first user) and with `EmailVerified=false`; no local
password or reset token was written.

## Password recovery

`POST /api/v1/auth/forgot-password` returned `202` and MailHog received the
Keycloak `Update Your Account` action email. The action link targets
`/login?reset=1`; the legacy `POST /auth/reset-password` returns `410 Gone`.

## Keycloak OTP

1. A Staff test user signed in and received `mfaSetupRequired=true`.
2. `POST /auth/mfa/setup` returned the QR/manual key and stored only a
   short-lived encrypted pending secret in Redis.
3. `POST /auth/mfa/enable` with a valid TOTP code returned `200`.
4. Keycloak listed an `otp` credential for the user; no `user_mfa` row was
   created.
5. A login without the code returned `{"mfaRequired":true,"twoStep":true}`.
6. The same login with the code returned the app user/session.
7. `POST /auth/mfa/disable` with the current password and a fresh code returned
   `200`; Keycloak retained only the password credential and the next login no
   longer required OTP.

## Repository checks

- `go test ./...` passed.
- `go test ./internal/handlers ./internal/keycloak ./internal/services` passed.
- `svelte-check` reported 0 errors.
- `pnpm run build` succeeded.
- `scripts/check-openapi.sh` reported artifacts in sync.
