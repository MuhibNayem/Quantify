package handlers_test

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
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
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

func setupHandlerFISTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())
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
		&domain.CashDrawerSession{},
		&domain.CashDrop{},
		&domain.AccountingPeriod{},
		&domain.Notification{},
		&domain.PriceBook{},
		&domain.PriceRule{},
		&domain.CustomerPriceBook{},
		&domain.CustomerPrice{},
		&domain.PriceOverrideApproval{},
		&domain.GlobalSearchEntry{},
	))
	require.NoError(t, repository.SeedChartOfAccounts(db))
	require.NoError(t, repository.SeedUnits(db))
	return db
}

func TestUnitsCRUDAndPackagingCompatibility(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupHandlerFISTestDB(t)
	h := handlers.NewUnitsHandler(db)

	r := gin.New()
	r.GET("/units", h.ListUnits)
	r.POST("/units", h.CreateUnit)
	r.PUT("/units/:id", h.UpdateUnit)
	r.DELETE("/units/:id", h.DeleteUnit)
	r.POST("/products/:productId/units", h.SaveProductUnit)

	// 1. Create custom packaging unit "reel_50".
	body, _ := json.Marshal(map[string]interface{}{
		"code":   "reel_50",
		"name":   "50m Reel",
		"symbol": "reel",
	})
	req := httptest.NewRequest("POST", "/units", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	var created domain.Unit
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	assert.Equal(t, "reel_50", created.Code)
	assert.Equal(t, "packaging", created.Dimension.Code)
	assert.True(t, created.IsCustom)

	// Duplicate code returns 409 Conflict.
	wDup := httptest.NewRecorder()
	reqDup := httptest.NewRequest("POST", "/units", bytes.NewBuffer(body))
	reqDup.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wDup, reqDup)
	assert.Equal(t, http.StatusConflict, wDup.Code)

	// 2. Update custom unit name.
	updBody, _ := json.Marshal(map[string]interface{}{"name": "50m Cable Reel", "symbol": "rl"})
	wUpd := httptest.NewRecorder()
	reqUpd := httptest.NewRequest("PUT", fmt.Sprintf("/units/%d", created.ID), bytes.NewBuffer(updBody))
	reqUpd.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wUpd, reqUpd)
	require.Equal(t, http.StatusOK, wUpd.Code, wUpd.Body.String())
	var updated domain.Unit
	require.NoError(t, json.Unmarshal(wUpd.Body.Bytes(), &updated))
	assert.Equal(t, "50m Cable Reel", updated.Name)
	assert.Equal(t, "rl", updated.Symbol)

	// 3. Attach custom packaging unit to a meter-based product -> ALLOWED!
	meter, err := repository.UnitByCode(db, "meter")
	require.NoError(t, err)
	kg, err := repository.UnitByCode(db, "kilogram")
	require.NoError(t, err)

	wire := domain.Product{SKU: "W-U1", Name: "Copper Wire", SellingPrice: 10, BaseUnitID: &meter.ID, AllowFractional: true}
	require.NoError(t, db.Create(&wire).Error)

	puBody, _ := json.Marshal(map[string]interface{}{
		"unitId": created.ID, "factor": 50, "price": 475, "isActive": true,
	})
	wPU := httptest.NewRecorder()
	reqPU := httptest.NewRequest("POST", fmt.Sprintf("/products/%d/units", wire.ID), bytes.NewBuffer(puBody))
	reqPU.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wPU, reqPU)
	require.Equal(t, http.StatusOK, wPU.Code, wPU.Body.String())

	// 4. Attempting to attach mass unit (kg) to a length product (meter) -> 400 Bad Request!
	badPU, _ := json.Marshal(map[string]interface{}{
		"unitId": kg.ID, "factor": 1, "price": 10, "isActive": true,
	})
	wBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest("POST", fmt.Sprintf("/products/%d/units", wire.ID), bytes.NewBuffer(badPU))
	reqBad.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wBad, reqBad)
	assert.Equal(t, http.StatusBadRequest, wBad.Code)

	// 5. Deleting a unit referenced by product_units -> 409 Conflict.
	wDelRef := httptest.NewRecorder()
	r.ServeHTTP(wDelRef, httptest.NewRequest("DELETE", fmt.Sprintf("/units/%d", created.ID), nil))
	assert.Equal(t, http.StatusConflict, wDelRef.Code)

	// 6. Delete after removing reference -> 200 OK, and re-creating same unit code restores cleanly.
	require.NoError(t, db.Where("unit_id = ?", created.ID).Delete(&domain.ProductUnit{}).Error)
	wDelOK := httptest.NewRecorder()
	r.ServeHTTP(wDelOK, httptest.NewRequest("DELETE", fmt.Sprintf("/units/%d", created.ID), nil))
	assert.Equal(t, http.StatusOK, wDelOK.Code)

	// Re-create previously soft-deleted custom unit code -> 201 Created (restored, no duplicate key 500).
	wReCreate := httptest.NewRecorder()
	reqReCreate := httptest.NewRequest("POST", "/units", bytes.NewBuffer(body))
	reqReCreate.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wReCreate, reqReCreate)
	require.Equal(t, http.StatusCreated, wReCreate.Code, wReCreate.Body.String())

	// Re-attach previously soft-deleted ProductUnit -> 200 OK (restored, no idx_product_unit conflict).
	wRePU := httptest.NewRecorder()
	reqRePU := httptest.NewRequest("POST", fmt.Sprintf("/products/%d/units", wire.ID), bytes.NewBuffer(puBody))
	reqRePU.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wRePU, reqRePU)
	require.Equal(t, http.StatusOK, wRePU.Code, wRePU.Body.String())
}

type stubProductRepo struct {
	db *gorm.DB
}

