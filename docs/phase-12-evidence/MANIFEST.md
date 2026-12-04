# Phase 12 Evidence Manifest

Generated: 2026-11-02T10:51:16Z

## Consolidated transcript

`acceptance.log` is the line-addressable transcript.

| Lines | Section |
|---:|---|
| 1–4 | Phase header and local-only scope |
| 5–17 | Migration up/down/up to version 21 (`EXIT_MIGRATIONS=0` at 15) |
| 18–51 | Backend unit suite (`EXIT_UNIT=0` at 50) |
| 52–86 | Tagged integration suite (`EXIT_INTEGRATION=0` at 85) |
| 87–405 | `make check` (`EXIT_MAKE_CHECK=0` at 404) |
| 406–415 | Live PII/retention (`PII_RETENTION_ACCEPTANCE=PASS` at 414) |
| 416–455 | Full-stack DR drill (`DR_RESTORE=PASS` at 454) |
| 456–463 | Helm lint and Compose config |
| 464–480 | Docker images (`EXIT_DOCKER_BUILD=0` at 479) |
| 481–482 | Final acceptance marker |

## Acceptance artifacts

| File | Lines | SHA-256 |
|---|---:|---|
| `docs/phase-12-evidence/acceptance.log` | 482 | `df3a454b297427657bd80ca1e506b1f0de66ab9b8a6be4e86ac5c2972e84e651` |
| `docs/phase-12-evidence/deploy.log` | 6 | `4528674cfcc35e49df28ce522b9113ed594eec4c9ba7d5729645cd624a04c11b` |
| `docs/phase-12-evidence/docker-build.log` | 118 | `e76d3eb312854ca856a607a717a7dc78303af34f8defff3ede21bcf48802c291` |
| `docs/phase-12-evidence/dr-drill.log` | 38 | `caa1e8423e0839fd8adf98c2265868908550cc90c0312ecef530418391e81cca` |
| `docs/phase-12-evidence/integration.log` | 33 | `75010605b4249fe03b573f3caab10f2ca1967446af2fe444ab4205478cb9ac72` |
| `docs/phase-12-evidence/make-check.log` | 317 | `912f4349a4669d9011ee63cfe1ebd256779555cec6d35f9f998ae6ca3d47b23f` |
| `docs/phase-12-evidence/migration-check.log` | 11 | `77c2ecd20940e49b72602d55c310adea2b55936e1e243a86bb0a77cddc11b0ff` |
| `docs/phase-12-evidence/pii-retention.log` | 8 | `8955c1061bf3348c5c11563db6a57c1035e8bef8000cd640aadfc7a3523ace89` |
| `docs/phase-12-evidence/unit.log` | 32 | `bb11961e56586cf9f2e4ccf7b4c8c33d38426d5cd700cf3007b4eeb6a2265080` |

## Implementation files

