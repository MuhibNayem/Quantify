package repository

import (
	"inventory/backend/internal/domain"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

// chartOfAccounts is the default chart of accounts. Codes follow a simple
// convention: 1xxx assets, 2xxx liabilities, 3xxx equity, 4xxx revenue, 5xxx expenses.
var chartOfAccounts = []domain.Account{
	{Code: domain.AccountCodeCash, Name: "Cash", Type: domain.AccountAsset, Description: "Cash on hand and drawer", System: true, IsActive: true},
	{Code: domain.AccountCodeSafeCash, Name: "Safe Cash", Type: domain.AccountAsset, Description: "Back-office safe cash transferred from registers", System: true, IsActive: true},
	{Code: domain.AccountCodeBank, Name: "Bank Account", Type: domain.AccountAsset, Description: "Shop bank checking/settlement account", System: true, IsActive: true},
	{Code: domain.AccountCodeCardClearing, Name: "Card Clearing", Type: domain.AccountAsset, Description: "POS card terminal settlements pending bank deposit", System: true, IsActive: true},
	{Code: domain.AccountCodeMobileMoney, Name: "Mobile Money / bKash", Type: domain.AccountAsset, Description: "Mobile wallet settlements (bKash/Nagad/etc.)", System: true, IsActive: true},
	{Code: domain.AccountCodeAccountsReceivable, Name: "Accounts Receivable", Type: domain.AccountAsset, Description: "Money owed by customers (credit sales)", System: true, IsActive: true},
	{Code: domain.AccountCodeInventory, Name: "Inventory", Type: domain.AccountAsset, Description: "Value of stock on hand", System: true, IsActive: true},
	{Code: domain.AccountCodeVendorPrepayments, Name: "Vendor Prepayments", Type: domain.AccountAsset, Description: "Overpayments and advance credits with suppliers", System: true, IsActive: true},
	{Code: domain.AccountCodeInputVATReceivable, Name: "Input VAT Receivable", Type: domain.AccountAsset, Description: "Recoverable VAT/tax paid on supplier purchase orders", System: true, IsActive: true},
	{Code: domain.AccountCodeAccountsPayable, Name: "Accounts Payable", Type: domain.AccountLiability, Description: "Money owed to suppliers", System: true, IsActive: true},
	{Code: domain.AccountCodeSalesTaxPayable, Name: "Sales Tax Payable", Type: domain.AccountLiability, Description: "Tax collected at checkout and owed to the tax authority", System: true, IsActive: true},
	{Code: domain.AccountCodeCustomerAdvances, Name: "Customer Advances", Type: domain.AccountLiability, Description: "Overpayments and advance credits owed to customers", System: true, IsActive: true},
	{Code: domain.AccountCodeOwnerEquity, Name: "Owner's Equity", Type: domain.AccountEquity, Description: "Owner's stake in the business", System: true, IsActive: true},
	{Code: domain.AccountCodeOwnerDrawings, Name: "Owner's Drawings", Type: domain.AccountEquity, Description: "Owner cash or goods withdrawn for personal use", System: true, IsActive: true},
	{Code: domain.AccountCodeOpeningBalanceEquity, Name: "Opening Balance Equity", Type: domain.AccountEquity, Description: "Offsetting equity for initial cash, bank, and stock setup", System: true, IsActive: true},
	{Code: domain.AccountCodeRetainedEarnings, Name: "Retained Earnings", Type: domain.AccountEquity, Description: "Accumulated net income closed at fiscal year-end", System: true, IsActive: true},
	{Code: domain.AccountCodeSalesRevenue, Name: "Sales Revenue", Type: domain.AccountRevenue, Description: "Revenue from sales", System: true, IsActive: true},
	{Code: domain.AccountCodeSalesDiscounts, Name: "Sales Discounts", Type: domain.AccountRevenue, Description: "Manual and loyalty discounts given (contra-revenue)", System: true, IsActive: true},
	{Code: domain.AccountCodeSalesReturns, Name: "Sales Returns", Type: domain.AccountRevenue, Description: "Customer refunds (contra-revenue)", System: true, IsActive: true},
	{Code: domain.AccountCodeInventoryAdjustmentGain, Name: "Inventory Adjustment Gain", Type: domain.AccountRevenue, Description: "Gains from positive stock adjustments", System: true, IsActive: true},
	{Code: domain.AccountCodeCOGS, Name: "Cost of Goods Sold", Type: domain.AccountExpense, Description: "Direct cost of sold inventory", System: true, IsActive: true},
	{Code: domain.AccountCodeShrinkageExpense, Name: "Inventory Shrinkage", Type: domain.AccountExpense, Description: "Damage, loss, and write-off expense", System: true, IsActive: true},
	{Code: domain.AccountCodeCashOverShort, Name: "Cash Over/Short", Type: domain.AccountExpense, Description: "Cash drawer shift closing variances", System: true, IsActive: true},
	{Code: domain.AccountCodeBadDebtExpense, Name: "Bad Debt Expense", Type: domain.AccountExpense, Description: "Uncollectible customer receivables written off", System: true, IsActive: true},
	{Code: domain.AccountCodeMarketingExpense, Name: "Marketing & Samples", Type: domain.AccountExpense, Description: "Free promotional samples and giveaways", System: true, IsActive: true},
	{Code: domain.AccountCodeWarrantyExpense, Name: "Warranty Expense", Type: domain.AccountExpense, Description: "Replacement and repair cost of warranty claims borne by the shop", System: true, IsActive: true},
	{Code: domain.AccountCodeVendorClaimsReceivable, Name: "Vendor Warranty Claims Receivable", Type: domain.AccountAsset, Description: "Warranty replacements recoverable from suppliers or brands", System: true, IsActive: true},
	{Code: domain.AccountCodeRentExpense, Name: "Rent Expense", Type: domain.AccountExpense, Description: "Shop, warehouse, and stall rent", System: true, IsActive: true},
	{Code: domain.AccountCodeUtilitiesExpense, Name: "Utilities Expense", Type: domain.AccountExpense, Description: "Electricity, water, internet, and phone bills", System: true, IsActive: true},
	{Code: domain.AccountCodeSalariesExpense, Name: "Salaries & Wages", Type: domain.AccountExpense, Description: "Staff payroll and daily labor wages", System: true, IsActive: true},
	{Code: domain.AccountCodeTransportExpense, Name: "Transport & Delivery", Type: domain.AccountExpense, Description: "Local delivery, courier, and freight expenses", System: true, IsActive: true},
	{Code: domain.AccountCodeGeneralExpense, Name: "General Shop Expenses", Type: domain.AccountExpense, Description: "Supplies, tea/refreshments, repairs, and petty cash expenses", System: true, IsActive: true},
}

// SeedChartOfAccounts idempotently inserts the default chart of accounts.
func SeedChartOfAccounts(db *gorm.DB) error {
	for _, acc := range chartOfAccounts {
		a := acc
		if err := db.Where("code = ?", a.Code).
			Assign(domain.Account{Name: a.Name, Type: a.Type, Description: a.Description, System: a.System, IsActive: true}).
			FirstOrCreate(&a).Error; err != nil {
			return err
		}
	}
	logrus.WithField("accounts", len(chartOfAccounts)).Info("Seeded chart of accounts")
	return nil
}
