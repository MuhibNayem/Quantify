package repository

import (
	"fmt"
	"time"

	"github.com/sirupsen/logrus"

	"gorm.io/driver/postgres"

	"gorm.io/gorm"

	"inventory/backend/internal/config"

	"inventory/backend/internal/domain"
)

var db *gorm.DB

// DB returns the package-level DB handle. Prefer injecting *gorm.DB via Container.
func DB() *gorm.DB { return db }

// SetDB replaces the package-level DB handle (for tests).
func SetDB(database *gorm.DB) { db = database }

// InitDBFromDSN opens a GORM connection from a pre-built DSN string. Used
// by the `-migrate` mode of cmd/server (one-shot migration runner) and
// by tests. Fatal-exits on connection failure (same contract as InitDB).
func InitDBFromDSN(dsn string) {
	opened, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		logrus.Fatalf("Failed to connect to database: %v", err)
	}
	db = opened
	configurePool(db, 10, 2, 30*time.Minute, 5*time.Minute)
	logrus.Info("Database connection established")
}

func configurePool(database *gorm.DB, maxOpen, maxIdle int, lifetime, idleTime time.Duration) {
	sqlDB, err := database.DB()
	if err != nil {
		logrus.WithError(err).Warn("Could not configure database pool")
		return
	}
	if maxOpen > 0 {
		sqlDB.SetMaxOpenConns(maxOpen)
	}
	if maxIdle > 0 {
		sqlDB.SetMaxIdleConns(maxIdle)
	}
	if lifetime > 0 {
		sqlDB.SetConnMaxLifetime(lifetime)
	}
	if idleTime > 0 {
		sqlDB.SetConnMaxIdleTime(idleTime)
	}
	logrus.WithFields(logrus.Fields{
		"max_open": maxOpen, "max_idle": maxIdle,
		"max_lifetime": lifetime.String(), "max_idle_time": idleTime.String(),
	}).Info("Database connection pool configured")
}

func InitDB(cfg *config.Config) {

	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s sslmode=disable",

		cfg.DBHost,

		cfg.DBUser,

		cfg.DBPassword,

		cfg.DBName,

		cfg.DBPort,
	)

	var err error

	db, err = gorm.Open(postgres.Open(dsn), &gorm.Config{})

	if err != nil {

		logrus.Fatalf("Failed to connect to database: %v", err)

	}

	logrus.Info("Database connection established")
	configurePool(db, cfg.DBMaxOpenConns, cfg.DBMaxIdleConns, cfg.DBConnMaxLifetime, cfg.DBConnMaxIdleTime)

	// AutoMigrate is now run AFTER the embedded SQL migrations
	// (see internal/bootstrap/app.go). The SQL migrations are the
	// source of truth for schema and seed data. AutoMigrate is a
	// safety net for any tables the GORM models describe but the
	// SQL migrations don't yet cover.
	ensureBarcodeUniqueIndex()

	ensureDefaultAlertSubscriptions()

}

// RunAutoMigrate applies GORM's AutoMigrate for all domain models.
// Called by the bootstrap after the embedded SQL migrations have
// already created the tables, so this is purely a no-op for the
// tables SQL has covered and only adds any GORM-only models.
func RunAutoMigrate() {
	if db == nil {
		logrus.Warn("RunAutoMigrate called before database was initialized")
		return
	}
	if err := db.Error; err != nil {
		logrus.Warnf("RunAutoMigrate skipped: %v", err)
		return
	}
	AutoMigrate()
}

