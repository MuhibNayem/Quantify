# Phase 8 Scope and Acceptance

- Phase: 8 — Inventory depth and wire-shop operations
- Status: local Docker/runtime and repository acceptance complete
- Evidence: [phase-8-evidence/](./phase-8-evidence/)
- Production infrastructure/cutover: deferred by the owner until after all phases

## In scope

| Requirement | Implementation | Acceptance |
| :--- | :--- | :--- |
| Batch-level cycle count | `Stocktake`/`StocktakeLine` snapshot per location | live API and unit test |
| Physical count capture | Submit counted quantities per line with notes | live API |
| Variance posting | Finalize adjusts batch quantity and writes `STOCK_TAKE_CORRECTION` | live stock and history |
| Snapshot safety | Finalization rejects batches changed after snapshot | unit test |
| Complete counts | Every line must be counted before finalize | unit test |
| Ledger impact | Positive variance to adjustment gain, negative to shrinkage | unit test |
| Wire remnant split | Split source batch into a new same-cost batch, preserving total | live API and unit test |
| Auditability | `BatchSplit` row and audit log per split; stocktake audit | live/unit tests |
| Permissions | Manager gets `inventory.read/write`; Admin has all | migration/seed |
| UI | Operations page cycle-count and split panels | Svelte check/build |

## Out of scope

- RFID/serial-number registry and bin-level coordinates.
- Offline stocktake capture and multi-device conflict resolution.
- Staging/production deployment and data migration; the owner handles
  infrastructure after all phases.

## Reproduce

```bash
cd backend && go test ./... && go test -tags=integration ./test/integration -count=1
cd client && pnpm run check && pnpm run build
```

With the local stack and Keycloak credentials:

```bash
export KEYCLOAK_DB_PASSWORD=...
export KEYCLOAK_ADMIN_PASSWORD=...
bash scripts/phase8-inventory-depth-acceptance.sh
```
