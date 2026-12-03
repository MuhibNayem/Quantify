# Phase 5 Evidence

All files were produced from the local Compose stack and repository on
2026-10-31. Production infrastructure was not changed.

| File | What it proves |
| :--- | :--- |
| `acceptance.log` | Ordered live acceptance commands with exit markers for MFA enrollment and Keycloak backup/restore; reproducible with `scripts/phase5-acceptance.sh`. |
| `mfa-live.log` | Admin login created a restricted session; identity was readable, business APIs returned 403, app-owned TOTP enrollment succeeded, and the session unlocked (`MFA_ACCEPTANCE=PASS`). |
| `keycloak-backup-restore.log` | Keycloak DB dump restored into a disposable database with matching realm and user counts (`KEYCLOAK_BACKUP_RESTORE=PASS`). |
| `integration-tests.log` | Full `-tags=integration` suite passes (`EXIT_INTEGRATION=0`). |
| `legacy-grep.log` | Reproducible `scripts/phase5-legacy-grep.sh`: no local JWT/config symbols or password column remain; migration 14 is applied; Keycloak event flags are enabled. |
| `make-check.log` | Backend tests, Svelte check, OpenAPI sync, and secret scan pass. |
| `checks.log` | Go build, frontend production build, Helm lint, and Compose config pass. |

Reproduce with the commands in [../phase-5-scope.md](../phase-5-scope.md).
