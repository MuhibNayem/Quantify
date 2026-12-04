# Phase 11 Evidence Manifest

Generated: 2026-10-31T20:15:21Z

## Environment

| Item | Value |
|---|---|
| Go | go version go1.25.1 darwin/arm64 |
| Node | v26.13.0 |
| pnpm | 11.18.0 |
| Docker | 29.9.2 |
| PostgreSQL | 15 (Docker) |
| ApacheBench | This is ApacheBench, Version 2.3 <$Revision: 1923142 $> |

## Consolidated transcript

`acceptance.log` is the line-addressable acceptance transcript.

| Lines | Section |
|---:|---|
| 1–4 | Phase header and scope |
| 5–18 | Migration up/down/up, version 20 (`EXIT_MIGRATIONS=0` at 17) |
| 19–21 | Go build (`EXIT_GO_BUILD=0` at 20) |
| 22–54 | Backend unit suite (`EXIT_UNIT=0` at 53) |
| 55–88 | Tagged integration suite, 248.7 s (`EXIT_INTEGRATION=0` at 87) |
| 89–406 | `make check` (`EXIT_MAKE_CHECK=0` at 405) |
| 407–428 | Frontend production build (`EXIT_FRONTEND_BUILD=0` at 427) |
| 429–436 | Helm lint and Compose config (`EXIT_HELM_LINT=0` at 434, `EXIT_COMPOSE_CONFIG=0` at 435) |
| 437–450 | Docker images (`EXIT_DOCKER_BUILD=0` at 449) |
| 451–458 | Rate-limit 429 regression (`EXIT_RATE_LIMIT_TEST=0` at 457) |
| 459–462 | Pool configuration and migration version 20 |
| 463–490 | Index catalog, 21 Phase 11 indexes |
| 491–647 | Query plans: trigram, FEFO, order history, audit |
| 648–652 | Load-test summary (`LOAD_TEST=PASS` at 651) |
| 653–697 | ApacheBench `/ready`: p95 60 ms, 0 failed, 4,252 rps |
| 698–741 | ApacheBench POS products: p95 80 ms, 0 failed, 1,154 rps |
| 742–744 | Final phase marker (`PHASE11_ACCEPTANCE=PASS` at 743) |
| 746–751 | Database fixture cleanup (`CLEANUP=PASS` at 751) |
| 753–756 | Keycloak fixture cleanup (`CLEANUP_KEYCLOAK=PASS` at 756) |

## Acceptance artifacts

