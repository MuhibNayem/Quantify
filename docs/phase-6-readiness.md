# Phase 6 Readiness

- Status: Complete for local Docker/runtime and repository acceptance
- Date: 2026-10-31
- Scope: [phase-6-scope.md](./phase-6-scope.md)
- Evidence: [phase-6-evidence/](./phase-6-evidence/)
- Production change: none. Local Compose and a disposable Postgres migration target were used.

## Delivered

- Migration `0015_commercial_pricing`: price books, quantity-tiered rules,
  customer assignments, direct customer rates, order-item price provenance,
  and pricing RBAC grants.
- `PricingService` resolves direct customer rates, then assigned books by
  product/subcategory/category specificity, exact unit, highest minimum
  quantity, priority, and recency. Currency-mismatched books are skipped.
- Checkout resolves prices inside the sale transaction. Contract prices do not
  stack with catalog promotions; catalog prices keep the existing promotion
  path. Order items persist catalog price, source, and matched IDs.
- `POST /pricing/quote` and admin CRUD endpoints with audit rows.
- POS requests effective quotes after customer/cart changes and uses them for
  cart totals; `/pricing` provides price-book and tier management.
- `PRICING_ENGINE` remains off by default; enabling it activates the resolver.

## Live evidence

`docs/phase-6-evidence/pricing-live.log`:

```text
PASS quantity-tier-price-quote
PASS catalog-price-preserved
PASS negotiated-customer-price
PASS contract-price-at-checkout
PASS order-item-price-provenance
PRICING_ACCEPTANCE=PASS
EXIT_PRICING_ACCEPTANCE=0
```

The live checkout stored `unit_price=6.0`, `catalog_unit_price=20.0`,
`price_source=price_book`, `price_book_id=...`, and `price_rule_id=...`.

`docs/phase-6-evidence/migration-check.log` records the migration up/down/up
reaching version 15 on an empty Postgres database with `EXIT_MIGRATIONS=0`.

## Residual risks

- Currency is validated but not converted; contracts must use the configured
  app currency or remain empty.
- Price-rule management accepts product/category IDs; the UI currently exposes
  product ID entry rather than a richer product picker.
- Contract approval workflow, effective-date scheduling UI, and customer
  self-service price visibility are future work.
- Staging/production cutover remains with the owner.
