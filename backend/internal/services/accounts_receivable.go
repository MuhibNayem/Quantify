package services

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/units"
)

// AccountsReceivableService manages credit sales (money owed) and the payments
// that settle them, keeping the ledger balanced at every step.
type AccountsReceivableService struct {
	DB     *gorm.DB
	Ledger *LedgerService
}

func NewAccountsReceivableService(db *gorm.DB) *AccountsReceivableService {
	return &AccountsReceivableService{DB: db, Ledger: NewLedgerService(db)}
}

// RecordPaymentRequest is a payment received from a customer. If Allocations is
// empty, the amount is applied FIFO against the customer's outstanding AR.
type RecordPaymentRequest struct {
	CustomerID  uint
	Amount      float64
	Method      string
	Notes       string
	Allocations []PaymentAllocationInput // optional explicit AR allocation
}

type PaymentAllocationInput struct {
	AccountsReceivableID uint
	Amount               float64
}

type arAllocationPlan struct {
	arID   uint
	amount decimal.Decimal
}

// RecordPayment records a customer payment, applies it to outstanding AR, and
// posts the balanced journal entry (DR Cash, CR Accounts Receivable for the
// allocated portion, and CR Customer Advances for any overpayment/unapplied
// credit so GL 1100 AR always matches the AR subledger).
func (s *AccountsReceivableService) RecordPayment(req RecordPaymentRequest, receivedBy uint) (*domain.Payment, error) {
	amount := decimal.NewFromFloat(req.Amount).Round(4)
	if !amount.IsPositive() {
		return nil, fmt.Errorf("payment amount must be positive")
	}

	var payment *domain.Payment
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		payment = &domain.Payment{
			CustomerID: req.CustomerID,
			Amount:     amount,
			Method:     req.Method,
			ReceivedAt: time.Now(),
			ReceivedBy: receivedBy,
			Notes:      req.Notes,
		}
		if err := tx.Create(payment).Error; err != nil {
			return err
		}

		// Determine allocations (explicit or FIFO) using exact decimal math.
		allocs, err := s.buildAllocations(tx, req, amount)
		if err != nil {
			return err
		}

		allocated := decimal.Zero
		remaining := amount
		for _, alloc := range allocs {
			if !remaining.IsPositive() {
				break
			}
			apply := alloc.amount
			if apply.GreaterThan(remaining) {
				apply = remaining
			}
			if !apply.IsPositive() {
				continue
			}
			if err := s.applyToAR(tx, payment.ID, req.CustomerID, alloc.arID, apply); err != nil {
				return err
			}
			allocated = allocated.Add(apply)
			remaining = remaining.Sub(apply)
		}

		payment.UnappliedAmount = amount.Sub(allocated).Round(4)

		// Post DR Cash / CR AR (allocated) / CR Customer Advances (unapplied).
		entry, err := s.Ledger.PostPayment(tx, payment)
		if err != nil {
			return fmt.Errorf("failed to post payment to ledger: %w", err)
		}
		payment.JournalEntryID = entry.ID

		return tx.Save(payment).Error
	})
	if err != nil {
		return nil, err
	}
	return payment, nil
}

