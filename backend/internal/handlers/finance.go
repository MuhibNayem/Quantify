package handlers

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/services"
)

// FinanceHandler exposes the general ledger and accounts-receivable endpoints:
// trial balance, income statement, balance sheet, AR aging, outstanding AR, and
// payment receipt.
type FinanceHandler struct {
	Ledger     services.Ledger
	AR         services.AccountsReceivable
	AP         services.AccountsPayable
	Periods    *services.AccountingPeriodService
	Accounts   *services.ChartOfAccountsService
	Expenses   *services.ExpenseService
	TaxClasses *services.TaxClassService
	DB         *gorm.DB
}

func NewFinanceHandler(db *gorm.DB) *FinanceHandler {
	return &FinanceHandler{
		Ledger:     services.NewLedgerService(db),
		AR:         services.NewAccountsReceivableService(db),
		AP:         services.NewAccountsPayableService(db),
		Periods:    services.NewAccountingPeriodService(db),
		Accounts:   services.NewChartOfAccountsService(db),
		Expenses:   services.NewExpenseService(db),
		TaxClasses: services.NewTaxClassService(db),
		DB:         db,
	}
}

func parseDateParam(raw string, endOfDay bool) *time.Time {
	if raw == "" {
		return nil
	}
	if t, err := time.Parse(time.RFC3339, raw); err == nil {
		return &t
	}
	if t, err := time.Parse("2006-01-02", raw); err == nil {
		if endOfDay {
			t = t.Add(24*time.Hour - time.Nanosecond)
		}
		return &t
	}
	return nil
}

func parseRange(c *gin.Context) (*time.Time, *time.Time) {
	from := parseDateParam(c.Query("from"), false)
	to := parseDateParam(c.Query("to"), true)
	return from, to
}

// GetTrialBalance godoc
// @Summary      General ledger trial balance
// @Tags         finance
// @Produce      json
// @Param        from query string false "from date (RFC3339)"
// @Param        to query string false "to date (RFC3339)"
// @Success      200 {array} services.TrialBalanceRow
// @Security     BearerAuth
// @Router       /finance/trial-balance [get]
func (h *FinanceHandler) GetTrialBalance(c *gin.Context) {
	from, to := parseRange(c)
	rows, err := h.Ledger.TrialBalance(from, to)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"rows": rows})
}

// GetIncomeStatement godoc
// @Summary      Income statement (P&L)
// @Tags         finance
// @Produce      json
// @Success      200 {object} services.IncomeStatement
// @Security     BearerAuth
// @Router       /finance/income-statement [get]
func (h *FinanceHandler) GetIncomeStatement(c *gin.Context) {
	from, to := parseRange(c)
	stmt, err := h.Ledger.IncomeStatement(from, to)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, stmt)
}

// GetBalanceSheet godoc
// @Summary      Balance sheet
// @Tags         finance
// @Produce      json
// @Success      200 {object} services.BalanceSheet
// @Security     BearerAuth
// @Router       /finance/balance-sheet [get]
func (h *FinanceHandler) GetBalanceSheet(c *gin.Context) {
	asOf := parseDateParam(c.Query("asOf"), true)
	if asOf == nil {
		asOf = parseDateParam(c.Query("to"), true)
	}
	bs, err := h.Ledger.BalanceSheet(nil, asOf)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, bs)
}

// GetARAging godoc
// @Summary      Accounts receivable aging report
// @Tags         finance
// @Produce      json
// @Success      200 {array} services.ARAgingBucket
// @Security     BearerAuth
// @Router       /finance/ar-aging [get]
func (h *FinanceHandler) GetARAging(c *gin.Context) {
	buckets, err := h.AR.ARAgingReport()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"buckets": buckets})
}

// GetOutstandingAR godoc
// @Summary      List outstanding (unpaid) receivables
// @Tags         finance
// @Produce      json
// @Param        customerId query int false "filter by customer"
// @Success      200 {array} domain.AccountsReceivable
// @Security     BearerAuth
// @Router       /finance/receivables [get]
func (h *FinanceHandler) GetOutstandingAR(c *gin.Context) {
	var customerID *uint
	if v := c.Query("customerId"); v != "" {
		if id, err := strconv.ParseUint(v, 10, 64); err == nil {
			uid := uint(id)
			customerID = &uid
		}
	}
	var ars []domain.AccountsReceivable
	var err error
	if c.Query("includePaid") == "true" {
		ars, err = h.AR.ListAll(customerID)
	} else {
		ars, err = h.AR.ListOutstanding(customerID)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"receivables": ars})
}

