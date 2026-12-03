# Commercial Pricing Engine

Phase 6 adds customer-specific commercial pricing behind `PRICING_ENGINE`.
When the flag is off, checkout resolves exactly the catalog/ProductUnit price
and applies promotions as before. When enabled, the resolver can override the
catalog price with a negotiated customer rate or a customer-assigned price
book.

## Model

- **Price book** — a named, currency-scoped list with priority and validity
  window.
- **Price rule** — a quantity-tiered fixed price for a product, subcategory, or
  category, optionally scoped to one selling unit.
- **Customer price-book assignment** — attaches a book to a customer with its
  own priority and validity window.
- **Customer price** — a direct customer/product (optionally unit) tier. Direct
  customer prices beat all price-book rules.

All amounts are per selling unit. A rule without `UnitID` is expressed per base
unit and scaled by the ProductUnit factor; a rule with `UnitID` applies only
when that exact selling unit is selected. Books with a non-empty currency must
match the configured app currency.

## Resolution precedence

1. Active direct customer price matching product, quantity, unit, and date.
2. Active assigned price book, matching target specificity:
   product > subcategory > category.
3. Exact-unit rule over a base-unit rule.
4. Highest matching `MinQuantity` tier.
5. Rule priority, then assignment/book priority, then newest id.
6. Catalog/ProductUnit price.

A contract price does not stack with a catalog promotion; catalog prices retain
the existing promotion engine. `OrderItem` persists `CatalogUnitPrice`,
`PriceSource`, and the price-book/rule/customer-price IDs for audit and replay.

## API

All mutation routes require `pricing.write` (Admin/Manager by default); reads
require `pricing.read`. `POST /pricing/quote` requires `pos.access`.

```text
GET/POST        /api/v1/pricing/books
PUT/DELETE      /api/v1/pricing/books/:id
GET/POST        /api/v1/pricing/books/:id/rules
PUT/DELETE      /api/v1/pricing/rules/:id
GET/POST        /api/v1/pricing/customers/:customerId/books
DELETE          /api/v1/pricing/customer-books/:id
GET/POST        /api/v1/pricing/customers/:customerId/prices
PUT/DELETE      /api/v1/pricing/customer-prices/:id
POST            /api/v1/pricing/quote
```

Quote request:

```json
{
  "customerId": 42,
  "currency": "USD",
  "items": [{ "productId": 7, "quantity": 3, "unitId": null }]
}
```

The response reports `unitPrice`, `catalogUnitPrice`, `source`, `label`, and
the matched rule identifiers. Checkout independently resolves the same rules
inside its transaction, so a stale browser quote can never set the charged
price.

## Rollout

1. Apply migration `0015_commercial_pricing`.
2. Leave `PRICING_ENGINE=false`; create books/rules and quote-check them.
3. Enable `PRICING_ENGINE=true` in a canary installation and compare order
   provenance against the catalog.
4. Enable broadly after the pricing and checkout acceptance suite passes.

`GET /api/v1/features` reports `pricingEngine` for the SPA/operator.
