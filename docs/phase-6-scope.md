# Phase 6 Scope and Acceptance

- Phase: 6 — Commercial pricing engine
- Status: local Docker/runtime and repository acceptance complete
- Evidence: [phase-6-evidence/](./phase-6-evidence/)
- Production infrastructure/cutover: deferred by the owner until after all phases

## In scope

| Requirement | Implementation | Acceptance |
| :--- | :--- | :--- |
| Customer price books | `PriceBook`, `PriceRule`, `CustomerPriceBook` models and migration 0015 | migration up/down/up; live API |
| Quantity tiers | `MinQuantity`/`MaxQuantity` resolve highest matching tier | live quote qty 3 selects the qty-3 tier |
| Customer-specific contracts | Direct `CustomerPrice` overrides assigned books | live quote qty 5 selects the direct rate |
| Unit-aware pricing | Rule/customer unit IDs; base-unit rules scale by ProductUnit factor | service unit test |
| Checkout authority | `SalesService` resolves inside the checkout transaction, not from the browser | live checkout subtotal and order item |
| Audit/provenance | `OrderItem.CatalogUnitPrice`, `PriceSource`, price-book/rule/customer-price IDs | live order item verification |
| Safe rollout | `PRICING_ENGINE` off preserves catalog/promotion behavior | resolver disabled unit test; flag docs |
| Management API | CRUD books/rules/assignments/customer prices; quote endpoint | live API exercise |
| POS display | POS refreshes customer/quantity quotes and uses them for cart totals | Svelte check/build |
| RBAC | `pricing.read`/`pricing.write`; Admin/Manager grants; quote uses `pos.access` | permission query/live admin |

## Out of scope

- Currency conversion or FX rates; a book with a different currency is skipped.
- Tax jurisdictions, contract documents/e-signature, and pricing approval workflow.
- Staging/production deployment and data migration; the owner handles infrastructure
  after all phases.

## Reproduce

```bash
cd backend && go test ./... && go test -tags=integration ./test/integration -count=1
cd client && pnpm run check && pnpm run build
```

With the local stack, `PRICING_ENGINE=true`, and Keycloak credentials:

```bash
export KEYCLOAK_DB_PASSWORD=...
export KEYCLOAK_ADMIN_PASSWORD=...
bash scripts/phase6-pricing-acceptance.sh
```