func (r *stubProductRepo) CreateProduct(p *domain.Product) error { return r.db.Create(p).Error }
func (r *stubProductRepo) UpdateProduct(p *domain.Product, updates map[string]interface{}) error {
	return r.db.Model(p).Updates(updates).Error
}
func (r *stubProductRepo) DeleteProduct(p *domain.Product) error { return r.db.Delete(p).Error }
func (r *stubProductRepo) GetProductBySKU(sku string) (*domain.Product, error) {
	var p domain.Product
	err := r.db.Where("sku = ?", sku).First(&p).Error
	return &p, err
}
func (r *stubProductRepo) GetProductByBarcode(barcode string) (*domain.Product, error) {
	var p domain.Product
	err := r.db.Where("barcode_upc = ?", barcode).First(&p).Error
	return &p, err
}
func (r *stubProductRepo) CreateBulk(products *[]domain.Product) error {
	return r.db.Create(products).Error
}
func (r *stubProductRepo) GetAll() ([]domain.Product, error) {
	var ps []domain.Product
	return ps, r.db.Find(&ps).Error
}
func (r *stubProductRepo) GetFiltered(filters map[string]interface{}) ([]domain.Product, error) {
	var ps []domain.Product
	return ps, r.db.Where(filters).Find(&ps).Error
}

func TestProductHandler_PersistsBaseUnitAndAllowFractional(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupHandlerFISTestDB(t)

	cat := domain.Category{Name: "Electrical"}
	sup := domain.Supplier{Name: "CableCo"}
	loc := domain.Location{Name: "Store 1"}
	require.NoError(t, db.Create(&cat).Error)
	require.NoError(t, db.Create(&sup).Error)
	require.NoError(t, db.Create(&loc).Error)

	meter, err := repository.UnitByCode(db, "meter")
	require.NoError(t, err)
	kg, err := repository.UnitByCode(db, "kilogram")
	require.NoError(t, err)

	prodRepo := &stubProductRepo{db: db}
	prodHandler := handlers.NewProductHandler(prodRepo, db)

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.POST("/products", prodHandler.CreateProduct)
	r.PUT("/products/:productId", prodHandler.UpdateProduct)

	// Create product with baseUnitId=meter and allowFractional=true.
	createBody, _ := json.Marshal(map[string]interface{}{
		"sku":             "CABLE-25",
		"name":            "2.5mm Cable",
		"categoryId":      cat.ID,
		"supplierId":      sup.ID,
		"locationId":      loc.ID,
		"purchasePrice":   5.0,
		"sellingPrice":    8.0,
		"baseUnitId":      meter.ID,
		"allowFractional": true,
	})
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/products", bytes.NewBuffer(createBody))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())

	var created domain.Product
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &created))
	require.NotNil(t, created.BaseUnitID)
	assert.Equal(t, meter.ID, *created.BaseUnitID)
	assert.True(t, created.AllowFractional)

	// Update product to baseUnitId=kg and allowFractional=false.
	updBody, _ := json.Marshal(map[string]interface{}{
		"name":            "2.5mm Cable (by kg)",
		"categoryId":      cat.ID,
		"supplierId":      sup.ID,
		"locationId":      loc.ID,
		"purchasePrice":   5.0,
		"sellingPrice":    8.0,
		"status":          "Active",
		"baseUnitId":      kg.ID,
		"allowFractional": false,
	})
	wUpd := httptest.NewRecorder()
	reqUpd := httptest.NewRequest("PUT", fmt.Sprintf("/products/%d", created.ID), bytes.NewBuffer(updBody))
	reqUpd.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wUpd, reqUpd)
	require.Equal(t, http.StatusOK, wUpd.Code, wUpd.Body.String())

	var reloaded domain.Product
	require.NoError(t, db.First(&reloaded, created.ID).Error)
	require.NotNil(t, reloaded.BaseUnitID)
	assert.Equal(t, kg.ID, *reloaded.BaseUnitID)
	assert.False(t, reloaded.AllowFractional)

	// Create product with baseUnitId: 0 normalizes cleanly to nil (never FK error).
	zeroUnitBody, _ := json.Marshal(map[string]interface{}{
		"sku":           "ZERO-UNIT",
		"name":          "Zero Unit Item",
		"categoryId":    cat.ID,
		"supplierId":    sup.ID,
		"locationId":    loc.ID,
		"purchasePrice": 1.0,
		"sellingPrice":  2.0,
		"baseUnitId":    0,
	})
	wZero := httptest.NewRecorder()
	reqZero := httptest.NewRequest("POST", "/products", bytes.NewBuffer(zeroUnitBody))
	reqZero.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(wZero, reqZero)
	require.Equal(t, http.StatusCreated, wZero.Code, wZero.Body.String())
	var createdZero domain.Product
	require.NoError(t, json.Unmarshal(wZero.Body.Bytes(), &createdZero))
	assert.Nil(t, createdZero.BaseUnitID)
}

