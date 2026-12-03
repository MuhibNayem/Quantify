package services

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/requests"
)

func setupFISTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&domain.Location{},
		&domain.Category{},
		&domain.SubCategory{},
		&domain.Supplier{},
		&domain.Product{},
		&domain.Batch{},
		&domain.StockAdjustment{},
		&domain.Order{},
		&domain.OrderItem{},
		&domain.Return{},
		&domain.ReturnItem{},
		&domain.Transaction{},
		&domain.LoyaltyAccount{},
		&domain.Promotion{},
		&domain.Role{},
		&domain.Permission{},
		&domain.RolePermission{},
		&domain.User{},
		&domain.AuditLog{},
		&domain.SystemSetting{},
		&domain.UnitDimension{},
		&domain.Unit{},
		&domain.ProductUnit{},
		&domain.Account{},
		&domain.JournalEntry{},
		&domain.JournalLine{},
		&domain.AccountsReceivable{},
		&domain.Payment{},
		&domain.PaymentAllocation{},
		&domain.AccountsPayable{},
		&domain.SupplierPayment{},
		&domain.SupplierPaymentAllocation{},
		&domain.PurchaseOrder{},
		&domain.PurchaseOrderItem{},
		&domain.PurchaseReturn{},
		&domain.PurchaseReturnItem{},
		&domain.CashDrawerSession{},
		&domain.CashDrop{},
		&domain.AccountingPeriod{},
		&domain.PriceBook{},
		&domain.PriceRule{},
		&domain.CustomerPriceBook{},
		&domain.CustomerPrice{},
		&domain.PriceOverrideApproval{},
	))
	require.NoError(t, repository.SeedChartOfAccounts(db))
	require.NoError(t, repository.SeedUnits(db))
	return db
}

func glAccountBalance(t *testing.T, ledger *LedgerService, code string) decimal.Decimal {
	t.Helper()
	rows, err := ledger.TrialBalance(nil, nil)
	require.NoError(t, err)
	for _, r := range rows {
		if r.Code == code {
			return r.Balance
		}
	}
	return decimal.Zero
}

func TestBalanceSheet_CumulativePointInTimeAndSoftDeleteFilter(t *testing.T) {
	db := setupFISTestDB(t)
	ledger := NewLedgerService(db)

	day1 := time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 2, 15, 12, 0, 0, 0, time.UTC)

	cashID := accID(t, db, domain.AccountCodeCash)
	equityID := accID(t, db, "3000")
	revID := accID(t, db, domain.AccountCodeSalesRevenue)

	// Day 1: Owner injects $1000 equity.
	require.NoError(t, ledger.Post(db, &domain.JournalEntry{
		Date: day1, Reference: "EQ-1", SourceType: "MANUAL",
		Lines: []domain.JournalLine{
			{AccountID: cashID, Debit: decimal.NewFromInt(1000)},
			{AccountID: equityID, Credit: decimal.NewFromInt(1000)},
		},
	}))

	// Day 2: Cash sale of $250.
	require.NoError(t, ledger.Post(db, &domain.JournalEntry{
		Date: day2, Reference: "SALE-2", SourceType: "SALE",
		Lines: []domain.JournalLine{
			{AccountID: cashID, Debit: decimal.NewFromInt(250)},
			{AccountID: revID, Credit: decimal.NewFromInt(250)},
		},
	}))

	// Soft-deleted journal entry must be excluded from TrialBalance and BalanceSheet.
	deletedEntry := &domain.JournalEntry{
		Date: day2, Reference: "DEL-1", SourceType: "MANUAL",
		Lines: []domain.JournalLine{
			{AccountID: cashID, Debit: decimal.NewFromInt(9999)},
			{AccountID: revID, Credit: decimal.NewFromInt(9999)},
		},
	}
	require.NoError(t, ledger.Post(db, deletedEntry))
	require.NoError(t, db.Delete(deletedEntry).Error)

	// BalanceSheet even when passed `from = day2` must be cumulative as of `to = day2`!
	bs, err := ledger.BalanceSheet(&day2, &day2)
	require.NoError(t, err)
	assert.True(t, bs.Balanced, "balance sheet must balance")
	assert.True(t, bs.Assets.Equal(decimal.NewFromInt(1250)), "assets should include Day 1 + Day 2 (1250), got %s", bs.Assets)
	assert.True(t, bs.RetainedEarnings.Equal(decimal.NewFromInt(250)), "retained earnings should be 250, got %s", bs.RetainedEarnings)
	assert.True(t, bs.Equity.Equal(decimal.NewFromInt(1250)), "total equity (owner equity + retained earnings) should be 1250, got %s", bs.Equity)

	// As of Day 1: only $1000 equity exists.
	bsDay1, err := ledger.BalanceSheet(nil, &day1)
	require.NoError(t, err)
	assert.True(t, bsDay1.Balanced)
	assert.True(t, bsDay1.Assets.Equal(decimal.NewFromInt(1000)), "day 1 assets expected 1000, got %s", bsDay1.Assets)
	assert.True(t, bsDay1.RetainedEarnings.IsZero())
}

func TestAROverpayment_ReconcilesGLWithSubledger(t *testing.T) {
	db := setupFISTestDB(t)
	ledger := NewLedgerService(db)
	arSvc := NewAccountsReceivableService(db)

	custID := uint(10)
	order := &domain.Order{OrderNumber: "ORD-AR-OVER", TotalAmount: 100.0, CustomerID: &custID}
	require.NoError(t, db.Create(order).Error)
	entry, err := ledger.PostSale(db, order, 0, 0, 0, true, 1)
	require.NoError(t, err)

	ar := domain.AccountsReceivable{
		CustomerID: custID, OrderID: order.ID,
		Amount: decimal.NewFromInt(100), PaidAmount: decimal.Zero,
		Status: "UNPAID", JournalEntryID: entry.ID,
	}
	require.NoError(t, db.Create(&ar).Error)

	// Customer overpays $150 against $100 AR.
	pmt, err := arSvc.RecordPayment(RecordPaymentRequest{
		CustomerID: custID, Amount: 150, Method: "cash",
	}, 1)
	require.NoError(t, err)
	assert.True(t, pmt.UnappliedAmount.Equal(decimal.NewFromInt(50)), "expected unapplied 50, got %s", pmt.UnappliedAmount)

	subledgerAR, err := arSvc.OutstandingByCustomer(custID)
	require.NoError(t, err)
	glAR := glAccountBalance(t, ledger, domain.AccountCodeAccountsReceivable)
	glAdvances := glAccountBalance(t, ledger, domain.AccountCodeCustomerAdvances)
	glCash := glAccountBalance(t, ledger, domain.AccountCodeCash)

	assert.True(t, subledgerAR.IsZero(), "AR subledger should be 0, got %s", subledgerAR)
	assert.True(t, glAR.Equal(subledgerAR), "GL AR (%s) must equal AR subledger (%s)", glAR, subledgerAR)
	assert.True(t, glAdvances.Equal(decimal.NewFromInt(50)), "Customer Advances expected 50, got %s", glAdvances)
	assert.True(t, glCash.Equal(decimal.NewFromInt(150)), "Cash expected 150, got %s", glCash)

	bs, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced)

	// Explicit allocation to another customer's AR must be rejected.
	otherCust := uint(99)
	otherAR := domain.AccountsReceivable{
		CustomerID: otherCust, OrderID: order.ID,
		Amount: decimal.NewFromInt(50), Status: "UNPAID",
	}
	require.NoError(t, db.Create(&otherAR).Error)
	_, err = arSvc.RecordPayment(RecordPaymentRequest{
		CustomerID: custID, Amount: 50, Method: "cash",
		Allocations: []PaymentAllocationInput{{AccountsReceivableID: otherAR.ID, Amount: 50}},
	}, 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not belong")
}