func AutoMigrate() {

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
		&domain.RolePermission{},
		&domain.Order{},
		&domain.OrderItem{},
		&domain.OrderPayment{},
		&domain.Return{},
		&domain.ReturnItem{},
		&domain.AuditLog{},
		&domain.CashDrawerSession{},
		&domain.CashDrop{},
		&domain.Promotion{},
		&domain.CategoryMapping{},
		&domain.BarcodeLookupCache{},
		&domain.OrderItemBatch{},
		&domain.ProductSupplier{},
		&domain.ProductSerial{},
		&domain.Warranty{},
		&domain.WarrantyClaim{},
		&domain.WarrantyClaimEvent{},
		&domain.PeriodicReport{},
		&domain.PurchaseReturn{},
		&domain.PurchaseReturnItem{},
		&domain.Account{},
		&domain.JournalEntry{},
		&domain.JournalLine{},
		&domain.Expense{},
		&domain.TaxClass{},
		&domain.AccountsReceivable{},
		&domain.CustomerAdvanceApplication{},
		&domain.Payment{},
		&domain.PaymentAllocation{},
		&domain.AccountsPayable{},
		&domain.SupplierPayment{},
		&domain.SupplierPaymentAllocation{},
		&domain.PriceOverrideApproval{},
	)

	if err != nil {

		logrus.Fatalf("Database schema auto-migration failed: %v", err)

	}

	logrus.Info("Database schema auto-migrated")

	// Fix schema first (drop legacy columns) before seeding
	fixRolePermissionsSchema()
	seedData()
}

func fixRolePermissionsSchema() {
	if db == nil {
		return
	}
	// The role_permissions table might have a legacy 'role' column from previous migrations.
	// This column has a NOT NULL constraint which breaks inserts since we now use foreign keys.
	// We safely drop it if it exists.
	query := `ALTER TABLE role_permissions DROP COLUMN IF EXISTS role;`
	if err := db.Exec(query).Error; err != nil {
		logrus.Warnf("Failed to drop legacy 'role' column from role_permissions (this is expected if table doesn't exist yet): %v", err)
	}
}

func seedData() {
	// Seeding moved to internal/migrations/sql/0002_seed.up.sql
	// (auto-applied on backend boot by internal/migrations/runner.go).
	// permMap := seedPermissions()
	// seedRoles(permMap)
	// seedSettings()
	// logrus.Info("System Data (Roles, Permissions, Settings) seeded")

	// Universal unit catalog is reference data with base-unit wiring logic,
	// so it's seeded in Go (idempotent). Safe on every boot.
	if err := SeedUnits(db); err != nil {
		logrus.Warnf("Failed to seed unit catalog: %v", err)
	}

	// Chart of accounts for the double-entry ledger (idempotent).
	if err := SeedChartOfAccounts(db); err != nil {
		logrus.Warnf("Failed to seed chart of accounts: %v", err)
	}
}

