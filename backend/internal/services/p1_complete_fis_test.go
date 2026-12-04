package services

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/requests"
	"inventory/backend/internal/units"
)

func setupP1TestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupFISTestDB(t)
	require.NoError(t, db.AutoMigrate(
		&domain.TaxClass{},
		&domain.Expense{},
		&domain.OrderPayment{},
		&domain.CustomerAdvanceApplication{},
	))
	classes := []domain.TaxClass{
		{Code: "EXEMPT", Name: "Tax Exempt", Rate: 0, IsInclusive: false, IsActive: true},
		{Code: "STANDARD", Name: "Standard VAT (15%)", Rate: 15, IsInclusive: false, IsActive: true},
		{Code: "VAT_INCLUSIVE", Name: "VAT Inclusive (15%)", Rate: 15, IsInclusive: true, IsActive: true},
	}
	for i := range classes {
		require.NoError(t, db.Create(&classes[i]).Error)
	}
	return db
}

type p1MapSettings map[string]string

func (m p1MapSettings) GetSetting(key string) (string, error) {
	return m[key], nil
}

func (p1MapSettings) GetAllSettings() (map[string][]domain.SystemSetting, error) {
	return map[string][]domain.SystemSetting{}, nil
}

func (m p1MapSettings) GetPublicSettings() (map[string]string, error) {
	return m, nil
}

func (p1MapSettings) UpdateSetting(string, string, uint) error {
	return nil
}

func seedP1CatalogFixture(t *testing.T, db *gorm.DB) (user domain.User, loc domain.Location, sup domain.Supplier) {
	t.Helper()
	loc = domain.Location{Name: "Main Shop"}
	require.NoError(t, db.Create(&loc).Error)
	sup = domain.Supplier{Name: "Dhaka Wholesale"}
	require.NoError(t, db.Create(&sup).Error)
	role := domain.Role{Name: "Admin"}
	require.NoError(t, db.Create(&role).Error)
	user = domain.User{
		Username:    "owner",
		Email:       "owner@shop.test",
		PhoneNumber: "01710000001",
		RoleID:      role.ID,
		IsActive:    true,
	}
	require.NoError(t, db.Create(&user).Error)
	return user, loc, sup
}