// buildAllocations returns explicit allocations or a FIFO plan over outstanding AR.
func (s *AccountsReceivableService) buildAllocations(tx *gorm.DB, req RecordPaymentRequest, amount decimal.Decimal) ([]arAllocationPlan, error) {
	if len(req.Allocations) > 0 {
		plan := make([]arAllocationPlan, 0, len(req.Allocations))
		sum := decimal.Zero
		for _, a := range req.Allocations {
			decAmt := decimal.NewFromFloat(a.Amount).Round(4)
			if !decAmt.IsPositive() {
				return nil, fmt.Errorf("allocation amount must be positive")
			}
			sum = sum.Add(decAmt)
			plan = append(plan, arAllocationPlan{arID: a.AccountsReceivableID, amount: decAmt})
		}
		if sum.GreaterThan(amount) {
			return nil, fmt.Errorf("explicit allocations %s exceed payment amount %s", sum, amount)
		}
		return plan, nil
	}
	// FIFO: oldest unpaid AR first.
	var ars []domain.AccountsReceivable
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("customer_id = ? AND status NOT IN ?", req.CustomerID, []string{"PAID", "WRITTEN_OFF"}).
		Order("created_at ASC, id ASC").Find(&ars).Error; err != nil {
		return nil, err
	}
	var plan []arAllocationPlan
	remaining := amount
	for _, ar := range ars {
		if !remaining.IsPositive() {
			break
		}
		outstanding := ar.Outstanding()
		if !outstanding.IsPositive() {
			continue
		}
		apply := outstanding
		if apply.GreaterThan(remaining) {
			apply = remaining
		}
		plan = append(plan, arAllocationPlan{arID: ar.ID, amount: apply})
		remaining = remaining.Sub(apply)
	}
	return plan, nil
}

// applyToAR applies an amount to a specific AR entry, updating its paid amount
// and status, and records the allocation.
func (s *AccountsReceivableService) applyToAR(tx *gorm.DB, paymentID uint, customerID uint, arID uint, amount decimal.Decimal) error {
	var ar domain.AccountsReceivable
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ar, arID).Error; err != nil {
		return fmt.Errorf("accounts receivable %d not found: %w", arID, err)
	}
	if ar.CustomerID != customerID {
		return fmt.Errorf("accounts receivable %d does not belong to customer %d", arID, customerID)
	}
	if amount.GreaterThan(ar.Outstanding()) {
		return fmt.Errorf("allocation %s exceeds outstanding %s on AR %d", amount, ar.Outstanding(), arID)
	}
	ar.PaidAmount = ar.PaidAmount.Add(amount).Round(4)
	if !ar.Outstanding().IsPositive() {
		ar.Status = "PAID"
	} else {
		ar.Status = "PARTIAL"
	}
	if err := tx.Save(&ar).Error; err != nil {
		return err
	}
	return tx.Create(&domain.PaymentAllocation{
		PaymentID:            paymentID,
		AccountsReceivableID: arID,
		Amount:               amount,
	}).Error
}

// OutstandingByCustomer returns the total outstanding AR for a customer.
func (s *AccountsReceivableService) OutstandingByCustomer(customerID uint) (decimal.Decimal, error) {
	var ars []domain.AccountsReceivable
	if err := s.DB.Where("customer_id = ? AND status != ?", customerID, "PAID").Find(&ars).Error; err != nil {
		return decimal.Zero, err
	}
	total := decimal.Zero
	for _, ar := range ars {
		total = total.Add(ar.Outstanding())
	}
	return total, nil
}

// ARAgingBucket is one aging band of outstanding receivables.
type ARAgingBucket struct {
	Label  string          `json:"Label"` // Current, 1-30, 31-60, 61-90, 90+
	Amount decimal.Decimal `json:"Amount"`
	Count  int             `json:"Count"`
}

// ARAgingReport buckets all outstanding receivables by age (days since the order).
func (s *AccountsReceivableService) ARAgingReport() ([]ARAgingBucket, error) {
	var ars []domain.AccountsReceivable
	if err := s.DB.Preload("Order").Where("status != ?", "PAID").Find(&ars).Error; err != nil {
		return nil, err
	}
	buckets := []ARAgingBucket{
		{Label: "Current", Amount: decimal.Zero},
		{Label: "1-30 days", Amount: decimal.Zero},
		{Label: "31-60 days", Amount: decimal.Zero},
		{Label: "61-90 days", Amount: decimal.Zero},
		{Label: "90+ days", Amount: decimal.Zero},
	}
	now := time.Now()
	for _, ar := range ars {
		outstanding := ar.Outstanding()
		days := 0
		if !ar.Order.OrderDate.IsZero() {
			days = int(now.Sub(ar.Order.OrderDate).Hours() / 24)
		}
		var idx int
		switch {
		case days <= 0:
			idx = 0
		case days <= 30:
			idx = 1
		case days <= 60:
			idx = 2
		case days <= 90:
			idx = 3
		default:
			idx = 4
		}
		buckets[idx].Amount = buckets[idx].Amount.Add(outstanding)
		buckets[idx].Count++
	}
	return buckets, nil
}

