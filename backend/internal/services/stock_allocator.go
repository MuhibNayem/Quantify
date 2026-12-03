package services

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/requests"
	"inventory/backend/internal/units"
)

func resolveDeductionLocation(product domain.Product, registerLocationID *uint) uint {
	if registerLocationID != nil && *registerLocationID != 0 {
		return *registerLocationID
	}
	return product.LocationID
}

// fetchProducts locks and loads every distinct product referenced in the
// checkout items. Deduplicating IDs allows selling the same product in
// multiple units (e.g. 1 coil + 25 cm of wire) on a single receipt.
func (s *SalesService) fetchProducts(tx *gorm.DB, items []requests.CheckoutItem) (map[uint]domain.Product, error) {
	seen := make(map[uint]struct{}, len(items))
	uniqueIDs := make([]uint, 0, len(items))
	for _, item := range items {
		if _, ok := seen[item.ProductID]; !ok {
			seen[item.ProductID] = struct{}{}
			uniqueIDs = append(uniqueIDs, item.ProductID)
		}
	}

	var products []domain.Product
	q := tx.Clauses(clause.Locking{Strength: "UPDATE"})
	if tx.Migrator().HasTable(&domain.TaxClass{}) {
		q = q.Preload("TaxClass")
	}
	if err := q.Where("id IN ?", uniqueIDs).Find(&products).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch products: %w", err)
	}

	if len(products) != len(uniqueIDs) {
		return nil, fmt.Errorf("some products not found")
	}

	productMap := make(map[uint]domain.Product, len(products))
	for _, p := range products {
		productMap[p.ID] = p
	}
	return productMap, nil
}

func (s *SalesService) fetchBatchesForProduct(tx *gorm.DB, productID uint) ([]*domain.Batch, error) {
	var batches []domain.Batch
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("product_id = ? AND quantity > 0", productID).
		Order("expiry_date ASC NULLS LAST, created_at ASC, id ASC").
		Find(&batches).Error
	if err != nil {
		return nil, fmt.Errorf("failed to fetch batches: %w", err)
	}

	out := make([]*domain.Batch, len(batches))
	for i := range batches {
		out[i] = &batches[i]
	}
	return out, nil
}

func (s *SalesService) fetchBatchesForLocation(tx *gorm.DB, productID, locationID uint) ([]*domain.Batch, error) {
	var batches []domain.Batch
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("product_id = ? AND quantity > 0", productID).
		Where("location_id = ?", locationID).
		Order("expiry_date ASC NULLS LAST, created_at ASC, id ASC").
		Find(&batches).Error
	if err != nil {
		return nil, fmt.Errorf("failed to fetch batches: %w", err)
	}

	out := make([]*domain.Batch, len(batches))
	for i := range batches {
		out[i] = &batches[i]
	}
	return out, nil
}

// ConsumeBatchCost computes the exact 4dp carrying value released when
// consuming `consumed` base units from `batch` (whose pre-consumption quantity
// is `batchQty`), and decrements `batch.RemainingValue` when tracked.
//
// When `batch.RemainingValue` is non-nil:
//   - Full depletion (`consumed >= batchQty`) releases the exact remaining
//     carrying value and zeroes `batch.RemainingValue`, guaranteeing zero
//     residual drift on GL 1200 Inventory even for repeating unit-cost divisions
//     (e.g. $100 / 300 m = $0.333333.../m).
//   - Partial consumption releases `ROUND(remainingValue * consumed / batchQty, 4)`
//     clamped to [0, remainingValue], subtracting that exact amount from
//     `batch.RemainingValue`.
//
// When `batch.RemainingValue` is nil (legacy rows without explicit carrying
// value), it falls back to `ROUND(consumed * unitCost, 4)`.
func ConsumeBatchCost(batch *domain.Batch, batchQty, consumed, fallbackUnitCost decimal.Decimal) decimal.Decimal {
	if !consumed.IsPositive() || !batchQty.IsPositive() {
		return decimal.Zero
	}
	if batch.RemainingValue != nil {
		remVal := batch.RemainingValue.Round(4)
		if remVal.IsNegative() {
			remVal = decimal.Zero
		}
		var released decimal.Decimal
		if consumed.GreaterThanOrEqual(batchQty) {
			released = remVal
		} else {
			released = remVal.Mul(consumed).Div(batchQty).Round(4)
			if released.GreaterThan(remVal) {
				released = remVal
			}
			if released.IsNegative() {
				released = decimal.Zero
			}
		}
		nextRem := remVal.Sub(released).Round(4)
		if nextRem.IsNegative() {
			nextRem = decimal.Zero
		}
		batch.RemainingValue = &nextRem
		return released
	}

	unitCost := units.Dec(batch.UnitCost)
	if !unitCost.IsPositive() {
		unitCost = fallbackUnitCost
	}
	unitCost = units.RoundPrice(unitCost)
	return consumed.Mul(unitCost).Round(4)
}

