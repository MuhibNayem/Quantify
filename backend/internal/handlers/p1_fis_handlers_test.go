package handlers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/handlers"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/requests"
	"inventory/backend/internal/services"
	"inventory/backend/internal/websocket"
)

func setupP1HandlerDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupHandlerFISTestDB(t)
	require.NoError(t, db.AutoMigrate(
		&domain.TaxClass{},
		&domain.Expense{},
		&domain.OrderPayment{},
		&domain.CustomerAdvanceApplication{},
	))
	prevDB := repository.DB()
	repository.SetDB(db)
	t.Cleanup(func() { repository.SetDB(prevDB) })
	return db
}

type p1HandlerSettings struct{}

func (p1HandlerSettings) GetSetting(string) (string, error) {
	return "", nil
}

func (p1HandlerSettings) GetAllSettings() (map[string][]domain.SystemSetting, error) {
	return map[string][]domain.SystemSetting{}, nil
}

func (p1HandlerSettings) GetPublicSettings() (map[string]string, error) {
	return map[string]string{}, nil
}

func (p1HandlerSettings) UpdateSetting(string, string, uint) error {
	return nil
}

func seedP1Users(t *testing.T, db *gorm.DB) (admin, clerk, cust domain.User, loc domain.Location, cat domain.Category, sup domain.Supplier) {
	t.Helper()
	loc = domain.Location{Name: "Shop Floor"}
	require.NoError(t, db.Create(&loc).Error)
	cat = domain.Category{Name: "Electronics"}
	require.NoError(t, db.Create(&cat).Error)
	sup = domain.Supplier{Name: "Supplier Co"}
	require.NoError(t, db.Create(&sup).Error)

	adminRole := domain.Role{Name: "Admin"}
	require.NoError(t, db.Create(&adminRole).Error)
	clerkRole := domain.Role{Name: "Cashier"}
	require.NoError(t, db.Create(&clerkRole).Error)

	admin = domain.User{Username: "admin", Email: "admin@shop.test", PhoneNumber: "01810000001", RoleID: adminRole.ID, IsActive: true}
	clerk = domain.User{Username: "cashier", Email: "cashier@shop.test", PhoneNumber: "01810000002", RoleID: clerkRole.ID, IsActive: true}
	cust = domain.User{Username: "buyer", Email: "buyer@shop.test", PhoneNumber: "01810000003", RoleID: clerkRole.ID, IsActive: true}
	require.NoError(t, db.Create(&admin).Error)
	require.NoError(t, db.Create(&clerk).Error)
	require.NoError(t, db.Create(&cust).Error)
	return
}

func TestP1_CashDrawerSafeDrop_And_CloseVariance_GL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupP1HandlerDB(t)
	admin, _, _, _, _, _ := seedP1Users(t, db)
	h := handlers.NewCashDrawerHandler(db)
	ledger := services.NewLedgerService(db)

	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("user_id", admin.ID); c.Next() })
	r.POST("/pos/cash-drawer/open", h.Open)
	r.POST("/pos/cash-drawer/drop", h.Drop)
	r.POST("/pos/cash-drawer/close", h.Close)

	openBody, _ := json.Marshal(map[string]interface{}{"startingCash": 500})
	wOpen := httptest.NewRecorder()
	reqOpen := httptest.NewRequest("POST", "/pos/cash-drawer/open", bytes.NewBuffer(openBody))
	reqOpen.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wOpen, reqOpen)
	require.Equal(t, http.StatusCreated, wOpen.Code, wOpen.Body.String())

	// Safe drop 150 -> DR 1010 Safe Cash 150 / CR 1000 Cash 150.
	dropBody, _ := json.Marshal(map[string]interface{}{"amount": 150, "reason": "Midday bank safe"})
	wDrop := httptest.NewRecorder()
	reqDrop := httptest.NewRequest("POST", "/pos/cash-drawer/drop", bytes.NewBuffer(dropBody))
	reqDrop.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wDrop, reqDrop)
	require.Equal(t, http.StatusOK, wDrop.Code, wDrop.Body.String())

	var safeDrop domain.CashDrop
	require.NoError(t, db.First(&safeDrop).Error)
	require.NotNil(t, safeDrop.JournalEntryID)

	// Close drawer with 340 instead of expected 350 -> $10 shortage -> DR 5200 Cash Over/Short 10 / CR 1000 Cash 10.
	closeBody, _ := json.Marshal(map[string]interface{}{"endingCash": 340, "notes": "Short 10"})
	wClose := httptest.NewRecorder()
	reqClose := httptest.NewRequest("POST", "/pos/cash-drawer/close", bytes.NewBuffer(closeBody))
	reqClose.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wClose, reqClose)
	require.Equal(t, http.StatusOK, wClose.Code, wClose.Body.String())

	var closed domain.CashDrawerSession
	require.NoError(t, db.First(&closed).Error)
	require.NotNil(t, closed.CloseJournalEntryID)
	assert.InDelta(t, -10.0, closed.Variance, 0.001)

	rows, err := ledger.TrialBalance(nil, nil)
	require.NoError(t, err)
	bal := func(code string) decimal.Decimal {
		for _, row := range rows {
			if row.Code == code {
				return row.Balance
			}
		}
		return decimal.Zero
	}
	assert.True(t, bal(domain.AccountCodeSafeCash).Equal(decimal.NewFromInt(150)))
	assert.True(t, bal(domain.AccountCodeCashOverShort).Equal(decimal.NewFromInt(10)))
	assert.True(t, bal(domain.AccountCodeCash).Equal(decimal.NewFromInt(-160)))
}

