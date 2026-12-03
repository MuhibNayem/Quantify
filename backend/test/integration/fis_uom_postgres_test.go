//go:build integration

package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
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

	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/handlers"
	"inventory/backend/internal/message_broker"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/migrations"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/requests"
	"inventory/backend/internal/services"
	"inventory/backend/internal/websocket"
)

func setupSQLMigratedPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	db := SetupPostgres(t)
	require.NoError(t, migrations.Run(db))
	require.NoError(t, repository.SeedChartOfAccounts(db))
	require.NoError(t, repository.SeedUnits(db))
	return db
}

func TestPostgres_LedgerImmutabilityAndBalanceTriggers(t *testing.T) {
	db := setupSQLMigratedPostgres(t)

	ledger := services.NewLedgerService(db)
	var cash, rev domain.Account
	require.NoError(t, db.Where("code = ?", domain.AccountCodeCash).First(&cash).Error)
	require.NoError(t, db.Where("code = ?", domain.AccountCodeSalesRevenue).First(&rev).Error)

	// 1. Valid balanced entry commits cleanly.
	entry := &domain.JournalEntry{
		Date: time.Now(), Reference: "PG-IMM-1", Description: "Initial", SourceType: "MANUAL",
		Lines: []domain.JournalLine{
			{AccountID: cash.ID, Debit: decimal.NewFromInt(100)},
			{AccountID: rev.ID, Credit: decimal.NewFromInt(100)},
		},
	}
	require.NoError(t, ledger.Post(db, entry))

	// 2. Direct SQL UPDATE on journal_entries must be rejected by trigger.
	err := db.Exec("UPDATE journal_entries SET description = 'tampered' WHERE id = ?", entry.ID).Error
	require.Error(t, err, "UPDATE on journal_entries must be blocked by immutability trigger")
	assert.Contains(t, err.Error(), "append-only")

	// 3. Direct SQL DELETE on journal_entries must be rejected by trigger.
	err = db.Exec("DELETE FROM journal_entries WHERE id = ?", entry.ID).Error
	require.Error(t, err, "DELETE on journal_entries must be blocked by immutability trigger")
	assert.Contains(t, err.Error(), "append-only")

	// 4. Direct SQL UPDATE on journal_lines must be rejected by trigger.
	err = db.Exec("UPDATE journal_lines SET debit = 999 WHERE journal_entry_id = ?", entry.ID).Error
	require.Error(t, err, "UPDATE on journal_lines must be blocked by immutability trigger")
	assert.Contains(t, err.Error(), "append-only")

	// 5. Direct SQL DELETE on journal_lines must be rejected by trigger.
	err = db.Exec("DELETE FROM journal_lines WHERE journal_entry_id = ?", entry.ID).Error
	require.Error(t, err, "DELETE on journal_lines must be blocked by immutability trigger")
	assert.Contains(t, err.Error(), "append-only")

	// 6. Direct SQL unbalanced journal entry must fail at COMMIT due to deferred constraint trigger.
	err = db.Transaction(func(tx *gorm.DB) error {
		var eid uint
		if err := tx.Raw(
			`INSERT INTO journal_entries (date, reference, description, source_type, created_at, updated_at)
			 VALUES (NOW(), 'PG-UNBAL', 'Bad', 'MANUAL', NOW(), NOW()) RETURNING id`,
		).Scan(&eid).Error; err != nil {
			return err
		}
		return tx.Exec(
			`INSERT INTO journal_lines (journal_entry_id, account_id, debit, credit, created_at, updated_at)
			 VALUES (?, ?, 100, 0, NOW(), NOW()), (?, ?, 0, 90, NOW(), NOW())`,
			eid, cash.ID, eid, rev.ID,
		).Error
	})
	require.Error(t, err, "unbalanced journal entry must be rejected by PostgreSQL trigger")
	assert.Contains(t, err.Error(), "unbalanced")

	// 7. Single-sided CHECK constraint rejects a line with both debit > 0 and credit > 0.
	err = db.Exec(`
		INSERT INTO journal_lines (journal_entry_id, account_id, debit, credit, created_at, updated_at)
		VALUES (?, ?, 10, 10, NOW(), NOW())
	`, entry.ID, cash.ID).Error
	require.Error(t, err, "line with both debit and credit must violate CHECK constraint")
	assert.Contains(t, err.Error(), "chk_journal_lines_single_sided")
}