func TestAPOverpaymentAndVendorReturn_ReconcilesGLWithSubledger(t *testing.T) {
	db := setupFISTestDB(t)
	ledger := NewLedgerService(db)
	apSvc := NewAccountsPayableService(db)
	vrSvc := NewVendorReturnService(db)

	sup := domain.Supplier{Name: "Copper Mill"}
	require.NoError(t, db.Create(&sup).Error)
	prod := domain.Product{SKU: "WIRE-AP", Name: "Wire", PurchasePrice: 10, SellingPrice: 15, LocationID: 1}
	require.NoError(t, db.Create(&prod).Error)
	batch := domain.Batch{ProductID: prod.ID, LocationID: 1, BatchNumber: "B-AP-1", Quantity: 50, UnitCost: 10}
	require.NoError(t, db.Create(&batch).Error)

	po := &domain.PurchaseOrder{SupplierID: sup.ID, Status: "RECEIVED", OrderDate: time.Now()}
	require.NoError(t, db.Create(po).Error)
	entry, err := ledger.PostPurchaseReceipt(db, po, 500, 1)
	require.NoError(t, err)
	ap := domain.AccountsPayable{
		SupplierID: sup.ID, PurchaseOrderID: po.ID,
		Amount: decimal.NewFromInt(500), Status: "UNPAID", JournalEntryID: entry.ID,
	}
	require.NoError(t, db.Create(&ap).Error)

	// 1. Vendor return of 10 units @ $10 = $100 -> reduces AP to $400.
	ret1, err := vrSvc.CreatePurchaseReturn(CreatePurchaseReturnRequest{
		PurchaseOrderID: po.ID, SupplierID: sup.ID, Reason: "Defective",
		Items: []struct {
			ProductID uint    `json:"product_id"`
			Quantity  float64 `json:"quantity"`
			BatchID   uint    `json:"batch_id"`
			Reason    string  `json:"reason"`
		}{{ProductID: prod.ID, Quantity: 10, BatchID: batch.ID, Reason: "Damaged"}},
	}, 1)
	require.NoError(t, err)
	require.NoError(t, vrSvc.ApprovePurchaseReturn(context.Background(), ret1.ID, 1))
	require.NoError(t, vrSvc.CompletePurchaseReturn(context.Background(), ret1.ID))

	subAP, err := apSvc.OutstandingBySupplier(sup.ID)
	require.NoError(t, err)
	glAP := glAccountBalance(t, ledger, domain.AccountCodeAccountsPayable)
	assert.True(t, subAP.Equal(decimal.NewFromInt(400)), "AP subledger expected 400, got %s", subAP)
	assert.True(t, glAP.Equal(subAP), "GL AP (%s) must equal AP subledger (%s)", glAP, subAP)

	// 2. Supplier payment of $450 (overpay by $50) -> AP = 0, Vendor Prepayments = 50.
	sp, err := apSvc.RecordPayment(RecordSupplierPaymentRequest{
		SupplierID: sup.ID, Amount: 450, Method: "bank",
	}, 1)
	require.NoError(t, err)
	assert.True(t, sp.UnappliedAmount.Equal(decimal.NewFromInt(50)))

	subAP, _ = apSvc.OutstandingBySupplier(sup.ID)
	glAP = glAccountBalance(t, ledger, domain.AccountCodeAccountsPayable)
	glPrep := glAccountBalance(t, ledger, domain.AccountCodeVendorPrepayments)
	assert.True(t, subAP.IsZero())
	assert.True(t, glAP.IsZero())
	assert.True(t, glPrep.Equal(decimal.NewFromInt(50)))

	// 3. Another vendor return of 5 units @ $10 = $50 when AP is already 0 -> Vendor Prepayments = 100.
	ret2, err := vrSvc.CreatePurchaseReturn(CreatePurchaseReturnRequest{
		PurchaseOrderID: po.ID, SupplierID: sup.ID, Reason: "More defects",
		Items: []struct {
			ProductID uint    `json:"product_id"`
			Quantity  float64 `json:"quantity"`
			BatchID   uint    `json:"batch_id"`
			Reason    string  `json:"reason"`
		}{{ProductID: prod.ID, Quantity: 5, BatchID: batch.ID, Reason: "Damaged"}},
	}, 1)
	require.NoError(t, err)
	require.NoError(t, vrSvc.ApprovePurchaseReturn(context.Background(), ret2.ID, 1))
	require.NoError(t, vrSvc.CompletePurchaseReturn(context.Background(), ret2.ID))

	glAP = glAccountBalance(t, ledger, domain.AccountCodeAccountsPayable)
	glPrep = glAccountBalance(t, ledger, domain.AccountCodeVendorPrepayments)
	assert.True(t, glAP.IsZero(), "GL AP must stay 0, got %s", glAP)
	assert.True(t, glPrep.Equal(decimal.NewFromInt(100)), "Vendor Prepayments expected 100, got %s", glPrep)

	bs, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced)
}

func TestCheckout_SameProductMultipleUnitsAndPackagingUnit(t *testing.T) {
	db := setupFISTestDB(t)
	meter, err := repository.UnitByCode(db, "meter")
	require.NoError(t, err)
	cm, err := repository.UnitByCode(db, "centimeter")
	require.NoError(t, err)
	coil, err := repository.UnitByCode(db, "coil")
	require.NoError(t, err)

	wire := domain.Product{
		SKU:             "WIRE-MULTI",
		Name:            "2.5mm Copper Cable",
		PurchasePrice:   6.00,
		SellingPrice:    10.00, // $10 per meter
		LocationID:      1,
		BaseUnitID:      &meter.ID,
		AllowFractional: true,
	}
	require.NoError(t, db.Create(&wire).Error)
	// Packaging unit (coil) on a length product: 1 coil = 100 m @ $950.
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: wire.ID, UnitID: coil.ID, Factor: 100, Price: 950, IsActive: true,
	}).Error)
	// Physical length unit (cm): 1 cm = 0.01 m (derived price = $0.10/cm).
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: wire.ID, UnitID: cm.ID, Factor: 0.01, Price: 0, IsActive: true,
	}).Error)

	batch := domain.Batch{ProductID: wire.ID, LocationID: 1, BatchNumber: "W-1", Quantity: 200, UnitCost: 6.00}
	require.NoError(t, db.Create(&batch).Error)

	svc := NewSalesService(db, stubSettingsService{}, nil)
	// Sell 1 coil (100 m) + 25 cm (0.25 m) + 2.5 m (base) of the SAME product on ONE receipt!
	err = svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{
			{ProductID: wire.ID, Quantity: 1, UnitID: &coil.ID},
			{ProductID: wire.ID, Quantity: 25, UnitID: &cm.ID},
			{ProductID: wire.ID, Quantity: 2.5},
		},
		PaymentMethod: "cash",
	}, 1)
	require.NoError(t, err)

	var after domain.Batch
	require.NoError(t, db.First(&after, batch.ID).Error)
	// 200 - (100 + 0.25 + 2.5) = 97.25 m
	assert.InDelta(t, 97.25, after.Quantity, 0.0001)

	var order domain.Order
	require.NoError(t, db.Preload("OrderItems").Last(&order).Error)
	require.Len(t, order.OrderItems, 3)
	// 950.00 + (25 * 0.10 = 2.50) + (2.5 * 10 = 25.00) = 977.50
	assert.InDelta(t, 977.50, order.TotalAmount, 0.001)

	var txRec domain.Transaction
	require.NoError(t, db.Where("order_id = ?", order.OrderNumber).First(&txRec).Error)
	assert.Equal(t, int64(97750), txRec.Amount)

	bs, err := NewLedgerService(db).BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced)
}