func TestP1_BatchOpeningStock_And_QRGenerateEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupP1HandlerDB(t)
	admin, _, _, loc, cat, sup := seedP1Users(t, db)
	ledger := services.NewLedgerService(db)

	prod := domain.Product{
		SKU: "QR-SKU-1", Name: "Router", CategoryID: cat.ID, SupplierID: sup.ID,
		LocationID: loc.ID, PurchasePrice: 25, SellingPrice: 40, BarcodeUPC: "88001122", Status: "Active",
	}
	require.NoError(t, db.Create(&prod).Error)

	boxDim := domain.UnitDimension{Code: "packaging_test", Name: "Pack"}
	require.NoError(t, db.Create(&boxDim).Error)
	boxUnit := domain.Unit{Code: "box_test", Name: "Box", Symbol: "box", DimensionID: boxDim.ID, Factor: 10}
	require.NoError(t, db.Create(&boxUnit).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: prod.ID, UnitID: boxUnit.ID, Factor: 10, Price: 380, Barcode: "88001122-BOX", IsActive: true,
	}).Error)

	barcodeRepo := repository.NewBarcodeRepository(db)
	barcodeSvc := services.NewBarcodeService(barcodeRepo)
	barcodeH := handlers.NewBarcodeHandler(barcodeSvc)

	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("user_id", admin.ID); c.Next() })
	r.POST("/products/:productId/stock/batches", handlers.CreateBatch)
	r.GET("/barcode/generate", barcodeH.GenerateBarcode)

	// Opening stock batch credits 3200 Opening Balance Equity instead of 5000 COGS.
	batchBody, _ := json.Marshal(map[string]interface{}{
		"quantity":      4,
		"batchNumber":   "INIT-1",
		"fundingSource": "opening_balance",
	})
	wBatch := httptest.NewRecorder()
	reqBatch := httptest.NewRequest("POST", fmt.Sprintf("/products/%d/stock/batches", prod.ID), bytes.NewBuffer(batchBody))
	reqBatch.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wBatch, reqBatch)
	require.Equal(t, http.StatusCreated, wBatch.Code, wBatch.Body.String())

	rows, err := ledger.TrialBalance(nil, nil)
	require.NoError(t, err)
	for _, row := range rows {
		if row.Code == domain.AccountCodeOpeningBalanceEquity {
			assert.True(t, row.Balance.Equal(decimal.NewFromInt(100)), "expected 100 opening equity, got %s", row.Balance)
		}
		if row.Code == domain.AccountCodeInventory {
			assert.True(t, row.Balance.Equal(decimal.NewFromInt(100)))
		}
	}

	// QR generation for base product and for specific unitId both return valid PNG images.
	for _, target := range []string{
		"/barcode/generate?sku=QR-SKU-1&format=qr",
		fmt.Sprintf("/barcode/generate?sku=QR-SKU-1&format=qr&unitId=%d", boxUnit.ID),
	} {
		wQR := httptest.NewRecorder()
		reqQR := httptest.NewRequest("GET", target, nil)
		r.ServeHTTP(wQR, reqQR)
		require.Equal(t, http.StatusOK, wQR.Code, target)
		assert.Equal(t, "image/png", wQR.Header().Get("Content-Type"))
		require.True(t, wQR.Body.Len() > 64)
		assert.Equal(t, []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}, wQR.Body.Bytes()[:8])
	}
}

