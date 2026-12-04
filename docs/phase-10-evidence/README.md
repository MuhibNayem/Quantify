# Phase 10 Evidence

All files were produced against the local Compose stack, an empty disposable
Postgres database, or the production client build on 2026-11-01. Production
infrastructure was not changed.

| File | What it proves |
| :--- | :--- |
| `acceptance.log` | Consolidated transcript for live replay, migration, unit, integration, make, build, and image checks. |
| `MANIFEST.md` | Required paths, hashes, and key PASS/exit markers. |
| `offline-idempotency-live.log` | First checkout, duplicate replay, stock deduplication, and distinct-key checkout; `OFFLINE_IDEMPOTENCY_ACCEPTANCE=PASS`. |
| `migration-check.log` | Migration 0019 and all prior migrations apply, revert to zero, and re-apply (`EXIT_MIGRATIONS=0`). |
| `unit-tests.log` | Replay, pricing/checkout, stocktake, period, and ledger tests. |
| `integration-tests.log` | Full tagged integration suite. |
| `make-check.log` | Backend tests, Svelte check, OpenAPI sync, and secret scan. |
| `checks.log` | Backend/frontend builds, Helm lint, and Compose config. |
| `docker-build.log` | Final backend/migrator images with migration 0019. |

Reproduce with the commands in [../phase-10-scope.md](../phase-10-scope.md).