func TestP1_SplitTender_CashCreditAndBkash(t *testing.T) {
	db := setupP1TestDB(t)
	user, loc, sup := seedP1CatalogFixture(t, db)
	cat := domain.Category{Name: "Hardware"}
	require.NoError(t, db.Create(&cat).Error)

	prod := domain.Product{
		SKU: "SPL-1", Name: "Drill Machine", CategoryID: cat.ID, SupplierID: sup.ID,
		LocationID: loc.ID, PurchasePrice: 60, SellingPrice: 100, Status: "Active",
	}
	require.NoError(t, db.Create(&prod).Error)
	rem := decimal.NewFromInt(600)
	require.NoError(t, db.Create(&domain.Batch{
		ProductID: prod.ID, LocationID: loc.ID, BatchNumber: "B1",
		Quantity: 10, UnitCost: 60, RemainingValue: &rem,
	}).Error)

	// Open cashier drawer with 200 float.
	drawer := domain.CashDrawerSession{
		UserID: user.ID, StartTime: time.Now(), StartingCash: 200, SystemCash: 200, Status: "OPEN",
	}
	require.NoError(t, db.Create(&drawer).Error)

	customer := domain.User{
		Username: "karim", Email: "karim@shop.test", PhoneNumber: "01710000002", RoleID: user.RoleID, IsActive: true,
	}
	require.NoError(t, db.Create(&customer).Error)

	salesSvc := NewSalesService(db, p1MapSettings{}, nil)
	ledger := NewLedgerService(db)

	// Case 1: Split Cash 40 + Credit (baki) 60 on $100 order.
	order, replayed, err := salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		CustomerID:    &customer.ID,
		PaymentMethod: "split",
		Payments: []requests.CheckoutPayment{
			{Method: "cash", Amount: decimal.NewFromInt(40)},
			{Method: "credit", Amount: decimal.NewFromInt(60)},
		},
		Items: []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
	}, user.ID, "")
	require.NoError(t, err)
	assert.False(t, replayed)
	assert.Equal(t, "split", order.PaymentMethod)
	assert.Equal(t, "COMPLETED", order.Status)
	assert.Len(t, order.Payments, 2)

	var updatedDrawer domain.CashDrawerSession
	require.NoError(t, db.First(&updatedDrawer, drawer.ID).Error)
	assert.InDelta(t, 40.0, updatedDrawer.TotalSales, 0.001, "drawer should increment only by cash leg (40), not full 100")
	assert.InDelta(t, 240.0, updatedDrawer.SystemCash, 0.001)

	var ar domain.AccountsReceivable
	require.NoError(t, db.Where("order_id = ?", order.ID).First(&ar).Error)
	assert.True(t, ar.Amount.Equal(decimal.NewFromInt(60)), "AR must equal credit leg 60, got %s", ar.Amount)

	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeCash).Equal(decimal.NewFromInt(40)))
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeAccountsReceivable).Equal(decimal.NewFromInt(60)))

	// Case 2: Split Cash 30 + bKash 70.
	_, _, err = salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		Payments: []requests.CheckoutPayment{
			{Method: "cash", Amount: decimal.NewFromInt(30)},
			{Method: "bkash", Amount: decimal.NewFromInt(70), Reference: "BKX-99"},
		},
		Items: []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
	}, user.ID, "")
	require.NoError(t, err)

	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeCash).Equal(decimal.NewFromInt(70)))
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeMobileMoney).Equal(decimal.NewFromInt(70)))

	bs, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced)

	// Case 3: Validation failures (sum mismatch and anonymous credit leg).
	err = salesSvc.ProcessCheckout(requests.CheckoutRequest{
		CustomerID: &customer.ID,
		Payments:   []requests.CheckoutPayment{{Method: "cash", Amount: decimal.NewFromInt(99)}},
		Items:      []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
	}, user.ID)
	assert.Error(t, err)

	err = salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Payments: []requests.CheckoutPayment{{Method: "credit", Amount: decimal.NewFromInt(100)}},
		Items:    []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
	}, user.ID)
	assert.Error(t, err)
}

