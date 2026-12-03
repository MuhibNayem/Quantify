# Phase 6 Evidence

All files were produced against the local Compose stack or an empty disposable
Postgres database on 2026-10-31. Production infrastructure was not changed.

| File | What it proves |
| :--- | :--- |
| `pricing-live.log` | Admin-created price book/tier, customer assignment, quote, direct rate, checkout, and order-item provenance; `PRICING_ACCEPTANCE=PASS`. |
| `migration-check.log` | Migration 0015 and all prior migrations apply, revert to zero, and re-apply (`EXIT_MIGRATIONS=0`). |
| `unit-tests.log` | Pricing resolver, tier, unit, and checkout contract tests. |
| `integration-tests.log` | Full tagged integration suite. |
| `make-check.log` | Backend tests, Svelte check, OpenAPI sync, and secret scan. |
| `checks.log` | Backend/frontend builds, Helm lint, and Compose config. |
| `docker-build.log` | Final backend/migrator images with migration 0015. |

Reproduce with the commands in [../phase-6-scope.md](../phase-6-scope.md).
