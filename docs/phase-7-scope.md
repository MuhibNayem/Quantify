# Phase 7 Scope and Acceptance

- Phase: 7 — Purchasing and unit-aware receiving
- Status: local Docker/runtime and repository acceptance complete
- Evidence: [phase-7-evidence/](./phase-7-evidence/)
- Production infrastructure/cutover: deferred by the owner until after all phases

## In scope

| Requirement | Implementation | Acceptance |
| :--- | :--- | :--- |
| Purchase unit on PO lines | `PurchaseOrderItem.UnitID`, `UnitFactor`, `BaseOrderedQuantity` | live PO creation via API |
| Receiving in purchase units | `ReceivePurchaseOrder` converts to base stock using stored factor | live receive and stock check |
| Base inventory correctness | Batch/stock-adjustment quantities use base units; unit cost is per base unit | live batch quantity/cost; unit test |
| AP/ledger value | Receipt value uses PO-unit quantity × PO-unit price | service/integration tests |
| Existing data safe | Migration 0016 backfills old lines as factor 1/base quantities | migration up/down/up |
| Rollout flag | `UOM_PURCHASING` off preserves base purchasing and rejects unit IDs | unit tests/docs |
| UI | PO detail shows purchase unit, conversion, and per-unit price | Svelte check/build |
| API compatibility | `unitId` optional on create/update; receiving uses stored PO unit | live API exercise |

## Out of scope

- Receiving against a different unit than the PO line; convert at the PO or
  create a separate line.
- Supplier price lists, landed-cost allocation, and multi-currency purchasing.
- Staging/production deployment and data migration; the owner handles
  infrastructure after all phases.

## Reproduce

```bash
cd backend && go test ./... && go test -tags=integration ./test/integration -count=1
cd client && pnpm run check && pnpm run build
```

With the local stack, `UOM_PURCHASING=true`, and Keycloak credentials:

```bash
export KEYCLOAK_DB_PASSWORD=...
export KEYCLOAK_ADMIN_PASSWORD=...
bash scripts/phase7-uom-acceptance.sh
```
