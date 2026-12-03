# Phase 11 Readiness — Scale & Efficiency

## Status

Complete. All acceptance gates pass on the local Docker boundary. No staging or
production infrastructure was changed.

## What changed

- **Database pool**: configurable `DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS`,
  `DB_CONN_MAX_LIFETIME`, and `DB_CONN_MAX_IDLE_TIME`, applied at connection
  creation and validated in config.
- **Migration 0020**: trigram and composite indexes for POS search, FEFO,
  order history, inventory movements, ledger, audit, notifications, and user
  listing; reversible down migration.
- **Caching**: settings single-key/public caches (30 s, invalidated on update),
  POS product page cache (5 s), and a 2 s readiness-probe cache. The readiness
  path now reads `schema_migrations` directly instead of constructing a
  golang-migrate driver per probe; the previous pattern retained a pool
  connection and exhausted the pool under a probe burst.
- **Rate limiting**: error handler now wraps the API limiter, so throttled
  requests return HTTP 429, not an empty 200.
- **Bounded lists**: products, sales orders, returns, purchase orders,
  stocktakes, AR, and AP cannot materialize unbounded result sets.
- **Cache nil-safety**: Redis helpers fail open when Redis is not configured,
  preventing test/tool panics and cache-outage crashes.
- **Load tooling**: `scripts/phase11-load-test.sh`, seeded local regression
  run, and query-plan evidence.

## Verification

| Gate | Result | Evidence |
|---|---|---|
| Migration up/down/up to version 20 | PASS | `docs/phase-11-evidence/migration-check.log`, `EXIT_MIGRATIONS=0` |
| Backend unit suite | PASS | `docs/phase-11-evidence/backend-unit.log`, `EXIT_UNIT=0` |
| Tagged integration suite | PASS (248.7 s) | `docs/phase-11-evidence/integration.log`, `EXIT_INTEGRATION=0` |
| `make check` | PASS | `docs/phase-11-evidence/make-check.log`, `EXIT_MAKE_CHECK=0` |
| Production frontend build | PASS | `docs/phase-11-evidence/frontend-build.log`, `EXIT_FRONTEND_BUILD=0` |
| Helm lint | PASS | `docs/phase-11-evidence/deploy-validation.log`, `EXIT_HELM_LINT=0` |
| Compose config | PASS (with required env) | `docs/phase-11-evidence/compose-config.log`, `EXIT_COMPOSE_CONFIG=0` |
| Docker images | PASS | `docs/phase-11-evidence/docker-build.log`, `EXIT_DOCKER_BUILD=0` |
| Load, `/ready` | p95 60 ms, 0 failed, 4,252 rps | `docs/phase-11-evidence/ab-ready.log`, `LOAD_TEST=PASS` |
| Load, POS products | p95 80 ms, 0 failed, 1,154 rps | `docs/phase-11-evidence/ab-pos-products.log`, `LOAD_TEST=PASS` |

## Operational notes

- `pg_trgm` must be installable by the migration role. The bundled Postgres
  image supports it; a managed database must enable the contrib extension
  before applying migration 0020.
- Size `DB_MAX_OPEN_CONNS` against Postgres `max_connections`; see
  `docs/performance.md`.
- The POS product cache is intentionally short (5 s). Checkout still validates
  stock inside its transaction; stale reads cannot create oversell.
- Readiness probes are cached for 2 s per replica. This does not replace
  liveness monitoring; `/health` remains uncached.
- The load numbers are local Docker regression indicators. Re-baseline on the
  customer's hardware and data size.

## Rollback

1. Revert the application image to the previous release.
2. Keep migration 0020 applied; its indexes are additive and harmless to the
   previous binary.
3. If a full schema rollback is required, run `0020_scale_indexes.down.sql`
   with the release tooling. It drops only the Phase 11 indexes and leaves
   `pg_trgm` installed for other consumers.
