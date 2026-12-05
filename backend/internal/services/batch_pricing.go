package services

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/units"
)

// Costing methods allowed under IAS 2 / BFRS. LIFO is deliberately absent:
// IAS 2.25 permits only FIFO or weighted average for interchangeable items.
const (
	CostingFEFO = "fefo" // FIFO cost flow, issue earliest expiry first (FIFO for non-perishables)
	CostingFIFO = "fifo" // strict first-received, first-issued
	CostingWAC  = "wac"  // moving weighted average, recomputed on every receipt
)

// Batch pricing modes.
const (
	BatchPricingCatalog = "catalog" // one shelf price per product (default)
	BatchPricingBatch   = "batch"   // the batch handed over decides the price
)

// NormalizeCostingMethod maps any stored value to a supported method.
func NormalizeCostingMethod(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case CostingFIFO:
		return CostingFIFO
	case CostingWAC:
		return CostingWAC
	default:
		return CostingFEFO
	}
}

// NormalizeBatchPricingMode maps any stored value to a supported mode.
func NormalizeBatchPricingMode(v string) string {
	if strings.ToLower(strings.TrimSpace(v)) == BatchPricingBatch {
		return BatchPricingBatch
	}
	return BatchPricingCatalog
}

// SettingString reads a setting with a default; nil-safe.
func SettingString(settings SettingsService, key, def string) string {
	if settings == nil {
		return def
	}
	v, err := settings.GetSetting(key)
	if err != nil || strings.TrimSpace(v) == "" {
		return def
	}
	return strings.TrimSpace(v)
}

// OrderBatchesForIssue sorts batches into the order stock should leave the
// shelf. FEFO: earliest expiry first (undated last), then oldest receipt.
// FIFO and WAC: oldest receipt first (WAC still moves goods physically FIFO;
// only the cost is averaged).
func OrderBatchesForIssue(batches []*domain.Batch, method string) {
	sort.SliceStable(batches, func(i, j int) bool {
		a, b := batches[i], batches[j]
		if method == CostingFEFO {
			switch {
			case a.ExpiryDate != nil && b.ExpiryDate == nil:
				return true
			case a.ExpiryDate == nil && b.ExpiryDate != nil:
				return false
			case a.ExpiryDate != nil && b.ExpiryDate != nil && !a.ExpiryDate.Equal(*b.ExpiryDate):
				return a.ExpiryDate.Before(*b.ExpiryDate)
			}
		}
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		return a.ID < b.ID
	})
}

// BatchBasePrice is the per-base-unit shelf price of a batch: its own price
// when set, otherwise the catalog price.
func BatchBasePrice(b *domain.Batch, product domain.Product) decimal.Decimal {
	if b != nil && b.SellingPrice != nil && *b.SellingPrice > 0 {
		return units.Dec(*b.SellingPrice)
	}
	return units.Dec(product.SellingPrice)
}

// batchLinePricing summarises the batches one checkout line drew from.
type batchLinePricing struct {
	// WeightedBasePrice is Σ(qty × batch price) / total qty, per base unit.
	WeightedBasePrice decimal.Decimal
	// WeightedMRP is the per-base-unit MRP ceiling for the line, or zero when
	// none of the batches carries an MRP.
	WeightedMRP decimal.Decimal
	// UsesBatchPrice reports whether any batch price differs from catalog.
	UsesBatchPrice bool
}

// priceTakenBatches stamps each taken batch with its shelf price/MRP and
// returns the line-level weighted price. Any shortfall (offline oversell) is
// priced at catalog.
func priceTakenBatches(taken []domain.OrderItemBatch, byID map[uint]*domain.Batch, product domain.Product, baseQty decimal.Decimal) batchLinePricing {
	out := batchLinePricing{}
	catalog := units.Dec(product.SellingPrice)
	if !baseQty.IsPositive() {
		out.WeightedBasePrice = catalog
		return out
	}
	priceSum := decimal.Zero
	mrpSum := decimal.Zero
	anyMRP := false
	covered := decimal.Zero
	for i := range taken {
		b := byID[taken[i].BatchID]
		qty := units.Dec(taken[i].Quantity)
		price := BatchBasePrice(b, product)
		taken[i].UnitPrice = units.RoundPrice(price).InexactFloat64()
		if b != nil && b.MRP != nil && *b.MRP > 0 {
			m := *b.MRP
			taken[i].MRP = &m
			anyMRP = true
			mrpSum = mrpSum.Add(qty.Mul(units.Dec(m)))
		} else {
			mrpSum = mrpSum.Add(qty.Mul(price))
		}
		if !price.Equal(catalog) {
			out.UsesBatchPrice = true
		}
		priceSum = priceSum.Add(qty.Mul(price))
		covered = covered.Add(qty)
	}
	if rest := baseQty.Sub(covered); rest.IsPositive() {
		priceSum = priceSum.Add(rest.Mul(catalog))
		mrpSum = mrpSum.Add(rest.Mul(catalog))
	}
	out.WeightedBasePrice = units.RoundPrice(priceSum.Div(baseQty))
	if anyMRP {
		out.WeightedMRP = units.RoundPrice(mrpSum.Div(baseQty))
	}
	return out
}