| File | Lines | SHA-256 |
|---|---:|---|
| `docs/phase-11-evidence/ab-pos-products.log` | 43 | `9fb8b2d0aa9985e04b8d96e00f40ae889ffe4f7d73d5b32e7040b867026869e2` |
| `docs/phase-11-evidence/ab-ready.log` | 43 | `ea29fcf751b9955461d63be25d3ea965c5d899c7ee1f0b765d243c153355ff31` |
| `docs/phase-11-evidence/acceptance.log` | 756 | `a47cf96bb1df096ad02b4c36007ced60c2d2c89e631c1fecd264460743f6c1ac` |
| `docs/phase-11-evidence/backend-unit.log` | 31 | `6c214d32b6483f6bd4f523e2a26b172628972d1ac0cd5e121a0c98c0ff654910` |
| `docs/phase-11-evidence/cleanup-keycloak.log` | 3 | `ea0a8c1a9bb6f08a544f0b431c942e05f844ad876b5b1472e3715399c1072f15` |
| `docs/phase-11-evidence/cleanup.log` | 4 | `a3564dc5dede114404f128afb424a202996c15fed53bed9ed2e52632341dd9d4` |
| `docs/phase-11-evidence/compose-config.log` | 1 | `bed6dc36b9132567c25e596edce0fc3ac6001e4b76b71b957d87c0187d0e66cf` |
| `docs/phase-11-evidence/deploy-validation.log` | 6 | `4528674cfcc35e49df28ce522b9113ed594eec4c9ba7d5729645cd624a04c11b` |
| `docs/phase-11-evidence/docker-build.log` | 119 | `aa9a7da8052dce202e9feab17c447f376817728d700bde579ddf2624a969d887` |
| `docs/phase-11-evidence/frontend-build.log` | 954 | `ba73be1c81c0979f5b97251af25cddd77152b71f68c584bd40160609156f9a61` |
| `docs/phase-11-evidence/go-build.log` | 1 | `961503df2822bb64b725354764936e2a12d346e1048ddbca0bc19bcf2074de49` |
| `docs/phase-11-evidence/indexes.log` | 26 | `0a984509103b7060c7ffb9038a174956b46c183f384fb90aefec0a7b8cbf4fc7` |
| `docs/phase-11-evidence/integration.log` | 32 | `4854bb7ec0542fa09ffe0ac09e0b5b08559f7e0c017d7d82f3eea5e1e1678931` |
| `docs/phase-11-evidence/load-test.log` | 3 | `86a858cdd53de27bf2aac2bdd46c420e7a57c7b657d77881320564e6842b325b` |
| `docs/phase-11-evidence/make-check.log` | 316 | `2d8ade87feeb55a022995f9b56f9cbd0e46ee68a270fa89a33ed0d0f0174393b` |
| `docs/phase-11-evidence/migration-check.log` | 12 | `70bbd94c18f7092d91abda98b962f3a87c5e003921f373160489fa3d9fb0a286` |
| `docs/phase-11-evidence/pool-and-version.log` | 2 | `64e56375e6a596eef524f7564070f059899beb49d050d352b2c489d069f1c45b` |
| `docs/phase-11-evidence/query-plans.log` | 155 | `8b3efdc87553b6d2f1999f6e270603644af3991931a7061abc24795f7ef7c753` |
| `docs/phase-11-evidence/rate-limit-test.log` | 6 | `82ab32d20c9c77fc8ffc59bbbe0cabc57d62ee5e6cb23d3bba4288e9cb5a570a` |

## Changed implementation files

| File | SHA-256 |
|---|---|
| `backend/CHANGELOG.md` | `fe33faffc777f69eb22e3deb16934d137b0aac7b6ff28823ec4b4ba84b40c472` |
| `backend/internal/config/config.go` | `c9e870d0ffc4d701d1da5ef03b1dab1c4650624b27e92a28612b1ab844464eec` |
| `backend/internal/config/config_test.go` | `fbeeecc9fdfcd89f0bb1e25579a8dc13fe496f8b1ad83cf5ff191e01de992023` |
| `backend/internal/repository/database.go` | `ed2095fd0d298521ac4521cd9538c358f7118ae161fac6051d68ec754d2a025f` |
| `backend/internal/repository/redis.go` | `05ee3c3667a3e7d8bc39b8e94b631a994c5a3e8d7024d7f5cce61e40d70a1841` |
| `backend/internal/services/settings_service.go` | `f00d844b568cdf28cf96f6333490438280df290e12aaff94586357715af4cb1d` |
| `backend/internal/services/settings_cache_test.go` | `11c4a4e1d97ec3326b520a4d50f2d1e9f14338bb375c963e68240bc5361a9c86` |
| `backend/internal/handlers/ready.go` | `556de251ffb305f6b9bcb85f978a1f8782d96ab828108fe3daa72aa9165e7328` |
| `backend/internal/handlers/sales.go` | `74d597a44c61422dd37284bad63193dc7662479feaa8d588959a3dd02e545161` |
| `backend/internal/handlers/products.go` | `3f80d68f6077b9dae13e3a8abad85e4a93285b7617231f6d3aeaf44d074eed5c` |
| `backend/internal/handlers/return_handler.go` | `b67e8665f3ab0ada12ed52e05fb4df12a53433c3ce74f4797a80aa473c1e590c` |
| `backend/internal/services/purchase_order_service.go` | `d41ee0746027ff3e6b8349de1f3b148bc8436af6d3e0acda702c635a2750ecbf` |
| `backend/internal/services/accounts_receivable.go` | `d6c3323b33312fb41e26353954079dbbab8ea3ad5dc9cb12196d61bc1b80c4f4` |
| `backend/internal/services/accounts_payable.go` | `a1e5b40139d4192fc25ae1d955c7ce83297e4571648577b6f127388fb2ba0a2d` |
| `backend/internal/services/inventory_depth_service.go` | `bb74a41e1096d0ba884bb71d610df706f53bc8fea5a2e991a5fad802df24c73a` |
| `backend/internal/middleware/ratelimit_test.go` | `748540441da794760ad8a4c379d2499d921ab65bfd64ef8b1744a6fd9b6471b7` |
| `backend/internal/router/router.go` | `1cccd1eb805135c59ce0d3b0aa819378dc4d7174b7717dadeb19f3a7fce806e0` |
| `backend/internal/migrations/sql/0020_scale_indexes.up.sql` | `6d9a98b2971a67e0cb94cbfd9e29376f46d9fe0d8c7042e18ededd17b040ce70` |
| `backend/internal/migrations/sql/0020_scale_indexes.down.sql` | `9f3cd5a10bdabd68640aaa937febd31dbede24b0689674ed647ffd00a188d654` |
| `scripts/phase11-load-test.sh` | `f9c2214b85fe17f9683646183040d4806f9b9a18c64f695efc4271a1d9145452` |
| `docker-compose.yml` | `7ee4f2cdaf4627adde83fc569c3834a4dec87c85ef2c5af7831ca7f565d316e6` |
| `deploy/helm/quantify-backend/values.yaml` | `91d6eab119b5aa52a7f0ada2b3d50825c028539c6ed532829948c81ddb289e65` |
| `docs/README.md` | `7c9aa11acc3dcbbba05893259012ad962c18ac45465fb20d17f94221676db256` |
| `docs/performance.md` | `91a862930963070762e4f1306396fc0b3fda9da6a9601b238398c7134fc622e8` |
| `docs/phase-11-scope.md` | `9734c2cda77cadc54756e4b3d8f3f6c584c92eba5525b6559ee5ff614e4bd9a6` |
| `docs/phase-11-readiness.md` | `5e176be06c75cefc1ac00af8c814a21b74162f0ee682fd64bd58d3cd34fae710` |