func TestPostgres_StockAdjustmentConcurrentForUpdateNoAggregateBug(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupSQLMigratedPostgres(t)

	prevDB := repository.DB()
	repository.SetDB(db)
	t.Cleanup(func() { repository.SetDB(prevDB) })

	message_broker.InitRabbitMQ("amqp://guest:guest@127.0.0.1:1/")
	t.Cleanup(message_broker.Close)

	var adminRole domain.Role
	require.NoError(t, db.Where("name = ?", "Admin").First(&adminRole).Error)
	user := domain.User{Username: "pg-stock-admin", Email: "pg-stock@example.com", RoleID: adminRole.ID, IsActive: true}
	require.NoError(t, db.Create(&user).Error)

	loc := domain.Location{Name: "PG Warehouse"}
	cat := domain.Category{Name: "PG Cat"}
	sup := domain.Supplier{Name: "PG Sup"}
	require.NoError(t, db.Create(&loc).Error)
	require.NoError(t, db.Create(&cat).Error)
	sub := domain.SubCategory{Name: "PG Sub", CategoryID: cat.ID}
	require.NoError(t, db.Create(&sub).Error)
	require.NoError(t, db.Create(&sup).Error)

	prod := domain.Product{
		SKU: "PG-STK-1", Name: "PG Wire", CategoryID: cat.ID, SubCategoryID: &sub.ID, SupplierID: sup.ID,
		LocationID: loc.ID, PurchasePrice: 4.50, SellingPrice: 8.00, Status: "Active",
	}
	require.NoError(t, db.Create(&prod).Error)
	require.NoError(t, db.Create(&domain.Batch{
		ProductID: prod.ID, LocationID: loc.ID, BatchNumber: "PG-B1", Quantity: 200, UnitCost: 4.50,
	}).Error)

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) {
		c.Set("user_id", user.ID)
		c.Next()
	})
	r.POST("/products/:productId/stock/adjustments", handlers.CreateStockAdjustment)

	// 1. STOCK_IN +50 on real PostgreSQL (previously failed with SQLSTATE 0A000 FOR UPDATE + SUM!).
	inBody, _ := json.Marshal(map[string]interface{}{
		"type": "STOCK_IN", "quantity": 50, "reasonCode": "COUNT_GAIN", "notes": "PG stock in",
	})
	wIn := httptest.NewRecorder()
	reqIn := httptest.NewRequest("POST", fmt.Sprintf("/products/%d/stock/adjustments", prod.ID), bytes.NewBuffer(inBody))
	reqIn.Header.Set("Content-Type", "application/json")
	inCtx, inCancel := context.WithTimeout(reqIn.Context(), 500*time.Millisecond)
	defer inCancel()
	r.ServeHTTP(wIn, reqIn.WithContext(inCtx))
	require.Equal(t, http.StatusCreated, wIn.Code, wIn.Body.String())

	// 2. 10 concurrent STOCK_OUT of 5 each on real PostgreSQL -> final qty = 200 + 50 - 50 = 200.
	const workers = 10
	var wg sync.WaitGroup
	codes := make(chan int, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outBody, _ := json.Marshal(map[string]interface{}{
				"type": "STOCK_OUT", "quantity": 5, "reasonCode": "DAMAGED",
			})
			req := httptest.NewRequest("POST", fmt.Sprintf("/products/%d/stock/adjustments", prod.ID), bytes.NewBuffer(outBody))
			req.Header.Set("Content-Type", "application/json")
			ctx, cancel := context.WithTimeout(req.Context(), 500*time.Millisecond)
			defer cancel()
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req.WithContext(ctx))
			codes <- w.Code
		}()
	}
	wg.Wait()
	close(codes)

	for code := range codes {
		assert.Equal(t, http.StatusCreated, code, "every concurrent PG STOCK_OUT must succeed without SQLSTATE 0A000")
	}

	var totalQty float64
	require.NoError(t, db.Model(&domain.Batch{}).Where("product_id = ?", prod.ID).Select("COALESCE(SUM(quantity), 0)").Row().Scan(&totalQty))
	assert.InDelta(t, 200.0, totalQty, 0.0001)

	bs, err := services.NewLedgerService(db).BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced)
}

func TestPostgres_Migration0022DownAndUpClean(t *testing.T) {
	db := setupSQLMigratedPostgres(t)

	sqlDB, err := db.DB()
	require.NoError(t, err)
	driver, err := mgpostgres.WithInstance(sqlDB, &mgpostgres.Config{})
	require.NoError(t, err)
	src, err := iofs.New(migrations.SQLFiles, "sql")
	require.NoError(t, err)
	m, err := migrate.NewWithInstance("iofs", src, "postgres", driver)
	require.NoError(t, err)

	// Step down 1 migration (reverts 0022), then step back up (re-applies 0022).
	require.NoError(t, m.Steps(-1), "0022 down migration must execute cleanly")
	require.NoError(t, m.Steps(1), "0022 up migration must re-apply cleanly")
}

