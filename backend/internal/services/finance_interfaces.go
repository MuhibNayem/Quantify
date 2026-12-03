package services

import (
	"context"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
)

type Ledger interface {
	Post(tx *gorm.DB, entry *domain.JournalEntry) error
	PostSale(tx *gorm.DB, order *domain.Order, cost float64, manualDiscount float64, loyaltyDiscount float64, onCredit bool, postedBy uint) (*domain.JournalEntry, error)
	PostReturn(tx *gorm.DB, ret *domain.Return, order *domain.Order, netRefund, taxRefund, restockCost float64, postedBy uint) (*domain.JournalEntry, error)
	PostPayment(tx *gorm.DB, payment *domain.Payment) (*domain.JournalEntry, error)
	PostPurchaseReceipt(tx *gorm.DB, po *domain.PurchaseOrder, value float64, postedBy uint) (*domain.JournalEntry, error)
	PostSupplierPayment(tx *gorm.DB, payment *domain.SupplierPayment) (*domain.JournalEntry, error)
	TrialBalance(from, to *time.Time) ([]TrialBalanceRow, error)
	IncomeStatement(from, to *time.Time) (*IncomeStatement, error)
	BalanceSheet(from, to *time.Time) (*BalanceSheet, error)
	PostManualJournal(ctx context.Context, input ManualJournalInput, userID uint) (*domain.JournalEntry, error)
	ReverseJournalEntry(ctx context.Context, entryID uint, reason string, userID uint) (*domain.JournalEntry, error)
	PostOpeningBalances(ctx context.Context, input OpeningBalanceInput, userID uint) (*domain.JournalEntry, error)
	ListJournalEntries(ctx context.Context, filter JournalFilter) ([]domain.JournalEntry, int64, error)
}

type AccountsReceivable interface {
	RecordPayment(req RecordPaymentRequest, receivedBy uint) (*domain.Payment, error)
	OutstandingByCustomer(customerID uint) (decimal.Decimal, error)
	ARAgingReport() ([]ARAgingBucket, error)
	ListOutstanding(customerID *uint) ([]domain.AccountsReceivable, error)
	ListAll(customerID *uint) ([]domain.AccountsReceivable, error)
	WriteOffBadDebt(ctx context.Context, arID uint, reason string, userID uint) (*domain.AccountsReceivable, error)
	AvailableAdvanceBalance(ctx context.Context, customerID uint) (decimal.Decimal, error)
	ApplyAdvanceToAR(ctx context.Context, customerID uint, amount decimal.Decimal, arID *uint, notes string, userID uint) (*domain.CustomerAdvanceApplication, error)
}

type AccountsPayable interface {
	RecordPayment(req RecordSupplierPaymentRequest, paidBy uint) (*domain.SupplierPayment, error)
	OutstandingBySupplier(supplierID uint) (decimal.Decimal, error)
	APAgingReport() ([]APAgingBucket, error)
	ListOutstanding(supplierID *uint) ([]domain.AccountsPayable, error)
	ListAll(supplierID *uint) ([]domain.AccountsPayable, error)
}

var (
	_ Ledger             = (*LedgerService)(nil)
	_ AccountsReceivable = (*AccountsReceivableService)(nil)
	_ AccountsPayable    = (*AccountsPayableService)(nil)
)