func seedPermissions() map[string]domain.Permission {
	permissions := []domain.Permission{
		// Inventory - Products
		{Name: "products.read", Group: "Product Management", Description: "View products"},
		{Name: "products.write", Group: "Product Management", Description: "Create/Edit products"},
		{Name: "products.delete", Group: "Product Management", Description: "Delete products"},
		// Inventory - Categories
		{Name: "categories.read", Group: "Product Management", Description: "View categories"},
		{Name: "categories.write", Group: "Product Management", Description: "Manage categories"},
		// Inventory - Locations
		{Name: "locations.read", Group: "Inventory", Description: "View locations"},
		{Name: "locations.write", Group: "Inventory", Description: "Manage locations"},
		// Suppliers
		{Name: "suppliers.read", Group: "Inventory", Description: "View suppliers"},
		{Name: "suppliers.write", Group: "Inventory", Description: "Manage suppliers"},
		// Barcode
		{Name: "barcode.read", Group: "Inventory", Description: "Lookup barcodes"},
		// Replenishment
		{Name: "replenishment.read", Group: "Inventory", Description: "View forecasts/suggestions"},
		{Name: "replenishment.write", Group: "Inventory", Description: "Generate forecasts and manage POs"},
		// CRM
		{Name: "customers.read", Group: "CRM", Description: "View customers"},
		{Name: "customers.write", Group: "CRM", Description: "Manage customers"},
		{Name: "loyalty.read", Group: "CRM", Description: "View loyalty info"},
		{Name: "loyalty.write", Group: "CRM", Description: "Manage loyalty points"},
		// POS / Sales
		{Name: "pos.access", Group: "POS", Description: "Access Point of Sale terminal"},
		{Name: "pos.discount", Group: "POS", Description: "Apply manual discounts at checkout"},
		{Name: "pos.price_override", Group: "POS", Description: "Override unit price on individual POS cart lines within policy guardrails"},
		{Name: "pos.price_override_below_cost", Group: "POS", Description: "Approve or apply POS line price overrides below cost or margin floor"},
		{Name: "pricing.read", Group: "Pricing", Description: "View price books and commercial prices"},
		{Name: "pricing.write", Group: "Pricing", Description: "Manage price books and customer pricing"},
		{Name: "orders.read", Group: "Orders", Description: "View order history"},
		{Name: "orders.manage", Group: "Orders", Description: "Manage orders"},
		// Returns
		{Name: "returns.request", Group: "POS", Description: "Request a return"},
		{Name: "returns.manage", Group: "POS", Description: "Approve/Reject returns"},
		// Reports
		{Name: "reports.sales", Group: "Reports", Description: "View sales reports"},
		{Name: "reports.inventory", Group: "Reports", Description: "View inventory reports"},
		{Name: "reports.financial", Group: "Reports", Description: "View financial reports"},
		{Name: "finance.manage", Group: "Finance", Description: "Close/reopen accounting periods and post manual journal entries"},
		{Name: "expenses.read", Group: "Finance", Description: "View shop operating expenses"},
		{Name: "expenses.write", Group: "Finance", Description: "Record and void shop operating expenses"},
		{Name: "tax.manage", Group: "Finance", Description: "Create and manage product tax classes"},
		// Bulk Operations
		{Name: "bulk.import", Group: "System", Description: "Import data in bulk"},
		{Name: "bulk.export", Group: "System", Description: "Export data in bulk"},
		// Settings & Access
		{Name: "settings.view", Group: "Settings", Description: "View system settings"},
		{Name: "settings.manage", Group: "Settings", Description: "Edit system settings"},
		{Name: "users.view", Group: "Access Control", Description: "View users"},
		{Name: "users.manage", Group: "Access Control", Description: "Manage users"},
		{Name: "roles.view", Group: "Access Control", Description: "View roles"},
		{Name: "roles.manage", Group: "Access Control", Description: "Manage roles"},
		// Alerts
		{Name: "alerts.view", Group: "Inventory", Description: "View alerts"},
		{Name: "alerts.manage", Group: "Inventory", Description: "Resolve alerts"},
		// Dashboard
		{Name: "dashboard.view", Group: "System", Description: "View dashboard overview"},
		// Module Access
		{Name: "inventory.view", Group: "Inventory", Description: "View inventory module"},
		{Name: "inventory.read", Group: "Inventory", Description: "Read inventory data"},
		{Name: "inventory.write", Group: "Inventory", Description: "Modify inventory data"},
		{Name: "crm.view", Group: "CRM", Description: "View CRM module"},
		{Name: "crm.read", Group: "CRM", Description: "Read CRM data"},
		{Name: "crm.write", Group: "CRM", Description: "Modify CRM data"},
		{Name: "pos.view", Group: "POS", Description: "View POS module"},
		{Name: "reports.view", Group: "Reports", Description: "View reports"},
		// Notifications
		{Name: "notifications.read", Group: "System", Description: "View consolidated notifications"},
		{Name: "notifications.write", Group: "System", Description: "Mark notifications as read/unread"},
	}

	permMap := make(map[string]domain.Permission)
	for _, p := range permissions {
		db.FirstOrCreate(&p, domain.Permission{Name: p.Name})
		permMap[p.Name] = p
	}
	return permMap
}