func TestP1_PerProductTaxClasses_And_ManualDiscountProration(t *testing.T) {
	db := setupP1TestDB(t)
	user, loc, sup := seedP1CatalogFixture(t, db)
	cat := domain.Category{Name: "Mixed"}
	require.NoError(t, db.Create(&cat).Error)

	var exemptTC, stdTC, inclTC domain.TaxClass
	require.NoError(t, db.Where("code = ?", "EXEMPT").First(&exemptTC).Error)
	require.NoError(t, db.Where("code = ?", "STANDARD").First(&stdTC).Error)
	require.NoError(t, db.Where("code = ?", "VAT_INCLUSIVE").First(&inclTC).Error)

	pExempt := domain.Product{
		SKU: "TAX-E", Name: "Rice", CategoryID: cat.ID, SupplierID: sup.ID, LocationID: loc.ID,
		PurchasePrice: 50, SellingPrice: 100, Status: "Active", TaxClassID: &exemptTC.ID,
	}
	pStd := domain.Product{
		SKU: "TAX-S", Name: "Biscuit", CategoryID: cat.ID, SupplierID: sup.ID, LocationID: loc.ID,
		PurchasePrice: 50, SellingPrice: 100, Status: "Active", TaxClassID: &stdTC.ID,
	}
	pIncl := domain.Product{
		SKU: "TAX-I", Name: "Soda", CategoryID: cat.ID, SupplierID: sup.ID, LocationID: loc.ID,
		PurchasePrice: 50, SellingPrice: 115, Status: "Active", TaxClassID: &inclTC.ID,
	}
	for _, p := range []*domain.Product{&pExempt, &pStd, &pIncl} {
		require.NoError(t, db.Create(p).Error)
		rem := decimal.NewFromInt(250)
		require.NoError(t, db.Create(&domain.Batch{
			ProductID: p.ID, LocationID: loc.ID, BatchNumber: p.SKU,
			Quantity: 5, UnitCost: 50, RemainingValue: &rem,
		}).Error)
	}

	salesSvc := NewSalesService(db, p1MapSettings{
		"manual_discount_enabled":        "true",
		"manual_discount_max_percent":    "20",
		"manual_discount_require_reason": "false",
	}, nil)

	// Part A: Mixed cart without discount:
	// EXEMPT: 100 net + 0 tax
	// STANDARD (15% excl): 100 net + 15 tax
	// VAT_INCLUSIVE (15% incl at 115): 100 net + 15 tax
	// Total net subtotal = 300, total tax = 30, total = 330.
	ord1, _, err := salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		PaymentMethod: "cash",
		Items: []requests.CheckoutItem{
			{ProductID: pExempt.ID, Quantity: 1},
			{ProductID: pStd.ID, Quantity: 1},
			{ProductID: pIncl.ID, Quantity: 1},
		},
	}, user.ID, "")
	require.NoError(t, err)
	assert.InDelta(t, 300.0, ord1.Subtotal, 0.001)
	assert.InDelta(t, 30.0, ord1.TaxAmount, 0.001)
	assert.InDelta(t, 330.0, ord1.TotalAmount, 0.001)
	assert.InDelta(t, 0.0, ord1.OrderItems[0].TaxAmount, 0.001)
	assert.InDelta(t, 15.0, ord1.OrderItems[1].TaxAmount, 0.001)
	assert.InDelta(t, 15.0, ord1.OrderItems[2].TaxAmount, 0.001)
	assert.True(t, ord1.OrderItems[2].TaxInclusive)

	// Part B: Single VAT_INCLUSIVE item ($115) with fixed discount 11.50 -> net price 103.50 -> 90.00 net + 13.50 tax!
	ord2, _, err := salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		PaymentMethod:       "cash",
		ManualDiscountType:  "fixed",
		ManualDiscountValue: 11.50,
		Items:               []requests.CheckoutItem{{ProductID: pIncl.ID, Quantity: 1}},
	}, user.ID, "")
	require.NoError(t, err)
	assert.InDelta(t, 90.0, ord2.Subtotal, 0.001)
	assert.InDelta(t, 13.50, ord2.TaxAmount, 0.001)
	assert.InDelta(t, 103.50, ord2.TotalAmount, 0.001)

	ledger := NewLedgerService(db)
	bs, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced)
}