// RecordPaymentRequest is the body for recording a customer payment.
type RecordPaymentRequest struct {
	CustomerID  uint                              `json:"customerId" binding:"required"`
	Amount      float64                           `json:"amount" binding:"required,gt=0"`
	Method      string                            `json:"method" binding:"required"`
	Notes       string                            `json:"notes"`
	Allocations []services.PaymentAllocationInput `json:"allocations"`
}

// RecordPayment godoc
// @Summary      Record a customer payment against receivables
// @Tags         finance
// @Accept       json
// @Produce      json
// @Param        request body RecordPaymentRequest true "payment"
// @Success      201 {object} domain.Payment
// @Security     BearerAuth
// @Router       /finance/payments [post]
func (h *FinanceHandler) RecordPayment(c *gin.Context) {
	var req RecordPaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	userID := c.GetUint("user_id")
	payment, err := h.AR.RecordPayment(services.RecordPaymentRequest{
		CustomerID:  req.CustomerID,
		Amount:      req.Amount,
		Method:      req.Method,
		Notes:       req.Notes,
		Allocations: req.Allocations,
	}, userID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, payment)
}

// GetAPAging godoc
// @Summary      Accounts payable aging report
// @Tags         finance
// @Produce      json
// @Success      200 {array} services.APAgingBucket
// @Security     BearerAuth
// @Router       /finance/ap-aging [get]
func (h *FinanceHandler) GetAPAging(c *gin.Context) {
	buckets, err := h.AP.APAgingReport()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"buckets": buckets})
}

// GetOutstandingAP godoc
// @Summary      List outstanding (unpaid) payables to suppliers
// @Tags         finance
// @Produce      json
// @Param        supplierId query int false "filter by supplier"
// @Success      200 {array} domain.AccountsPayable
// @Security     BearerAuth
// @Router       /finance/payables [get]
func (h *FinanceHandler) GetOutstandingAP(c *gin.Context) {
	var supplierID *uint
	if v := c.Query("supplierId"); v != "" {
		if id, err := strconv.ParseUint(v, 10, 64); err == nil {
			uid := uint(id)
			supplierID = &uid
		}
	}
	var aps []domain.AccountsPayable
	var err error
	if c.Query("includePaid") == "true" {
		aps, err = h.AP.ListAll(supplierID)
	} else {
		aps, err = h.AP.ListOutstanding(supplierID)
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"payables": aps})
}

// RecordSupplierPaymentRequest is the body for recording a payment to a supplier.
type RecordSupplierPaymentRequest struct {
	SupplierID  uint                                      `json:"supplierId" binding:"required"`
	Amount      float64                                   `json:"amount" binding:"required,gt=0"`
	Method      string                                    `json:"method" binding:"required"`
	Notes       string                                    `json:"notes"`
	Allocations []services.SupplierPaymentAllocationInput `json:"allocations"`
}

// RecordSupplierPayment godoc
// @Summary      Record a payment to a supplier against payables
// @Tags         finance
// @Accept       json
// @Produce      json
// @Param        request body RecordSupplierPaymentRequest true "payment"
// @Success      201 {object} domain.SupplierPayment
// @Security     BearerAuth
// @Router       /finance/supplier-payments [post]
func (h *FinanceHandler) RecordSupplierPayment(c *gin.Context) {
	var req RecordSupplierPaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	userID := c.GetUint("user_id")
	payment, err := h.AP.RecordPayment(services.RecordSupplierPaymentRequest{
		SupplierID:  req.SupplierID,
		Amount:      req.Amount,
		Method:      req.Method,
		Notes:       req.Notes,
		Allocations: req.Allocations,
	}, userID)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, payment)
}

// ListAccounts godoc
// @Summary      List the chart of accounts
// @Tags         finance
// @Success      200 {array} domain.Account
// @Security     BearerAuth
// @Router       /finance/accounts [get]
func (h *FinanceHandler) ListAccounts(c *gin.Context) {
	var accounts []domain.Account
	if err := h.DB.Order("code").Find(&accounts).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"accounts": accounts})
}

// ListAccountingPeriods godoc
// @Summary      List accounting periods
// @Tags         finance
// @Success      200 {array} domain.AccountingPeriod
// @Security     BearerAuth
// @Router       /finance/periods [get]
func (h *FinanceHandler) ListAccountingPeriods(c *gin.Context) {
	periods, err := h.Periods.List(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"periods": periods})
}

