# Performance & Capacity

This document describes the scale controls introduced in Phase 11 and the
operational defaults for a single-tenant Quantify installation.

## Database connection pool

Every backend replica opens a bounded pool:

| Variable | Default | Purpose |
|---|---:|---|
| `DB_MAX_OPEN_CONNS` | `50` | Hard cap on concurrent database connections per replica |
| `DB_MAX_IDLE_CONNS` | `10` | Warm connections retained between bursts |
| `DB_CONN_MAX_LIFETIME` | `30m` | Recycles connections through PgBouncer/Postgres restarts |
| `DB_CONN_MAX_IDLE_TIME` | `5m` | Returns idle capacity to Postgres |

The values are loaded from the environment and applied in
`repository.InitDB` (and the one-shot migrator uses a conservative pool).
Size replica pools against `max_connections`:

```
replicas × DB_MAX_OPEN_CONNS + migration/ops reserve < postgres max_connections
```

For example, two API replicas with 50 connections each need Postgres
`max_connections` of at least 120 to leave room for migrations, monitoring,
and administration.

## Indexes

Migration `0020_scale_indexes` adds indexes for the read paths that grow with
transaction volume:

- **POS/catalog search**: GIN trigram indexes on `products.name`,
  `products.sku`, and `products.barcode_upc`; `(status, category_id)`.
- **FEFO stock selection**: partial `(product_id, location_id, expiry_date)`
  and `(location_id, product_id)` indexes for positive batch quantities.
- **Order history**: `(user_id, order_date DESC)`,
  `(customer_id, order_date DESC)`, `(status, order_date DESC)`, and
  `(order_id, product_id)`.
- **Inventory movements**: stock-adjustment product/location + timestamp,
  purchase-order status + creation time, returns status + creation time.
- **Ledger**: journal date + source, and account + entry.
- **Audit/notifications**: user/action + timestamp, and user/read/triggered.
- **Users**: active status + role for the admin list.

`CREATE EXTENSION IF NOT EXISTS pg_trgm` is part of the migration. PostgreSQL
contrib must be available on the managed database; it is included in the
bundled `postgres:15-alpine` image.

## Read caches

| Cache | Key | TTL | Invalidation |
|---|---|---|---|
| Product catalog pages | `products:page:...` | 5 min | Product create/update/delete clears `products:*` |
| POS product pages | `pos:products:v2:...` | 5 s | Short TTL; checkout revalidates stock authoritatively |
| Single setting | `settings:key:<key>` | 30 s | `UpdateSetting` deletes the key |
| Public settings | `settings:public` | 30 s | `UpdateSetting` deletes the public payload |
| Readiness | in-process | 2 s | Per replica; bounds external probe fan-out |

Readiness uses a direct `schema_migrations` query plus dependency pings, then
caches the verdict for 2 seconds. Do not replace that query with a new
golang-migrate driver per probe; the driver wrapper retains a pool connection
and a burst of probes can exhaust `DB_MAX_OPEN_CONNS`.

Reporting caches retain their existing TTLs (5 minutes to 24 hours) and are
invalidated through the reporting service's existing `NotifyReportUpdate`
paths.

Redis is optional for unit tests and local tools: cache helpers fail open when
no Redis client is configured, so a cache outage degrades latency rather than
availability.

## Bounded responses

The following endpoints now cap their result sets:

- `GET /products` — page >= 1, 1–200 rows.
- `GET /sales/products` — page >= 1, 1–1000 rows (POS search surface).
- `GET /sales/orders` — default 100, maximum 200.
- `GET /returns` — default 100, maximum 200.
- `GET /replenishment/purchase-orders` — 200 most recent.
- `GET /inventory/stocktakes` — 200 most recent.
- AR/AP outstanding lists — 500 rows per call.

## Local load test

`scripts/phase11-load-test.sh` creates a temporary Keycloak administrator,
logs in through the normal OIDC session flow, and runs ApacheBench against a
running local stack. It requires the same Keycloak environment variables as the
other acceptance scripts and `ab` on `PATH`.

```bash
export KEYCLOAK_DB_PASSWORD=...
export KEYCLOAK_ADMIN_PASSWORD=...
export KEYCLOAK_BACKEND_CLIENT_SECRET=...
export KEYCLOAK_PROVISIONER_CLIENT_SECRET=...
export KEYCLOAK_AI_CLIENT_SECRET=...
bash scripts/phase11-load-test.sh
```

The recorded Phase 11 run used 1,000 seeded products, 5,000 `/ready` requests
at 50 concurrent connections, and 1,000 POS product requests at 25 concurrent
connections:

```
LOAD name=ready p95_ms=60 failed=0 rps=4252.06
LOAD name=pos-products p95_ms=80 failed=0 rps=1153.70
LOAD_TEST=PASS
```

These are local Docker numbers for regression trending, not a production
capacity promise. Re-run against the customer's hardware and database size.

## Rate limiting

The API-wide limiter is configured with `RATE_LIMIT_REQUESTS` and
`RATE_LIMIT_WINDOW` (defaults `300` per minute). Auth endpoints have their own
bucket via `AUTH_RATE_LIMIT_REQUESTS` / `AUTH_RATE_LIMIT_WINDOW`.
Rate-limit rejections now render as HTTP 429 through the shared error handler;
they previously could be emitted before the handler was registered and appear
as an empty 200.

## Checking plans

To inspect a hot query in a live database:

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT products.id, products.name, COALESCE(SUM(batches.quantity), 0) AS stock
FROM products
LEFT JOIN batches ON batches.product_id = products.id
WHERE products.deleted_at IS NULL
  AND products.name ILIKE '%search term%'
GROUP BY products.id, products.name
LIMIT 50;
```

`docs/phase-11-evidence/query-plans.log` contains the local plans for POS
search, FEFO batch selection, order history, and audit lookup.