func (s *SalesService) allocateStock(
	tx *gorm.DB,
	product domain.Product,
	batches []*domain.Batch,
	locationID uint,
	quantity decimal.Decimal,
	customerID *uint,
	userID uint,
) (decimal.Decimal, decimal.Decimal, error) {
	availableStock := decimal.Zero
	for _, b := range batches {
		availableStock = units.AddQtyDec(availableStock, units.Dec(b.Quantity))
	}

	if availableStock.LessThan(quantity) {
		locLabel := "any location"
		if locationID != 0 {
			locLabel = fmt.Sprintf("location %d", locationID)
		}
		return decimal.Zero, decimal.Zero, fmt.Errorf(
			"insufficient stock for product '%s' at %s (Available: %s, Requested: %s)",
			product.Name, locLabel, availableStock.String(), quantity.String(),
		)
	}

	qtyToReduce := quantity
	cost := decimal.Zero
	fallbackCost := units.RoundPrice(units.Dec(product.PurchasePrice))

	for _, batch := range batches {
		if !qtyToReduce.IsPositive() {
			break
		}
		batchQty := units.Dec(batch.Quantity)
		consumed := batchQty
		if consumed.GreaterThan(qtyToReduce) {
			consumed = qtyToReduce
		}
		cost = cost.Add(ConsumeBatchCost(batch, batchQty, consumed, fallbackCost))

		if batchQty.GreaterThanOrEqual(qtyToReduce) {
			batch.Quantity = units.SubQtyDec(batchQty, qtyToReduce).InexactFloat64()
			qtyToReduce = decimal.Zero
		} else {
			qtyToReduce = units.SubQtyDec(qtyToReduce, batchQty)
			batch.Quantity = 0
		}
		if err := tx.Save(batch).Error; err != nil {
			return decimal.Zero, decimal.Zero, fmt.Errorf("failed to update batch %s: %w", batch.BatchNumber, err)
		}
	}

	cost = cost.Round(4)
	unitCost := decimal.Zero
	if quantity.IsPositive() {
		unitCost = units.RoundPrice(cost.Div(quantity))
	}
	var custLabel string
	if customerID != nil {
		custLabel = fmt.Sprintf("%d", *customerID)
	} else {
		custLabel = "walk-in"
	}
	adjustment := domain.StockAdjustment{
		ProductID:        product.ID,
		LocationID:       locationID,
		Type:             "STOCK_OUT",
		Quantity:         quantity.InexactFloat64(),
		UnitCost:         unitCost.InexactFloat64(),
		ReasonCode:       "SALE",
		Notes:            fmt.Sprintf("Sale to customer ID: %s", custLabel),
		AdjustedBy:       userID,
		AdjustedAt:       time.Now(),
		PreviousQuantity: availableStock.InexactFloat64(),
		NewQuantity:      units.SubQtyDec(availableStock, quantity).InexactFloat64(),
	}
	if err := tx.Create(&adjustment).Error; err != nil {
		return decimal.Zero, decimal.Zero, fmt.Errorf("failed to create stock adjustment: %w", err)
	}

	return availableStock, cost, nil
}