// CreateAccountingPeriodRequest is the body for creating a period.
type CreateAccountingPeriodRequest struct {
	Name      string    `json:"name"`
	StartDate time.Time `json:"startDate" binding:"required"`
	EndDate   time.Time `json:"endDate" binding:"required"`
	Notes     string    `json:"notes"`
}

// CreateAccountingPeriod godoc
// @Summary      Create an accounting period
// @Tags         finance
// @Accept       json
// @Produce      json
// @Router       /finance/periods [post]
func (h *FinanceHandler) CreateAccountingPeriod(c *gin.Context) {
	var req CreateAccountingPeriodRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	period, err := h.Periods.Create(c.Request.Context(), services.CreateAccountingPeriodInput{
		Name: req.Name, StartDate: req.StartDate, EndDate: req.EndDate, Notes: req.Notes,
		CreatedBy: c.GetUint("user_id"),
	})
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusCreated, period)
}

// CloseAccountingPeriod godoc
// @Summary      Close an accounting period
// @Tags         finance
// @Router       /finance/periods/{id}/close [post]
func (h *FinanceHandler) CloseAccountingPeriod(c *gin.Context) {
	id, ok := financeID(c)
	if !ok {
		return
	}
	period, err := h.Periods.Close(c.Request.Context(), id, c.GetUint("user_id"))
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, period)
}

// ReopenAccountingPeriod godoc
// @Summary      Reopen a closed accounting period
// @Tags         finance
// @Router       /finance/periods/{id}/reopen [post]
func (h *FinanceHandler) ReopenAccountingPeriod(c *gin.Context) {
	id, ok := financeID(c)
	if !ok {
		return
	}
	period, err := h.Periods.Reopen(c.Request.Context(), id, c.GetUint("user_id"))
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, period)
}

// ManualJournalLineRequest is one debit or credit leg.
type ManualJournalLineRequest struct {
	AccountID   uint            `json:"accountId" binding:"required"`
	Debit       decimal.Decimal `json:"debit"`
	Credit      decimal.Decimal `json:"credit"`
	Description string          `json:"description"`
}

// ManualJournalRequest is an operator-supplied journal entry.
type ManualJournalRequest struct {
	Date        *time.Time                 `json:"date"`
	Reference   string                     `json:"reference"`
	Description string                     `json:"description" binding:"required"`
	Lines       []ManualJournalLineRequest `json:"lines" binding:"required,min=2,dive"`
}

// PostManualJournal godoc
// @Summary      Post a balanced manual journal entry
// @Tags         finance
// @Accept       json
// @Produce      json
// @Router       /finance/journal-entries [post]
func (h *FinanceHandler) PostManualJournal(c *gin.Context) {
	var req ManualJournalRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	entry := services.ManualJournalInput{Reference: req.Reference, Description: req.Description}
	if req.Date != nil {
		entry.Date = *req.Date
	}
	for _, line := range req.Lines {
		entry.Lines = append(entry.Lines, domain.JournalLine{
			AccountID: line.AccountID, Debit: line.Debit, Credit: line.Credit, Description: line.Description,
		})
	}
	created, err := h.Ledger.PostManualJournal(c.Request.Context(), entry, c.GetUint("user_id"))
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, created)
}

// ListJournalEntries godoc
// @Summary      List journal entries for audit
// @Tags         finance
// @Router       /finance/journal-entries [get]
func (h *FinanceHandler) ListJournalEntries(c *gin.Context) {
	from, to := parseRange(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	filter := services.JournalFilter{From: from, To: to, SourceType: c.Query("sourceType"), Page: page, Limit: limit}
	if value := c.Query("accountId"); value != "" {
		id, err := strconv.ParseUint(value, 10, 64)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid accountId"})
			return
		}
		accountID := uint(id)
		filter.AccountID = &accountID
	}
	entries, total, err := h.Ledger.ListJournalEntries(c.Request.Context(), filter)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"entries": entries, "total": total, "page": page, "limit": limit})
}

func financeID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.Error(appErrors.NewAppError("Invalid period id", http.StatusBadRequest, nil))
		return 0, false
	}
	return uint(id), true
}