func TestCheckout_FixedAmountPromotionScalesAcrossUnits(t *testing.T) {
	db := setupFISTestDB(t)
	meter, _ := repository.UnitByCode(db, "meter")
	cm, _ := repository.UnitByCode(db, "centimeter")
	coil, _ := repository.UnitByCode(db, "coil")

	wire := domain.Product{
		SKU: "WIRE-PROMO", Name: "Promo Wire", PurchasePrice: 5, SellingPrice: 10,
		LocationID: 1, BaseUnitID: &meter.ID, AllowFractional: true,
	}
	require.NoError(t, db.Create(&wire).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{ProductID: wire.ID, UnitID: cm.ID, Factor: 0.01, IsActive: true}).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{ProductID: wire.ID, UnitID: coil.ID, Factor: 100, IsActive: true}).Error)
	require.NoError(t, db.Create(&domain.Batch{ProductID: wire.ID, LocationID: 1, BatchNumber: "WP-1", Quantity: 500, UnitCost: 5}).Error)

	// $1 OFF per base unit (meter).
	now := time.Now()
	require.NoError(t, db.Create(&domain.Promotion{
		Name: "$1 off/m", DiscountType: "FIXED_AMOUNT", DiscountValue: 1.0,
		StartDate: now.Add(-time.Hour), EndDate: now.Add(time.Hour),
		IsActive: true, ProductID: &wire.ID, Priority: 1,
	}).Error)

	svc := NewSalesService(db, stubSettingsService{}, nil)
	require.NoError(t, svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{
			{ProductID: wire.ID, Quantity: 10, UnitID: &cm.ID},  // $0.10 - $0.01 = $0.09/cm -> $0.90
			{ProductID: wire.ID, Quantity: 1, UnitID: &coil.ID}, // $1000 - $100 = $900/coil
		},
		PaymentMethod: "cash",
	}, 1))

	var order domain.Order
	require.NoError(t, db.Preload("OrderItems").Last(&order).Error)
	assert.InDelta(t, 0.09, order.OrderItems[0].UnitPrice, 0.0001, "cm promo must scale by 0.01, not subtract $1")
	assert.InDelta(t, 900.0, order.OrderItems[1].UnitPrice, 0.0001, "coil promo must scale by 100")
	assert.InDelta(t, 900.90, order.TotalAmount, 0.001)
}

func TestCheckout_FixedManualDiscountNoLongerUncappedWhenMaxAmountZero(t *testing.T) {
	db := setupFISTestDB(t)
	prod := domain.Product{SKU: "MD-CAP", Name: "Item", PurchasePrice: 50, SellingPrice: 100, LocationID: 1}
	require.NoError(t, db.Create(&prod).Error)
	require.NoError(t, db.Create(&domain.Batch{ProductID: prod.ID, LocationID: 1, BatchNumber: "B1", Quantity: 10, UnitCost: 50}).Error)

	settings := mapSettingsService{values: map[string]string{
		"manual_discount_enabled":        "true",
		"manual_discount_max_percent":    "10",
		"manual_discount_max_amount":     "0", // Previously allowed 100% off!
		"manual_discount_require_reason": "true",
	}}
	svc := NewSalesService(db, settings, nil)

	// Attempting $50 off $100 (50%) when max_amount=0 and max_percent=10 must FAIL.
	err := svc.ProcessCheckout(requests.CheckoutRequest{
		Items:                []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
		PaymentMethod:        "cash",
		ManualDiscountType:   "fixed",
		ManualDiscountValue:  50,
		ManualDiscountReason: "trying bypass",
	}, 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exceeds")

	// Attempting $10 off $100 (10%) succeeds.
	require.NoError(t, svc.ProcessCheckout(requests.CheckoutRequest{
		Items:                []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
		PaymentMethod:        "cash",
		ManualDiscountType:   "fixed",
		ManualDiscountValue:  10,
		ManualDiscountReason: "valid 10% fixed",
	}, 1))
}

func TestCheckout_PerLineBargainingGuardrailsApprovalAndSaveCustomerPrice(t *testing.T) {
	db := setupFISTestDB(t)

	// Seed roles & permissions for cashier vs manager.
	permOverride := domain.Permission{Name: "pos.price_override", Group: "POS"}
	permBelow := domain.Permission{Name: "pos.price_override_below_cost", Group: "POS"}
	require.NoError(t, db.Create(&permOverride).Error)
	require.NoError(t, db.Create(&permBelow).Error)

	cashierRole := domain.Role{Name: "Cashier"}
	managerRole := domain.Role{Name: "Manager"}
	require.NoError(t, db.Create(&cashierRole).Error)
	require.NoError(t, db.Create(&managerRole).Error)
	require.NoError(t, db.Model(&cashierRole).Association("Permissions").Append(&permOverride))
	require.NoError(t, db.Model(&managerRole).Association("Permissions").Append(&permOverride, &permBelow))

	cashier := domain.User{Username: "cashier1", Email: "c1@test.com", PhoneNumber: "555-0001", RoleID: cashierRole.ID, IsActive: true}
	manager := domain.User{Username: "manager1", Email: "m1@test.com", PhoneNumber: "555-0002", RoleID: managerRole.ID, IsActive: true}
	customer := domain.User{Username: "buyer1", Email: "b1@test.com", PhoneNumber: "555-0003", RoleID: cashierRole.ID, IsActive: true}
	require.NoError(t, db.Create(&cashier).Error)
	require.NoError(t, db.Create(&manager).Error)
	require.NoError(t, db.Create(&customer).Error)

	prod := domain.Product{
		SKU: "BRG-1", Name: "Power Drill", PurchasePrice: 60, SellingPrice: 100, LocationID: 1,
	}
	require.NoError(t, db.Create(&prod).Error)
	require.NoError(t, db.Create(&domain.Batch{
		ProductID: prod.ID, LocationID: 1, BatchNumber: "BRG-B1", Quantity: 50, UnitCost: 60,
	}).Error)

	settings := mapSettingsService{values: map[string]string{
		"price_override_enabled":              "true",
		"price_override_require_reason":       "true",
		"price_override_max_discount_percent": "25",
		"price_override_min_margin_percent":   "10", // min price = 60 / 0.90 = 66.6667
		"price_override_allow_below_cost":     "false",
	}}
	svc := NewSalesService(db, settings, nil)
	svc.Pricing = NewPricingService(db, true)

	// 1. Missing reason -> rejected.
	p85 := decimal.RequireFromString("85.00")
	err := svc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1, OverrideUnitPrice: &p85}},
		PaymentMethod: "cash",
	}, cashier.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "reason")

	// 2. Standard bargain ($85 = 15% off, margin 29.4%) + SaveAsCustomerPrice -> succeeds & audited.
	err = svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{
			ProductID:           prod.ID,
			Quantity:            1,
			OverrideUnitPrice:   &p85,
			OverrideReason:      "regular customer bargain",
			SaveAsCustomerPrice: true,
		}},
		CustomerID:    &customer.ID,
		PaymentMethod: "cash",
	}, cashier.ID)
	require.NoError(t, err)

	var orderItem domain.OrderItem
	require.NoError(t, db.Last(&orderItem).Error)
	assert.Equal(t, domain.PriceSourceManualOverride, orderItem.PriceSource)
	assert.InDelta(t, 100.0, orderItem.CatalogUnitPrice, 0.001)
	assert.InDelta(t, 85.0, orderItem.UnitPrice, 0.001)
	assert.Equal(t, "regular customer bargain", orderItem.OverrideReason)
	require.NotNil(t, orderItem.OverrideBy)
	assert.Equal(t, cashier.ID, *orderItem.OverrideBy)

	var auditCount int64
	db.Model(&domain.AuditLog{}).Where("action = ?", "PRICE_OVERRIDE").Count(&auditCount)
	assert.Equal(t, int64(1), auditCount)

	// Saved customer price resolves automatically on future quotes.
	resolved, err := svc.Pricing.Resolve(context.Background(), PriceQuery{
		CustomerID: &customer.ID, Product: prod, Quantity: 1, CatalogUnitPrice: 100, Currency: "USD",
	})
	require.NoError(t, err)
	assert.Equal(t, domain.PriceSourceCustomerRate, resolved.Source)
	assert.InDelta(t, 85.0, resolved.UnitPrice, 0.001)

	// 3. Cashier breaching 25% cap ($70 off $100 = 30% off) without manager approval -> rejected.
	p70 := decimal.RequireFromString("70.00")
	err = svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{
			ProductID: prod.ID, Quantity: 1, OverrideUnitPrice: &p70, OverrideReason: "deep discount",
		}},
		PaymentMethod: "cash",
	}, cashier.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "manager approval required")

	// 4. Below cost ($55 < $60) when allow_below_cost=false -> rejected EVEN for manager.
	p55 := decimal.RequireFromString("55.00")
	err = svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{
			ProductID: prod.ID, Quantity: 1, OverrideUnitPrice: &p55, OverrideReason: "clearance",
		}},
		PaymentMethod: "cash",
	}, manager.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "below-cost sales are disabled")

	// 5. Manager issues single-use approval code for $65 (breaches 25% cap & 10% min margin) -> cashier succeeds once, replay fails.
	p65 := decimal.RequireFromString("65.00")
	approval, err := svc.CreatePriceOverrideApproval(context.Background(), manager.ID, prod.ID, nil, nil, p65, "vip match", 10*time.Minute)
	require.NoError(t, err)

	// Trying to go lower than approved floor ($62 < $65) -> rejected.
	p62 := decimal.RequireFromString("62.00")
	err = svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{
			ProductID: prod.ID, Quantity: 1, OverrideUnitPrice: &p62,
			OverrideReason: "trying lower", OverrideApprovalCode: approval.Code,
		}},
		PaymentMethod: "cash",
	}, cashier.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "lower than manager-approved floor")

	// Exact approved price ($65) succeeds and records ApprovedBy = manager.ID.
	require.NoError(t, svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{
			ProductID: prod.ID, Quantity: 1, OverrideUnitPrice: &p65,
			OverrideReason: "vip match", OverrideApprovalCode: approval.Code,
		}},
		PaymentMethod: "cash",
	}, cashier.ID))

	var approvedLine domain.OrderItem
	require.NoError(t, db.Last(&approvedLine).Error)
	require.NotNil(t, approvedLine.ApprovedBy)
	assert.Equal(t, manager.ID, *approvedLine.ApprovedBy)

	// Reusing the same single-use approval code must FAIL.
	err = svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{
			ProductID: prod.ID, Quantity: 1, OverrideUnitPrice: &p65,
			OverrideReason: "replay", OverrideApprovalCode: approval.Code,
		}},
		PaymentMethod: "cash",
	}, cashier.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already been used")

	// 6. Penny-exact Transaction.Amount check on $19.99 bargain (no int64(19.99*100)=1998 bug!).
	settings.values["price_override_allow_below_cost"] = "true"
	p1999 := decimal.RequireFromString("19.99")
	require.NoError(t, svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{
			ProductID: prod.ID, Quantity: 1, OverrideUnitPrice: &p1999, OverrideReason: "clearance 19.99",
		}},
		PaymentMethod: "cash",
	}, manager.ID))
	var lastOrder domain.Order
	require.NoError(t, db.Last(&lastOrder).Error)
	var lastTx domain.Transaction
	require.NoError(t, db.Where("order_id = ?", lastOrder.OrderNumber).First(&lastTx).Error)
	assert.Equal(t, int64(1999), lastTx.Amount, "19.99 must be 1999 cents, never 1998")

	// Ledger Balance Sheet remains perfectly balanced across all overrides.
	bs, err := NewLedgerService(db).BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced)
}