func TestReturns_ProratesDiscountedOrderOwnershipBatchCostAndCreditAR(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupHandlerFISTestDB(t)

	// Seed settings: 10% tax, manual discount enabled, loyalty 0.01/pt.
	for k, v := range map[string]string{
		"tax_rate_percentage":            "10",
		"manual_discount_enabled":        "true",
		"manual_discount_max_percent":    "20",
		"manual_discount_max_amount":     "100",
		"manual_discount_require_reason": "true",
		"loyalty_points_redemption_rate": "0.01",
		"loyalty_points_earning_rate":    "0",
	} {
		require.NoError(t, db.Create(&domain.SystemSetting{Key: k, Value: v, Group: "Policy", Type: "string"}).Error)
	}

	permReturns := domain.Permission{Name: "returns.manage", Group: "POS"}
	permDiscount := domain.Permission{Name: "pos.discount", Group: "POS"}
	require.NoError(t, db.Create(&permReturns).Error)
	require.NoError(t, db.Create(&permDiscount).Error)

	staffRole := domain.Role{Name: "Staff"}
	mgrRole := domain.Role{Name: "Manager"}
	custRole := domain.Role{Name: "Customer"}
	require.NoError(t, db.Create(&staffRole).Error)
	require.NoError(t, db.Create(&mgrRole).Error)
	require.NoError(t, db.Create(&custRole).Error)
	require.NoError(t, db.Model(&mgrRole).Association("Permissions").Append(&permReturns, &permDiscount))

	cashier := domain.User{Username: "cashier", Email: "cashier@ex.com", PhoneNumber: "555-1001", RoleID: mgrRole.ID, IsActive: true}
	otherManager := domain.User{Username: "mgr2", Email: "mgr2@ex.com", PhoneNumber: "555-1002", RoleID: mgrRole.ID, IsActive: true}
	customer := domain.User{Username: "cust1", Email: "cust1@ex.com", PhoneNumber: "555-1003", RoleID: custRole.ID, IsActive: true}
	stranger := domain.User{Username: "stranger", Email: "stranger@ex.com", PhoneNumber: "555-1004", RoleID: custRole.ID, IsActive: true}
	require.NoError(t, db.Create(&cashier).Error)
	require.NoError(t, db.Create(&otherManager).Error)
	require.NoError(t, db.Create(&customer).Error)
	require.NoError(t, db.Create(&stranger).Error)
	require.NoError(t, db.Create(&domain.LoyaltyAccount{UserID: customer.ID, Points: 2000}).Error)

	loc := domain.Location{Name: "Main"}
	require.NoError(t, db.Create(&loc).Error)
	prod := domain.Product{SKU: "RET-1", Name: "Valve", PurchasePrice: 50, SellingPrice: 100, LocationID: loc.ID}
	require.NoError(t, db.Create(&prod).Error)

	// Two batches at DIFFERENT costs: Batch 1 = 10 @ $50, Batch 2 = 20 @ $60.
	// Seed GL Inventory = $500 + $1200 = $1700 via opening equity.
	b1 := domain.Batch{ProductID: prod.ID, LocationID: loc.ID, BatchNumber: "B1", Quantity: 10, UnitCost: 50}
	b2 := domain.Batch{ProductID: prod.ID, LocationID: loc.ID, BatchNumber: "B2", Quantity: 20, UnitCost: 60}
	require.NoError(t, db.Create(&b1).Error)
	require.NoError(t, db.Create(&b2).Error)

	ledger := services.NewLedgerService(db)
	var invAcc, eqAcc domain.Account
	require.NoError(t, db.Where("code = ?", domain.AccountCodeInventory).First(&invAcc).Error)
	require.NoError(t, db.Where("code = ?", "3000").First(&eqAcc).Error)
	require.NoError(t, ledger.Post(db, &domain.JournalEntry{
		Reference: "OPEN-INV", SourceType: "MANUAL",
		Lines: []domain.JournalLine{
			{AccountID: invAcc.ID, Debit: decimal.NewFromInt(1700)},
			{AccountID: eqAcc.ID, Credit: decimal.NewFromInt(1700)},
		},
	}))

	settingsRepo := repository.NewSettingsRepository(db)
	settingsSvc := services.NewSettingsService(settingsRepo)
	salesSvc := services.NewSalesService(db, settingsSvc, nil)
	hub := websocket.NewHub()
	go hub.Run()
	notifRepo := repository.NewNotificationRepository(db)
	retHandler := handlers.NewReturnHandler(db, &config.Config{}, settingsSvc, hub, notifRepo, nil)

	// Checkout on CREDIT: 2 items @ $100 = $200 gross; 10% manual discount (-$20) -> $180 subtotal;
	// 10% tax (+$18) -> $198; redeem 1000 points (-$10 loyalty) -> $188 total AR!
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:                []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 2}},
		CustomerID:           &customer.ID,
		PaymentMethod:        "credit",
		PointsToRedeem:       1000,
		ManualDiscountType:   "percent",
		ManualDiscountValue:  10,
		ManualDiscountReason: "bulk discount",
	}, cashier.ID))

	var order domain.Order
	require.NoError(t, db.Preload("OrderItems").Last(&order).Error)
	assert.InDelta(t, 180.0, order.Subtotal, 0.01)
	assert.InDelta(t, 18.0, order.TaxAmount, 0.01)
	assert.InDelta(t, 188.0, order.TotalAmount, 0.01)

	// Customer pays $120 against $188 AR -> AR outstanding = $68.
	arSvc := services.NewAccountsReceivableService(db)
	_, err := arSvc.RecordPayment(services.RecordPaymentRequest{
		CustomerID: customer.ID, Amount: 120, Method: "cash",
	}, cashier.ID)
	require.NoError(t, err)

	makeRouter := func(actingUser uint) *gin.Engine {
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.Use(func(c *gin.Context) {
			c.Set("user_id", actingUser)
			c.Next()
		})
		r.POST("/returns/request", retHandler.RequestReturn)
		r.POST("/returns/:id/process", retHandler.ProcessReturn)
		return r
	}

	// Stranger cannot request return for customer's order!
	reqBody, _ := json.Marshal(map[string]interface{}{
		"order_number": order.OrderNumber,
		"items": []map[string]interface{}{
			{"order_item_id": order.OrderItems[0].ID, "quantity": 1, "condition": "GOOD", "reason": "Wrong size"},
		},
	})
	wStranger := httptest.NewRecorder()
	makeRouter(stranger.ID).ServeHTTP(wStranger, httptest.NewRequest("POST", "/returns/request", bytes.NewBuffer(reqBody)))
	assert.Equal(t, http.StatusBadRequest, wStranger.Code)

	// Customer (NOT cashier!) CAN request return for their own order!
	wCust := httptest.NewRecorder()
	makeRouter(customer.ID).ServeHTTP(wCust, httptest.NewRequest("POST", "/returns/request", bytes.NewBuffer(reqBody)))
	require.Equal(t, http.StatusCreated, wCust.Code, wCust.Body.String())

	var ret1 domain.Return
	require.NoError(t, db.Last(&ret1).Error)
	// Prorated refund for 1 of 2 items on $188 paid order MUST be $94.00 (NOT $110!).
	assert.InDelta(t, 94.0, ret1.RefundAmount, 0.001)

	// Other manager approves return #1.
	approveBody, _ := json.Marshal(map[string]string{"action": "approve"})
	wApp := httptest.NewRecorder()
	makeRouter(otherManager.ID).ServeHTTP(wApp, httptest.NewRequest("POST", fmt.Sprintf("/returns/%d/process", ret1.ID), bytes.NewBuffer(approveBody)))
	require.Equal(t, http.StatusOK, wApp.Code, wApp.Body.String())

	// Check Batch 2 cost was NOT overwritten ($60 preserved)!
	var b2After domain.Batch
	require.NoError(t, db.First(&b2After, b2.ID).Error)
	assert.Equal(t, 60.0, b2After.UnitCost, "existing higher-cost batch unit cost must never be overwritten")
	assert.Equal(t, 20.0, b2After.Quantity)

	// Check physical inventory valuation == GL 1200 Inventory ($1700 - 2*$50 + 1*$50 = $1650).
	var allBatches []domain.Batch
	require.NoError(t, db.Where("product_id = ?", prod.ID).Find(&allBatches).Error)
	physicalVal := decimal.Zero
	for _, b := range allBatches {
		physicalVal = physicalVal.Add(decimal.NewFromFloat(b.Quantity).Mul(decimal.NewFromFloat(b.UnitCost)))
	}
	rows, err := ledger.TrialBalance(nil, nil)
	require.NoError(t, err)
	glByCode := map[string]decimal.Decimal{}
	for _, row := range rows {
		glByCode[row.Code] = row.Balance
	}
	assert.True(t, physicalVal.Equal(decimal.NewFromInt(1650)), "physical inventory expected 1650, got %s", physicalVal)
	assert.True(t, glByCode[domain.AccountCodeInventory].Equal(physicalVal), "GL 1200 Inventory (%s) must match physical batch valuation (%s)", glByCode[domain.AccountCodeInventory], physicalVal)

	// Check AR reconciliation: AR was $68 outstanding; $94 credit-order return reduces AR to $0
	// and credits $26 ($94 - $68) to 2200 Customer Advances!
	subAR, err := arSvc.OutstandingByCustomer(customer.ID)
	require.NoError(t, err)
	assert.True(t, subAR.IsZero(), "AR subledger should be 0, got %s", subAR)
	assert.True(t, glByCode[domain.AccountCodeAccountsReceivable].Equal(subAR), "GL 1100 AR (%s) must equal AR subledger (%s)", glByCode[domain.AccountCodeAccountsReceivable], subAR)
	assert.True(t, glByCode[domain.AccountCodeCustomerAdvances].Equal(decimal.NewFromInt(26)), "Customer Advances expected 26, got %s", glByCode[domain.AccountCodeCustomerAdvances])

	bs, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced)
}