func writeFinanceError(c *gin.Context, err error) {
	if appErr, ok := err.(*appErrors.AppError); ok {
		c.Error(appErr)
		return
	}
	c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
}

// ── Chart of Accounts CRUD ─────────────────────────────────────────────────

type CreateAccountRequest struct {
	Code        string             `json:"code" binding:"required"`
	Name        string             `json:"name" binding:"required"`
	Type        domain.AccountType `json:"type" binding:"required"`
	Description string             `json:"description"`
}

type UpdateAccountRequest struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	IsActive    *bool   `json:"isActive"`
}

func (h *FinanceHandler) CreateAccount(c *gin.Context) {
	var req CreateAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	acc, err := h.Accounts.Create(c.Request.Context(), services.CreateAccountInput{
		Code:        req.Code,
		Name:        req.Name,
		Type:        req.Type,
		Description: req.Description,
	})
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, acc)
}

func (h *FinanceHandler) UpdateAccount(c *gin.Context) {
	id, ok := financeID(c)
	if !ok {
		return
	}
	var req UpdateAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	acc, err := h.Accounts.Update(c.Request.Context(), id, services.UpdateAccountInput{
		Name:        req.Name,
		Description: req.Description,
		IsActive:    req.IsActive,
	})
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, acc)
}

func (h *FinanceHandler) DeleteAccount(c *gin.Context) {
	id, ok := financeID(c)
	if !ok {
		return
	}
	if err := h.Accounts.Delete(c.Request.Context(), id); err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

// ── Journal Reversal, Fiscal Year-End Close & Opening Balances ─────────────

type ReverseJournalRequest struct {
	Reason string `json:"reason"`
}

func (h *FinanceHandler) ReverseJournalEntry(c *gin.Context) {
	id, ok := financeID(c)
	if !ok {
		return
	}
	var req ReverseJournalRequest
	_ = c.ShouldBindJSON(&req)
	rev, err := h.Ledger.ReverseJournalEntry(c.Request.Context(), id, req.Reason, c.GetUint("user_id"))
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, rev)
}

func (h *FinanceHandler) CloseFiscalYear(c *gin.Context) {
	id, ok := financeID(c)
	if !ok {
		return
	}
	period, entry, err := h.Periods.CloseFiscalYear(c.Request.Context(), id, c.GetUint("user_id"))
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"period": period, "closingEntry": entry})
}

type OpeningBalanceLineRequest struct {
	AccountID   uint            `json:"accountId"`
	AccountCode string          `json:"accountCode"`
	Amount      decimal.Decimal `json:"amount" binding:"required"`
	Description string          `json:"description"`
}

type PostOpeningBalancesRequest struct {
	Date        *time.Time                  `json:"date"`
	Reference   string                      `json:"reference"`
	Description string                      `json:"description"`
	Balances    []OpeningBalanceLineRequest `json:"balances" binding:"required,min=1,dive"`
}

func (h *FinanceHandler) PostOpeningBalances(c *gin.Context) {
	var req PostOpeningBalancesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	input := services.OpeningBalanceInput{
		Reference:   req.Reference,
		Description: req.Description,
	}
	if req.Date != nil {
		input.Date = *req.Date
	}
	for _, b := range req.Balances {
		input.Balances = append(input.Balances, services.OpeningAccountBalance{
			AccountID:   b.AccountID,
			AccountCode: b.AccountCode,
			Amount:      b.Amount,
			Description: b.Description,
		})
	}
	entry, err := h.Ledger.PostOpeningBalances(c.Request.Context(), input, c.GetUint("user_id"))
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, entry)
}

// ── Shop Operating Expenses ────────────────────────────────────────────────

type CreateExpenseRequest struct {
	Date           *time.Time      `json:"date"`
	Category       string          `json:"category"`
	AccountID      uint            `json:"accountId"`
	PaymentMethod  string          `json:"paymentMethod"`
	Amount         decimal.Decimal `json:"amount" binding:"required"`
	VendorName     string          `json:"vendorName"`
	Notes          string          `json:"notes"`
	FromCashDrawer bool            `json:"fromCashDrawer"`
}

type VoidExpenseRequest struct {
	Reason string `json:"reason"`
}

func (h *FinanceHandler) ListExpenses(c *gin.Context) {
	from, to := parseRange(c)
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	expenses, total, err := h.Expenses.List(c.Request.Context(), services.ExpenseFilter{
		From:     from,
		To:       to,
		Category: c.Query("category"),
		Status:   c.Query("status"),
		Page:     page,
		Limit:    limit,
	})
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"expenses": expenses, "total": total, "page": page, "limit": limit})
}

