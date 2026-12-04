# Inventory Depth and Wire-Shop Operations

Phase 8 adds batch-level cycle counts and batch splitting for cut goods/remnants.

## Stocktakes / cycle counts

`POST /api/v1/inventory/stocktakes` snapshots every non-empty batch at a
location (optionally filtered by product IDs). Each line records its batch,
system quantity, and landed unit cost.

1. Counts are submitted with `PUT /inventory/stocktakes/{id}/counts`.
2. Finalization requires every line to be counted and refuses to run if a
   batch changed after the snapshot.
3. Each variance updates the batch quantity and writes a
   `STOCK_TAKE_CORRECTION` stock adjustment with previous/new product totals.
4. Positive variance posts to inventory adjustment gain; negative variance
   posts to shrinkage through the ledger.
5. The stocktake is marked `FINALIZED` with an audit record; cancellation is
   allowed until finalization.

```json
{
  "locationId": 2,
  "productIds": [7],
  "notes": "Aisle 3 cycle count"
}
```

```json
{
  "counts": [
    { "lineId": 41, "countedQuantity": 65, "notes": "cut end" }
  ]
}
```

## Batch split / wire remnants

`POST /api/v1/inventory/batches/{batchId}/split` moves part of a batch into a
new batch without changing total stock or valuation:

```json
{
  "quantity": 30,
  "batchNumber": "REMNANT-30FT",
  "reason": "wire cut"
}
```

The new batch inherits product, location, expiry, and unit cost. The source
quantity is reduced, and a `BatchSplit` audit row is recorded. This is useful
for coils/spools where the cut piece and remnant need separate traceability.

## Permissions

- `inventory.read`: view stocktakes and lines.
- `inventory.write`: create/count/finalize/cancel stocktakes and split batches.
- Admin has all; Manager receives both in migration 0017 / role seeding.

## UI

The Operations page includes a cycle-count panel (location snapshot, per-line
counts, save/finalize) and a split/remnant panel.