func TestP1_FinanceHandlers_RBAC_And_Endpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupP1HandlerDB(t)
	admin, clerk, cust, _, _, _ := seedP1Users(t, db)
	roleRepo := repository.NewRoleRepository(db, nil)
	fh := handlers.NewFinanceHandler(db)

	var currentActor uint = admin.ID
	currentRole := "Admin"
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set("user_id", currentActor)
		c.Set("role", currentRole)
		c.Next()
	})
	fin := r.Group("/finance")
	fin.POST("/accounts", middleware.RequirePermission(roleRepo, "finance.manage"), fh.CreateAccount)
	fin.PUT("/accounts/:id", middleware.RequirePermission(roleRepo, "finance.manage"), fh.UpdateAccount)
	fin.DELETE("/accounts/:id", middleware.RequirePermission(roleRepo, "finance.manage"), fh.DeleteAccount)
	fin.POST("/expenses", middleware.RequirePermission(roleRepo, "expenses.write"), fh.CreateExpense)
	fin.GET("/expenses", middleware.RequirePermission(roleRepo, "expenses.read"), fh.ListExpenses)
	fin.POST("/expenses/:id/void", middleware.RequirePermission(roleRepo, "expenses.write"), fh.VoidExpense)
	fin.POST("/tax-classes", middleware.RequirePermission(roleRepo, "tax.manage"), fh.CreateTaxClass)
	fin.GET("/tax-classes", middleware.RequirePermission(roleRepo, "products.read"), fh.ListTaxClasses)
	fin.POST("/opening-balances", middleware.RequirePermission(roleRepo, "finance.manage"), fh.PostOpeningBalances)
	fin.POST("/journal-entries/:id/reverse", middleware.RequirePermission(roleRepo, "finance.manage"), fh.ReverseJournalEntry)
	fin.GET("/advances", middleware.RequirePermission(roleRepo, "reports.financial"), fh.GetCustomerAdvanceBalance)

	// Cashier without permissions gets 403 Forbidden.
	currentActor = clerk.ID
	currentRole = "Cashier"
	wForb := httptest.NewRecorder()
	reqForb := httptest.NewRequest("POST", "/finance/expenses", bytes.NewBufferString(`{"category":"rent","amount":100,"paymentMethod":"cash"}`))
	reqForb.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wForb, reqForb)
	assert.Equal(t, http.StatusForbidden, wForb.Code)

	// Admin succeeds across all endpoints.
	currentActor = admin.ID
	currentRole = "Admin"
	wAcc := httptest.NewRecorder()
	reqAcc := httptest.NewRequest("POST", "/finance/accounts", bytes.NewBufferString(`{"code":"5955","name":"Shop Tea","type":"EXPENSE"}`))
	reqAcc.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wAcc, reqAcc)
	require.Equal(t, http.StatusCreated, wAcc.Code, wAcc.Body.String())

	wExp := httptest.NewRecorder()
	reqExp := httptest.NewRequest("POST", "/finance/expenses", bytes.NewBufferString(`{"category":"rent","amount":250,"paymentMethod":"bank","vendorName":"Landlord"}`))
	reqExp.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wExp, reqExp)
	require.Equal(t, http.StatusCreated, wExp.Code, wExp.Body.String())
	var createdExp domain.Expense
	require.NoError(t, json.Unmarshal(wExp.Body.Bytes(), &createdExp))

	wVoid := httptest.NewRecorder()
	reqVoid := httptest.NewRequest("POST", fmt.Sprintf("/finance/expenses/%d/void", createdExp.ID), bytes.NewBufferString(`{"reason":"mistake"}`))
	reqVoid.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wVoid, reqVoid)
	require.Equal(t, http.StatusOK, wVoid.Code, wVoid.Body.String())

	wTax := httptest.NewRecorder()
	reqTax := httptest.NewRequest("POST", "/finance/tax-classes", bytes.NewBufferString(`{"code":"REDUCED","name":"Reduced 5%","rate":5,"isInclusive":false}`))
	reqTax.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wTax, reqTax)
	require.Equal(t, http.StatusCreated, wTax.Code, wTax.Body.String())

	wAdv := httptest.NewRecorder()
	reqAdv := httptest.NewRequest("GET", fmt.Sprintf("/finance/advances?customerId=%d", cust.ID), nil)
	r.ServeHTTP(wAdv, reqAdv)
	require.Equal(t, http.StatusOK, wAdv.Code, wAdv.Body.String())
}

