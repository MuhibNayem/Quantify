# Phase 9 Evidence

All files were produced against the local Compose stack or an empty disposable
Postgres database on 2026-11-01. Production infrastructure was not changed.

| File | What it proves |
| :--- | :--- |
| `acceptance.log` | Canonical consolidated transcript: live acceptance, migration up/down/up, unit tests, full integration suite, `make check`, build gates, and image build. |
| `MANIFEST.md` | Required evidence paths, SHA-256 hashes, and key PASS/exit markers. |
| `financial-controls-live.log` | Period creation, manual journal posting, close lock, blocked posting, reopen, and audit feed; `FINANCIAL_CONTROLS_ACCEPTANCE=PASS`. |
| `migration-check.log` | Migration 0018 and all prior migrations apply, revert to zero, and re-apply (`EXIT_MIGRATIONS=0`). |
| `unit-tests.log` | Period overlap, posting lock, balanced/unbalanced manual entries, and journal feed tests. |
| `integration-tests.log` | Full tagged integration suite, including Postgres period-lock coverage. |
| `make-check.log` | Backend tests, Svelte check, OpenAPI sync, and secret scan. |
| `checks.log` | Backend/frontend builds, Helm lint, and Compose config. |
| `docker-build.log` | Final backend/migrator images with migration 0018. |

Reproduce with the commands in [../phase-9-scope.md](../phase-9-scope.md).
