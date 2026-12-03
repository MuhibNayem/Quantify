//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-migrate/migrate/v4"
	mgpostgres "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/handlers"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/migrations"
	"inventory/backend/internal/requests"
	"inventory/backend/internal/services"
)

type pgP1Settings struct{}

func (pgP1Settings) GetSetting(string) (string, error)                    { return "", nil }
func (pgP1Settings) GetAllSettings() (map[string][]domain.SystemSetting, error) {
	return map[string][]domain.SystemSetting{}, nil
}
func (pgP1Settings) GetPublicSettings() (map[string]string, error) {
	return map[string]string{}, nil
}
func (pgP1Settings) UpdateSetting(string, string, uint) error { return nil }

func pgAccountBal(t *testing.T, ledger *services.LedgerService, code string) decimal.Decimal {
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

func assertPGBalancedAndInv(t *testing.T, db *gorm.DB, ledger *services.LedgerService, step string) {
	t.Helper()
	rows, err := ledger.TrialBalance(nil, nil)
	require.NoError(t, err)
	td, tc := decimal.Zero, decimal.Zero
	for _, r := range rows {
		td = td.Add(r.TotalDebit)
		tc = tc.Add(r.TotalCredit)
	}
	assert.True(t, td.Equal(tc), "%s: TrialBalance debits (%s) != credits (%s)", step, td, tc)

	bs, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced, "%s: BalanceSheet must balance", step)

	var batches []domain.Batch
	require.NoError(t, db.Find(&batches).Error)
	sumRem := decimal.Zero
	for _, b := range batches {
		if b.RemainingValue != nil {
			sumRem = sumRem.Add(*b.RemainingValue)
		}
	}
	glInv := pgAccountBal(t, ledger, domain.AccountCodeInventory)
	assert.True(t, glInv.Equal(sumRem), "%s: GL 1200 (%s) != SUM(RemainingValue) (%s)", step, glInv, sumRem)
}

func TestPostgres_P1_Migration0023DownAndUpClean(t *testing.T) {
	db := setupSQLMigratedPostgres(t)

	sqlDB, err := db.DB()
	require.NoError(t, err)
	driver, err := mgpostgres.WithInstance(sqlDB, &mgpostgres.Config{})
	require.NoError(t, err)
	src, err := iofs.New(migrations.SQLFiles, "sql")
	require.NoError(t, err)
	m, err := migrate.NewWithInstance("iofs", src, "postgres", driver)
	require.NoError(t, err)

	// Step down 1 migration (reverts 0023) then re-apply 0023 cleanly.
	require.NoError(t, m.Steps(-1), "0023 down migration must succeed")
	require.NoError(t, m.Steps(1), "0023 up migration must succeed")

	var tcCount int64
	require.NoError(t, db.Model(&domain.TaxClass{}).Count(&tcCount).Error)
	assert.Equal(t, int64(3), tcCount)
}