func TestCheckout_ApprovalCustomerScopingSameOrderDoubleUseAndFractionalCustomerRate(t *testing.T) {
	db := setupFISTestDB(t)

	permOverride := domain.Permission{Name: "pos.price_override", Group: "POS"}
	permBelow := domain.Permission{Name: "pos.price_override_below_cost", Group: "POS"}
	require.NoError(t, db.Create(&permOverride).Error)
	require.NoError(t, db.Create(&permBelow).Error)

	cashierRole := domain.Role{Name: "Cashier2"}
	managerRole := domain.Role{Name: "Manager2"}
	require.NoError(t, db.Create(&cashierRole).Error)
	require.NoError(t, db.Create(&managerRole).Error)
	require.NoError(t, db.Model(&cashierRole).Association("Permissions").Append(&permOverride))
	require.NoError(t, db.Model(&managerRole).Association("Permissions").Append(&permOverride, &permBelow))

	cashier := domain.User{Username: "cashier_sc", Email: "csc@test.com", PhoneNumber: "555-3001", RoleID: cashierRole.ID, IsActive: true}
	manager := domain.User{Username: "mgr_sc", Email: "msc@test.com", PhoneNumber: "555-3002", RoleID: managerRole.ID, IsActive: true}
	vipCust := domain.User{Username: "vip_cust", Email: "vip@test.com", PhoneNumber: "555-3003", RoleID: cashierRole.ID, IsActive: true}
	otherCust := domain.User{Username: "other_cust", Email: "oth@test.com", PhoneNumber: "555-3004", RoleID: cashierRole.ID, IsActive: true}
	require.NoError(t, db.Create(&cashier).Error)
	require.NoError(t, db.Create(&manager).Error)
	require.NoError(t, db.Create(&vipCust).Error)
	require.NoError(t, db.Create(&otherCust).Error)

	meter, err := repository.UnitByCode(db, "meter")
	require.NoError(t, err)
	wire := domain.Product{
		SKU: "BRG-WIRE", Name: "Copper Wire", PurchasePrice: 50, SellingPrice: 100,
		LocationID: 1, BaseUnitID: &meter.ID, AllowFractional: true,
	}
	require.NoError(t, db.Create(&wire).Error)
	require.NoError(t, db.Create(&domain.Batch{ProductID: wire.ID, LocationID: 1, BatchNumber: "BW-1", Quantity: 50, UnitCost: 50}).Error)

	settings := mapSettingsService{values: map[string]string{
		"price_override_enabled":              "true",
		"price_override_require_reason":       "true",
		"price_override_max_discount_percent": "20",
		"price_override_min_margin_percent":   "0",
		"price_override_allow_below_cost":     "true",
	}}
	svc := NewSalesService(db, settings, nil)
	svc.Pricing = NewPricingService(db, true)

	// 1. Customer-scoped approval for vipCust at $60.
	p60 := decimal.RequireFromString("60.00")
	approval, err := svc.CreatePriceOverrideApproval(context.Background(), manager.ID, wire.ID, nil, &vipCust.ID, p60, "VIP rate", 10*time.Minute)
	require.NoError(t, err)

	// Walk-in customer (nil) must be REJECTED.
	err = svc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: wire.ID, Quantity: 1, OverrideUnitPrice: &p60, OverrideReason: "try walkin", OverrideApprovalCode: approval.Code}},
		PaymentMethod: "cash",
	}, cashier.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "different customer")

	// Wrong customer (otherCust) must be REJECTED.
	err = svc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: wire.ID, Quantity: 1, OverrideUnitPrice: &p60, OverrideReason: "try other", OverrideApprovalCode: approval.Code}},
		CustomerID:    &otherCust.ID,
		PaymentMethod: "cash",
	}, cashier.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "different customer")

	// Using the same single-use approval code on TWO lines in the SAME checkout must be REJECTED.
	err = svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{
			{ProductID: wire.ID, Quantity: 1, OverrideUnitPrice: &p60, OverrideReason: "line 1", OverrideApprovalCode: approval.Code},
			{ProductID: wire.ID, Quantity: 1, OverrideUnitPrice: &p60, OverrideReason: "line 2", OverrideApprovalCode: approval.Code},
		},
		CustomerID:    &vipCust.ID,
		PaymentMethod: "cash",
	}, cashier.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "already been used")

	// Matching customer + single line + SaveAsCustomerPrice succeeds!
	require.NoError(t, svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{
			ProductID: wire.ID, Quantity: 1, OverrideUnitPrice: &p60, OverrideReason: "VIP rate",
			OverrideApprovalCode: approval.Code, SaveAsCustomerPrice: true,
		}},
		CustomerID:    &vipCust.ID,
		PaymentMethod: "cash",
	}, cashier.ID))

	// 2. Saved customer negotiated price MUST apply to fractional quantity < 1 (e.g. 0.5 m)!
	resolved, err := svc.Pricing.Resolve(context.Background(), PriceQuery{
		CustomerID: &vipCust.ID, Product: wire, Quantity: 0.5, CatalogUnitPrice: 100, Currency: "USD",
	})
	require.NoError(t, err)
	assert.Equal(t, domain.PriceSourceCustomerRate, resolved.Source)
	assert.InDelta(t, 60.0, resolved.UnitPrice, 0.001)

	// 3. $0.00 comp override on zero-cost item succeeds cleanly without ledger crash.
	freeProd := domain.Product{SKU: "FREE-SAMPLE", Name: "Sample", PurchasePrice: 0, SellingPrice: 10, LocationID: 1}
	require.NoError(t, db.Create(&freeProd).Error)
	require.NoError(t, db.Create(&domain.Batch{ProductID: freeProd.ID, LocationID: 1, BatchNumber: "FS-1", Quantity: 10, UnitCost: 0}).Error)
	pZero := decimal.Zero
	require.NoError(t, svc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: freeProd.ID, Quantity: 1, OverrideUnitPrice: &pZero, OverrideReason: "free sample"}},
		PaymentMethod: "cash",
	}, manager.ID))

	// 4. PaymentService CreatePayment uses penny-exact decimal conversion (19.99 -> 1999, never 1998).
	paySvc := NewPaymentService(&config.Config{SSLCommerzSuccessURL: "http://ok"}, repository.NewPaymentRepository(db))
	_, err = paySvc.CreatePayment(PaymentMethodCash, 19.99, "PAY-1999", "USD", "Buyer", "b@ex.com", "555")
	require.NoError(t, err)
	var payTx domain.Transaction
	require.NoError(t, db.Where("order_id = ?", "PAY-1999").First(&payTx).Error)
	assert.Equal(t, int64(1999), payTx.Amount, "CreatePayment(19.99) must record 1999 cents")

	// 5. PurchaseOrderService ReceivePurchaseOrder rejects non-positive ReceivedQuantity.
	sup := domain.Supplier{Name: "PO Sup"}
	require.NoError(t, db.Create(&sup).Error)
	poSvc := NewPurchaseOrderServiceWithUOM(db, nil, true)
	po, err := poSvc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: sup.ID, Status: "DRAFT", OrderDate: time.Now(), CreatedBy: manager.ID,
		PurchaseOrderItems: []domain.PurchaseOrderItem{{ProductID: wire.ID, OrderedQuantity: 10, UnitPrice: 50}},
	})
	require.NoError(t, err)
	_, err = poSvc.ApprovePurchaseOrder("1", manager.ID)
	require.NoError(t, err)
	_, err = poSvc.ReceivePurchaseOrder(context.Background(), "1", manager.ID, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{PurchaseOrderItemID: po.PurchaseOrderItems[0].ID, ReceivedQuantity: -5, BatchNumber: "BAD-1"}})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "must be positive")
}

