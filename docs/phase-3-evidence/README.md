# Phase 3 Evidence

Raw artifacts captured on 2026-10-31 from a disposable database, local
Keycloak, and a local app-owned reset mock.

| Artifact | Content |
| :--- | :--- |
| [acceptance.log](./acceptance.log) | Full `scripts/phase3-acceptance.sh` run; exit 0 |
| [dry-run.csv](./dry-run.csv) | Pre-migration classification report |
| [live.csv](./live.csv) | Live create/link report with email results |
| [rerun.csv](./rerun.csv) | Idempotency rerun; only `already_linked` |
| [migration-check.log](./migration-check.log) | Migration up/down/up at version 13 |
| [unit-tests.log](./unit-tests.log) | Focused Go tests, 100 PASS entries |
| [make-check.log](./make-check.log) | `make check`; OpenAPI sync and secret scan green |
| [build-and-gates.log](./build-and-gates.log) | Go build, frontend check/build, Helm lint, Compose config |
| [docker-build.log](./docker-build.log) | Backend image build and `/app/inventory-keycloak-migrate -h` |

The acceptance transcript records 8 scanned users, 3 created, 1 linked, 1
missing email, 1 invalid email, 1 unsupported role, 1 AI exception, 4 app-owned
reset requests, old-password rejection after linking (200 before, 400 after), a
successful snapshot restore, and an idempotent rerun.

No production credentials or tokens are present. Keycloak UUIDs are identity
references, not credentials; the migration-check command uses the disposable
Compose database default.
