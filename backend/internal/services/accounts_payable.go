package services

import (
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
)

// AccountsPayableService manages money owed to suppliers (from received POs)
// and the payments that settle it, keeping the ledger balanced.
type AccountsPayableService struct {
	DB     *gorm.DB
	Ledger *LedgerService
}

func NewAccountsPayableService(db *gorm.DB) *AccountsPayableService {
	return &AccountsPayableService{DB: db, Ledger: NewLedgerService(db)}
}

// RecordSupplierPaymentRequest is a payment made to a supplier. If Allocations
// is empty, the amount is applied FIFO against the supplier's outstanding AP.
type RecordSupplierPaymentRequest struct {
	SupplierID  uint
	Amount      float64
	Method      string
	Notes       string
	Allocations []SupplierPaymentAllocationInput
}

type SupplierPaymentAllocationInput struct {
	AccountsPayableID uint
	Amount            float64
}

type apAllocationPlan struct {
	apID   uint
	amount decimal.Decimal
}

// RecordPayment records a payment to a supplier, applies it to outstanding AP,
// and posts the balanced journal entry (DR Accounts Payable for the allocated
// portion, DR Vendor Prepayments for any overpayment, CR Cash).
func (s *AccountsPayableService) RecordPayment(req RecordSupplierPaymentRequest, paidBy uint) (*domain.SupplierPayment, error) {
	amount := decimal.NewFromFloat(req.Amount).Round(4)
	if !amount.IsPositive() {
		return nil, fmt.Errorf("payment amount must be positive")
	}

	var payment *domain.SupplierPayment
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		payment = &domain.SupplierPayment{
			SupplierID: req.SupplierID,
			Amount:     amount,
			Method:     req.Method,
			PaidAt:     time.Now(),
			PaidBy:     paidBy,
			Notes:      req.Notes,
		}
		if err := tx.Create(payment).Error; err != nil {
			return err
		}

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
			if err := s.applyToAP(tx, payment.ID, req.SupplierID, alloc.apID, apply); err != nil {
				return err
			}
			allocated = allocated.Add(apply)
			remaining = remaining.Sub(apply)
		}

		payment.UnappliedAmount = amount.Sub(allocated).Round(4)

		entry, err := s.Ledger.PostSupplierPayment(tx, payment)
		if err != nil {
			return fmt.Errorf("failed to post supplier payment to ledger: %w", err)
		}
		payment.JournalEntryID = entry.ID

		return tx.Save(payment).Error
	})
	if err != nil {
		return nil, err
	}
	return payment, nil
}

func (s *AccountsPayableService) buildAllocations(tx *gorm.DB, req RecordSupplierPaymentRequest, amount decimal.Decimal) ([]apAllocationPlan, error) {
	if len(req.Allocations) > 0 {
		plan := make([]apAllocationPlan, 0, len(req.Allocations))
		sum := decimal.Zero
		for _, a := range req.Allocations {
			decAmt := decimal.NewFromFloat(a.Amount).Round(4)
			if !decAmt.IsPositive() {
				return nil, fmt.Errorf("allocation amount must be positive")
			}
			sum = sum.Add(decAmt)
			plan = append(plan, apAllocationPlan{apID: a.AccountsPayableID, amount: decAmt})
		}
		if sum.GreaterThan(amount) {
			return nil, fmt.Errorf("explicit allocations %s exceed payment amount %s", sum, amount)
		}
		return plan, nil
	}
	var aps []domain.AccountsPayable
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("supplier_id = ? AND status != ?", req.SupplierID, "PAID").
		Order("created_at ASC, id ASC").Find(&aps).Error; err != nil {
		return nil, err
	}
	var plan []apAllocationPlan
	remaining := amount
	for _, ap := range aps {
		if !remaining.IsPositive() {
			break
		}
		outstanding := ap.Outstanding()
		if !outstanding.IsPositive() {
			continue
		}
		apply := outstanding
		if apply.GreaterThan(remaining) {
			apply = remaining
		}
		plan = append(plan, apAllocationPlan{apID: ap.ID, amount: apply})
		remaining = remaining.Sub(apply)
	}
	return plan, nil
}