func seedRoles(permMap map[string]domain.Permission) {
	roles := []domain.Role{
		{Name: "Admin", Description: "Full system access", IsSystem: true},
		{Name: "Manager", Description: "Store management access", IsSystem: true},
		{Name: "Staff", Description: "Standard employee access", IsSystem: true},
		{Name: "Customer", Description: "Customer portal access", IsSystem: true},
	}

	for _, r := range roles {
		var role domain.Role
		if err := db.FirstOrCreate(&role, domain.Role{Name: r.Name}).Error; err != nil {
			logrus.Errorf("Failed to seed role %s: %v", r.Name, err)
			continue
		}

		// Assign Default Permissions
		var permsToAssign []domain.Permission
		switch r.Name {
		case "Admin":
			// Admin gets ALL permissions
			for _, p := range permMap {
				permsToAssign = append(permsToAssign, p)
			}
		case "Manager":
			permsToAssign = append(permsToAssign,
				permMap["products.read"], permMap["products.write"], permMap["products.delete"],
				permMap["categories.read"], permMap["categories.write"],
				permMap["locations.read"], permMap["locations.write"],
				permMap["suppliers.read"], permMap["suppliers.write"],
				permMap["barcode.read"],
				permMap["replenishment.read"], permMap["replenishment.write"],
				permMap["customers.read"], permMap["customers.write"],
				permMap["loyalty.read"], permMap["loyalty.write"],
				permMap["pos.access"], permMap["pos.discount"],
				permMap["pos.price_override"], permMap["pos.price_override_below_cost"],
				permMap["pricing.read"], permMap["pricing.write"],
				permMap["orders.read"], permMap["orders.manage"],
				permMap["returns.request"], permMap["returns.manage"],
				permMap["reports.sales"], permMap["reports.inventory"], permMap["reports.financial"],
				permMap["finance.manage"], permMap["expenses.read"], permMap["expenses.write"], permMap["tax.manage"],
				permMap["alerts.view"], permMap["alerts.manage"],
				permMap["bulk.import"], permMap["bulk.export"],
				permMap["users.view"], permMap["users.manage"],
				permMap["settings.view"],
				permMap["dashboard.view"],
				permMap["inventory.view"], permMap["inventory.read"], permMap["inventory.write"],
				permMap["crm.view"], permMap["pos.view"],
				permMap["notifications.read"], permMap["notifications.write"],
			)
		case "Staff":
			permsToAssign = append(permsToAssign,
				permMap["products.read"],
				permMap["categories.read"],
				permMap["locations.read"],
				permMap["suppliers.read"],
				permMap["barcode.read"],
				permMap["customers.read"],
				permMap["pos.access"],
				permMap["orders.read"],
				permMap["returns.request"],
				permMap["alerts.view"],
				permMap["dashboard.view"],
				permMap["inventory.view"], permMap["crm.view"], permMap["pos.view"],
				permMap["notifications.read"], permMap["notifications.write"],
			)
		}

		if len(permsToAssign) > 0 {
			if err := db.Model(&role).Association("Permissions").Replace(permsToAssign); err != nil {
				logrus.Errorf("Failed to assign permissions to role %s: %v", r.Name, err)
			}
		}
	}
}