func TestSalesHandler_PriceOverridePermissionsAndApprovalEndpoint(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupHandlerFISTestDB(t)

	for k, v := range map[string]string{
		"price_override_enabled":              "true",
		"price_override_require_reason":       "true",
		"price_override_max_discount_percent": "20",
		"price_override_min_margin_percent":   "0",
		"price_override_allow_below_cost":     "false",
	} {
		require.NoError(t, db.Create(&domain.SystemSetting{Key: k, Value: v, Group: "Policy", Type: "string"}).Error)
	}

	pOverride := domain.Permission{Name: "pos.price_override", Group: "POS"}
	pBelow := domain.Permission{Name: "pos.price_override_below_cost", Group: "POS"}
	pPricing := domain.Permission{Name: "pricing.write", Group: "Pricing"}
	require.NoError(t, db.Create(&pOverride).Error)
	require.NoError(t, db.Create(&pBelow).Error)
	require.NoError(t, db.Create(&pPricing).Error)

	basicRole := domain.Role{Name: "BasicStaff"}
	bargainRole := domain.Role{Name: "BargainCashier"}
	mgrRole := domain.Role{Name: "StoreManager"}
	require.NoError(t, db.Create(&basicRole).Error)
	require.NoError(t, db.Create(&bargainRole).Error)
	require.NoError(t, db.Create(&mgrRole).Error)
	require.NoError(t, db.Model(&bargainRole).Association("Permissions").Append(&pOverride))
	require.NoError(t, db.Model(&mgrRole).Association("Permissions").Append(&pOverride, &pBelow, &pPricing))

	basicUser := domain.User{Username: "basic", Email: "basic@ex.com", PhoneNumber: "555-2001", RoleID: basicRole.ID, IsActive: true}
	cashierUser := domain.User{Username: "cashier2", Email: "c2@ex.com", PhoneNumber: "555-2002", RoleID: bargainRole.ID, IsActive: true}
	mgrUser := domain.User{Username: "mgr", Email: "mgr@ex.com", PhoneNumber: "555-2003", RoleID: mgrRole.ID, IsActive: true}
	require.NoError(t, db.Create(&basicUser).Error)
	require.NoError(t, db.Create(&cashierUser).Error)
	require.NoError(t, db.Create(&mgrUser).Error)

	prod := domain.Product{SKU: "P-OV1", Name: "Pump", PurchasePrice: 50, SellingPrice: 100, LocationID: 1}
	require.NoError(t, db.Create(&prod).Error)
	require.NoError(t, db.Create(&domain.Batch{ProductID: prod.ID, LocationID: 1, BatchNumber: "B-OV1", Quantity: 20, UnitCost: 50}).Error)

	settingsSvc := services.NewSettingsService(repository.NewSettingsRepository(db))
	salesSvc := services.NewSalesService(db, settingsSvc, nil)
	salesHandler := handlers.NewSalesHandler(db, settingsSvc, nil, salesSvc)

	makeRouter := func(uid uint) *gin.Engine {
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.Use(func(c *gin.Context) {
			c.Set("user_id", uid)
			c.Next()
		})
		r.POST("/sales/checkout", salesHandler.Checkout)
		r.POST("/sales/price-override/approve", salesHandler.ApprovePriceOverride)
		return r
	}

	// 1. User without pos.price_override gets 403.
	body1, _ := json.Marshal(map[string]interface{}{
		"items": []map[string]interface{}{
			{"productId": prod.ID, "quantity": 1, "overrideUnitPrice": "90.00", "overrideReason": "test"},
		},
		"paymentMethod": "cash",
	})
	w1 := httptest.NewRecorder()
	makeRouter(basicUser.ID).ServeHTTP(w1, httptest.NewRequest("POST", "/sales/checkout", bytes.NewBuffer(body1)))
	assert.Equal(t, http.StatusForbidden, w1.Code)

	// 2. Cashier with pos.price_override but WITHOUT pricing.write trying saveAsCustomerPrice gets 403.
	body2, _ := json.Marshal(map[string]interface{}{
		"items": []map[string]interface{}{
			{"productId": prod.ID, "quantity": 1, "overrideUnitPrice": "90.00", "overrideReason": "test", "saveAsCustomerPrice": true},
		},
		"customerId":    basicUser.ID,
		"paymentMethod": "cash",
	})
	w2 := httptest.NewRecorder()
	makeRouter(cashierUser.ID).ServeHTTP(w2, httptest.NewRequest("POST", "/sales/checkout", bytes.NewBuffer(body2)))
	assert.Equal(t, http.StatusForbidden, w2.Code)

	// 3. Manager issues approval code for $60 (40% off > 20% cap), cashier checks out successfully!
	appReq, _ := json.Marshal(map[string]interface{}{
		"productId":         prod.ID,
		"approvedUnitPrice": "60.00",
		"reason":            "floor sample",
	})
	wApp := httptest.NewRecorder()
	makeRouter(mgrUser.ID).ServeHTTP(wApp, httptest.NewRequest("POST", "/sales/price-override/approve", bytes.NewBuffer(appReq)))
	require.Equal(t, http.StatusCreated, wApp.Code, wApp.Body.String())

	var approval domain.PriceOverrideApproval
	require.NoError(t, json.Unmarshal(wApp.Body.Bytes(), &approval))
	require.NotEmpty(t, approval.Code)

	body3, _ := json.Marshal(map[string]interface{}{
		"items": []map[string]interface{}{
			{
				"productId":            prod.ID,
				"quantity":             1,
				"overrideUnitPrice":    "60.00",
				"overrideReason":       "floor sample",
				"overrideApprovalCode": approval.Code,
			},
		},
		"paymentMethod": "cash",
	})
	w3 := httptest.NewRecorder()
	makeRouter(cashierUser.ID).ServeHTTP(w3, httptest.NewRequest("POST", "/sales/checkout", bytes.NewBuffer(body3)))
	require.Equal(t, http.StatusCreated, w3.Code, w3.Body.String())

	// 4. Manager can approve a $0.00 comp unit price (must not be rejected by binding:"required").
	appZeroReq, _ := json.Marshal(map[string]interface{}{
		"productId":         prod.ID,
		"approvedUnitPrice": "0.00",
		"reason":            "warranty replacement",
	})
	wAppZero := httptest.NewRecorder()
	makeRouter(mgrUser.ID).ServeHTTP(wAppZero, httptest.NewRequest("POST", "/sales/price-override/approve", bytes.NewBuffer(appZeroReq)))
	require.Equal(t, http.StatusCreated, wAppZero.Code, wAppZero.Body.String())
}