func TestP1_SplitOrderReturn_ReconcilesAR_And_CapsCashDrawerRefund(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupP1HandlerDB(t)
	admin, _, cust, loc, cat, sup := seedP1Users(t, db)

	prod := domain.Product{
		SKU: "RET-SPL", Name: "Jacket", CategoryID: cat.ID, SupplierID: sup.ID,
		LocationID: loc.ID, PurchasePrice: 50, SellingPrice: 100, Status: "Active",
	}
	require.NoError(t, db.Create(&prod).Error)
	rem := decimal.NewFromInt(200)
	require.NoError(t, db.Create(&domain.Batch{
		ProductID: prod.ID, LocationID: loc.ID, BatchNumber: "B1",
		Quantity: 4, UnitCost: 50, RemainingValue: &rem,
	}).Error)

	// Open drawer with 200 float.
	drawer := domain.CashDrawerSession{UserID: admin.ID, StartTime: time.Now(), StartingCash: 200, SystemCash: 200, Status: "OPEN"}
	require.NoError(t, db.Create(&drawer).Error)

	salesSvc := services.NewSalesService(db, p1HandlerSettings{}, nil)
	// Checkout 2 units ($200): $60 cash + $140 credit.
	ord, _, err := salesSvc.ProcessCheckoutOrder(requests.CheckoutRequest{
		CustomerID:    &cust.ID,
		PaymentMethod: "split",
		Payments: []requests.CheckoutPayment{
			{Method: "cash", Amount: decimal.NewFromInt(60)},
			{Method: "credit", Amount: decimal.NewFromInt(140)},
		},
		Items: []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 2}},
	}, admin.ID, "")
	require.NoError(t, err)

	hub := websocket.NewHub()
	go hub.Run()
	retH := handlers.NewReturnHandler(db, &config.Config{}, p1HandlerSettings{}, hub, repository.NewNotificationRepository(db), nil)

	// Create PENDING return for all 2 units ($200) and approve it.
	ret := domain.Return{
		OrderID:      ord.ID,
		Status:       "PENDING",
		Reason:       "defective",
		RefundAmount: 200,
		ReturnItems: []domain.ReturnItem{
			{OrderItemID: ord.OrderItems[0].ID, ProductID: prod.ID, Quantity: 2, Reason: "defective", Condition: "GOOD"},
		},
	}
	require.NoError(t, db.Create(&ret).Error)

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) { c.Set("user_id", admin.ID); c.Next() })
	r.POST("/returns/:returnId/process", retH.ProcessReturn)

	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", fmt.Sprintf("/returns/%d/process", ret.ID), bytes.NewBufferString(`{"action":"approve"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	// AR ($140) is settled, Cash drawer refund capped at $60 (the cash paid!), ending SystemCash == 200 + 60 - 60 = 200.
	var ar domain.AccountsReceivable
	require.NoError(t, db.Where("order_id = ?", ord.ID).First(&ar).Error)
	assert.Equal(t, "PAID", ar.Status)
	assert.True(t, ar.Outstanding().IsZero())

	var updatedDrawer domain.CashDrawerSession
	require.NoError(t, db.First(&updatedDrawer, drawer.ID).Error)
	assert.InDelta(t, 60.0, updatedDrawer.TotalRefunds, 0.001)
	assert.InDelta(t, 200.0, updatedDrawer.SystemCash, 0.001)
}