func (s *AccountsPayableService) applyToAP(tx *gorm.DB, paymentID uint, supplierID uint, apID uint, amount decimal.Decimal) error {
	var ap domain.AccountsPayable
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ap, apID).Error; err != nil {
		return fmt.Errorf("accounts payable %d not found: %w", apID, err)
	}
	if ap.SupplierID != supplierID {
		return fmt.Errorf("accounts payable %d does not belong to supplier %d", apID, supplierID)
	}
	if amount.GreaterThan(ap.Outstanding()) {
		return fmt.Errorf("allocation %s exceeds outstanding %s on AP %d", amount, ap.Outstanding(), apID)
	}
	ap.PaidAmount = ap.PaidAmount.Add(amount).Round(4)
	if !ap.Outstanding().IsPositive() {
		ap.Status = "PAID"
	} else {
		ap.Status = "PARTIAL"
	}
	if err := tx.Save(&ap).Error; err != nil {
		return err
	}
	return tx.Create(&domain.SupplierPaymentAllocation{
		SupplierPaymentID: paymentID,
		AccountsPayableID: apID,
		Amount:            amount,
	}).Error
}

// OutstandingBySupplier returns the total outstanding AP for a supplier.
func (s *AccountsPayableService) OutstandingBySupplier(supplierID uint) (decimal.Decimal, error) {
	var aps []domain.AccountsPayable
	if err := s.DB.Where("supplier_id = ? AND status != ?", supplierID, "PAID").Find(&aps).Error; err != nil {
		return decimal.Zero, err
	}
	total := decimal.Zero
	for _, ap := range aps {
		total = total.Add(ap.Outstanding())
	}
	return total, nil
}

// APAgingBucket is one aging band of outstanding payables.
type APAgingBucket struct {
	Label  string          `json:"Label"`
	Amount decimal.Decimal `json:"Amount"`
	Count  int             `json:"Count"`
}

// APAgingReport buckets all outstanding payables by age (days since receipt).
func (s *AccountsPayableService) APAgingReport() ([]APAgingBucket, error) {
	var aps []domain.AccountsPayable
	if err := s.DB.Preload("PurchaseOrder").Where("status != ?", "PAID").Find(&aps).Error; err != nil {
		return nil, err
	}
	buckets := []APAgingBucket{
		{Label: "Current", Amount: decimal.Zero},
		{Label: "1-30 days", Amount: decimal.Zero},
		{Label: "31-60 days", Amount: decimal.Zero},
		{Label: "61-90 days", Amount: decimal.Zero},
		{Label: "90+ days", Amount: decimal.Zero},
	}
	now := time.Now()
	for _, ap := range aps {
		outstanding := ap.Outstanding()
		days := 0
		if !ap.PurchaseOrder.OrderDate.IsZero() {
			days = int(now.Sub(ap.PurchaseOrder.OrderDate).Hours() / 24)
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

// ListOutstanding returns all non-paid AP entries (optionally for one supplier).
func (s *AccountsPayableService) ListOutstanding(supplierID *uint) ([]domain.AccountsPayable, error) {
	q := s.DB.Preload("Supplier").Preload("PurchaseOrder").Where("status != ?", "PAID")
	if supplierID != nil {
		q = q.Where("supplier_id = ?", *supplierID)
	}
	var aps []domain.AccountsPayable
	err := q.Order("created_at ASC").Limit(500).Find(&aps).Error
	return aps, err
}

// ListAll returns all AP entries including paid supplier bills
// (optionally filtered by supplier), newest first.
func (s *AccountsPayableService) ListAll(supplierID *uint) ([]domain.AccountsPayable, error) {
	q := s.DB.Preload("Supplier").Preload("PurchaseOrder")
	if supplierID != nil {
		q = q.Where("supplier_id = ?", *supplierID)
	}
	var aps []domain.AccountsPayable
	err := q.Order("created_at DESC").Limit(500).Find(&aps).Error
	return aps, err
}