func seedSettings() {
	settings := []domain.SystemSetting{
		{Key: "business_name", Value: "Quantify Business", Group: "General", Type: "string"},
		{Key: "currency_symbol", Value: "$", Group: "General", Type: "string"},
		{Key: "currency_code", Value: "USD", Group: "General", Type: "string", Description: "ISO 4217 Currency Code"},
		{Key: "timezone", Value: "UTC", Group: "General", Type: "string"},
		{Key: "locale", Value: "en-US", Group: "General", Type: "string", Description: "System Locale (e.g., en-US, bn-BD)"},
		{Key: "return_window_days", Value: "30", Group: "Policy", Type: "number", Description: "Number of days allowing returns after purchase"},
		{Key: "sales_trends_cache_ttl", Value: "5m", Group: "System", Type: "string", Description: "Cache TTL for sales trends report"},
		// Loyalty Settings
		{Key: "loyalty_points_earning_rate", Value: "1", Group: "Loyalty", Type: "number", Description: "Points earned per currency unit spent"},
		{Key: "loyalty_points_redemption_rate", Value: "0.01", Group: "Loyalty", Type: "number", Description: "Currency value of 1 point"},
		{Key: "loyalty_tier_silver", Value: "500", Group: "Loyalty", Type: "number", Description: "Points required for Silver tier"},
		{Key: "loyalty_tier_gold", Value: "2500", Group: "Loyalty", Type: "number", Description: "Points required for Gold tier"},
		{Key: "loyalty_tier_platinum", Value: "10000", Group: "Loyalty", Type: "number", Description: "Points required for Platinum tier"},
		// Tax Settings
		{Key: "tax_rate_percentage", Value: "0", Group: "Financial", Type: "number", Description: "Default tax rate percentage"},
		// Manual Discount Policy (admin opt-in)
		{Key: "manual_discount_enabled", Value: "false", Group: "Policy", Type: "boolean", Description: "Allow employees to apply manual discounts at checkout"},
		{Key: "manual_discount_max_percent", Value: "10", Group: "Policy", Type: "number", Description: "Maximum percentage discount an employee may apply"},
		{Key: "manual_discount_max_amount", Value: "0", Group: "Policy", Type: "number", Description: "Maximum fixed-amount discount (0 = capped by manual_discount_max_percent)"},
		{Key: "manual_discount_require_reason", Value: "true", Group: "Policy", Type: "boolean", Description: "Require a reason note for manual discounts"},
		// Per-line Price Override / Bargaining Policy
		{Key: "price_override_enabled", Value: "true", Group: "Policy", Type: "boolean", Description: "Allow authorized staff to negotiate custom per-line prices at POS"},
		{Key: "price_override_require_reason", Value: "true", Group: "Policy", Type: "boolean", Description: "Require a reason when overriding a line item price at POS"},
		{Key: "price_override_max_discount_percent", Value: "25", Group: "Policy", Type: "number", Description: "Maximum percent below catalog price a cashier may negotiate without manager approval"},
		{Key: "price_override_min_margin_percent", Value: "0", Group: "Policy", Type: "number", Description: "Minimum gross margin percent above cost required without manager approval"},
		{Key: "price_override_allow_below_cost", Value: "false", Group: "Policy", Type: "boolean", Description: "Allow managers with below-cost permission to approve sales below landed batch cost"},
	}

	for _, s := range settings {
		var count int64
		db.Model(&domain.SystemSetting{}).Where("key = ?", s.Key).Count(&count)
		if count == 0 {
			if err := db.Create(&s).Error; err != nil {
				logrus.Errorf("Failed to seed setting %s: %v", s.Key, err)
			} else {
				logrus.Infof("Seeded setting: %s", s.Key)
			}
		}
	}
}

func ensureDefaultAlertSubscriptions() {

	defaultTypes := []string{"LOW_STOCK", "OUT_OF_STOCK", "OVERSTOCK", "EXPIRY_ALERT"}

	for _, alertType := range defaultTypes {

		var count int64

		if err := db.Model(&domain.AlertRoleSubscription{}).
			Where("alert_type = ? AND role = ?", alertType, "Admin").
			Count(&count).Error; err != nil {

			logrus.Errorf("Failed to check default alert subscription for %s: %v", alertType, err)

			continue

		}

		if count == 0 {

			subscription := domain.AlertRoleSubscription{

				AlertType: alertType,

				Role: "Admin",
			}

			if err := db.Create(&subscription).Error; err != nil {

				logrus.Errorf("Failed to seed default alert subscription for %s: %v", alertType, err)

			} else {

				logrus.Infof("Seeded default alert subscription %s -> Admin", alertType)

			}

		}

	}

}

func ensureBarcodeUniqueIndex() {
	if db == nil {
		return
	}

	dropConstraint := `
DO $$
BEGIN
	IF EXISTS (
		SELECT 1
		FROM pg_constraint
		WHERE conname = 'products_barcode_upc_key'
	) THEN
		ALTER TABLE products DROP CONSTRAINT products_barcode_upc_key;
	END IF;
END $$;
`
	if err := db.Exec(dropConstraint).Error; err != nil {
		logrus.Errorf("Failed to drop legacy barcode constraint: %v", err)
	}

	createPartialIndex := `
CREATE UNIQUE INDEX IF NOT EXISTS idx_products_barcode_upc_not_null
ON products (barcode_upc)
WHERE barcode_upc IS NOT NULL AND barcode_upc <> '';
`
	if err := db.Exec(createPartialIndex).Error; err != nil {
		logrus.Errorf("Failed to ensure partial barcode index: %v", err)
	}
}

// CloseDB closes the database connection.

func CloseDB() {

	sqlDB, err := db.DB()

	if err != nil {

		logrus.Errorf("Error getting underlying DB: %v", err)

		return

	}

	if err := sqlDB.Close(); err != nil {

		logrus.Errorf("Error closing database connection: %v", err)

	}

	logrus.Info("Database connection closed")

}