func TestReturns_SequentialPartialReturnsZeroOutTaxAndRefundExactOrderTotal(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupHandlerFISTestDB(t)

	for k, v := range map[string]string{
		"tax_rate_percentage": "7",
	} {
		require.NoError(t, db.Create(&domain.SystemSetting{Key: k, Value: v, Group: "Financial", Type: "number"}).Error)
	}

	permReturns := domain.Permission{Name: "returns.manage", Group: "POS"}
	require.NoError(t, db.Create(&permReturns).Error)
	mgrRole := domain.Role{Name: "SeqMgr"}
	require.NoError(t, db.Create(&mgrRole).Error)
	require.NoError(t, db.Model(&mgrRole).Association("Permissions").Append(&permReturns))
	mgr := domain.User{Username: "seqmgr", Email: "seqmgr@ex.com", PhoneNumber: "555-7001", RoleID: mgrRole.ID, IsActive: true}
	require.NoError(t, db.Create(&mgr).Error)

	loc := domain.Location{Name: "SeqStore"}
	require.NoError(t, db.Create(&loc).Error)
	prod := domain.Product{SKU: "SEQ-333", Name: "Widget", PurchasePrice: 2.00, SellingPrice: 3.33, LocationID: loc.ID}
	require.NoError(t, db.Create(&prod).Error)
	require.NoError(t, db.Create(&domain.Batch{ProductID: prod.ID, LocationID: loc.ID, BatchNumber: "SEQ-B1", Quantity: 10, UnitCost: 2.00}).Error)

	settingsSvc := services.NewSettingsService(repository.NewSettingsRepository(db))
	salesSvc := services.NewSalesService(db, settingsSvc, nil)
	hub := websocket.NewHub()
	go hub.Run()
	retHandler := handlers.NewReturnHandler(db, &config.Config{}, settingsSvc, hub, repository.NewNotificationRepository(db), nil)

	// Buy 3 @ $3.33 = $9.99, 7% tax = $0.70, Total = $10.69.
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 3}},
		PaymentMethod: "cash",
	}, mgr.ID))

	var order domain.Order
	require.NoError(t, db.Preload("OrderItems").Last(&order).Error)
	assert.InDelta(t, 9.99, order.Subtotal, 0.001)
	assert.InDelta(t, 0.70, order.TaxAmount, 0.001)
	assert.InDelta(t, 10.69, order.TotalAmount, 0.001)

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set("user_id", mgr.ID)
		c.Next()
	})
	r.POST("/returns/request", retHandler.RequestReturn)
	r.POST("/returns/:id/process", retHandler.ProcessReturn)

	// Return 1 item three separate times (3 sequential partial returns = 100%).
	cumRefund := decimal.Zero
	for i := 0; i < 3; i++ {
		reqBody, _ := json.Marshal(map[string]interface{}{
			"order_number": order.OrderNumber,
			"items": []map[string]interface{}{
				{"order_item_id": order.OrderItems[0].ID, "quantity": 1, "condition": "GOOD", "reason": fmt.Sprintf("part %d", i+1)},
			},
		})
		wReq := httptest.NewRecorder()
		r.ServeHTTP(wReq, httptest.NewRequest("POST", "/returns/request", bytes.NewBuffer(reqBody)))
		require.Equal(t, http.StatusCreated, wReq.Code, wReq.Body.String())

		var ret domain.Return
		require.NoError(t, db.Last(&ret).Error)
		cumRefund = cumRefund.Add(decimal.NewFromFloat(ret.RefundAmount))

		appBody, _ := json.Marshal(map[string]string{"action": "approve"})
		wApp := httptest.NewRecorder()
		r.ServeHTTP(wApp, httptest.NewRequest("POST", fmt.Sprintf("/returns/%d/process", ret.ID), bytes.NewBuffer(appBody)))
		require.Equal(t, http.StatusOK, wApp.Code, wApp.Body.String())
	}

	assert.True(t, cumRefund.Equal(decimal.RequireFromString("10.69")), "cumulative refund must equal exact $10.69, got %s", cumRefund)

	ledger := services.NewLedgerService(db)
	rows, err := ledger.TrialBalance(nil, nil)
	require.NoError(t, err)
	gl := map[string]decimal.Decimal{}
	for _, row := range rows {
		gl[row.Code] = row.Balance
	}
	assert.True(t, gl[domain.AccountCodeSalesTaxPayable].IsZero(), "Sales Tax Payable (2100) must be 0.00 after 100%% sequential return, got %s", gl[domain.AccountCodeSalesTaxPayable])
	assert.True(t, gl[domain.AccountCodeCash].IsZero(), "Cash (1000) must be 0.00 after 100%% sequential return, got %s", gl[domain.AccountCodeCash])

	bs, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced)
}