// ListOutstanding returns all non-paid AR entries (optionally for one customer).
func (s *AccountsReceivableService) ListOutstanding(customerID *uint) ([]domain.AccountsReceivable, error) {
	q := s.DB.Preload("Customer").Preload("Order").Where("status NOT IN ?", []string{"PAID", "WRITTEN_OFF"})
	if customerID != nil {
		q = q.Where("customer_id = ?", *customerID)
	}
	var ars []domain.AccountsReceivable
	err := q.Order("created_at ASC").Limit(500).Find(&ars).Error
	return ars, err
}

// ListAll returns all AR entries including settled and written-off invoices
// (optionally filtered by customer), newest first.
func (s *AccountsReceivableService) ListAll(customerID *uint) ([]domain.AccountsReceivable, error) {
	q := s.DB.Preload("Customer").Preload("Order")
	if customerID != nil {
		q = q.Where("customer_id = ?", *customerID)
	}
	var ars []domain.AccountsReceivable
	err := q.Order("created_at DESC").Limit(500).Find(&ars).Error
	return ars, err
}

// WriteOffBadDebt writes off the remaining unpaid balance of an AR invoice,
// posting DR 5300 Bad Debt Expense / CR 1100 Accounts Receivable so the subledger
// and GL stay reconciled.
func (s *AccountsReceivableService) WriteOffBadDebt(ctx context.Context, arID uint, reason string, userID uint) (*domain.AccountsReceivable, error) {
	cleanReason := strings.TrimSpace(reason)
	if cleanReason == "" {
		cleanReason = "Uncollectible balance written off"
	}
	var ar domain.AccountsReceivable
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ar, arID).Error; err != nil {
			return appErrors.NewAppError("Accounts receivable not found", 404, err)
		}
		outstanding := ar.Outstanding().Round(4)
		if !outstanding.IsPositive() {
			return appErrors.NewAppError("Accounts receivable has no outstanding balance to write off", 409, nil)
		}
		badDebtID, err := s.Ledger.accountID(tx, domain.AccountCodeBadDebtExpense)
		if err != nil {
			return appErrors.NewAppError("Bad Debt Expense account (5300) not found", 500, err)
		}
		arAccID, err := s.Ledger.accountID(tx, domain.AccountCodeAccountsReceivable)
		if err != nil {
			return appErrors.NewAppError("Accounts Receivable account (1100) not found", 500, err)
		}
		entry := &domain.JournalEntry{
			Date:        time.Now(),
			Reference:   fmt.Sprintf("BDW-%05d", ar.ID),
			Description: fmt.Sprintf("Bad debt write-off AR #%d (%s)", ar.ID, cleanReason),
			SourceType:  "BAD_DEBT",
			SourceID:    ar.ID,
			PostedBy:    userID,
			Lines: []domain.JournalLine{
				{AccountID: badDebtID, Debit: outstanding, Description: "Bad Debt Expense"},
				{AccountID: arAccID, Credit: outstanding, Description: "Accounts Receivable"},
			},
		}
		if err := s.Ledger.Post(tx, entry); err != nil {
			return appErrors.NewAppError(err.Error(), 400, err)
		}
		ar.WrittenOffAmount = ar.WrittenOffAmount.Add(outstanding).Round(4)
		ar.WriteOffReason = cleanReason
		ar.WriteOffJournalEntryID = &entry.ID
		ar.Status = "WRITTEN_OFF"
		if err := tx.Save(&ar).Error; err != nil {
			return err
		}
		return repository.WriteAudit(ctx, tx, &domain.AuditLog{
			Action:   "AR_BAD_DEBT_WRITE_OFF",
			Entity:   "AccountsReceivable",
			EntityID: fmt.Sprintf("%d", ar.ID),
			UserID:   userID,
			Changes:  fmt.Sprintf(`{"amount":%q,"reason":%q,"journal_entry_id":%d}`, outstanding.String(), cleanReason, entry.ID),
		})
	})
	if err != nil {
		return nil, err
	}
	_ = s.DB.WithContext(ctx).Preload("Customer").Preload("Order").First(&ar, ar.ID).Error
	return &ar, nil
}

