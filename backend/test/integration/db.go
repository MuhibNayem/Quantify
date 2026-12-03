//go:build integration

package integration

import (
	"context"
	"database/sql"
	"testing"
	"time"

	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
)

func SetupPostgres(t *testing.T) *gorm.DB {
	t.Helper()
	ctx := context.Background()
	pg, err := tcpostgres.RunContainer(ctx,
		tcpostgres.WithDatabase("test"),
		tcpostgres.WithPassword("test"),
		tcpostgres.WithUsername("test"),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pg.Terminate(ctx) })

	dsn, _ := pg.ConnectionString(ctx)
	for i := 0; i < 30; i++ {
		db, err := sql.Open("postgres", dsn)
		if err == nil && db.Ping() == nil {
			db.Close()
			break
		}
		time.Sleep(time.Second)
	}
	gdb, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return gdb
}

func Migrate(t *testing.T, db *gorm.DB) {
	t.Helper()
	err := db.AutoMigrate(
		&domain.User{},
		&domain.UnitDimension{},
		&domain.Unit{},
		&domain.Product{},
		&domain.ProductUnit{},
		&domain.Category{},
		&domain.SubCategory{},
		&domain.Supplier{},
		&domain.Location{},
		&domain.StockAdjustment{},
		&domain.Batch{},
		&domain.PurchaseOrder{},
		&domain.PurchaseOrderItem{},
		&domain.ReorderSuggestion{},
		&domain.DemandForecast{},
		&domain.Alert{},
		&domain.UserNotificationSettings{},
		&domain.ProductAlertSettings{},
		&domain.StockTransfer{},
		&domain.Transaction{},
		&domain.LoyaltyAccount{},
		&domain.TimeClock{},
		&domain.Job{},
		&domain.Notification{},
		&domain.AlertRoleSubscription{},
		&domain.UserNotificationSubscription{},
		&domain.GlobalSearchEntry{},
		&domain.SystemSetting{},
		&domain.Permission{},
		&domain.Role{},
		&domain.RolePermission{},
		&domain.Order{},
		&domain.OrderItem{},
		&domain.Return{},
		&domain.ReturnItem{},
		&domain.AuditLog{},
		&domain.CashDrawerSession{},
		&domain.CashDrop{},
		&domain.Promotion{},
		&domain.PurchaseReturn{},
		&domain.PurchaseReturnItem{},
		&domain.Account{},
		&domain.JournalEntry{},
		&domain.JournalLine{},
		&domain.AccountsReceivable{},
		&domain.Payment{},
		&domain.PaymentAllocation{},
		&domain.AccountsPayable{},
		&domain.SupplierPayment{},
		&domain.SupplierPaymentAllocation{},
		&domain.PriceBook{},
		&domain.PriceRule{},
		&domain.CustomerPriceBook{},
		&domain.CustomerPrice{},
		&domain.PriceOverrideApproval{},
		&domain.Stocktake{},
		&domain.StocktakeLine{},
		&domain.BatchSplit{},
		&domain.AccountingPeriod{},
	)
	if err != nil {
		t.Fatalf("auto-migrate failed: %v", err)
	}

	accounts := []domain.Account{
		{Code: domain.AccountCodeCash, Name: "Cash", Type: domain.AccountAsset, IsActive: true, System: true},
		{Code: domain.AccountCodeAccountsReceivable, Name: "Accounts Receivable", Type: domain.AccountAsset, IsActive: true, System: true},
		{Code: domain.AccountCodeInventory, Name: "Inventory", Type: domain.AccountAsset, IsActive: true, System: true},
		{Code: domain.AccountCodeVendorPrepayments, Name: "Vendor Prepayments", Type: domain.AccountAsset, IsActive: true, System: true},
		{Code: domain.AccountCodeAccountsPayable, Name: "Accounts Payable", Type: domain.AccountLiability, IsActive: true, System: true},
		{Code: domain.AccountCodeSalesTaxPayable, Name: "Sales Tax Payable", Type: domain.AccountLiability, IsActive: true, System: true},
		{Code: domain.AccountCodeCustomerAdvances, Name: "Customer Advances", Type: domain.AccountLiability, IsActive: true, System: true},
		{Code: domain.AccountCodeSalesRevenue, Name: "Sales Revenue", Type: domain.AccountRevenue, IsActive: true, System: true},
		{Code: domain.AccountCodeSalesDiscounts, Name: "Sales Discounts", Type: domain.AccountRevenue, IsActive: true, System: true},
		{Code: domain.AccountCodeSalesReturns, Name: "Sales Returns", Type: domain.AccountRevenue, IsActive: true, System: true},
		{Code: domain.AccountCodeInventoryAdjustmentGain, Name: "Inventory Adjustment Gain", Type: domain.AccountRevenue, IsActive: true, System: true},
		{Code: domain.AccountCodeCOGS, Name: "Cost of Goods Sold", Type: domain.AccountExpense, IsActive: true, System: true},
		{Code: domain.AccountCodeShrinkageExpense, Name: "Shrinkage Expense", Type: domain.AccountExpense, IsActive: true, System: true},
	}
	if err := db.Create(&accounts).Error; err != nil {
		t.Fatalf("seed ledger accounts failed: %v", err)
	}
}