| File | SHA-256 |
|---|---|
| `backend/internal/pii/pii.go` | `9b75705bd13fe50538accbab01b59ecd8d844f5b21acc9bdd568736347372136` |
| `backend/internal/pii/pii_test.go` | `0b1a2366ef09148d85188325239f096801fe8cb6c1425177dab1637def5838c0` |
| `backend/internal/domain/models.go` | `0d1d671b9d0ef9b25c4ecef3e56732782c81b67dca8009a631c2e940d83ec7a6` |
| `backend/internal/domain/pii_hooks_test.go` | `00a4c763e45617018c612ae585972883d62d0dcea597fab9bb58194bf12e9dee` |
| `backend/internal/migrations/pii_backfill.go` | `f52f8be28aba13282fc96bf566675d2d8308496f51f4fb6b10d97e3e4dc059e2` |
| `backend/internal/migrations/sql/0021_pii_retention.up.sql` | `3f61af4f98cde34423d2933cfe03a1573cb858d7c66e7ba863b969e7afd5a025` |
| `backend/internal/migrations/sql/0021_pii_retention.down.sql` | `3eb8b00e50884bc538c597e17f1b87828a7cc9ab10c58b3ca881272603d6c11d` |
| `backend/internal/services/retention_service.go` | `f49821f5d018c7870988a4f0a47854d82790e00de3615d01963c90696d0f5c9c` |
| `backend/internal/services/retention_service_test.go` | `d350a10f56ef5886d9c334ff2d94e7e0949313734d6fe297cad529c17c239621` |
| `backend/internal/handlers/retention.go` | `fc86d304211106657702b35c703d261fa74e18fecdac4ca13b9828c3dad6abef` |
| `backend/internal/handlers/user.go` | `315649f17a43db7020f1ea686fe52a989a63f8676ea1dfc131b9d51a7262a246` |
| `backend/internal/handlers/crm.go` | `59d2d109d64660713043ffac37cfa43960f42aad67728f88f9df9f95bcf1414b` |
| `backend/internal/handlers/alerts.go` | `38da670750be562720aaa73dbebf22dda3bac8d1f438e2988cf411cde0a63be0` |
| `backend/internal/repository/crm.go` | `c237adea69a6684d71503cb473d11746fdb36a46ed4d6c0de1274b2ea0b037ac` |
| `backend/internal/repository/crm_reports.go` | `4484690334428908433a576c8a026336a1b85ca2082d13a927d81ef303766ee0` |
| `backend/internal/repository/user_repository.go` | `95105c53fd24a383c353885450c3a7be1422fd67f9c61d9ea266d958a8e6386d` |
| `backend/internal/repository/supplier.go` | `c477e1dd9ce0849df3cfa0609ee1c4625bbd7034d7c6dc0ef1bebf798c6cc18f` |
| `backend/internal/config/config.go` | `e38c500f4f400c3dea947892fe4650345d443032b10486b6d5f1858659a7f75a` |
| `backend/internal/bootstrap/app.go` | `d5f96082a7d7f2396be9d420e46d8e118aaf07e040f12e27240f07d3e050590c` |
| `backend/internal/router/groups/operations.go` | `89ff24addb3461d696ddcfca7d6ff074c811e8d14aee2ae9e227b1aafeaef8c3` |
| `backend/internal/router/groups/users.go` | `4a87f2f21c8d6f67b648a08f13345ebd20c05728ad3e5d02144d783a58af9db5` |
| `backend/cmd/keycloak-migrate/main.go` | `f8aa30501adbf9f7fbf7331e382cfb0b5a608f44dbc91ce8a575aee8826d71bb` |
| `deploy/helm/quantify-backend/templates/backup.yaml` | `c53ad7396e34b3c7b4edec8da6229a5dc526b1d2f419710f8f718dbbb70dda19` |
| `deploy/helm/quantify-backend/values.yaml` | `c511a923d6b5a5ad1352cbd7caa23975bd10e65ae37de53230832c653473b6e0` |
| `deploy/k8s/external-secrets/backend-external-secret.yaml` | `dd1cc94d4986687e2232bab599c963d2ef37b8cb3a531c9e5910d51d2e1c299c` |
| `scripts/phase12-dr-drill.sh` | `c91b6a384c484cae07ab1df76ededee2a94fff45a02a7627599d3e6b00e331ee` |
| `scripts/phase12-security-acceptance.sh` | `7c5c36bab265116f13d203c65247309fbc9cd8c6a76651680de9bae2aae0fe55` |
| `docs/phase-12-scope.md` | `30c6f648083a99fe0f454d3a595c0d29501db7ce125dab32b8415e8111a315fc` |
| `docs/phase-12-readiness.md` | `0661267d3256590080d59f53e7f6cc2e0b4177a88d8e6150c5ef01c7e2eb6e8d` |
| `docs/data-retention.md` | `512cf0f5f178c1c7e06e81cb93bae49978a8fe45a02d67507afd43a4152cdfbc` |
| `docs/security.md` | `fadd0d4f6d889145eecdda773656cc53862c58cc4f0ce503700e40a28df3f50c` |
| `docs/runbook.md` | `395ff6b3ddf61771c01bc47648ad554c898023365cf00f7cc3fbf3ae2d7e997e` |

## Required markers

```bash
grep -nE "EXIT_MIGRATIONS=0|EXIT_UNIT=0|EXIT_INTEGRATION=0|EXIT_MAKE_CHECK=0|PII_RETENTION_ACCEPTANCE=PASS|DR_RESTORE=PASS|EXIT_HELM_LINT=0|EXIT_COMPOSE_CONFIG=0|EXIT_DOCKER_BUILD=0|PHASE12_ACCEPTANCE=PASS" docs/phase-12-evidence/acceptance.log
```

```
15:EXIT_MIGRATIONS=0
50:EXIT_UNIT=0
85:EXIT_INTEGRATION=0
404:EXIT_MAKE_CHECK=0
414:PII_RETENTION_ACCEPTANCE=PASS
454:DR_RESTORE=PASS
461:EXIT_HELM_LINT=0
462:EXIT_COMPOSE_CONFIG=0
479:EXIT_DOCKER_BUILD=0
481:PHASE12_ACCEPTANCE=PASS
482:Required markers: EXIT_MIGRATIONS=0 EXIT_UNIT=0 EXIT_INTEGRATION=0 EXIT_MAKE_CHECK=0 PII_RETENTION_ACCEPTANCE=PASS DR_RESTORE=PASS EXIT_HELM_LINT=0 EXIT_COMPOSE_CONFIG=0 EXIT_DOCKER_BUILD=0
```

## Notes

- Local Docker boundary only. No staging or production infrastructure was changed.
- PII live test: user/customer fields ciphertext at rest; reads and encrypted exact email lookup succeeded. Supplier/notification field hooks are covered by the unit suite.
- Retention live test: 1 candidate, 1 purged, 0 failed; Keycloak identity removed, local PII anonymized, `PII_PURGE` audit present.
- DR drill restored application DB (7 users, 0 orders, 0 audit), Keycloak DB (2 realms, 5 users), and MinIO (1 object); RTO 11s, RPO 1s; backup SHA-256 values recorded.
- Temporary users, restore databases/buckets, and markers were removed; final stack stopped.