// AvailableAdvanceBalance returns a customer's remaining unapplied credit
// balance in 2200 Customer Advances (from payment overpayments + paid credit
// return credits minus prior advance applications).
func (s *AccountsReceivableService) AvailableAdvanceBalance(ctx context.Context, customerID uint) (decimal.Decimal, error) {
	return AvailableCustomerAdvanceTx(s.DB.WithContext(ctx), customerID)
}

// AvailableCustomerAdvanceTx computes available customer advance balance inside tx.
func AvailableCustomerAdvanceTx(tx *gorm.DB, customerID uint) (decimal.Decimal, error) {
	if customerID == 0 {
		return decimal.Zero, nil
	}
	var unappliedStr, returnAdvStr, appliedStr string
	if err := tx.Table("payments").
		Select("COALESCE(SUM(unapplied_amount), 0)").
		Where("customer_id = ? AND deleted_at IS NULL", customerID).
		Row().Scan(&unappliedStr); err != nil {
		return decimal.Zero, err
	}
	if tx.Migrator().HasTable(&domain.Return{}) && tx.Migrator().HasColumn(&domain.Return{}, "advance_credit") {
		if err := tx.Table("returns").
			Select("COALESCE(SUM(returns.advance_credit), 0)").
			Joins("JOIN orders ON orders.id = returns.order_id").
			Where("orders.customer_id = ? AND returns.status IN ? AND returns.deleted_at IS NULL AND orders.deleted_at IS NULL",
				customerID, []string{"APPROVED", "COMPLETED"}).
			Row().Scan(&returnAdvStr); err != nil {
			return decimal.Zero, err
		}
	}
	if tx.Migrator().HasTable(&domain.CustomerAdvanceApplication{}) {
		if err := tx.Table("customer_advance_applications").
			Select("COALESCE(SUM(amount), 0)").
			Where("customer_id = ? AND deleted_at IS NULL", customerID).
			Row().Scan(&appliedStr); err != nil {
			return decimal.Zero, err
		}
	}
	unapplied, _ := decimal.NewFromString(unappliedStr)
	retAdv, _ := decimal.NewFromString(returnAdvStr)
	applied, _ := decimal.NewFromString(appliedStr)
	avail := units.RoundMoney(unapplied.Add(retAdv).Sub(applied))
	if avail.IsNegative() {
		return decimal.Zero, nil
	}
	return avail, nil
}

