# Phase 8 Evidence

All files were produced against the local Compose stack or an empty disposable
Postgres database on 2026-11-01. Production infrastructure was not changed.

| File | What it proves |
| :--- | :--- |
| `inventory-depth-live.log` | Batch split, stocktake count, finalize, stock variance, and adjustment history; `INVENTORY_DEPTH_ACCEPTANCE=PASS`. |
| `migration-check.log` | Migration 0017 and all prior migrations apply, revert to zero, and re-apply (`EXIT_MIGRATIONS=0`). |
| `unit-tests.log` | Stocktake, stale-snapshot, complete-count, ledger, and split tests. |
| `integration-tests.log` | Full tagged integration suite, including Postgres depth tests. |
| `make-check.log` | Backend tests, Svelte check, OpenAPI sync, and secret scan. |
| `checks.log` | Backend/frontend builds, Helm lint, and Compose config. |
| `docker-build.log` | Final backend/migrator images with migration 0017. |

Reproduce with the commands in [../phase-8-scope.md](../phase-8-scope.md).