func TestPostgres_P1_EndToEndRetailShopFIS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupSQLMigratedPostgres(t)
	ctx := context.Background()
	ledger := services.NewLedgerService(db)
	coaSvc := services.NewChartOfAccountsService(db)
	expSvc := services.NewExpenseService(db)
	periodSvc := services.NewAccountingPeriodService(db)
	arSvc := services.NewAccountsReceivableService(db)
	poSvc := services.NewPurchaseOrderService(db, nil)
	salesSvc := NewSalesServiceForTest(db)

	var adminRole, custRole domain.Role
	require.NoError(t, db.Where("name = ?", "Admin").First(&adminRole).Error)
	require.NoError(t, db.Where("name = ?", "Customer").First(&custRole).Error)

	admin := domain.User{Username: "pg-owner", Email: "pg-owner@shop.test", PhoneNumber: "01900000001", RoleID: adminRole.ID, IsActive: true}
	cust := domain.User{Username: "pg-cust", Email: "pg-cust@shop.test", PhoneNumber: "01900000002", RoleID: custRole.ID, IsActive: true}
	require.NoError(t, db.Create(&admin).Error)
	require.NoError(t, db.Create(&cust).Error)

	loc := domain.Location{Name: "Main Counter"}
	cat := domain.Category{Name: "Shop Goods"}
	sup := domain.Supplier{Name: "Prime Importers"}
	require.NoError(t, db.Create(&loc).Error)
	require.NoError(t, db.Create(&cat).Error)
	sub := domain.SubCategory{Name: "General", CategoryID: cat.ID}
	require.NoError(t, db.Create(&sub).Error)
	require.NoError(t, db.Create(&sup).Error)

	var stdTC, inclTC domain.TaxClass
	require.NoError(t, db.Where("code = ?", "STANDARD").First(&stdTC).Error)
	require.NoError(t, db.Where("code = ?", "VAT_INCLUSIVE").First(&inclTC).Error)

	pStd := domain.Product{
		SKU: "PG-STD", Name: "Tea Box", CategoryID: cat.ID, SubCategoryID: &sub.ID, SupplierID: sup.ID,
		LocationID: loc.ID, PurchasePrice: 50, SellingPrice: 100, TaxClassID: &stdTC.ID, Status: "Active",
	}
	pIncl := domain.Product{
		SKU: "PG-INCL", Name: "Bottle Soda", CategoryID: cat.ID, SubCategoryID: &sub.ID, SupplierID: sup.ID,
		LocationID: loc.ID, PurchasePrice: 50, SellingPrice: 115, TaxClassID: &inclTC.ID, Status: "Active",
	}
	require.NoError(t, db.Create(&pStd).Error)
	require.NoError(t, db.Create(&pIncl).Error)

	// 1. Custom CoA + Opening Balances.
	customAcc, err := coaSvc.Create(ctx, services.CreateAccountInput{Code: "5990", Name: "Shop Packaging", Type: domain.AccountExpense})
	require.NoError(t, err)
	assert.NotZero(t, customAcc.ID)

	obJE, err := ledger.PostOpeningBalances(ctx, services.OpeningBalanceInput{
		Balances: []services.OpeningAccountBalance{
			{AccountCode: domain.AccountCodeCash, Amount: decimal.NewFromInt(5000)},
			{AccountCode: domain.AccountCodeBank, Amount: decimal.NewFromInt(10000)},
			{AccountCode: domain.AccountCodeAccountsPayable, Amount: decimal.NewFromInt(1000)},
		},
	}, admin.ID)
	require.NoError(t, err)
	assertPGBalancedAndInv(t, db, ledger, "after opening balances")

	// 2. PO Receive with Input VAT + Landed Cost across 2 products.
	po, err := poSvc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: sup.ID,
		OrderDate:  time.Now(),
		CreatedBy:  admin.ID,
		PurchaseOrderItems: []domain.PurchaseOrderItem{
			{ProductID: pStd.ID, OrderedQuantity: 2, UnitPrice: 50},
			{ProductID: pIncl.ID, OrderedQuantity: 4, UnitPrice: 50},
		},
	})
	require.NoError(t, err)
	poID := fmt.Sprintf("%d", po.ID)
	_, err = poSvc.ApprovePurchaseOrder(poID, admin.ID)
	require.NoError(t, db.Preload("PurchaseOrderItems").First(po, po.ID).Error)

	_, err = poSvc.ReceivePurchaseOrderWithOptions(ctx, poID, admin.ID, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{
		{PurchaseOrderItemID: po.PurchaseOrderItems[0].ID, ReceivedQuantity: 2, BatchNumber: "PG-B1"},
		{PurchaseOrderItemID: po.PurchaseOrderItems[1].ID, ReceivedQuantity: 4, BatchNumber: "PG-B2"},
	}, services.ReceivePOOptions{
		InputVATAmount:   decimal.NewFromInt(45),
		LandedCostAmount: decimal.NewFromInt(30),
		LandedCostMethod: "cash",
	})
	require.NoError(t, err)
	assertPGBalancedAndInv(t, db, ledger, "after PO receive with VAT + landed cost")

	// 3. Open Cash Drawer -> Mixed TaxClass Split-Tender Sale (Cash 70 + bKash 100 + Credit 50 = 220).
	// Cart: 1 pStd (100 + 5% excl = 105) + 1 pIncl (100 net + 15% incl = 115) => 200 net + 20 tax = 220 total.
	drawer := domain.CashDrawerSession{UserID: admin.ID, LocationID: loc.ID, StartTime: time.Now(), StartingCash: 500, SystemCash: 500, Status: "OPEN"}
	require.NoError(t, db.Create(&drawer).Error)

	ord, _, err := salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		CustomerID:    &cust.ID,
		PaymentMethod: "split",
		Payments: []requests.CheckoutPayment{
			{Method: "cash", Amount: decimal.NewFromInt(70)},
			{Method: "bkash", Amount: decimal.NewFromInt(100), Reference: "PG-BK1"},
			{Method: "credit", Amount: decimal.NewFromInt(50)},
		},
		Items: []requests.CheckoutItem{
			{ProductID: pStd.ID, Quantity: 1},
			{ProductID: pIncl.ID, Quantity: 1},
		},
	}, admin.ID, "")
	require.NoError(t, err)
	assert.InDelta(t, 220.0, ord.TotalAmount, 0.001)
	assertPGBalancedAndInv(t, db, ledger, "after mixed tax split sale")

	// 4. Shop Expense from open cash drawer + Drawer Safe Drop + Shift Close Shortage.
	_, err = expSvc.Create(ctx, services.CreateExpenseInput{
		Category:       "rent",
		PaymentMethod:  "cash",
		Amount:         decimal.NewFromInt(200),
		VendorName:     "Plaza Owner",
		FromCashDrawer: true,
	}, admin.ID)
	require.NoError(t, err)

	dh := handlers.NewCashDrawerHandler(db)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) { c.Set("user_id", admin.ID); c.Next() })
	r.POST("/drop", dh.Drop)
	r.POST("/close", dh.Close)

	wDrop := httptest.NewRecorder()
	reqDrop := httptest.NewRequest("POST", "/drop", bytes.NewBufferString(`{"amount":150,"reason":"Safe"}`))
	reqDrop.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wDrop, reqDrop)
	require.Equal(t, http.StatusOK, wDrop.Code, wDrop.Body.String())

	// Expected cash: 500 + 70 (cash sale) - 200 (expense) - 150 (drop) = 220. Count 210 => $10 shortage.
	wClose := httptest.NewRecorder()
	reqClose := httptest.NewRequest("POST", "/close", bytes.NewBufferString(`{"endingCash":210,"notes":"Counted"}`))
	reqClose.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wClose, reqClose)
	require.Equal(t, http.StatusOK, wClose.Code, wClose.Body.String())
	assertPGBalancedAndInv(t, db, ledger, "after expense + drop + drawer shortage")

	// 5. Overpayment -> Customer Advance ($70) -> Write-Off / Advance Application -> Journal Reversal -> Year-End Close.
	_, err = arSvc.RecordPayment(services.RecordPaymentRequest{
		CustomerID: cust.ID,
		Amount:     120,
		Method:     "cash",
	}, admin.ID)
	require.NoError(t, err)

	// Open second AR $100 and apply $70 advance, then write off remaining $30 as bad debt.
	ord2, _, err := salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		CustomerID:    &cust.ID,
		PaymentMethod: "credit",
		Items:         []requests.CheckoutItem{{ProductID: pIncl.ID, Quantity: 1}}, // 115 total
	}, admin.ID, "")
	require.NoError(t, err)
	var ar2 domain.AccountsReceivable
	require.NoError(t, db.Where("order_id = ?", ord2.ID).First(&ar2).Error)

	_, err = arSvc.ApplyAdvanceToAR(ctx, cust.ID, decimal.NewFromInt(70), &ar2.ID, "Apply credit", admin.ID)
	require.NoError(t, err)
	_, err = arSvc.WriteOffBadDebt(ctx, ar2.ID, "Uncollectible remainder", admin.ID)
	require.NoError(t, err)

	// Reverse a posted entry (opening balance entry).
	_, err = ledger.ReverseJournalEntry(ctx, obJE.ID, "Test reversal on PG", admin.ID)
	require.NoError(t, err)
	assertPGBalancedAndInv(t, db, ledger, "after advance + write-off + reversal")

	// Year-End Close.
	fy, err := periodSvc.Create(ctx, services.CreateAccountingPeriodInput{
		Name:      "FY-PG-2026",
		StartDate: time.Now().AddDate(0, 0, -2),
		EndDate:   time.Now().AddDate(0, 0, 2),
		CreatedBy: admin.ID,
	})
	require.NoError(t, err)
	_, _, err = periodSvc.CloseFiscalYear(ctx, fy.ID, admin.ID)
	require.NoError(t, err)

	isAfter, err := ledger.IncomeStatement(nil, nil)
	require.NoError(t, err)
	assert.True(t, isAfter.Revenue.IsZero())
	assert.True(t, isAfter.Expenses.IsZero())
	assertPGBalancedAndInv(t, db, ledger, "after year-end close")

	// Sanity check unused json import is not needed — ensure all assertions pass cleanly.
	_ = json.Marshal
}

func NewSalesServiceForTest(db *gorm.DB) *services.SalesService {
	return services.NewSalesService(db, pgP1Settings{}, nil)
}
