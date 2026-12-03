# Quantify Documentation

This directory contains specification, operations, and reference documentation
for the Quantify backend. Start with the core docs below; the API contract is
in [`backend/api/openapi.yaml`](../backend/api/openapi.yaml).

## Core specification

| Document | What it covers |
| :--- | :--- |
| [architecture.md](./architecture.md) | Layered design (Handler → Service → Repository), the DI container, ADRs (router split, golang-migrate, koanf config), deployment topology, and the request lifecycle. |
| [business_logic.md](./business_logic.md) | RBAC model and permission catalog, checkout flow (FEFO, locking, promotions, tax, loyalty), return flow, bulk import lifecycle, and settings-driven loyalty tiers. |
| [security.md](./security.md) | STRIDE-lite threat model, controls per threat, secret handling, and the key rotation runbook. |
| [identity.md](./identity.md) | Keycloak realm, verified registration, action-email recovery, Keycloak OTP, opaque sessions, Helm, and backups. |
| [keycloak-native-auth-evidence.md](./keycloak-native-auth-evidence.md) | Local live evidence for keyless registration, Keycloak action emails, and OTP enrollment/login/disable. |
| [feature-flags.md](./feature-flags.md) | Phase 0 rollout flags, defaults, and rollback rules. |
| [pricing-engine.md](./pricing-engine.md) | Phase 6 customer contracts, price books, quantity tiers, quote API, and checkout provenance. |
| [purchasing-uom.md](./purchasing-uom.md) | Phase 7 unit-aware purchase orders, receiving conversions, and base-stock accounting. |
| [inventory-depth.md](./inventory-depth.md) | Phase 8 batch cycle counts, variance posting, and wire-remnant batch splitting. |
| [financial-controls.md](./financial-controls.md) | Phase 9 accounting periods, posting locks, manual journals, and audit feed. |
| [offline-reliability.md](./offline-reliability.md) | Phase 10 offline app shell, IndexedDB checkout queue, and idempotent replay. |
| [performance.md](./performance.md) | Phase 11 connection pools, indexes, caches, bounded lists, and load-test procedure. |
| [phase-12-scope.md](./phase-12-scope.md) | Phase 12 PII, retention, backup, and DR scope. |
| [phase-12-readiness.md](./phase-12-readiness.md) | Phase 12 implemented controls and live evidence. |
| [phase-11-scope.md](./phase-11-scope.md) | Phase 11 scope and acceptance matrix. |
| [phase-11-readiness.md](./phase-11-readiness.md) | Phase 11 implementation, load evidence, and rollback notes. |
| [phase-10-scope.md](./phase-10-scope.md) | Phase 10 scope and acceptance matrix. |
| [phase-10-readiness.md](./phase-10-readiness.md) | Phase 10 implementation, live replay evidence, and residual risks. |
| [phase-9-scope.md](./phase-9-scope.md) | Phase 9 scope and acceptance matrix. |
| [phase-9-readiness.md](./phase-9-readiness.md) | Phase 9 implementation, live control evidence, and residual risks. |
| [phase-8-scope.md](./phase-8-scope.md) | Phase 8 scope and acceptance matrix. |
| [phase-8-readiness.md](./phase-8-readiness.md) | Phase 8 implementation, live depth evidence, and residual risks. |
| [phase-7-scope.md](./phase-7-scope.md) | Phase 7 scope and acceptance matrix. |
| [phase-7-readiness.md](./phase-7-readiness.md) | Phase 7 implementation, live UOM evidence, and residual risks. |
| [phase-6-scope.md](./phase-6-scope.md) | Phase 6 scope and acceptance matrix. |
| [phase-6-readiness.md](./phase-6-readiness.md) | Phase 6 implementation, live pricing evidence, and residual risks. |
| [phase-0-readiness.md](./phase-0-readiness.md) | Phase 0 guardrails, approvals, snapshots, and CI acceptance evidence. |
| [phase-2-scope.md](./phase-2-scope.md) | Phase 2 OIDC/session scope, acceptance matrix, and reproducer. |
| [phase-2-readiness.md](./phase-2-readiness.md) | Phase 2 implementation and live acceptance evidence. |
| [phase-3-scope.md](./phase-3-scope.md) | Phase 3 migration/hard-cutover scope and acceptance matrix. |
| [phase-3-cutover.md](./phase-3-cutover.md) | Freeze, migrate, smoke-test, monitor, and rollback runbook. |
| [phase-3-readiness.md](./phase-3-readiness.md) | Phase 3 implementation, rehearsal evidence, and residual risks. |
| [phase-4-scope.md](./phase-4-scope.md) | Phase 4 frontend/AI scope and acceptance matrix. |
| [phase-4-readiness.md](./phase-4-readiness.md) | Phase 4 app-owned auth, AI client credentials, E2E evidence, and residual risks. |
| [data-retention.md](./data-retention.md) | Retention policy for identity, sessions, audit, backups, PII, and logs. |
| [threat-model.md](./threat-model.md) | Frozen trust boundaries, STRIDE review, residual risks, and review cadence. |
| [adr/](./adr/) | Accepted architecture decisions, including auth and feature flags. |
| [runbook.md](./runbook.md) | Health checks, common incidents (Postgres/Redis/RabbitMQ/MinIO down, job backlog), deploy and rollback procedures. |

## Reference & guides

| Document | What it covers |
| :--- | :--- |
| [access_control.md](./access_control.md) | Mapping of permissions to sidebar items and UI routes, plus recommended role configurations. |
| [reports_user_guide.md](./reports_user_guide.md) | End-user guide to the reporting suite. |
| [report-walkthrough.md](./report-walkthrough.md) | Technical walkthrough of report implementation. |
| [shop_owner_manual.md](./shop_owner_manual.md) | Operator-facing manual for running a store on Quantify. |
| [bulk_import_hardening_plan.md](./bulk_import_hardening_plan.md) | Design notes behind the confirmation-gated bulk import. |
| [backend_analysis.md](./backend_analysis.md) | Historical backend analysis notes. |
| [log-shipping.md](./log-shipping.md) | Log shipping / aggregation notes. |

## Where else to look

- **API contract:** `backend/api/openapi.yaml` (Swagger UI at `/swagger/` when running).
- **Change history:** `backend/CHANGELOG.md` — the authoritative record of behavior changes per phase.
- **Config reference:** the environment variable table in the root [`README.md`](../README.md), sourced from `backend/internal/config/config.go`.