func TestRBACAdminBypassConsistency(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupHandlerFISTestDB(t)

	for k, v := range map[string]string{
		"manual_discount_enabled":             "true",
		"manual_discount_max_percent":         "20",
		"manual_discount_max_amount":          "50",
		"manual_discount_require_reason":      "true",
		"price_override_enabled":              "true",
		"price_override_require_reason":       "true",
		"price_override_max_discount_percent": "25",
		"price_override_min_margin_percent":   "0",
		"price_override_allow_below_cost":     "true",
	} {
		require.NoError(t, db.Create(&domain.SystemSetting{Key: k, Value: v, Group: "Policy", Type: "string"}).Error)
	}

	// Create all 4 standard roles with ZERO permissions attached.
	// Admin must bypass via role name (matching middleware.RequirePermission);
	// Manager, Staff, and Customer must remain strictly permission-gated.
	adminRole := domain.Role{Name: "Admin"}
	mgrRole := domain.Role{Name: "Manager"}
	staffRole := domain.Role{Name: "Staff"}
	custRole := domain.Role{Name: "Customer"}
	require.NoError(t, db.Create(&adminRole).Error)
	require.NoError(t, db.Create(&mgrRole).Error)
	require.NoError(t, db.Create(&staffRole).Error)
	require.NoError(t, db.Create(&custRole).Error)

	adminUser := domain.User{Username: "rbac-admin", Email: "rbac-admin@ex.com", PhoneNumber: "555-6001", RoleID: adminRole.ID, IsActive: true}
	mgrUser := domain.User{Username: "rbac-mgr", Email: "rbac-mgr@ex.com", PhoneNumber: "555-6002", RoleID: mgrRole.ID, IsActive: true}
	staffUser := domain.User{Username: "rbac-staff", Email: "rbac-staff@ex.com", PhoneNumber: "555-6003", RoleID: staffRole.ID, IsActive: true}
	custUser := domain.User{Username: "rbac-cust", Email: "rbac-cust@ex.com", PhoneNumber: "555-6004", RoleID: custRole.ID, IsActive: true}
	otherCust := domain.User{Username: "rbac-other", Email: "rbac-other@ex.com", PhoneNumber: "555-6005", RoleID: custRole.ID, IsActive: true}
	require.NoError(t, db.Create(&adminUser).Error)
	require.NoError(t, db.Create(&mgrUser).Error)
	require.NoError(t, db.Create(&staffUser).Error)
	require.NoError(t, db.Create(&custUser).Error)
	require.NoError(t, db.Create(&otherCust).Error)

	loc := domain.Location{Name: "RBAC Store"}
	require.NoError(t, db.Create(&loc).Error)
	prod := domain.Product{SKU: "RBAC-1", Name: "Valve", PurchasePrice: 50, SellingPrice: 100, LocationID: loc.ID}
	require.NoError(t, db.Create(&prod).Error)
	require.NoError(t, db.Create(&domain.Batch{ProductID: prod.ID, LocationID: loc.ID, BatchNumber: "RB-1", Quantity: 50, UnitCost: 50}).Error)

	settingsSvc := services.NewSettingsService(repository.NewSettingsRepository(db))
	salesSvc := services.NewSalesService(db, settingsSvc, nil)
	salesHandler := handlers.NewSalesHandler(db, settingsSvc, nil, salesSvc)
	hub := websocket.NewHub()
	go hub.Run()
	retHandler := handlers.NewReturnHandler(db, &config.Config{}, settingsSvc, hub, repository.NewNotificationRepository(db), nil)

	makeRouter := func(uid uint) *gin.Engine {
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.Use(func(c *gin.Context) {
			c.Set("user_id", uid)
			c.Next()
		})
		r.POST("/sales/checkout", salesHandler.Checkout)
		r.POST("/returns/request", retHandler.RequestReturn)
		return r
	}

	// 1. Manual discount + per-line override + saveAsCustomerPrice + below-cost floor:
	// Admin (even with zero permissions) succeeds; Manager, Staff, Customer get 403.
	privilegedCheckout, _ := json.Marshal(map[string]interface{}{
		"items": []map[string]interface{}{
			{
				"productId":           prod.ID,
				"quantity":            1,
				"overrideUnitPrice":   "40.00",
				"overrideReason":      "admin vip clearance",
				"saveAsCustomerPrice": true,
			},
		},
		"customerId":           custUser.ID,
		"paymentMethod":        "cash",
		"manualDiscountType":   "percent",
		"manualDiscountValue":  5,
		"manualDiscountReason": "admin courtesy",
	})

	for _, denied := range []struct {
		name string
		uid  uint
	}{
		{"Manager without permissions", mgrUser.ID},
		{"Staff without permissions", staffUser.ID},
		{"Customer without permissions", custUser.ID},
	} {
		w := httptest.NewRecorder()
		makeRouter(denied.uid).ServeHTTP(w, httptest.NewRequest("POST", "/sales/checkout", bytes.NewBuffer(privilegedCheckout)))
		assert.Equal(t, http.StatusForbidden, w.Code, "%s must be denied 403", denied.name)
	}

	wAdmin := httptest.NewRecorder()
	makeRouter(adminUser.ID).ServeHTTP(wAdmin, httptest.NewRequest("POST", "/sales/checkout", bytes.NewBuffer(privilegedCheckout)))
	require.Equal(t, http.StatusCreated, wAdmin.Code, "Admin must bypass permission checks: %s", wAdmin.Body.String())

	// 2. Return request authorization (canRequestReturnForOrder):
	// Order created by staffUser for custUser.
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 2}},
		CustomerID:    &custUser.ID,
		PaymentMethod: "cash",
	}, staffUser.ID))
	var staffOrder domain.Order
	require.NoError(t, db.Preload("OrderItems").Where("user_id = ?", staffUser.ID).Last(&staffOrder).Error)

	retPayload, _ := json.Marshal(map[string]interface{}{
		"order_number": staffOrder.OrderNumber,
		"items": []map[string]interface{}{
			{"order_item_id": staffOrder.OrderItems[0].ID, "quantity": 1, "condition": "GOOD", "reason": "defective"},
		},
	})

	// Manager (without returns.manage/orders.manage/pos.access) and unrelated Customer are denied.
	for _, denied := range []struct {
		name string
		uid  uint
	}{
		{"Manager without permissions", mgrUser.ID},
		{"Unrelated Customer", otherCust.ID},
	} {
		w := httptest.NewRecorder()
		makeRouter(denied.uid).ServeHTTP(w, httptest.NewRequest("POST", "/returns/request", bytes.NewBuffer(retPayload)))
		assert.Equal(t, http.StatusBadRequest, w.Code, "%s must be denied return request on another user's order", denied.name)
	}

	// Admin (neither cashier nor customer, and with zero permissions) succeeds via Admin bypass!
	wAdminRet := httptest.NewRecorder()
	makeRouter(adminUser.ID).ServeHTTP(wAdminRet, httptest.NewRequest("POST", "/returns/request", bytes.NewBuffer(retPayload)))
	require.Equal(t, http.StatusCreated, wAdminRet.Code, "Admin must be authorized to request returns for any order: %s", wAdminRet.Body.String())

	// Zero user ID (unauthenticated/corrupted context) must be denied on both Checkout and RequestReturn.
	wZeroSale := httptest.NewRecorder()
	makeRouter(0).ServeHTTP(wZeroSale, httptest.NewRequest("POST", "/sales/checkout", bytes.NewBuffer(privilegedCheckout)))
	assert.Equal(t, http.StatusForbidden, wZeroSale.Code, "userID=0 must be denied privileged checkout")

	zeroOrder := domain.Order{
		OrderNumber: "ORD-ZERO-TEST", UserID: 0, TotalAmount: 100, Status: "COMPLETED", PaymentMethod: "cash", OrderDate: time.Now(),
	}
	require.NoError(t, db.Create(&zeroOrder).Error)
	zeroItem := domain.OrderItem{OrderID: zeroOrder.ID, ProductID: prod.ID, Quantity: 1, BaseQuantity: 1, UnitPrice: 100, TotalPrice: 100}
	require.NoError(t, db.Create(&zeroItem).Error)
	zeroRetPayload, _ := json.Marshal(map[string]interface{}{
		"order_number": zeroOrder.OrderNumber,
		"items":        []map[string]interface{}{{"order_item_id": zeroItem.ID, "quantity": 1, "condition": "GOOD", "reason": "spoof"}},
	})
	wZeroRet := httptest.NewRecorder()
	makeRouter(0).ServeHTTP(wZeroRet, httptest.NewRequest("POST", "/returns/request", bytes.NewBuffer(zeroRetPayload)))
	assert.Equal(t, http.StatusBadRequest, wZeroRet.Code, "userID=0 must be denied return request even if order.UserID==0")
}