## Required markers

```bash
grep -nE "EXIT_MIGRATIONS=0|EXIT_GO_BUILD=0|EXIT_UNIT=0|EXIT_INTEGRATION=0|EXIT_MAKE_CHECK=0|EXIT_FRONTEND_BUILD=0|EXIT_HELM_LINT=0|EXIT_COMPOSE_CONFIG=0|EXIT_DOCKER_BUILD=0|LOAD_TEST=PASS|PHASE11_ACCEPTANCE=PASS|CLEANUP=PASS|CLEANUP_KEYCLOAK=PASS" docs/phase-11-evidence/acceptance.log
```

```
17:EXIT_MIGRATIONS=0
20:EXIT_GO_BUILD=0
53:EXIT_UNIT=0
87:EXIT_INTEGRATION=0
405:EXIT_MAKE_CHECK=0
427:EXIT_FRONTEND_BUILD=0
434:EXIT_HELM_LINT=0
435:EXIT_COMPOSE_CONFIG=0
449:EXIT_DOCKER_BUILD=0
651:LOAD_TEST=PASS
743:PHASE11_ACCEPTANCE=PASS
744:Required markers: EXIT_MIGRATIONS=0 EXIT_GO_BUILD=0 EXIT_UNIT=0 EXIT_INTEGRATION=0 EXIT_MAKE_CHECK=0 EXIT_FRONTEND_BUILD=0 EXIT_HELM_LINT=0 EXIT_COMPOSE_CONFIG=0 EXIT_DOCKER_BUILD=0 LOAD_TEST=PASS
751:CLEANUP=PASS
756:CLEANUP_KEYCLOAK=PASS
```

## Notes

- Local Docker boundary only. No staging or production infrastructure was changed.
- Load test used 1,000 seeded products; products, batches, categories, and temporary users were removed afterwards (`cleanup.log`, `cleanup-keycloak.log`).
- `/ready` p95 60 ms and POS products p95 80 ms, both with 0 failed requests.
- The readiness probe now uses a direct `schema_migrations` query; the probe burst test caught and fixed a pool-connection retention issue in the prior golang-migrate wrapper.
- Migration 0020 was verified up/down/up on an empty PostgreSQL 15 database.
