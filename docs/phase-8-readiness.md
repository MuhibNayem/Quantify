# Phase 8 Readiness

- Status: Complete for local Docker/runtime and repository acceptance
- Date: 2026-11-01
- Scope: [phase-8-scope.md](./phase-8-scope.md)
- Evidence: [phase-8-evidence/](./phase-8-evidence/)
- Production change: none. Local Compose and a disposable Postgres migration target were used.

## Delivered

- Migration `0017_inventory_depth`: stocktakes, batch-level stocktake lines,
  and batch split history. Manager receives inventory read/write permissions.
- Batch-level stocktake snapshot, per-line counts, complete-count enforcement,
  stale-snapshot protection, variance adjustment, ledger posting, and audit.
- Batch split/remnant operation preserving quantity, unit cost, expiry, and
  location, with split history and audit.
- Operations UI for cycle counts and wire remnant splitting.
- API routes under `/inventory/stocktakes` and `/inventory/batches/{id}/split`.

## Live evidence

`docs/phase-8-evidence/inventory-depth-live.log`:

```text
PASS batch-split-preserves-total
PASS stocktake-count-saved
PASS stocktake-finalized-with-variance
PASS stocktake-adjustment-audit
INVENTORY_DEPTH_ACCEPTANCE=PASS
EXIT_INVENTORY_DEPTH_ACCEPTANCE=0
```

A 100-unit coil was split into a 30-unit remnant and 70-unit source. A cycle
count of the resulting batches with one −5 variance finalized at 95 units and
recorded a `STOCK_TAKE_CORRECTION` `STOCK_OUT` adjustment.

`docs/phase-8-evidence/migration-check.log` records migration up/down/up
reaching version 17 with `EXIT_MIGRATIONS=0`.

## Residual risks

- A stocktake is batch-level; bin/shelf coordinates and serial-number registries
  are not modeled.
- Offline counting and multi-device conflict merge are future work.
- Ledger posting assumes the chart of accounts is seeded (normal bootstrap).
- Staging/production cutover remains with the owner.
