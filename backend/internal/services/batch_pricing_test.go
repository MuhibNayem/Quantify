package services

import (
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/requests"
)

func setupBatchPricingDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupSalesTestDBWithFile(t)
	require.NoError(t, db.AutoMigrate(&domain.OrderItemBatch{}, &domain.ProductSerial{}, &domain.Warranty{},
		&domain.WarrantyClaim{}, &domain.WarrantyClaimEvent{}, &domain.ProductSupplier{}))
	for _, a := range []domain.Account{
		{Code: domain.AccountCodeWarrantyExpense, Name: "Warranty Expense", Type: domain.AccountExpense},
		{Code: domain.AccountCodeVendorClaimsReceivable, Name: "Vendor Claims", Type: domain.AccountAsset},
	} {
		a := a
		require.NoError(t, db.Create(&a).Error)
	}
	return db
}

func f64(v float64) *float64 { return &v }

func mkBatch(t *testing.T, db *gorm.DB, productID uint, number string, qty, cost float64, price, mrp *float64, age time.Duration) domain.Batch {
	t.Helper()
	val := decimal.NewFromFloat(qty * cost).Round(4)
	b := domain.Batch{ProductID: productID, LocationID: 1, BatchNumber: number, Quantity: qty, UnitCost: cost,
		ReceivedUnitCost: cost, RemainingValue: &val, SellingPrice: price, MRP: mrp}
	require.NoError(t, db.Create(&b).Error)
	created := time.Now().Add(-age)
	require.NoError(t, db.Model(&b).UpdateColumn("created_at", created).Error)
	return b
}

func checkoutOne(t *testing.T, svc *SalesService, item requests.CheckoutItem) *domain.Order {
	t.Helper()
	order, _, err := svc.ProcessCheckoutOrder(requests.CheckoutRequest{Items: []requests.CheckoutItem{item}, PaymentMethod: "cash"}, 1, "")
	require.NoError(t, err)
	return order
}

// Old stock keeps its old price; a sale spanning two batches is charged the
// quantity-weighted price and each batch row records its own price.
func TestBatchPricing_SplitLineUsesEachBatchPrice(t *testing.T) {
	db := setupBatchPricingDB(t)
	p := seedProductWithLocation(t, db, "RICE", 1)
	require.NoError(t, db.Model(&p).Update("selling_price", 130).Error)
	old := mkBatch(t, db, p.ID, "OLD", 2, 90, f64(120), nil, 48*time.Hour)
	mkBatch(t, db, p.ID, "NEW", 10, 100, f64(130), nil, time.Hour)

	svc := NewSalesService(db, mapSettingsService{values: map[string]string{"batch_pricing_mode": "batch"}}, nil)
	order := checkoutOne(t, svc, requests.CheckoutItem{ProductID: p.ID, Quantity: 3})

	line := order.OrderItems[0]
	// (2×120 + 1×130) / 3 = 123.3333
	assert.InDelta(t, 123.3333, line.UnitPrice, 0.0001)
	assert.Equal(t, domain.PriceSourceBatch, line.PriceSource)
	var rows []domain.OrderItemBatch
	require.NoError(t, db.Order("id").Find(&rows).Error)
	require.Len(t, rows, 2)
	assert.Equal(t, old.ID, rows[0].BatchID)
	assert.InDelta(t, 120, rows[0].UnitPrice, 0.0001)
	assert.InDelta(t, 130, rows[1].UnitPrice, 0.0001)
	// COGS is the true batch cost: 2×90 + 1×100.
	assert.InDelta(t, 280, line.LineCost.InexactFloat64(), 0.0001)
}

// Catalog mode ignores batch prices entirely.
func TestBatchPricing_CatalogModeIgnoresBatchPrice(t *testing.T) {
	db := setupBatchPricingDB(t)
	p := seedProductWithLocation(t, db, "RICE", 1)
	mkBatch(t, db, p.ID, "B1", 5, 5, f64(8), nil, time.Hour)
	svc := NewSalesService(db, mapSettingsService{values: map[string]string{}}, nil)
	order := checkoutOne(t, svc, requests.CheckoutItem{ProductID: p.ID, Quantity: 1})
	assert.InDelta(t, 10, order.OrderItems[0].UnitPrice, 0.0001)
	assert.Equal(t, domain.PriceSourceCatalog, order.OrderItems[0].PriceSource)
}