func TestCustomerReturn_RepeatingPOUnitCostZeroResidualCOGSAndInventory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupHandlerFISTestDB(t)

	meter, err := repository.UnitByCode(db, "meter")
	require.NoError(t, err)
	coil, err := repository.UnitByCode(db, "coil")
	require.NoError(t, err)

	sup := domain.Supplier{Name: "Return Coil Mill"}
	loc := domain.Location{Name: "Return Depot"}
	require.NoError(t, db.Create(&sup).Error)
	require.NoError(t, db.Create(&loc).Error)

	adminRole := domain.Role{Name: "Admin"}
	require.NoError(t, db.Create(&adminRole).Error)
	admin := domain.User{Username: "ret-admin", Email: "ret-admin@ex.com", PhoneNumber: "555-7001", RoleID: adminRole.ID, IsActive: true}
	require.NoError(t, db.Create(&admin).Error)

	wire := domain.Product{
		SKU: "RET-COIL-300", Name: "300m Return Coil", PurchasePrice: 0.3333, SellingPrice: 1.00,
		LocationID: loc.ID, BaseUnitID: &meter.ID, AllowFractional: true,
	}
	require.NoError(t, db.Create(&wire).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: wire.ID, UnitID: coil.ID, Factor: 300, PurchasePrice: 100.00, Price: 280.00, IsActive: true,
	}).Error)

	// 1. Receive $100.00 PO for 1 coil (300 m -> $0.333333.../m).
	poSvc := services.NewPurchaseOrderServiceWithUOM(db, nil, true)
	po, err := poSvc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: sup.ID, Status: "DRAFT", OrderDate: time.Now(), CreatedBy: admin.ID,
		PurchaseOrderItems: []domain.PurchaseOrderItem{{
			ProductID: wire.ID, OrderedQuantity: 1, UnitPrice: 100.00, UnitID: &coil.ID,
		}},
	})
	require.NoError(t, err)
	_, err = poSvc.ApprovePurchaseOrder(fmt.Sprintf("%d", po.ID), admin.ID)
	require.NoError(t, err)
	_, err = poSvc.ReceivePurchaseOrder(context.Background(), fmt.Sprintf("%d", po.ID), admin.ID, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{PurchaseOrderItemID: po.PurchaseOrderItems[0].ID, ReceivedQuantity: 1, BatchNumber: "RET-COIL-B1"}})
	require.NoError(t, err)

	settingsSvc := services.NewSettingsService(repository.NewSettingsRepository(db))
	salesSvc := services.NewSalesService(db, settingsSvc, nil)
	hub := websocket.NewHub()
	go hub.Run()
	retHandler := handlers.NewReturnHandler(db, &config.Config{}, settingsSvc, hub, repository.NewNotificationRepository(db), nil)

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set("user_id", admin.ID)
		c.Next()
	})
	r.POST("/returns/request", retHandler.RequestReturn)
	r.POST("/returns/:id/process", retHandler.ProcessReturn)

	// 2. Sell all 300 m in one order -> COGS = $100.0000, GL 1200 Inventory = $0.0000.
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: wire.ID, Quantity: 300}},
		PaymentMethod: "cash",
	}, admin.ID))

	var order domain.Order
	require.NoError(t, db.Preload("OrderItems").Last(&order).Error)
	require.Len(t, order.OrderItems, 1)
	require.NotNil(t, order.OrderItems[0].LineCost)
	assert.True(t, order.OrderItems[0].LineCost.Equal(decimal.NewFromInt(100)))

	// 3. Return all 300 m across 3 sequential 100 m GOOD returns.
	for i := 0; i < 3; i++ {
		reqBody, _ := json.Marshal(map[string]interface{}{
			"order_number": order.OrderNumber,
			"items": []map[string]interface{}{
				{"order_item_id": order.OrderItems[0].ID, "quantity": 100, "condition": "GOOD", "reason": "unused cut"},
			},
		})
		wReq := httptest.NewRecorder()
		r.ServeHTTP(wReq, httptest.NewRequest("POST", "/returns/request", bytes.NewBuffer(reqBody)))
		require.Equal(t, http.StatusCreated, wReq.Code, "return request %d failed: %s", i+1, wReq.Body.String())

		var created domain.Return
		require.NoError(t, db.Last(&created).Error)

		wProc := httptest.NewRecorder()
		r.ServeHTTP(wProc, httptest.NewRequest("POST", fmt.Sprintf("/returns/%d/process", created.ID), bytes.NewBufferString(`{"action":"approve"}`)))
		require.Equal(t, http.StatusOK, wProc.Code, "return process %d failed: %s", i+1, wProc.Body.String())
	}

	ledger := services.NewLedgerService(db)
	getGL := func() map[string]decimal.Decimal {
		rows, err := ledger.TrialBalance(nil, nil)
		require.NoError(t, err)
		out := make(map[string]decimal.Decimal, len(rows))
		for _, row := range rows {
			out[row.Code] = row.Balance
		}
		return out
	}

	// After 100% return in 3 cuts: net COGS must be EXACTLY $0.0000 (zero $0.01 phantom COGS!)
	// and GL 1200 Inventory must be restored to EXACTLY $100.0000!
	gl := getGL()
	assert.True(t, gl[domain.AccountCodeCOGS].IsZero(),
		"net GL 5000 COGS must be 0.0000 after 3x100m full return, got %s", gl[domain.AccountCodeCOGS])
	assert.True(t, gl[domain.AccountCodeInventory].Equal(decimal.NewFromInt(100)),
		"GL 1200 Inventory must be restored to 100.0000 after 3x100m full return, got %s", gl[domain.AccountCodeInventory])

	// 4. Resell all 300 m across fractional cuts -> GL 1200 Inventory returns to EXACTLY $0.0000, COGS = $100.0000.
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: wire.ID, Quantity: 133.33}},
		PaymentMethod: "cash",
	}, admin.ID))
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: wire.ID, Quantity: 166.67}},
		PaymentMethod: "cash",
	}, admin.ID))

	gl = getGL()
	assert.True(t, gl[domain.AccountCodeInventory].IsZero(),
		"GL 1200 Inventory must be 0.0000 after reselling returned coil, got %s", gl[domain.AccountCodeInventory])
	assert.True(t, gl[domain.AccountCodeCOGS].Equal(decimal.NewFromInt(100)),
		"GL 5000 COGS must be 100.0000 after reselling returned coil, got %s", gl[domain.AccountCodeCOGS])

	bs, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced)
}