func TestSalesService_RBACAdminBypassAndNonAdminDenial(t *testing.T) {
	db := setupFISTestDB(t)

	// Create Admin, Manager, Staff, and Customer roles with ZERO permissions attached.
	adminRole := domain.Role{Name: "Admin"}
	mgrRole := domain.Role{Name: "Manager"}
	staffRole := domain.Role{Name: "Staff"}
	custRole := domain.Role{Name: "Customer"}
	require.NoError(t, db.Create(&adminRole).Error)
	require.NoError(t, db.Create(&mgrRole).Error)
	require.NoError(t, db.Create(&staffRole).Error)
	require.NoError(t, db.Create(&custRole).Error)

	admin := domain.User{Username: "svc-admin", Email: "svc-admin@test.com", PhoneNumber: "555-4001", RoleID: adminRole.ID, IsActive: true}
	mgr := domain.User{Username: "svc-mgr", Email: "svc-mgr@test.com", PhoneNumber: "555-4002", RoleID: mgrRole.ID, IsActive: true}
	staff := domain.User{Username: "svc-staff", Email: "svc-staff@test.com", PhoneNumber: "555-4003", RoleID: staffRole.ID, IsActive: true}
	cust := domain.User{Username: "svc-cust", Email: "svc-cust@test.com", PhoneNumber: "555-4004", RoleID: custRole.ID, IsActive: true}
	require.NoError(t, db.Create(&admin).Error)
	require.NoError(t, db.Create(&mgr).Error)
	require.NoError(t, db.Create(&staff).Error)
	require.NoError(t, db.Create(&cust).Error)

	prod := domain.Product{SKU: "ADM-OVR", Name: "Motor", PurchasePrice: 60, SellingPrice: 100, LocationID: 1}
	require.NoError(t, db.Create(&prod).Error)
	require.NoError(t, db.Create(&domain.Batch{ProductID: prod.ID, LocationID: 1, BatchNumber: "AO-1", Quantity: 20, UnitCost: 60}).Error)

	settings := mapSettingsService{values: map[string]string{
		"price_override_enabled":              "true",
		"price_override_require_reason":       "true",
		"price_override_max_discount_percent": "10",
		"price_override_min_margin_percent":   "20",
		"price_override_allow_below_cost":     "true",
	}}
	svc := NewSalesService(db, settings, nil)

	p45 := decimal.RequireFromString("45.00") // Below cost ($60) and exceeds 10% cap.
	// Manager, Staff, and Customer without pos.price_override_below_cost are all denied.
	for _, u := range []domain.User{mgr, staff, cust} {
		err := svc.ProcessCheckout(requests.CheckoutRequest{
			Items: []requests.CheckoutItem{{
				ProductID: prod.ID, Quantity: 1, OverrideUnitPrice: &p45, OverrideReason: "deep discount",
			}},
			PaymentMethod: "cash",
		}, u.ID)
		require.Error(t, err, "%s without permission must be denied below-cost override", u.Username)
		assert.Contains(t, err.Error(), "manager approval required")
	}

	// Admin (with zero explicit permissions) bypasses and succeeds directly.
	require.NoError(t, svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{
			ProductID: prod.ID, Quantity: 1, OverrideUnitPrice: &p45, OverrideReason: "admin override",
		}},
		PaymentMethod: "cash",
	}, admin.ID))

	// Approval code issued by Admin (with zero explicit permissions) is also honored for Staff.
	approval, err := svc.CreatePriceOverrideApproval(context.Background(), admin.ID, prod.ID, nil, nil, p45, "admin code", 10*time.Minute)
	require.NoError(t, err)
	require.NoError(t, svc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{{
			ProductID: prod.ID, Quantity: 1, OverrideUnitPrice: &p45,
			OverrideReason: "admin approved", OverrideApprovalCode: approval.Code,
		}},
		PaymentMethod: "cash",
	}, staff.ID))
}