// The printed MRP is a ceiling: a higher catalog price is capped, and a
// manual price above MRP is refused.
func TestBatchPricing_MRPCap(t *testing.T) {
	db := setupBatchPricingDB(t)
	p := seedProductWithLocation(t, db, "SOAP", 1)
	mkBatch(t, db, p.ID, "B1", 10, 5, nil, f64(9), time.Hour)
	svc := NewSalesService(db, mapSettingsService{values: map[string]string{"batch_pricing_mode": "batch"}}, nil)
	order := checkoutOne(t, svc, requests.CheckoutItem{ProductID: p.ID, Quantity: 1})
	assert.InDelta(t, 9, order.OrderItems[0].UnitPrice, 0.0001)

	over := decimal.NewFromInt(12)
	_, _, err := svc.ProcessCheckoutOrder(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{ProductID: p.ID, Quantity: 1, OverrideUnitPrice: &over, OverrideReason: "x"}}, PaymentMethod: "cash",
	}, 1, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "above its MRP")
}

// The cashier batch picker draws only from the chosen batch.
func TestBatchPricing_ManualBatchPick(t *testing.T) {
	db := setupBatchPricingDB(t)
	p := seedProductWithLocation(t, db, "MILK", 1)
	first := mkBatch(t, db, p.ID, "FIRST", 5, 5, f64(9), nil, 48*time.Hour)
	second := mkBatch(t, db, p.ID, "SECOND", 5, 6, f64(11), nil, time.Hour)
	svc := NewSalesService(db, mapSettingsService{values: map[string]string{"batch_pricing_mode": "batch"}}, nil)
	order := checkoutOne(t, svc, requests.CheckoutItem{ProductID: p.ID, Quantity: 2, BatchID: &second.ID})
	assert.InDelta(t, 11, order.OrderItems[0].UnitPrice, 0.0001)
	assertBatchQty(t, db, first.ID, 5)
	assertBatchQty(t, db, second.ID, 3)

	_, _, err := svc.ProcessCheckoutOrder(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{ProductID: p.ID, Quantity: 4, BatchID: &second.ID}}, PaymentMethod: "cash",
	}, 1, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "has only")
}

// FIFO issues the oldest receipt even when a newer batch expires sooner.
func TestCosting_FIFOvsFEFOOrder(t *testing.T) {
	soon := time.Now().Add(24 * time.Hour)
	late := time.Now().Add(90 * 24 * time.Hour)
	older := &domain.Batch{Model: gorm.Model{ID: 1, CreatedAt: time.Now().Add(-48 * time.Hour)}, ExpiryDate: &late}
	newer := &domain.Batch{Model: gorm.Model{ID: 2, CreatedAt: time.Now()}, ExpiryDate: &soon}

	fefo := []*domain.Batch{older, newer}
	OrderBatchesForIssue(fefo, CostingFEFO)
	assert.Equal(t, uint(2), fefo[0].ID)

	fifo := []*domain.Batch{newer, older}
	OrderBatchesForIssue(fifo, CostingFIFO)
	assert.Equal(t, uint(1), fifo[0].ID)
}

// WAC pooling spreads value evenly and keeps the GL total to the cent.
func TestCosting_WACPoolingPreservesValue(t *testing.T) {
	db := setupBatchPricingDB(t)
	p := seedProductWithLocation(t, db, "OIL", 1)
	mkBatch(t, db, p.ID, "A", 3, 100, nil, nil, 48*time.Hour) // 300
	mkBatch(t, db, p.ID, "B", 7, 110, nil, nil, time.Hour)    // 770
	require.NoError(t, PoolWeightedAverageCost(db, p.ID))

	var bs []domain.Batch
	require.NoError(t, db.Where("product_id = ?", p.ID).Order("id").Find(&bs).Error)
	total := decimal.Zero
	for _, b := range bs {
		assert.InDelta(t, 107, b.UnitCost, 0.0001) // 1070 / 10
		total = total.Add(*b.RemainingValue)
	}
	assert.True(t, total.Equal(decimal.NewFromInt(1070)), "total %s", total)
	// The original buying price is still on record.
	assert.InDelta(t, 100, bs[0].ReceivedUnitCost, 0.0001)
}

