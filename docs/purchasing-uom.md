# Unit-Aware Purchasing

`UOM_PURCHASING` enables purchase orders and receipts in a product's configured
purchase unit while inventory remains in the product's base stock unit.

## Semantics

- A PO item stores `UnitID`, `UnitFactor`, and quantities in that purchase unit.
- `BaseOrderedQuantity` and `BaseReceivedQuantity` are the converted base-stock
  quantities used for stock movements.
- A receipt quantity is interpreted in the PO item's purchase unit. The batch
  and stock adjustment use `received × UnitFactor` base units.
- `UnitPrice` is per purchase unit. Batch/stock `UnitCost` is
  `UnitPrice ÷ UnitFactor`.
- Accounts payable and ledger value use the purchase-unit quantity multiplied
  by `UnitPrice`; inventory value therefore agrees with the base quantity and
  base unit cost.
- With the flag off, base-unit purchasing is unchanged. Supplying a `unitId`
  while the flag is off is rejected rather than silently treated as base units.
- Units must be active `ProductUnit` rows for the product. After any receipt,
  the PO item's purchase unit cannot be changed.

## API

`POST /api/v1/replenishment/purchase-orders` and `PUT .../{id}` accept:

```json
{
  "productId": 7,
  "orderedQuantity": 2,
  "unitPrice": 10,
  "unitId": 4
}
```

Receiving stays in the PO unit:

```json
{
  "items": [
    { "purchaseOrderItemId": 12, "receivedQuantity": 2, "batchNumber": "B-1" }
  ]
}
```

The response exposes `Unit`, `UnitFactor`, `BaseOrderedQuantity`, and
`BaseReceivedQuantity` for reconciliation.

## Migration and rollout

Migration `0016_purchase_uom` adds the fields and backfills existing rows as
base-unit quantities with factor `1`. Enable `UOM_PURCHASING` after confirming
the product/unit conversion setup; disable it to stop new unit-aware PO lines,
while historical unit-aware receipts remain readable.