func TestInventoryGLZeroResidual_RepeatingPOUnitCost(t *testing.T) {
	db := setupFISTestDB(t)
	require.NoError(t, db.AutoMigrate(&domain.BatchSplit{}))

	meter, err := repository.UnitByCode(db, "meter")
	require.NoError(t, err)
	cm, err := repository.UnitByCode(db, "centimeter")
	require.NoError(t, err)
	coil, err := repository.UnitByCode(db, "coil")
	require.NoError(t, err)
	piece, err := repository.UnitByCode(db, "each")
	require.NoError(t, err)
	box, err := repository.UnitByCode(db, "box")
	require.NoError(t, err)

	sup := domain.Supplier{Name: "Precision Cable Mill"}
	loc := domain.Location{Name: "Main Warehouse"}
	require.NoError(t, db.Create(&sup).Error)
	require.NoError(t, db.Create(&loc).Error)

	// 1. $100.00 PO for 1 coil = 300 m ($100 / 300 = $0.333333.../m repeating decimal).
	wire := domain.Product{
		SKU: "COIL-300M", Name: "300m Wire Coil", PurchasePrice: 0.3333, SellingPrice: 1.00,
		LocationID: loc.ID, BaseUnitID: &meter.ID, AllowFractional: true,
	}
	require.NoError(t, db.Create(&wire).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: wire.ID, UnitID: coil.ID, Factor: 300, PurchasePrice: 100.00, Price: 280.00, IsActive: true,
	}).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: wire.ID, UnitID: cm.ID, Factor: 0.01, Price: 0, IsActive: true,
	}).Error)

	poSvc := NewPurchaseOrderServiceWithUOM(db, nil, true)
	po, err := poSvc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: sup.ID, Status: "DRAFT", OrderDate: time.Now(), CreatedBy: 1,
		PurchaseOrderItems: []domain.PurchaseOrderItem{{
			ProductID: wire.ID, OrderedQuantity: 1, UnitPrice: 100.00, UnitID: &coil.ID,
		}},
	})
	require.NoError(t, err)
	_, err = poSvc.ApprovePurchaseOrder(formatID(po.ID), 1)
	require.NoError(t, err)
	_, err = poSvc.ReceivePurchaseOrder(context.Background(), formatID(po.ID), 1, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{
		PurchaseOrderItemID: po.PurchaseOrderItems[0].ID,
		ReceivedQuantity:    1,
		BatchNumber:         "COIL-100-300M",
	}})
	require.NoError(t, err)

	ledger := NewLedgerService(db)
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeInventory).Equal(decimal.NewFromInt(100)),
		"GL 1200 Inventory must equal $100.0000 after PO receipt")

	var origBatch domain.Batch
	require.NoError(t, db.Where("product_id = ?", wire.ID).First(&origBatch).Error)
	require.NotNil(t, origBatch.RemainingValue)
	assert.True(t, origBatch.RemainingValue.Equal(decimal.NewFromInt(100)))

	salesSvc := NewSalesService(db, stubSettingsService{}, nil)
	depthSvc := NewInventoryDepthService(db)

	assertInvReconciled := func(step string) {
		t.Helper()
		var batches []domain.Batch
		require.NoError(t, db.Where("product_id = ?", wire.ID).Find(&batches).Error)
		sumRem := decimal.Zero
		for _, b := range batches {
			require.NotNil(t, b.RemainingValue, "%s: batch %s must track RemainingValue", step, b.BatchNumber)
			sumRem = sumRem.Add(*b.RemainingValue)
		}
		glInv := glAccountBalance(t, ledger, domain.AccountCodeInventory)
		assert.True(t, glInv.Equal(sumRem), "%s: GL 1200 Inventory (%s) must equal SUM(batch.RemainingValue) (%s)", step, glInv, sumRem)
		bs, err := ledger.BalanceSheet(nil, nil)
		require.NoError(t, err)
		assert.True(t, bs.Balanced, "%s: balance sheet must balance", step)
	}

	// Deplete all 300 m across multiple fractional sales, mixed UOMs, and a batch split:
	// 100 + 75.5 + 33.33 + 1.75 (175 cm) + 49.42 + 13.3333 + 26.6667 = 300.0000 m.
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: wire.ID, Quantity: 100}},
		PaymentMethod: "cash",
	}, 1))
	assertInvReconciled("after 100m sale")

	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: wire.ID, Quantity: 75.5}},
		PaymentMethod: "cash",
	}, 1))
	assertInvReconciled("after 75.5m sale")

	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{
			{ProductID: wire.ID, Quantity: 33.33},
			{ProductID: wire.ID, Quantity: 175, UnitID: &cm.ID},
		},
		PaymentMethod: "cash",
	}, 1))
	assertInvReconciled("after 33.33m + 175cm sale")

	// Split 40 m off the remaining 89.42 m coil into a remnant batch.
	remnant, err := depthSvc.SplitBatch(context.Background(), origBatch.ID, 40, "COIL-REM-40M", "cut remnant", 1)
	require.NoError(t, err)
	require.NotNil(t, remnant.RemainingValue)
	assertInvReconciled("after 40m batch split")

	// Deplete the remaining 49.42 m of the original batch and all 40 m of the remnant across 3 sales.
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: wire.ID, Quantity: 49.42}},
		PaymentMethod: "cash",
	}, 1))
	assertInvReconciled("after depleting original batch (49.42m)")

	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: wire.ID, Quantity: 13.3333}},
		PaymentMethod: "cash",
	}, 1))
	assertInvReconciled("after 13.3333m cut")

	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: wire.ID, Quantity: 26.6667}},
		PaymentMethod: "cash",
	}, 1))
	assertInvReconciled("after final 26.6667m cut")

	// Physical stock is 0, GL 1200 Inventory is EXACTLY $0.0000, COGS is EXACTLY $100.0000!
	var totalQty float64
	require.NoError(t, db.Model(&domain.Batch{}).Where("product_id = ?", wire.ID).Select("COALESCE(SUM(quantity), 0)").Row().Scan(&totalQty))
	assert.Equal(t, 0.0, totalQty)

	glInv := glAccountBalance(t, ledger, domain.AccountCodeInventory)
	glCOGS := glAccountBalance(t, ledger, domain.AccountCodeCOGS)
	assert.True(t, glInv.IsZero(), "GL 1200 Inventory must be exactly 0.0000 after full depletion, got %s", glInv)
	assert.True(t, glCOGS.Equal(decimal.NewFromInt(100)), "GL 5000 COGS must be exactly 100.0000, got %s", glCOGS)

	// 2. Also test a round-UP repeating cost ($10 / 7 pcs = $1.428571..., which previously went NEGATIVE -$0.0002!).
	widget := domain.Product{
		SKU: "BOX-7", Name: "7-Pack Bolt", PurchasePrice: 1.4286, SellingPrice: 3.00,
		LocationID: loc.ID, BaseUnitID: &piece.ID, AllowFractional: false,
	}
	require.NoError(t, db.Create(&widget).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: widget.ID, UnitID: box.ID, Factor: 7, PurchasePrice: 10.00, Price: 20.00, IsActive: true,
	}).Error)

	po2, err := poSvc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: sup.ID, Status: "DRAFT", OrderDate: time.Now(), CreatedBy: 1,
		PurchaseOrderItems: []domain.PurchaseOrderItem{{
			ProductID: widget.ID, OrderedQuantity: 1, UnitPrice: 10.00, UnitID: &box.ID,
		}},
	})
	require.NoError(t, err)
	_, err = poSvc.ApprovePurchaseOrder(formatID(po2.ID), 1)
	require.NoError(t, err)
	_, err = poSvc.ReceivePurchaseOrder(context.Background(), formatID(po2.ID), 1, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{
		PurchaseOrderItemID: po2.PurchaseOrderItems[0].ID,
		ReceivedQuantity:    1,
		BatchNumber:         "BOX-10-7PC",
	}})
	require.NoError(t, err)

	// Sell 1 piece 7 separate times.
	for i := 0; i < 7; i++ {
		require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
			Items:         []requests.CheckoutItem{{ProductID: widget.ID, Quantity: 1}},
			PaymentMethod: "cash",
		}, 1))
	}

	glInv = glAccountBalance(t, ledger, domain.AccountCodeInventory)
	glCOGS = glAccountBalance(t, ledger, domain.AccountCodeCOGS)
	assert.True(t, glInv.IsZero(), "GL 1200 Inventory must be exactly 0.0000 after 7x1pc depletion, got %s", glInv)
	assert.True(t, glCOGS.Equal(decimal.NewFromInt(110)), "GL 5000 COGS must be exactly 110.0000 ($100 + $10), got %s", glCOGS)
}

