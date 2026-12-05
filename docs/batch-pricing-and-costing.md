# Batch pricing, costing and warranty: how Quantify does it

This note explains how Quantify handles batches that have different prices, supplier price changes, the costing method, and warranties. It also covers how each of these flows into the accounts.

## What market leaders do

| Practice | Who does it | Quantify |
|---|---|---|
| Store **MRP and selling price per batch**, bill each batch at its own price | Odoo lot-pricing apps, Logic ERP, GoFrugal, Marg/BUSY (batch-wise MRP stock), Zoho Inventory (batch price management) | `Batch.SellingPrice`, `Batch.MRP`, and setting `batch_pricing_mode = batch` |
| On an **MRP or price change**, old stock keeps its batch price and new stock gets the new one | SAP (batch-specific conditions over material price), GoFrugal "Change selling … batch wise" | Old batches keep their price; a new receipt sets its own price; `PATCH /batches/:id/pricing` reprices a single batch |
| Suggest a **new selling price when cost moves**, for example "same margin" | Zoho (sales margin on new batches), GoFrugal | The receive form flags cost changes of 0.5% or more and suggests `catalog × newCost / oldCost` |
| **Batch cost drives COGS**, so profit is known per batch | SAP B1 serial/batch valuation | `order_item_batches` records each batch's cost and price; the Product performance page shows it |
| **Costing**: FIFO or weighted average, with **no LIFO** | IAS 2.25 (and BFRS) has prohibited LIFO since the 2003 revision; Business Central and SAP B1 offer FIFO and average | Setting `inventory_costing_method`: `fefo` (default), `fifo` or `wac` |
| **Price change does not revalue stock** | Business Central "Adjust Item Costs/Prices" changes only the unit *price* | Repricing changes the selling price only. Cost, GL 1200 and past profit are untouched. |

## The rules in the code

### Checkout
1. Stock is issued in costing-method order: FEFO (earliest expiry) or FIFO (oldest receipt). A cashier can **pin a batch** using `batchId`.
2. Each batch drawn is stamped with its **shelf price** (its own price, or the catalog price if it has none) and its **MRP**.
3. In `batch` mode, a line's unit price is the **quantity-weighted batch price**. For example, 2 units at 120 plus 1 unit at 130 bills 123.33 each, 370 in total. A pack-unit price is scaled by the same ratio.
4. Promotions and price books then apply on top. The **MRP is a ceiling**: prices are clamped to it, and manual overrides above it are refused.
5. COGS is the real carrying value of the batches consumed. Revenue and COGS post to the GL exactly as before.

### Receiving
- PO receipts record **supplier, PO and PO line** on the batch, plus the original `ReceivedUnitCost`. Optional per-batch selling price, MRP and serials can be added.
- The supplier price list (`product_suppliers`) is refreshed with the last purchase price.
- The product's purchase price is set to the latest landed cost.

### Weighted average cost (WAC)
- On every receipt, and once when switching to WAC, all open batches of the product are re-valued to `total value ÷ total qty`.
- The **total value is preserved to 4 dp**; the last batch absorbs rounding. GL 1200 therefore needs no entry.
- `ReceivedUnitCost` keeps each batch's original buying price for reports.

### Warranty and claims
- Each product has a warranty policy: days, type, provider, terms, and serial tracking (`none`, `optional` or `required`).
- At checkout, serials are validated: one per unit when required, and a serial that has already been sold is refused. Certificates are issued per serial, or per line when no serials are captured.
- Certificates can be looked up by warranty number, invoice, serial/IMEI or customer phone. The phone is stored with deterministic encryption.
- Claim workflow: Received → Diagnosing → Sent to vendor → In repair → Repaired / Replaced / Rejected → Handed over.
- **Replaced** issues one unit from stock (`WARRANTY_REPLACEMENT`) and posts its cost as Dr 5450 Warranty Expense, or Dr 1310 Vendor Claims Receivable when the cost is charged to the vendor, against Cr 1200 Inventory.
- **Repaired** can record a cash repair cost, posted as Dr 5450 or 1310 against Cr 1000.

## Sources
- Zoho Inventory, batch price management: https://www.zoho.com/au/inventory/help/advanced-inventory-tracking/batch-price-management/batch-price-management.html
- Odoo lot-based pricelist / lot MRP apps: https://apps.odoo.com/apps/modules/18.0/lot_based_pricelist and https://apps.odoo.com/apps/modules/18.0/stock_lot_mrp
- GoFrugal, change selling price (batch-wise): https://community.gofrugal.com/portal/en/kb/articles/change-selling-28-10-2025
- Logic ERP, batch-wise MRP-wise stock: https://kb.logicerp.com/logic-erp-in-action-a-feature-overview/retail/inventory-management/batch-wise-mrp-wise-stock
- SAP Business One, serial/batch valuation: https://learning.sap.com/courses/managing-logistics-in-sap-business-one/exploring-the-inventory-valuation-methods-in-sap-business-one
- Business Central, costing methods: https://learn.microsoft.com/dynamics365/business-central/design-details-costing-methods
- IAS 2 Inventories (FIFO / weighted average; LIFO removed): https://www.iasplus.com/standard/ias02.htm
