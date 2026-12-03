# Phase 7 Readiness

- Status: Complete for local Docker/runtime and repository acceptance
- Date: 2026-10-31
- Scope: [phase-7-scope.md](./phase-7-scope.md)
- Evidence: [phase-7-evidence/](./phase-7-evidence/)
- Production change: none. Local Compose and a disposable Postgres migration target were used.

## Delivered

- Migration `0016_purchase_uom`: unit, factor, base ordered/received fields; old
  PO lines are backfilled as base quantities with factor 1.
- `PurchaseOrderItem` now stores the purchase unit, conversion factor, and base
  quantities. `UnitPrice` remains per purchase unit.
- Unit-aware PO creation/update resolves active `ProductUnit` rows and rejects
  unit changes after receipts.
- Receiving converts PO-unit quantities to base-stock batch and adjustment
  quantities, stores base unit cost, and values AP/ledger at the PO-unit price.
- `UOM_PURCHASING` controls the new path; off remains base-unit purchasing.
- PO detail UI shows the purchase unit and per-unit price.
- Email and PO responses include unit information.

## Live evidence

`docs/phase-7-evidence/uom-live.log`:

```text
PASS po-unit-conversion
PASS receive-unit-converts-to-base
PASS base-stock-and-batch-cost
UOM_ACCEPTANCE=PASS
EXIT_UOM_ACCEPTANCE=0
```

A 2-dozen order at 10 per dozen produced 24 base units, a base unit cost of
10/12, and a `RECEIVED` PO.

`docs/phase-7-evidence/migration-check.log` records migration up/down/up
reaching version 16 with `EXIT_MIGRATIONS=0`.

## Residual risks

- The receiving API assumes the PO line's unit; receiving in a different unit
  requires converting or creating a separate line.
- The PO creation UI remains replenishment-driven; manual PO creation with a
  unit selector is API-first.
- Landed costs, supplier price lists, and multi-currency purchasing are future
  work.
- Staging/production cutover remains with the owner.