// Serial-tracked products need one serial per unit; warranties are issued
// per serial and can be found by serial, invoice or phone.
func TestWarranty_IssueLookupAndReplace(t *testing.T) {
	db := setupBatchPricingDB(t)
	p := seedProductWithLocation(t, db, "PHONE", 1)
	require.NoError(t, db.Model(&p).Updates(map[string]interface{}{
		"selling_price": 20000, "warranty_days": 365, "warranty_type": "replacement", "warranty_provider": "brand", "serial_tracking": "required",
	}).Error)
	mkBatch(t, db, p.ID, "PH1", 5, 15000, nil, nil, time.Hour)
	svc := NewSalesService(db, mapSettingsService{values: map[string]string{}}, nil)

	_, _, err := svc.ProcessCheckoutOrder(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{ProductID: p.ID, Quantity: 2, SerialNumbers: []string{"IMEI-1"}}}, PaymentMethod: "cash",
	}, 1, "")
	require.Error(t, err, "missing serial must be refused")

	order, _, err := svc.ProcessCheckoutOrder(requests.CheckoutRequest{
		Items:                 []requests.CheckoutItem{{ProductID: p.ID, Quantity: 2, SerialNumbers: []string{"IMEI-1", "IMEI-2"}}},
		PaymentMethod:         "cash",
		WarrantyCustomerName:  "Rahim",
		WarrantyCustomerPhone: "01711000000",
	}, 1, "")
	require.NoError(t, err)
	require.Len(t, order.OrderItems[0].Warranties, 2)
	assert.Equal(t, 365, order.OrderItems[0].Warranties[0].DurationDays)

	// Selling the same serial again is refused.
	_, _, err = svc.ProcessCheckoutOrder(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{ProductID: p.ID, Quantity: 1, SerialNumbers: []string{"imei-1"}}}, PaymentMethod: "cash",
	}, 1, "")
	require.Error(t, err)

	ws := NewWarrantyService(db)
	bySerial, err := ws.Lookup("imei-2", 10)
	require.NoError(t, err)
	require.Len(t, bySerial, 1)
	byInvoice, _ := ws.Lookup(order.OrderNumber, 10)
	assert.Len(t, byInvoice, 2)
	byPhone, _ := ws.Lookup("01711000000", 10)
	assert.Len(t, byPhone, 2)
	assert.Equal(t, "Rahim", byPhone[0].CustomerName)

	claim, err := ws.CreateClaim(CreateClaimInput{WarrantyID: bySerial[0].ID, IssueDescription: "No display"}, 1)
	require.NoError(t, err)
	_, err = ws.TransitionClaim(claim.ID, TransitionClaimInput{Status: domain.ClaimHandedOver}, 1)
	require.Error(t, err, "cannot skip the workflow")
	_, err = ws.TransitionClaim(claim.ID, TransitionClaimInput{Status: domain.ClaimDiagnosing, Diagnosis: "Dead panel"}, 1)
	require.NoError(t, err)
	done, err := ws.TransitionClaim(claim.ID, TransitionClaimInput{Status: domain.ClaimReplaced, ReplacementSerial: "IMEI-9"}, 1)
	require.NoError(t, err)
	assert.True(t, done.ReplacementCost.Equal(decimal.NewFromInt(15000)))
	require.NotNil(t, done.JournalEntryID)

	var stock float64
	db.Model(&domain.Batch{}).Where("product_id = ?", p.ID).Select("SUM(quantity)").Scan(&stock)
	assert.InDelta(t, 2, stock, 0.0001) // 5 − 2 sold − 1 replacement

	var oldSerial domain.ProductSerial
	require.NoError(t, db.Where("serial_number = ?", "IMEI-2").First(&oldSerial).Error)
	assert.Equal(t, domain.SerialReplaced, oldSerial.Status)
	var w domain.Warranty
	require.NoError(t, db.First(&w, bySerial[0].ID).Error)
	assert.Equal(t, "IMEI-9", w.SerialNumber)

	// "ready" filter chip must return replaced/repaired/rejected claims awaiting handover.
	readyClaims, readyTotal, _, err := ws.ListClaims("ready", "", 1, 25)
	require.NoError(t, err)
	assert.Equal(t, int64(1), readyTotal)
	require.Len(t, readyClaims, 1)
	assert.Equal(t, claim.ID, readyClaims[0].ID)

	// Case-insensitive search in ListClaims must work on both SQLite and PostgreSQL.
	searched, _, _, err := ws.ListClaims("all", "imei-2", 1, 25)
	require.NoError(t, err)
	assert.Len(t, searched, 1)

	final, err := ws.TransitionClaim(claim.ID, TransitionClaimInput{Status: domain.ClaimHandedOver}, 1)
	require.NoError(t, err)
	assert.NotNil(t, final.HandedOverAt)
	assert.Len(t, final.Events, 4)
}