// PoolWeightedAverageCost re-values every open batch of a product to the
// moving weighted-average cost: total carrying value ÷ total quantity. The
// total value (GL 1200) is preserved exactly; the last batch absorbs the 4dp
// rounding remainder. Batches keep ReceivedUnitCost, so the original buying
// price of each batch is still reported.
func PoolWeightedAverageCost(tx *gorm.DB, productID uint) error {
	var batches []domain.Batch
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("product_id = ? AND quantity > 0", productID).
		Order("id ASC").Find(&batches).Error; err != nil {
		return fmt.Errorf("load batches for average cost: %w", err)
	}
	if len(batches) < 2 {
		return nil
	}
	totalQty := decimal.Zero
	totalVal := decimal.Zero
	for _, b := range batches {
		q := units.Dec(b.Quantity)
		totalQty = totalQty.Add(q)
		if b.RemainingValue != nil {
			totalVal = totalVal.Add(b.RemainingValue.Round(4))
		} else {
			totalVal = totalVal.Add(q.Mul(units.Dec(b.UnitCost)).Round(4))
		}
	}
	if !totalQty.IsPositive() {
		return nil
	}
	avg := units.RoundPrice(totalVal.Div(totalQty))
	allocated := decimal.Zero
	for i, b := range batches {
		q := units.Dec(b.Quantity)
		var val decimal.Decimal
		if i == len(batches)-1 {
			val = totalVal.Sub(allocated).Round(4)
		} else {
			val = totalVal.Mul(q).Div(totalQty).Round(4)
		}
		allocated = allocated.Add(val)
		if err := tx.Model(&domain.Batch{}).Where("id = ?", b.ID).Updates(map[string]interface{}{
			"unit_cost":       avg.InexactFloat64(),
			"remaining_value": val,
		}).Error; err != nil {
			return fmt.Errorf("pool average cost: %w", err)
		}
	}
	return nil
}

// ApplyCostingAfterReceipt pools cost when the configured method is WAC.
func ApplyCostingAfterReceipt(tx *gorm.DB, settings SettingsService, productID uint) error {
	if NormalizeCostingMethod(SettingString(settings, "inventory_costing_method", CostingFEFO)) != CostingWAC {
		return nil
	}
	return PoolWeightedAverageCost(tx, productID)
}

// PoolAllProductsWAC is run once when a business switches to WAC so every
// product starts from a single average cost.
func PoolAllProductsWAC(db *gorm.DB) (int, error) {
	var ids []uint
	if err := db.Model(&domain.Batch{}).Where("quantity > 0").
		Distinct("product_id").Pluck("product_id", &ids).Error; err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		if err := db.Transaction(func(tx *gorm.DB) error { return PoolWeightedAverageCost(tx, id) }); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// settingFromDB reads a system setting straight from the table, for services
// that run inside a transaction without a SettingsService.
func settingFromDB(tx *gorm.DB, key, def string) string {
	if tx == nil || !tx.Migrator().HasTable(&domain.SystemSetting{}) {
		return def
	}
	var st domain.SystemSetting
	if err := tx.Where("key = ?", key).First(&st).Error; err != nil || strings.TrimSpace(st.Value) == "" {
		return def
	}
	return strings.TrimSpace(st.Value)
}

// poolIfWAC pools cost for productID when WAC is the configured method.
func PoolIfWAC(tx *gorm.DB, productID uint) error {
	if NormalizeCostingMethod(settingFromDB(tx, "inventory_costing_method", CostingFEFO)) != CostingWAC {
		return nil
	}
	return PoolWeightedAverageCost(tx, productID)
}

// ReceiveItemPricing carries optional per-line batch prices at receiving,
// expressed per RECEIVED unit (the same unit as the quantity).
type ReceiveItemPricing struct {
	SellingPrice *float64
	MRP          *float64
	Serials      []string
}

// basePriceFromReceived converts a per-received-unit price to per base unit.
func BasePricePerUnit(v *float64, factor decimal.Decimal) *float64 {
	if v == nil || *v <= 0 {
		return nil
	}
	if !factor.IsPositive() {
		factor = decimal.NewFromInt(1)
	}
	out := units.RoundPrice(units.Dec(*v).Div(factor)).InexactFloat64()
	return &out
}

// upsertSupplierPrice refreshes the supplier price list after a receipt.
func upsertSupplierPrice(tx *gorm.DB, productID, supplierID uint, unitID *uint, factor decimal.Decimal, price decimal.Decimal, at time.Time) error {
	if supplierID == 0 || !tx.Migrator().HasTable(&domain.ProductSupplier{}) {
		return nil
	}
	var ps domain.ProductSupplier
	q := tx.Where("product_id = ? AND supplier_id = ?", productID, supplierID)
	if unitID != nil {
		q = q.Where("unit_id = ?", *unitID)
	} else {
		q = q.Where("unit_id IS NULL")
	}
	p := price.Round(4).InexactFloat64()
	err := q.First(&ps).Error
	if err == gorm.ErrRecordNotFound {
		var count int64
		tx.Model(&domain.ProductSupplier{}).Where("product_id = ?", productID).Count(&count)
		f := factor
		if !f.IsPositive() {
			f = decimal.NewFromInt(1)
		}
		ps = domain.ProductSupplier{ProductID: productID, SupplierID: supplierID, UnitID: unitID,
			UnitFactor: f.InexactFloat64(), Price: p, IsPreferred: count == 0,
			LastPurchasePrice: &p, LastPurchasedAt: &at}
		return tx.Create(&ps).Error
	}
	if err != nil {
		return err
	}
	return tx.Model(&ps).Updates(map[string]interface{}{"last_purchase_price": p, "last_purchased_at": at}).Error
}
