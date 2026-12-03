# Phase 7 Evidence

All files were produced against the local Compose stack or an empty disposable
Postgres database on 2026-10-31. Production infrastructure was not changed.

| File | What it proves |
| :--- | :--- |
| `uom-live.log` | Unit-aware PO creation, receiving, base-stock conversion, and batch unit cost; `UOM_ACCEPTANCE=PASS`. |
| `migration-check.log` | Migration 0016 and all prior migrations apply, revert to zero, and re-apply (`EXIT_MIGRATIONS=0`). |
| `unit-tests.log` | PO unit conversion and existing purchasing tests. |
| `integration-tests.log` | Full tagged integration suite, including the UOM receipt test. |
| `make-check.log` | Backend tests, Svelte check, OpenAPI sync, and secret scan. |
| `checks.log` | Backend/frontend builds, Helm lint, and Compose config. |
| `docker-build.log` | Final backend/migrator images with migration 0016. |

Reproduce with the commands in [../phase-7-scope.md](../phase-7-scope.md).