func TestPostgres_EndToEndFISDynamicUOMBargaining(t *testing.T) {
	db := setupSQLMigratedPostgres(t)

	var adminRole, custRole domain.Role
	require.NoError(t, db.Where("name = ?", "Admin").First(&adminRole).Error)
	require.NoError(t, db.Where("name = ?", "Customer").First(&custRole).Error)

	admin := domain.User{Username: "e2e-admin", Email: "e2e-admin@ex.com", PhoneNumber: "555-9001", RoleID: adminRole.ID, IsActive: true}
	customer := domain.User{Username: "e2e-cust", Email: "e2e-cust@ex.com", PhoneNumber: "555-9002", RoleID: custRole.ID, IsActive: true}
	require.NoError(t, db.Create(&admin).Error)
	require.NoError(t, db.Create(&customer).Error)

	loc := domain.Location{Name: "Shop Floor"}
	cat := domain.Category{Name: "Hardware"}
	sup := domain.Supplier{Name: "Wire Mills"}
	require.NoError(t, db.Create(&loc).Error)
	require.NoError(t, db.Create(&cat).Error)
	sub := domain.SubCategory{Name: "Cables", CategoryID: cat.ID}
	require.NoError(t, db.Create(&sub).Error)
	require.NoError(t, db.Create(&sup).Error)

	meter, err := repository.UnitByCode(db, "meter")
	require.NoError(t, err)
	cm, err := repository.UnitByCode(db, "centimeter")
	require.NoError(t, err)
	coil, err := repository.UnitByCode(db, "coil")
	require.NoError(t, err)

	wire := domain.Product{
		SKU: "E2E-WIRE", Name: "4mm Copper Wire", CategoryID: cat.ID, SubCategoryID: &sub.ID, SupplierID: sup.ID,
		LocationID: loc.ID, PurchasePrice: 5.00, SellingPrice: 10.00,
		BaseUnitID: &meter.ID, AllowFractional: true, Status: "Active",
	}
	require.NoError(t, db.Create(&wire).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{ProductID: wire.ID, UnitID: coil.ID, Factor: 100, Price: 950, IsActive: true}).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{ProductID: wire.ID, UnitID: cm.ID, Factor: 0.01, Price: 0, IsActive: true}).Error)

	// 1. Receive PO of 300 m @ $5/m = $1,500 Inventory / $1,500 AP.
	poSvc := services.NewPurchaseOrderServiceWithUOM(db, nil, true)
	po, err := poSvc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: sup.ID, Status: "DRAFT", OrderDate: time.Now(), CreatedBy: admin.ID,
		PurchaseOrderItems: []domain.PurchaseOrderItem{
			{ProductID: wire.ID, OrderedQuantity: 300, UnitPrice: 5.00},
		},
	})
	require.NoError(t, err)
	_, err = poSvc.ApprovePurchaseOrder(fmt.Sprintf("%d", po.ID), admin.ID)
	require.NoError(t, err)
	_, err = poSvc.ReceivePurchaseOrder(context.Background(), fmt.Sprintf("%d", po.ID), admin.ID, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{PurchaseOrderItemID: po.PurchaseOrderItems[0].ID, ReceivedQuantity: 300, BatchNumber: "PO-W1"}})
	require.NoError(t, err)

	// 2. Sell 1 coil (100m, bargained from $950 down to $880) + 50 cm (0.50m @ $0.10/cm = $5) on CREDIT.
	settingsSvc := services.NewSettingsService(repository.NewSettingsRepository(db))
	salesSvc := services.NewSalesService(db, settingsSvc, nil)
	bargainedCoil := decimal.RequireFromString("880.00")
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{
			{
				ProductID:           wire.ID,
				Quantity:            1,
				UnitID:              &coil.ID,
				OverrideUnitPrice:   &bargainedCoil,
				OverrideReason:      "contractor price",
				SaveAsCustomerPrice: true,
			},
			{
				ProductID: wire.ID,
				Quantity:  50,
				UnitID:    &cm.ID,
			},
		},
		CustomerID:    &customer.ID,
		PaymentMethod: "credit",
	}, admin.ID))

	// 3. Customer pays $1,000 against $885 AR ($115 overpayment -> Customer Advances).
	arSvc := services.NewAccountsReceivableService(db)
	pmt, err := arSvc.RecordPayment(services.RecordPaymentRequest{
		CustomerID: customer.ID, Amount: 1000, Method: "cash",
	}, admin.ID)
	require.NoError(t, err)
	assert.True(t, pmt.UnappliedAmount.Equal(decimal.NewFromInt(115)))

	// 4. Verify ALL FIS invariants on real PostgreSQL!
	ledger := services.NewLedgerService(db)
	bs, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced, "Balance sheet MUST balance: Assets=%s L+E=%s", bs.Assets, bs.TotalLiabilitiesAndEquity)

	rows, err := ledger.TrialBalance(nil, nil)
	require.NoError(t, err)
	gl := map[string]decimal.Decimal{}
	for _, r := range rows {
		gl[r.Code] = r.Balance
	}

	subAR, err := arSvc.OutstandingByCustomer(customer.ID)
	require.NoError(t, err)
	assert.True(t, gl[domain.AccountCodeAccountsReceivable].Equal(subAR), "GL AR == Subledger AR")
	assert.True(t, gl[domain.AccountCodeCustomerAdvances].Equal(decimal.NewFromInt(115)), "Customer Advances == 115")

	apSvc := services.NewAccountsPayableService(db)
	subAP, err := apSvc.OutstandingBySupplier(sup.ID)
	require.NoError(t, err)
	assert.True(t, gl[domain.AccountCodeAccountsPayable].Equal(subAP), "GL AP == Subledger AP")

	// Physical batch inventory = (300 - 100.5) * $5 = 199.5 * 5 = $997.50 == GL 1200 Inventory!
	var batches []domain.Batch
	require.NoError(t, db.Where("product_id = ?", wire.ID).Find(&batches).Error)
	physInv := decimal.Zero
	for _, b := range batches {
		physInv = physInv.Add(decimal.NewFromFloat(b.Quantity).Mul(decimal.NewFromFloat(b.UnitCost)))
	}
	assert.True(t, physInv.Equal(decimal.RequireFromString("997.5")), "physical inventory expected 997.5, got %s", physInv)
	assert.True(t, gl[domain.AccountCodeInventory].Equal(physInv), "GL 1200 Inventory (%s) must equal physical batch valuation (%s)", gl[domain.AccountCodeInventory], physInv)
}

