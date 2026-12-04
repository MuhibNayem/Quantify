# ADR 0002: Deployment-Controlled Phase Flags

- Status: Accepted
- Date: 2026-10-30
- Owners: Platform engineering

## Context

Pricing, unit-aware purchasing, offline idempotency, and the authentication
cutover span multiple releases. Shipping them without a rollback switch would
make a partially deployed phase difficult to disable without rebuilding the
product.

## Decision

Three remaining flags are read at process start from environment or TOML configuration:

- `PRICING_ENGINE` (default `false`)
- `UOM_PURCHASING` (default `false`)
- `OFFLINE_IDEMPOTENCY` (default `false`)

`AUTH_PROVIDER` was removed in Phase 5 when the legacy local-auth path was
deleted; authentication is always Keycloak/OIDC. The remaining flags are
exposed at `GET /api/v1/features`. The endpoint
is read-only and contains no tenant data. Flags do not alter schema by
themselves; each phase ships its migration and tests independently.

## Consequences

- A bad phase can be disabled by restoring the previous environment value and
  restarting the backend.
- Flags are not hot-reloaded, so the restart is an explicit operational step.
- The SPA can hide unfinished surfaces by reading the public flags endpoint.
- Flag values must be recorded in deployment change tickets and included in the
  support bundle.

## Change control

Adding, removing, or changing a flag's default requires updating this ADR, the
environment examples, Compose, Helm values, and the feature-flag documentation.