func TestP1_Expenses_CoA_Reversal_YearEndClose_OpeningBalances_BadDebt_Advances(t *testing.T) {
	db := setupP1TestDB(t)
	ctx := context.Background()
	user, loc, sup := seedP1CatalogFixture(t, db)
	cat := domain.Category{Name: "General"}
	require.NoError(t, db.Create(&cat).Error)
	prod := domain.Product{
		SKU: "GEN-1", Name: "Pump", CategoryID: cat.ID, SupplierID: sup.ID, LocationID: loc.ID,
		PurchasePrice: 100, SellingPrice: 200, Status: "Active",
	}
	require.NoError(t, db.Create(&prod).Error)
	cust := domain.User{Username: "raju", Email: "raju@shop.test", PhoneNumber: "01710000003", RoleID: user.RoleID, IsActive: true}
	require.NoError(t, db.Create(&cust).Error)

	ledger := NewLedgerService(db)
	coaSvc := NewChartOfAccountsService(db)
	expSvc := NewExpenseService(db)
	periodSvc := NewAccountingPeriodService(db)
	arSvc := NewAccountsReceivableService(db)

	// 1. Opening Balances wizard: Cash 5000 + Bank 10000 - AP 2000 = 13000 in 3200 Opening Balance Equity.
	obEntry, err := ledger.PostOpeningBalances(ctx, OpeningBalanceInput{
		Balances: []OpeningAccountBalance{
			{AccountCode: domain.AccountCodeCash, Amount: decimal.NewFromInt(5000)},
			{AccountCode: domain.AccountCodeBank, Amount: decimal.NewFromInt(10000)},
			{AccountCode: domain.AccountCodeAccountsPayable, Amount: decimal.NewFromInt(2000)},
		},
	}, user.ID)
	require.NoError(t, err)
	assert.NotZero(t, obEntry.ID)
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeOpeningBalanceEquity).Equal(decimal.NewFromInt(13000)))

	// 2. CoA CRUD: create custom expense account 5950, update it, try delete on system account (fails), delete custom (succeeds).
	customAcc, err := coaSvc.Create(ctx, CreateAccountInput{Code: "5950", Name: "Packaging Supplies", Type: domain.AccountExpense})
	require.NoError(t, err)
	newName := "Bags & Packaging"
	customAcc, err = coaSvc.Update(ctx, customAcc.ID, UpdateAccountInput{Name: &newName})
	require.NoError(t, err)
	assert.Equal(t, "Bags & Packaging", customAcc.Name)

	cashID := accID(t, db, domain.AccountCodeCash)
	require.Error(t, coaSvc.Delete(ctx, cashID)) // system account protected
	require.NoError(t, coaSvc.Delete(ctx, customAcc.ID))

	// 3. Journal Reversal + double-reversal block.
	revEntry, err := ledger.ReverseJournalEntry(ctx, obEntry.ID, "Fix initial entry", user.ID)
	require.NoError(t, err)
	require.NotNil(t, revEntry.ReversedEntryID)
	assert.Equal(t, obEntry.ID, *revEntry.ReversedEntryID)
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeOpeningBalanceEquity).IsZero())
	_, err = ledger.ReverseJournalEntry(ctx, obEntry.ID, "Retry", user.ID)
	assert.Error(t, err)

	// Re-post cash opening balance 5000 for remaining tests.
	_, err = ledger.PostOpeningBalances(ctx, OpeningBalanceInput{
		Balances: []OpeningAccountBalance{{AccountCode: domain.AccountCodeCash, Amount: decimal.NewFromInt(5000)}},
	}, user.ID)
	require.NoError(t, err)

	// 4. Open Cash Drawer -> Expense from drawer -> Void expense (double-void fails).
	drawer := domain.CashDrawerSession{UserID: user.ID, StartTime: time.Now(), StartingCash: 500, SystemCash: 500, Status: "OPEN"}
	require.NoError(t, db.Create(&drawer).Error)

	rentExp, err := expSvc.Create(ctx, CreateExpenseInput{
		Category:       "rent",
		PaymentMethod:  "cash",
		Amount:         decimal.NewFromInt(200),
		VendorName:     "Landlord",
		FromCashDrawer: true,
	}, user.ID)
	require.NoError(t, err)
	assert.Equal(t, "POSTED", rentExp.Status)
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeRentExpense).Equal(decimal.NewFromInt(200)))

	var dAfter domain.CashDrawerSession
	require.NoError(t, db.First(&dAfter, drawer.ID).Error)
	assert.InDelta(t, 200.0, dAfter.TotalDrops, 0.001)
	assert.InDelta(t, 300.0, dAfter.SystemCash, 0.001)

	// Record another active expense (utilities 100) before voiding rent, so Year-End Close sees net expenses.
	_, err = expSvc.Create(ctx, CreateExpenseInput{
		Category:      "utilities",
		PaymentMethod: "cash",
		Amount:        decimal.NewFromInt(100),
	}, user.ID)
	require.NoError(t, err)

	voidedRent, err := expSvc.Void(ctx, rentExp.ID, "Duplicate entry", user.ID)
	require.NoError(t, err)
	assert.Equal(t, "VOIDED", voidedRent.Status)
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeRentExpense).IsZero())
	_, err = expSvc.Void(ctx, rentExp.ID, "Retry", user.ID)
	assert.Error(t, err)

	// 5. PO Receive with Input VAT + Landed Cost + Full Depletion Zero Residual.
	poSvc := NewPurchaseOrderService(db, nil)
	po, err := poSvc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: sup.ID,
		OrderDate:  time.Now(),
		CreatedBy:  user.ID,
		PurchaseOrderItems: []domain.PurchaseOrderItem{
			{ProductID: prod.ID, OrderedQuantity: 3, UnitPrice: 100},
		},
	})
	require.NoError(t, err)
	poIDStr := fmt.Sprintf("%d", po.ID)
	_, err = poSvc.ApprovePurchaseOrder(poIDStr, user.ID)
	require.NoError(t, db.Preload("PurchaseOrderItems").First(po, po.ID).Error)

	_, err = poSvc.ReceivePurchaseOrderWithOptions(ctx, poIDStr, user.ID, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{PurchaseOrderItemID: po.PurchaseOrderItems[0].ID, ReceivedQuantity: 3, BatchNumber: "PO-B1"}}, ReceivePOOptions{
		InputVATAmount:   decimal.NewFromInt(45),
		LandedCostAmount: decimal.NewFromInt(30),
		LandedCostMethod: "cash",
	})
	require.NoError(t, err)
	// Inventory = 300 goods + 30 landed = 330; Input VAT 1400 = 45; AP 2000 = 345.
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeInventory).Equal(decimal.NewFromInt(330)))
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeInputVATReceivable).Equal(decimal.NewFromInt(45)))
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeAccountsPayable).Equal(decimal.NewFromInt(345)))

	// 6. Reason-driven Stock Out (OWNER_USE 1 unit @ 110 -> DR 3100 Owner's Drawings, OPENING_STOCK 1 unit -> CR 3200).
	salesSvc := NewSalesService(db, p1MapSettings{}, nil)
	var batch domain.Batch
	require.NoError(t, db.Where("product_id = ?", prod.ID).First(&batch).Error)
	adjOwner := domain.StockAdjustment{
		ProductID: prod.ID, LocationID: loc.ID, Type: "STOCK_OUT",
		ReasonCode: "OWNER_USE", Quantity: 1, UnitCost: 110, AdjustedBy: user.ID, AdjustedAt: time.Now(),
	}
	require.NoError(t, db.Create(&adjOwner).Error)
	_, err = ledger.PostStockAdjustmentDecimal(db, &adjOwner, decimal.NewFromInt(110), user.ID)
	require.NoError(t, err)
	// 3100 Owner's Drawings is EQUITY (credit-normal), so a $110 debit balance is -110.
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeOwnerDrawings).Equal(decimal.NewFromInt(-110)))

	adjSample := domain.StockAdjustment{
		ProductID: prod.ID, LocationID: loc.ID, Type: "STOCK_OUT",
		ReasonCode: "FREE_SAMPLE", Quantity: 1, UnitCost: 110, AdjustedBy: user.ID, AdjustedAt: time.Now(),
	}
	require.NoError(t, db.Create(&adjSample).Error)
	_, err = ledger.PostStockAdjustmentDecimal(db, &adjSample, decimal.NewFromInt(110), user.ID)
	require.NoError(t, err)
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeMarketingExpense).Equal(decimal.NewFromInt(110)))

	// Reduce batch remaining quantity/value cleanly so we can sell remaining 1 unit ($200 credit -> bad debt write-off).
	remOne := decimal.NewFromInt(110)
	require.NoError(t, db.Model(&batch).Updates(map[string]interface{}{"quantity": 1, "remaining_value": remOne}).Error)

	// 7. Credit Sale $200 -> Bad Debt Write-Off -> Excluded from ListOutstanding.
	creditOrd, _, err := salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		CustomerID:    &cust.ID,
		PaymentMethod: "credit",
		Items:         []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
	}, user.ID, "")
	require.NoError(t, err)

	var ar1 domain.AccountsReceivable
	require.NoError(t, db.Where("order_id = ?", creditOrd.ID).First(&ar1).Error)
	writtenOff, err := arSvc.WriteOffBadDebt(ctx, ar1.ID, "Customer unreachable", user.ID)
	require.NoError(t, err)
	assert.Equal(t, "WRITTEN_OFF", writtenOff.Status)
	assert.True(t, writtenOff.Outstanding().IsZero())
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeBadDebtExpense).Equal(decimal.NewFromInt(200)))
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeAccountsReceivable).IsZero())

	openAR, err := arSvc.ListOutstanding(&cust.ID)
	require.NoError(t, err)
	assert.Empty(t, openAR)

	// 8. Customer Advance Flow: payment overpayment 100 -> Apply 40 to AR -> Redeem 60 at POS -> 0 remaining.
	remTwo := decimal.NewFromInt(200)
	require.NoError(t, db.Create(&domain.Batch{
		ProductID: prod.ID, LocationID: loc.ID, BatchNumber: "B-ADV",
		Quantity: 5, UnitCost: 40, RemainingValue: &remTwo,
	}).Error)

	// Sell 200 on credit (AR #2), pay 300 -> 100 becomes unapplied advance credit!
	ordForAR, _, err := salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		CustomerID:    &cust.ID,
		PaymentMethod: "credit",
		Items:         []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
	}, user.ID, "")
	require.NoError(t, err)
	var ar2 domain.AccountsReceivable
	require.NoError(t, db.Where("order_id = ?", ordForAR.ID).First(&ar2).Error)

	_, err = arSvc.RecordPayment(RecordPaymentRequest{
		CustomerID: cust.ID,
		Amount:     300,
		Method:     "cash",
	}, user.ID)
	require.NoError(t, err)

	avail, err := arSvc.AvailableAdvanceBalance(ctx, cust.ID)
	require.NoError(t, err)
	assert.True(t, avail.Equal(decimal.NewFromInt(100)), "expected 100 advance balance, got %s", avail)

	// Create AR #3 ($200) and apply $40 advance to it.
	ordForAR3, _, err := salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		CustomerID:    &cust.ID,
		PaymentMethod: "credit",
		Items:         []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
	}, user.ID, "")
	require.NoError(t, err)
	var ar3 domain.AccountsReceivable
	require.NoError(t, db.Where("order_id = ?", ordForAR3.ID).First(&ar3).Error)

	_, err = arSvc.ApplyAdvanceToAR(ctx, cust.ID, decimal.NewFromInt(40), &ar3.ID, "Apply part of credit", user.ID)
	require.NoError(t, err)
	avail, err = arSvc.AvailableAdvanceBalance(ctx, cust.ID)
	require.NoError(t, err)
	assert.True(t, avail.Equal(decimal.NewFromInt(60)))

	// Over-redemption at POS ($70 > $60 available) rejected.
	_, _, err = salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		CustomerID: &cust.ID,
		Payments: []requests.CheckoutPayment{
			{Method: "advance", Amount: decimal.NewFromInt(70)},
			{Method: "cash", Amount: decimal.NewFromInt(130)},
		},
		Items: []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
	}, user.ID, "")
	assert.Error(t, err)

	// Exact remaining $60 advance + $140 cash succeeds.
	_, _, err = salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		CustomerID: &cust.ID,
		Payments: []requests.CheckoutPayment{
			{Method: "advance", Amount: decimal.NewFromInt(60)},
			{Method: "cash", Amount: decimal.NewFromInt(140)},
		},
		Items: []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
	}, user.ID, "")
	require.NoError(t, err)
	avail, err = arSvc.AvailableAdvanceBalance(ctx, cust.ID)
	require.NoError(t, err)
	assert.True(t, avail.IsZero())
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeCustomerAdvances).IsZero())

	// 9. Fiscal Year-End Close: close period covering today -> Revenue & Expenses net to 0, Retained Earnings (3300) holds Net Income, BalanceSheet balanced.
	beforeIS, err := ledger.IncomeStatement(nil, nil)
	require.NoError(t, err)
	assert.False(t, beforeIS.NetIncome.IsZero())

	fy, err := periodSvc.Create(ctx, CreateAccountingPeriodInput{
		Name:      "FY-TEST",
		StartDate: time.Now().AddDate(0, 0, -2),
		EndDate:   time.Now().AddDate(0, 0, 2),
		CreatedBy: user.ID,
	})
	require.NoError(t, err)
	closedFY, closeJE, err := periodSvc.CloseFiscalYear(ctx, fy.ID, user.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.AccountingPeriodClosed, closedFY.Status)
	require.NotNil(t, closeJE)

	afterIS, err := ledger.IncomeStatement(nil, nil)
	require.NoError(t, err)
	assert.True(t, afterIS.Revenue.IsZero(), "revenue must be zeroed after year close")
	assert.True(t, afterIS.COGS.IsZero(), "COGS must be zeroed after year close")
	assert.True(t, afterIS.Expenses.IsZero(), "expenses must be zeroed after year close")
	assert.True(t, glAccountBalance(t, ledger, domain.AccountCodeRetainedEarnings).Equal(units.RoundMoney(beforeIS.NetIncome)))

	bsFinal, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bsFinal.Balanced)
}