func TestPostgres_MicroUnitBatchPrecisionAndConcurrentRaces(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupSQLMigratedPostgres(t)

	var adminRole, staffRole domain.Role
	require.NoError(t, db.Where("name = ?", "Admin").First(&adminRole).Error)
	require.NoError(t, db.Where("name = ?", "Staff").First(&staffRole).Error)

	// Grant Staff only pos.price_override (NOT pos.price_override_below_cost) so approval codes are required.
	var pOverride domain.Permission
	require.NoError(t, db.Where("name = ?", "pos.price_override").First(&pOverride).Error)
	require.NoError(t, db.Model(&staffRole).Association("Permissions").Append(&pOverride))

	admin := domain.User{Username: "pg-race-admin", Email: "pg-race-admin@ex.com", PhoneNumber: "555-8101", RoleID: adminRole.ID, IsActive: true}
	cashier := domain.User{Username: "pg-race-cashier", Email: "pg-race-cashier@ex.com", PhoneNumber: "555-8102", RoleID: staffRole.ID, IsActive: true}
	require.NoError(t, db.Create(&admin).Error)
	require.NoError(t, db.Create(&cashier).Error)

	loc := domain.Location{Name: "Lab Store"}
	cat := domain.Category{Name: "Spices"}
	sup := domain.Supplier{Name: "Spice Co"}
	require.NoError(t, db.Create(&loc).Error)
	require.NoError(t, db.Create(&cat).Error)
	sub := domain.SubCategory{Name: "Saffron", CategoryID: cat.ID}
	require.NoError(t, db.Create(&sub).Error)
	require.NoError(t, db.Create(&sup).Error)

	kg, err := repository.UnitByCode(db, "kilogram")
	require.NoError(t, err)
	mg, err := repository.UnitByCode(db, "milligram")
	require.NoError(t, err)

	// 1. Micro-unit PostgreSQL persistence: selling 5 mg + 1001 mg from a 10 kg batch
	// MUST persist exact 9.998994 kg in batches.quantity (numeric(18,6), never rounded to 10.0000!).
	saffron := domain.Product{
		SKU: "PG-SAFFRON", Name: "Saffron", CategoryID: cat.ID, SubCategoryID: &sub.ID, SupplierID: sup.ID,
		LocationID: loc.ID, PurchasePrice: 1000.00, SellingPrice: 2000.00,
		BaseUnitID: &kg.ID, AllowFractional: true, Status: "Active",
	}
	require.NoError(t, db.Create(&saffron).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: saffron.ID, UnitID: mg.ID, Factor: 0.000001, Price: 0.0020, IsActive: true,
	}).Error)
	batch := domain.Batch{ProductID: saffron.ID, LocationID: loc.ID, BatchNumber: "SAF-1", Quantity: 10, UnitCost: 1000.00}
	require.NoError(t, db.Create(&batch).Error)

	settingsSvc := services.NewSettingsService(repository.NewSettingsRepository(db))
	salesSvc := services.NewSalesService(db, settingsSvc, nil)

	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		Items: []requests.CheckoutItem{
			{ProductID: saffron.ID, Quantity: 5, UnitID: &mg.ID},
			{ProductID: saffron.ID, Quantity: 1001, UnitID: &mg.ID},
		},
		PaymentMethod: "cash",
	}, admin.ID))

	var rawQty string
	require.NoError(t, db.Raw("SELECT quantity::text FROM batches WHERE id = ?", batch.ID).Scan(&rawQty).Error)
	gotQty, err := decimal.NewFromString(rawQty)
	require.NoError(t, err)
	assert.True(t, gotQty.Equal(decimal.RequireFromString("9.998994")), "PostgreSQL batches.quantity must preserve 6dp (9.998994), got %s", rawQty)

	// 2. Concurrent single-use manager approval code race on real PostgreSQL:
	// 6 goroutines race to use the same code -> EXACTLY 1 succeeds, 5 fail!
	drill := domain.Product{
		SKU: "PG-RACE-DRILL", Name: "Race Drill", CategoryID: cat.ID, SubCategoryID: &sub.ID, SupplierID: sup.ID,
		LocationID: loc.ID, PurchasePrice: 50, SellingPrice: 100, Status: "Active",
	}
	require.NoError(t, db.Create(&drill).Error)
	require.NoError(t, db.Create(&domain.Batch{ProductID: drill.ID, LocationID: loc.ID, BatchNumber: "RD-1", Quantity: 100, UnitCost: 50}).Error)

	p60 := decimal.RequireFromString("60.00")
	approval, err := salesSvc.CreatePriceOverrideApproval(context.Background(), admin.ID, drill.ID, nil, nil, p60, "one-time exception", 10*time.Minute)
	require.NoError(t, err)

	const racers = 6
	var wg sync.WaitGroup
	errs := make(chan error, racers)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- salesSvc.ProcessCheckout(requests.CheckoutRequest{
				Items: []requests.CheckoutItem{{
					ProductID:            drill.ID,
					Quantity:             1,
					OverrideUnitPrice:    &p60,
					OverrideReason:       "raced bargain",
					OverrideApprovalCode: approval.Code,
				}},
				PaymentMethod: "cash",
			}, cashier.ID)
		}()
	}
	wg.Wait()
	close(errs)

	successes := 0
	for e := range errs {
		if e == nil {
			successes++
		}
	}
	assert.Equal(t, 1, successes, "exactly 1 concurrent checkout may consume a single-use approval code")

	// 3. Concurrent RequestReturn race on the same order on real PostgreSQL:
	// 6 goroutines request a return simultaneously -> EXACTLY 1 pending return created!
	var raceOrder domain.Order
	require.NoError(t, db.Preload("OrderItems").Where("user_id = ?", cashier.ID).Last(&raceOrder).Error)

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

	retCodes := make(chan int, racers)
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			body, _ := json.Marshal(map[string]interface{}{
				"order_number": raceOrder.OrderNumber,
				"items": []map[string]interface{}{
					{"order_item_id": raceOrder.OrderItems[0].ID, "quantity": 1, "condition": "GOOD", "reason": "race test"},
				},
			})
			w := httptest.NewRecorder()
			req := httptest.NewRequest("POST", "/returns/request", bytes.NewBuffer(body))
			req.Header.Set("Content-Type", "application/json")
			r.ServeHTTP(w, req)
			retCodes <- w.Code
		}()
	}
	wg.Wait()
	close(retCodes)

	createdReturns := 0
	for code := range retCodes {
		if code == http.StatusCreated {
			createdReturns++
		}
	}
	assert.Equal(t, 1, createdReturns, "exactly 1 concurrent RequestReturn may succeed for an order")
}