func (h *FinanceHandler) CreateExpense(c *gin.Context) {
	var req CreateExpenseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	exp, err := h.Expenses.Create(c.Request.Context(), services.CreateExpenseInput{
		Date:           req.Date,
		Category:       req.Category,
		AccountID:      req.AccountID,
		PaymentMethod:  req.PaymentMethod,
		Amount:         req.Amount,
		VendorName:     req.VendorName,
		Notes:          req.Notes,
		FromCashDrawer: req.FromCashDrawer,
	}, c.GetUint("user_id"))
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, exp)
}

func (h *FinanceHandler) VoidExpense(c *gin.Context) {
	id, ok := financeID(c)
	if !ok {
		return
	}
	var req VoidExpenseRequest
	_ = c.ShouldBindJSON(&req)
	exp, err := h.Expenses.Void(c.Request.Context(), id, req.Reason, c.GetUint("user_id"))
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, exp)
}

// ── Bad Debt Write-Off & Customer Advances ─────────────────────────────────

type WriteOffBadDebtRequest struct {
	Reason string `json:"reason"`
}

func (h *FinanceHandler) WriteOffBadDebt(c *gin.Context) {
	id, ok := financeID(c)
	if !ok {
		return
	}
	var req WriteOffBadDebtRequest
	_ = c.ShouldBindJSON(&req)
	ar, err := h.AR.WriteOffBadDebt(c.Request.Context(), id, req.Reason, c.GetUint("user_id"))
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, ar)
}

func (h *FinanceHandler) GetCustomerAdvanceBalance(c *gin.Context) {
	raw := c.Query("customerId")
	if raw == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "customerId is required"})
		return
	}
	id, err := strconv.ParseUint(raw, 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid customerId"})
		return
	}
	bal, err := h.AR.AvailableAdvanceBalance(c.Request.Context(), uint(id))
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"customerId": uint(id), "available": bal})
}

type ApplyAdvanceRequest struct {
	CustomerID           uint            `json:"customerId" binding:"required"`
	Amount               decimal.Decimal `json:"amount" binding:"required"`
	AccountsReceivableID *uint           `json:"accountsReceivableId"`
	Notes                string          `json:"notes"`
}

func (h *FinanceHandler) ApplyAdvanceToAR(c *gin.Context) {
	var req ApplyAdvanceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	appRec, err := h.AR.ApplyAdvanceToAR(c.Request.Context(), req.CustomerID, req.Amount, req.AccountsReceivableID, req.Notes, c.GetUint("user_id"))
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, appRec)
}

// ── Tax Classes CRUD ───────────────────────────────────────────────────────

type TaxClassRequest struct {
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	Rate        float64 `json:"rate"`
	IsInclusive bool    `json:"isInclusive"`
	IsDefault   bool    `json:"isDefault"`
	IsActive    *bool   `json:"isActive"`
}

func (h *FinanceHandler) ListTaxClasses(c *gin.Context) {
	classes, err := h.TaxClasses.List(c.Request.Context())
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"taxClasses": classes})
}

func (h *FinanceHandler) CreateTaxClass(c *gin.Context) {
	var req TaxClassRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	tc, err := h.TaxClasses.Create(c.Request.Context(), services.TaxClassInput{
		Code:        req.Code,
		Name:        req.Name,
		Rate:        req.Rate,
		IsInclusive: req.IsInclusive,
		IsDefault:   req.IsDefault,
		IsActive:    req.IsActive,
	})
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusCreated, tc)
}

func (h *FinanceHandler) UpdateTaxClass(c *gin.Context) {
	id, ok := financeID(c)
	if !ok {
		return
	}
	var req TaxClassRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	tc, err := h.TaxClasses.Update(c.Request.Context(), id, services.TaxClassInput{
		Code:        req.Code,
		Name:        req.Name,
		Rate:        req.Rate,
		IsInclusive: req.IsInclusive,
		IsDefault:   req.IsDefault,
		IsActive:    req.IsActive,
	})
	if err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, tc)
}

func (h *FinanceHandler) DeleteTaxClass(c *gin.Context) {
	id, ok := financeID(c)
	if !ok {
		return
	}
	if err := h.TaxClasses.Delete(c.Request.Context(), id); err != nil {
		writeFinanceError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}
