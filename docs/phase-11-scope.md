# Phase 11 — Scale & Efficiency

## Objective

Make Quantify predictable under production load without changing business
semantics or the single-tenant deployment model. The phase focuses on four
measurable levers:

1. **Database connections** — bounded, configurable pool per backend replica.
2. **Hot-path indexes** — composite and trigram indexes for POS search, FEFO
   batch selection, order history, ledger, audit, and notification reads.
3. **Read caching** — Redis caches for settings and POS product pages, and a
   short readiness-probe cache to stop probe bursts from fanning out to every
   dependency.
4. **Bounded response sizes** — explicit maxima on paginated/list endpoints so
   a single request cannot materialize an unbounded table.

## In scope

- `DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS`, `DB_CONN_MAX_LIFETIME`, and
  `DB_CONN_MAX_IDLE_TIME` configuration and pool wiring.
- Migration `0020_scale_indexes` (up/down/up verified).
- POS product cache (5 second TTL), settings cache (30 second TTL), readiness
  probe cache (2 second TTL).
- Correct HTTP status for rate-limit rejections (429 through `ErrorHandler`).
- Pagination/limit hardening for products, sales orders, returns, purchase
  orders, stocktakes, AR, and AP lists.
- A reproducible local load script (`scripts/phase11-load-test.sh`) and query
  plan evidence.

## Out of scope

- Staging and production infrastructure changes.
- Multi-tenant data partitioning; each installation keeps its own database.
- Distributed cache invalidation beyond Redis, which is already the shared
  cache layer in the supported deployment.

## Acceptance targets

| Gate | Target |
|---|---|
| Migration up/down/up | version 20, clean |
| Backend unit suite | exit 0 |
| Tagged integration suite | exit 0 |
| `make check` | exit 0 (backend, Svelte, OpenAPI, secret scan) |
| Production frontend build | exit 0 |
| Helm lint / Compose config | exit 0 |
| Docker images | build exit 0 |
| Local load, `/ready` | 0 failed, p95 < 500 ms |
| Local load, POS products | 0 failed, p95 < 500 ms |
