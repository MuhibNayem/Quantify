# ADR 0003 — Keycloak role and permission synchronization

- **Status:** Accepted
- **Date:** 2026-10-31
- **Owner:** Backend / Identity

## Context

Quantify has an application-owned RBAC model: `roles`, `permissions`, and
`role_permissions` in the business database drive authorization. Keycloak
provides authentication and a realm-role catalog. Before this decision, only a
small fixed set of realm roles were mirrored from Keycloak into Quantify on
login; custom roles and permission changes were local-only. That created drift,
made custom roles fail for managed users, and left active sessions with stale
roles.

## Decision

The local database remains the authorization source of truth. Keycloak is the
enterprise-visible identity and role catalog, kept synchronized in one
direction:

1. Every local role is a Keycloak realm role.
2. Every local permission is a managed Keycloak realm role named
   `permission.<name>`.
3. A local role's permissions are represented as Keycloak **composite** roles.
4. Managed roles carry the `quantify_managed=true` role attribute. Sync only
   deletes stale roles with this marker (or the `permission.` prefix); it never
   touches unrelated realm roles.
5. User role changes remove the old managed app role from the Keycloak user and
   assign the new one. Permission roles are never direct user mappings.
6. `POST /api/v1/roles/sync` forces reconciliation;
   `GET /api/v1/roles/sync/status` reports missing roles, missing permission
   roles, composite drift, and orphaned managed roles.
7. Sync runs at startup and every `ROLE_SYNC_INTERVAL` (default 5 minutes), with
   Prometheus metrics and structured logs. It is enabled by
   `ROLE_SYNC_ENABLED` and requires the provisioner client to have
   `manage-realm` in addition to its existing user-management roles.

## Consequences

- Custom roles and arbitrary permission grants are represented in Keycloak
  without a second permission catalogue.
- Local role/permission edits are reflected in Keycloak within the sync window;
  a failed sync is reported to the caller and remains visible as drift.
- Keycloak tokens can contain the composite permission role names. Application
  authorization still resolves permissions from the local database; permission
  roles are filtered out when choosing the user's app role.
- The provisioner has broader realm permissions than before. The sync endpoint
  is gated by `roles.manage` and the service account remains the only holder of
  those credentials.
- Deleting a role that is still assigned to a Keycloak user can fail. The
  reconciliation report surfaces the orphan rather than silently forcing role
  removal from users.
- Sync is eventually consistent across replicas. The sync service serializes
  its own work, and concurrent role creation is handled as an idempotent
  conflict.

## Alternatives considered

- **Make Keycloak the permission source of truth.** Rejected: permissions are a
  product authorization concern, Keycloak has no native permission model, and
  the local RBAC tables already back audit and UI contracts.
- **Keep permissions only locally and sync role names only.** Rejected by the
  requirement that every role and permission be visible and managed in
  Keycloak, and it leaves no composite representation of grants.
- **Synchronous dual-write without reconciliation.** Rejected: external calls
  cannot participate in the database transaction; drift would be invisible.