func TestInventoryGLZeroResidual_CrossServiceTransferVendorReturnStocktakeAndFreePO(t *testing.T) {
	db := setupFISTestDB(t)
	require.NoError(t, db.AutoMigrate(&domain.StockTransfer{}, &domain.Stocktake{}, &domain.StocktakeLine{}, &domain.BatchSplit{}))

	meter, err := repository.UnitByCode(db, "meter")
	require.NoError(t, err)
	coil, err := repository.UnitByCode(db, "coil")
	require.NoError(t, err)
	each, err := repository.UnitByCode(db, "each")
	require.NoError(t, err)

	sup := domain.Supplier{Name: "Multi-Flow Mill"}
	loc1 := domain.Location{Name: "Warehouse A"}
	loc2 := domain.Location{Name: "Store B"}
	require.NoError(t, db.Create(&sup).Error)
	require.NoError(t, db.Create(&loc1).Error)
	require.NoError(t, db.Create(&loc2).Error)

	ledger := NewLedgerService(db)
	poSvc := NewPurchaseOrderServiceWithUOM(db, nil, true)
	salesSvc := NewSalesService(db, stubSettingsService{}, nil)
	transferSvc := NewStockTransferService(db)
	vrSvc := NewVendorReturnService(db)
	depthSvc := NewInventoryDepthService(db)

	var invAcc, eqAcc domain.Account
	require.NoError(t, db.Where("code = ?", domain.AccountCodeInventory).First(&invAcc).Error)
	require.NoError(t, db.Where("code = ?", domain.AccountCodeOwnerEquity).First(&eqAcc).Error)

	// ── Scenario A: Repeating PO ($100 / 300m) transferred into destination that
	// already holds a batch at a different unit cost (100m @ $0.50 = $50), then both depleted.
	wire := domain.Product{
		SKU: "XFER-COIL", Name: "Transfer Wire", PurchasePrice: 0.3333, SellingPrice: 1.00,
		LocationID: loc1.ID, BaseUnitID: &meter.ID, AllowFractional: true,
	}
	require.NoError(t, db.Create(&wire).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: wire.ID, UnitID: coil.ID, Factor: 300, PurchasePrice: 100.00, Price: 280.00, IsActive: true,
	}).Error)

	poA, err := poSvc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: sup.ID, Status: "DRAFT", OrderDate: time.Now(), CreatedBy: 1,
		PurchaseOrderItems: []domain.PurchaseOrderItem{{
			ProductID: wire.ID, OrderedQuantity: 1, UnitPrice: 100.00, UnitID: &coil.ID,
		}},
	})
	require.NoError(t, err)
	_, err = poSvc.ApprovePurchaseOrder(formatID(poA.ID), 1)
	require.NoError(t, err)
	_, err = poSvc.ReceivePurchaseOrder(context.Background(), formatID(poA.ID), 1, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{PurchaseOrderItemID: poA.PurchaseOrderItems[0].ID, ReceivedQuantity: 1, BatchNumber: "XFER-B1"}})
	require.NoError(t, err)

	// Seed existing batch at loc2: 100 m @ $0.50 = $50.00 + matching opening GL entry.
	fifty := decimal.NewFromInt(50)
	require.NoError(t, db.Create(&domain.Batch{
		ProductID: wire.ID, LocationID: loc2.ID, BatchNumber: "LOC2-OPEN", Quantity: 100, UnitCost: 0.50, RemainingValue: &fifty,
	}).Error)
	require.NoError(t, ledger.Post(db, &domain.JournalEntry{
		Date: time.Now(), Reference: "OPEN-LOC2", Description: "Opening stock loc2", SourceType: "MANUAL", PostedBy: 1,
		Lines: []domain.JournalLine{
			{AccountID: invAcc.ID, Debit: fifty, Description: "Opening Inventory"},
			{AccountID: eqAcc.ID, Credit: fifty, Description: "Owner Equity"},
		},
	}))

	// Transfer 100 m from loc1 ($33.3333) into loc2 ($50.00) -> loc2 has 200 m / $83.3333.
	require.NoError(t, transferSvc.Transfer(context.Background(), StockTransferRequest{
		ProductID: wire.ID, SourceLocationID: loc1.ID, DestLocationID: loc2.ID, Quantity: 100, Reason: "rebalance", UserID: 1,
	}))

	// Deplete loc1 (200 m) and loc2 (200 m) via fractional sales.
	loc1ID := loc1.ID
	loc2ID := loc2.ID
	for _, sale := range []struct {
		loc *uint
		qty float64
	}{
		{&loc1ID, 66.6667},
		{&loc1ID, 133.3333},
		{&loc2ID, 77.7777},
		{&loc2ID, 122.2223},
	} {
		require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
			Items:              []requests.CheckoutItem{{ProductID: wire.ID, Quantity: sale.qty}},
			RegisterLocationID: sale.loc,
			PaymentMethod:      "cash",
		}, 1))
	}
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeInventory).IsZero(),
		"Scenario A: GL 1200 Inventory must be 0.0000, got %s", glAccountBalance(t, ledger, domain.AccountCodeInventory))
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeCOGS).Equal(decimal.NewFromInt(150)),
		"Scenario A: GL 5000 COGS must be 150.0000, got %s", glAccountBalance(t, ledger, domain.AccountCodeCOGS))

	// ── Scenario B: Merging two legacy (RemainingValue == nil) batches via Transfer
	// produces repeating weighted-average cost ($400 / 30 = $13.333333...) -> zero drift.
	bolt := domain.Product{
		SKU: "LEG-XFER", Name: "Legacy Bolt", PurchasePrice: 10, SellingPrice: 25,
		LocationID: loc1.ID, BaseUnitID: &each.ID, AllowFractional: false,
	}
	require.NoError(t, db.Create(&bolt).Error)
	require.NoError(t, db.Create(&domain.Batch{
		ProductID: bolt.ID, LocationID: loc1.ID, BatchNumber: "LEG-1", Quantity: 10, UnitCost: 10,
	}).Error)
	require.NoError(t, db.Create(&domain.Batch{
		ProductID: bolt.ID, LocationID: loc2.ID, BatchNumber: "LEG-2", Quantity: 20, UnitCost: 15,
	}).Error)
	fourHundred := decimal.NewFromInt(400)
	require.NoError(t, ledger.Post(db, &domain.JournalEntry{
		Date: time.Now(), Reference: "OPEN-LEG", Description: "Opening legacy stock", SourceType: "MANUAL", PostedBy: 1,
		Lines: []domain.JournalLine{
			{AccountID: invAcc.ID, Debit: fourHundred, Description: "Opening Inventory"},
			{AccountID: eqAcc.ID, Credit: fourHundred, Description: "Owner Equity"},
		},
	}))
	require.NoError(t, transferSvc.Transfer(context.Background(), StockTransferRequest{
		ProductID: bolt.ID, SourceLocationID: loc1.ID, DestLocationID: loc2.ID, Quantity: 10, Reason: "consolidate", UserID: 1,
	}))
	for _, qty := range []float64{11, 9, 10} {
		require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
			Items:              []requests.CheckoutItem{{ProductID: bolt.ID, Quantity: qty}},
			RegisterLocationID: &loc2ID,
			PaymentMethod:      "cash",
		}, 1))
	}
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeInventory).IsZero(),
		"Scenario B: GL 1200 Inventory must be 0.0000 after legacy weighted-avg transfer depletion, got %s", glAccountBalance(t, ledger, domain.AccountCodeInventory))
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeCOGS).Equal(decimal.NewFromInt(550)),
		"Scenario B: cumulative GL 5000 COGS must be 550.0000 ($150 + $400), got %s", glAccountBalance(t, ledger, domain.AccountCodeCOGS))

	// ── Scenario C: Repeating PO ($100 / 300m) + partial sale + Vendor Return +
	// Stocktake shrinkage + final sale -> GL 1200 Inventory == $0.0000.
	cable := domain.Product{
		SKU: "MIX-COIL", Name: "Mixed Ops Wire", PurchasePrice: 0.3333, SellingPrice: 1.00,
		LocationID: loc1.ID, BaseUnitID: &meter.ID, AllowFractional: true,
	}
	require.NoError(t, db.Create(&cable).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: cable.ID, UnitID: coil.ID, Factor: 300, PurchasePrice: 100.00, Price: 280.00, IsActive: true,
	}).Error)

	poC, err := poSvc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: sup.ID, Status: "DRAFT", OrderDate: time.Now(), CreatedBy: 1,
		PurchaseOrderItems: []domain.PurchaseOrderItem{{
			ProductID: cable.ID, OrderedQuantity: 1, UnitPrice: 100.00, UnitID: &coil.ID,
		}},
	})
	require.NoError(t, err)
	_, err = poSvc.ApprovePurchaseOrder(formatID(poC.ID), 1)
	require.NoError(t, err)
	_, err = poSvc.ReceivePurchaseOrder(context.Background(), formatID(poC.ID), 1, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{PurchaseOrderItemID: poC.PurchaseOrderItems[0].ID, ReceivedQuantity: 1, BatchNumber: "MIX-B1"}})
	require.NoError(t, err)

	var mixBatch domain.Batch
	require.NoError(t, db.Where("product_id = ?", cable.ID).First(&mixBatch).Error)

	// 1. Sell 75.5 m (remaining: 224.5 m).
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: cable.ID, Quantity: 75.5}},
		PaymentMethod: "cash",
	}, 1))

	// 2. Vendor return 50 m (remaining: 174.5 m).
	vr, err := vrSvc.CreatePurchaseReturn(CreatePurchaseReturnRequest{
		SupplierID:      sup.ID,
		PurchaseOrderID: poC.ID,
		Reason:          "damaged section",
		Items: []struct {
			ProductID uint    `json:"product_id"`
			Quantity  float64 `json:"quantity"`
			BatchID   uint    `json:"batch_id"`
			Reason    string  `json:"reason"`
		}{{
			ProductID: cable.ID, BatchID: mixBatch.ID, Quantity: 50, Reason: "kinked",
		}},
	}, 1)
	require.NoError(t, err)
	require.NoError(t, vrSvc.ApprovePurchaseReturn(context.Background(), vr.ID, 1))
	require.NoError(t, vrSvc.CompletePurchaseReturn(context.Background(), vr.ID))

	// 3. Stocktake shrinkage of 24.5 m (counted = 150 m).
	stk, err := depthSvc.CreateStocktake(context.Background(), CreateStocktakeInput{
		LocationID: loc1.ID, ProductIDs: []uint{cable.ID}, Notes: "cycle count", CreatedBy: 1,
	})
	require.NoError(t, err)
	require.Len(t, stk.Lines, 1)
	_, err = depthSvc.SubmitCounts(context.Background(), stk.ID, []StocktakeCount{{
		LineID: stk.Lines[0].ID, CountedQuantity: 150, Notes: "scrap write-off",
	}})
	require.NoError(t, err)
	_, err = depthSvc.FinalizeStocktake(context.Background(), stk.ID, 1)
	require.NoError(t, err)

	// 4. Sell remaining 150 m across 2 sales.
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: cable.ID, Quantity: 83.3333}},
		PaymentMethod: "cash",
	}, 1))
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: cable.ID, Quantity: 66.6667}},
		PaymentMethod: "cash",
	}, 1))

	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeInventory).IsZero(),
		"Scenario C: GL 1200 Inventory must be 0.0000 after sale+vendorReturn+stocktake+sale, got %s", glAccountBalance(t, ledger, domain.AccountCodeInventory))

	// ── Scenario D: Free ($0.00) PO receipt for a product with PurchasePrice = $50
	// must NOT fall back to $50 and drive GL 1200 Inventory negative upon sale.
	promo := domain.Product{
		SKU: "FREE-PO", Name: "Promo Sample", PurchasePrice: 50, SellingPrice: 80,
		LocationID: loc1.ID, BaseUnitID: &each.ID, AllowFractional: false,
	}
	require.NoError(t, db.Create(&promo).Error)
	poD, err := poSvc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: sup.ID, Status: "DRAFT", OrderDate: time.Now(), CreatedBy: 1,
		PurchaseOrderItems: []domain.PurchaseOrderItem{{
			ProductID: promo.ID, OrderedQuantity: 10, UnitPrice: 0,
		}},
	})
	require.NoError(t, err)
	_, err = poSvc.ApprovePurchaseOrder(formatID(poD.ID), 1)
	require.NoError(t, err)
	_, err = poSvc.ReceivePurchaseOrder(context.Background(), formatID(poD.ID), 1, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{PurchaseOrderItemID: poD.PurchaseOrderItems[0].ID, ReceivedQuantity: 10, BatchNumber: "FREE-1"}})
	require.NoError(t, err)

	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: promo.ID, Quantity: 10}},
		PaymentMethod: "cash",
	}, 1))

	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeInventory).IsZero(),
		"Scenario D: free PO receipt + sale must keep GL 1200 Inventory at 0.0000, got %s", glAccountBalance(t, ledger, domain.AccountCodeInventory))

	bs, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced, "balance sheet must remain balanced across all scenarios")
}