// ApplyAdvanceToAR applies a customer's available 2200 Customer Advances credit
// toward an explicit AR invoice (or FIFO oldest open AR), posting DR 2200 / CR 1100.
func (s *AccountsReceivableService) ApplyAdvanceToAR(
	ctx context.Context,
	customerID uint,
	amount decimal.Decimal,
	arID *uint,
	notes string,
	userID uint,
) (*domain.CustomerAdvanceApplication, error) {
	amt := units.RoundMoney(amount)
	if customerID == 0 {
		return nil, appErrors.NewAppError("customerId is required", 400, nil)
	}
	if !amt.IsPositive() {
		return nil, appErrors.NewAppError("Application amount must be positive", 400, nil)
	}

	var appRec *domain.CustomerAdvanceApplication
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Lock the customer row so concurrent advance applications serialize.
		var cust domain.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&cust, customerID).Error; err != nil {
			return appErrors.NewAppError("Customer not found", 404, err)
		}
		avail, err := AvailableCustomerAdvanceTx(tx, customerID)
		if err != nil {
			return err
		}
		if amt.GreaterThan(avail) {
			return appErrors.NewAppError(fmt.Sprintf("Requested advance %s exceeds available credit balance %s", amt.StringFixed(2), avail.StringFixed(2)), 409, nil)
		}

		var targets []domain.AccountsReceivable
		if arID != nil && *arID > 0 {
			var ar domain.AccountsReceivable
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ar, *arID).Error; err != nil {
				return appErrors.NewAppError("Accounts receivable not found", 404, err)
			}
			if ar.CustomerID != customerID {
				return appErrors.NewAppError("Accounts receivable does not belong to customer", 400, nil)
			}
			targets = []domain.AccountsReceivable{ar}
		} else {
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("customer_id = ? AND status NOT IN ?", customerID, []string{"PAID", "WRITTEN_OFF"}).
				Order("created_at ASC, id ASC").Find(&targets).Error; err != nil {
				return err
			}
		}

		remaining := amt
		appliedTotal := decimal.Zero
		var primaryARID *uint
		for i := range targets {
			if !remaining.IsPositive() {
				break
			}
			out := targets[i].Outstanding()
			if !out.IsPositive() {
				continue
			}
			apply := out
			if apply.GreaterThan(remaining) {
				apply = remaining
			}
			targets[i].CreditedAmount = targets[i].CreditedAmount.Add(apply).Round(4)
			if !targets[i].Outstanding().IsPositive() {
				targets[i].Status = "PAID"
			} else {
				targets[i].Status = "PARTIAL"
			}
			if err := tx.Save(&targets[i]).Error; err != nil {
				return err
			}
			if primaryARID == nil {
				idCopy := targets[i].ID
				primaryARID = &idCopy
			}
			appliedTotal = appliedTotal.Add(apply)
			remaining = remaining.Sub(apply)
		}
		if !appliedTotal.IsPositive() {
			return appErrors.NewAppError("Customer has no open accounts receivable to settle", 409, nil)
		}

		advID, err := s.Ledger.accountID(tx, domain.AccountCodeCustomerAdvances)
		if err != nil {
			return appErrors.NewAppError("Customer Advances account (2200) not found", 500, err)
		}
		arAccID, err := s.Ledger.accountID(tx, domain.AccountCodeAccountsReceivable)
		if err != nil {
			return appErrors.NewAppError("Accounts Receivable account (1100) not found", 500, err)
		}
		entry := &domain.JournalEntry{
			Date:        time.Now(),
			Reference:   fmt.Sprintf("ADV-%d-%d", customerID, time.Now().UnixNano()),
			Description: fmt.Sprintf("Customer #%d advance credit applied to AR", customerID),
			SourceType:  "ADVANCE_APPLICATION",
			SourceID:    customerID,
			PostedBy:    userID,
			Lines: []domain.JournalLine{
				{AccountID: advID, Debit: appliedTotal, Description: "Customer Advances"},
				{AccountID: arAccID, Credit: appliedTotal, Description: "Accounts Receivable"},
			},
		}
		if err := s.Ledger.Post(tx, entry); err != nil {
			return appErrors.NewAppError(err.Error(), 400, err)
		}

		appRec = &domain.CustomerAdvanceApplication{
			CustomerID:           customerID,
			AccountsReceivableID: primaryARID,
			Amount:               appliedTotal,
			AppliedBy:            userID,
			JournalEntryID:       &entry.ID,
			Notes:                strings.TrimSpace(notes),
		}
		if err := tx.Create(appRec).Error; err != nil {
			return err
		}
		return repository.WriteAudit(ctx, tx, &domain.AuditLog{
			Action:   "CUSTOMER_ADVANCE_APPLIED",
			Entity:   "CustomerAdvanceApplication",
			EntityID: fmt.Sprintf("%d", appRec.ID),
			UserID:   userID,
			Changes:  fmt.Sprintf(`{"customer_id":%d,"amount":%q,"journal_entry_id":%d}`, customerID, appliedTotal.String(), entry.ID),
		})
	})
	if err != nil {
		return nil, err
	}
	return appRec, nil
}
