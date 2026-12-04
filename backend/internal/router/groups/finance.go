package groups

import (
	"inventory/backend/internal/app"
	"inventory/backend/internal/handlers"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/repository"

	"github.com/gin-gonic/gin"
)

func RegisterFinance(rg *gin.RouterGroup, c *app.Container, roleRepo repository.RoleRepository) {
	financeHandler := handlers.NewFinanceHandler(c.DB)

	finance := rg.Group("/finance")
	{
		finance.GET("/trial-balance", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.GetTrialBalance)
		finance.GET("/income-statement", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.GetIncomeStatement)
		finance.GET("/balance-sheet", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.GetBalanceSheet)
		finance.GET("/ar-aging", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.GetARAging)
		finance.GET("/receivables", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.GetOutstandingAR)
		finance.POST("/receivables/:id/write-off", middleware.RequirePermission(roleRepo, "finance.manage"), financeHandler.WriteOffBadDebt)
		finance.POST("/payments", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.RecordPayment)
		finance.GET("/advances", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.GetCustomerAdvanceBalance)
		finance.POST("/advances/apply", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.ApplyAdvanceToAR)
		finance.GET("/ap-aging", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.GetAPAging)
		finance.GET("/payables", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.GetOutstandingAP)
		finance.POST("/supplier-payments", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.RecordSupplierPayment)

		finance.GET("/accounts", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.ListAccounts)
		finance.POST("/accounts", middleware.RequirePermission(roleRepo, "finance.manage"), financeHandler.CreateAccount)
		finance.PUT("/accounts/:id", middleware.RequirePermission(roleRepo, "finance.manage"), financeHandler.UpdateAccount)
		finance.DELETE("/accounts/:id", middleware.RequirePermission(roleRepo, "finance.manage"), financeHandler.DeleteAccount)

		finance.GET("/periods", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.ListAccountingPeriods)
		finance.POST("/periods", middleware.RequirePermission(roleRepo, "finance.manage"), financeHandler.CreateAccountingPeriod)
		finance.POST("/periods/:id/close", middleware.RequirePermission(roleRepo, "finance.manage"), financeHandler.CloseAccountingPeriod)
		finance.POST("/periods/:id/close-year", middleware.RequirePermission(roleRepo, "finance.manage"), financeHandler.CloseFiscalYear)
		finance.POST("/periods/:id/reopen", middleware.RequirePermission(roleRepo, "finance.manage"), financeHandler.ReopenAccountingPeriod)

		finance.GET("/journal-entries", middleware.RequirePermission(roleRepo, "reports.financial"), financeHandler.ListJournalEntries)
		finance.POST("/journal-entries", middleware.RequirePermission(roleRepo, "finance.manage"), financeHandler.PostManualJournal)
		finance.POST("/journal-entries/:id/reverse", middleware.RequirePermission(roleRepo, "finance.manage"), financeHandler.ReverseJournalEntry)
		finance.POST("/opening-balances", middleware.RequirePermission(roleRepo, "finance.manage"), financeHandler.PostOpeningBalances)

		finance.GET("/expenses", middleware.RequirePermission(roleRepo, "expenses.read"), financeHandler.ListExpenses)
		finance.POST("/expenses", middleware.RequirePermission(roleRepo, "expenses.write"), financeHandler.CreateExpense)
		finance.POST("/expenses/:id/void", middleware.RequirePermission(roleRepo, "expenses.write"), financeHandler.VoidExpense)

		finance.GET("/tax-classes", middleware.RequirePermission(roleRepo, "products.read"), financeHandler.ListTaxClasses)
		finance.POST("/tax-classes", middleware.RequirePermission(roleRepo, "tax.manage"), financeHandler.CreateTaxClass)
		finance.PUT("/tax-classes/:id", middleware.RequirePermission(roleRepo, "tax.manage"), financeHandler.UpdateTaxClass)
		finance.DELETE("/tax-classes/:id", middleware.RequirePermission(roleRepo, "tax.manage"), financeHandler.DeleteTaxClass)
	}
}