func TestPostgres_RepeatingPOUnitCostZeroResidualGL(t *testing.T) {
	db := setupSQLMigratedPostgres(t)

	var adminRole domain.Role
	require.NoError(t, db.Where("name = ?", "Admin").First(&adminRole).Error)
	admin := domain.User{Username: "pg-zero-admin", Email: "pg-zero@ex.com", PhoneNumber: "555-8801", RoleID: adminRole.ID, IsActive: true}
	require.NoError(t, db.Create(&admin).Error)

	loc := domain.Location{Name: "PG Coil Depot"}
	cat := domain.Category{Name: "PG Electrical"}
	sup := domain.Supplier{Name: "PG Mill"}
	require.NoError(t, db.Create(&loc).Error)
	require.NoError(t, db.Create(&cat).Error)
	sub := domain.SubCategory{Name: "PG Coils", CategoryID: cat.ID}
	require.NoError(t, db.Create(&sub).Error)
	require.NoError(t, db.Create(&sup).Error)

	meter, err := repository.UnitByCode(db, "meter")
	require.NoError(t, err)
	cm, err := repository.UnitByCode(db, "centimeter")
	require.NoError(t, err)
	coil, err := repository.UnitByCode(db, "coil")
	require.NoError(t, err)

	wire := domain.Product{
		SKU: "PG-COIL-300", Name: "300m Coil", CategoryID: cat.ID, SubCategoryID: &sub.ID, SupplierID: sup.ID,
		LocationID: loc.ID, PurchasePrice: 0.3333, SellingPrice: 1.00,
		BaseUnitID: &meter.ID, AllowFractional: true, Status: "Active",
	}
	require.NoError(t, db.Create(&wire).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: wire.ID, UnitID: coil.ID, Factor: 300, PurchasePrice: 100.00, Price: 280.00, IsActive: true,
	}).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: wire.ID, UnitID: cm.ID, Factor: 0.01, Price: 0, IsActive: true,
	}).Error)

	// Receive 1 coil (300 m) @ $100.00 ($0.333333.../m).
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
	}{{PurchaseOrderItemID: po.PurchaseOrderItems[0].ID, ReceivedQuantity: 1, BatchNumber: "PG-300M-1"}})
	require.NoError(t, err)

	settingsSvc := services.NewSettingsService(repository.NewSettingsRepository(db))
	salesSvc := services.NewSalesService(db, settingsSvc, nil)

	// Deplete all 300 m across 4 fractional/mixed-UOM sales: 100 + 75.5 + (24.25 + 25cm) + 100 = 300 m.
	for _, items := range [][]requests.CheckoutItem{
		{{ProductID: wire.ID, Quantity: 100}},
		{{ProductID: wire.ID, Quantity: 75.5}},
		{{ProductID: wire.ID, Quantity: 24.25}, {ProductID: wire.ID, Quantity: 25, UnitID: &cm.ID}},
		{{ProductID: wire.ID, Quantity: 100}},
	} {
		require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
			Items: items, PaymentMethod: "cash",
		}, admin.ID))
	}

	ledger := services.NewLedgerService(db)
	rows, err := ledger.TrialBalance(nil, nil)
	require.NoError(t, err)
	gl := map[string]decimal.Decimal{}
	for _, r := range rows {
		gl[r.Code] = r.Balance
	}

	assert.True(t, gl[domain.AccountCodeInventory].IsZero(), "PG GL 1200 Inventory must be exactly 0.0000, got %s", gl[domain.AccountCodeInventory])
	assert.True(t, gl[domain.AccountCodeCOGS].Equal(decimal.NewFromInt(100)), "PG GL 5000 COGS must be exactly 100.0000, got %s", gl[domain.AccountCodeCOGS])

	// Verify exact line_cost was persisted in PostgreSQL numeric(19,4) across all 4 orders.
	var totalLineCost string
	require.NoError(t, db.Table("order_items").Select("COALESCE(SUM(line_cost), 0)").Row().Scan(&totalLineCost))
	assert.True(t, decimal.RequireFromString(totalLineCost).Equal(decimal.NewFromInt(100)),
		"PG SUM(order_items.line_cost) must equal 100.0000, got %s", totalLineCost)

	bs, err := ledger.BalanceSheet(nil, nil)
	require.NoError(t, err)
	assert.True(t, bs.Balanced)
}
