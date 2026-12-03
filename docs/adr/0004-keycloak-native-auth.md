# ADR 0004: Keycloak-Native Registration, Recovery, and OTP

- Status: Accepted
- Date: 2026-10-31
- Owners: Platform engineering
- Supersedes: ADR 0001 sections 3, 7, and 8; the no-hosted-page consequence

## Context

ADR 0001 deliberately kept registration, password recovery, and TOTP enrollment
inside the product UI. That required Quantify to store reset tokens and OTP
secrets, issue recovery codes, and reimplement behavior Keycloak already owns.
The trusted local reference implementation (`sightglass`) demonstrates the
supported Keycloak-native pattern:

- create users with no password and required actions;
- send Keycloak action emails for verification and password changes;
- store TOTP as a Keycloak `otp` credential and pass `totp` to the password
  grant.

## Decision

1. Registration creates a Keycloak user with no credentials, required actions
   `VERIFY_EMAIL` and `UPDATE_PASSWORD`, and sends Keycloak's verification email.
   The local row is created for product roles and approval state only and is
   marked unverified until the first successful Keycloak login.
2. Password recovery asks Keycloak to send a single-use `UPDATE_PASSWORD` action
   email. Unverified identities receive the verification link instead. No reset
   token is stored in Quantify and `POST /auth/reset-password` returns `410`.
3. TOTP enrollment generates a 20-character ASCII shared key, verifies one code,
   and writes a Keycloak `otp` credential. The QR/manual key is the base32
   encoding of the same bytes. Login passes the code to Keycloak as `totp`.
4. Keycloak hosts the action pages reached from email links. The product still
   owns the visible sign-in and account pages; no Keycloak token is exposed to
   browser JavaScript.
5. A legacy app-owned `user_mfa` credential remains readable only for migration.
   After its next successful code check, or after a new enrollment, it is written
   to Keycloak and deleted locally.
6. Keycloak's Admin API remains a server-side boundary using the dedicated
   provisioner service account. Browser clients never call Keycloak administratively.

## Consequences

- Operators must configure Keycloak SMTP and register the app login redirect URI
  for each installation's public URL.
- Keycloak owns action-token lifetime, single-use behavior, brute-force
  accounting, and OTP validation.
- Quantify no longer stores TOTP secrets or recovery-code hashes for new
  enrollments; backups of the Keycloak database become the second-factor backup.
- Existing installations must reconcile the `quantify-backend` redirect URIs
  (`/login`, `/login?verified=1`, `/login?reset=1`) before enabling the flow.
- The SvelteKit `/reset-password` page is informational only.

## Change control

Changing MFA ownership, action-token ownership, or the browser/Keycloak trust
boundary requires a superseding ADR.
