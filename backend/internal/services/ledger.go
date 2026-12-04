// Package services — ledger.go implements a double-entry general ledger.
//
// Every financial event posts a JournalEntry whose lines sum to zero
// (Σ debits == Σ credits). This invariant is enforced on every Post and is the
// mathematical guarantee that the books always balance — the foundation for a
// correct trial balance, income statement, and balance sheet.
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

var zero = decimal.Zero

// TenderLeg represents one payment tender in a single- or split-tender sale.
type TenderLeg struct {
	Method string
	Amount decimal.Decimal
}

// LedgerService posts balanced journal entries and produces financial reports.
type LedgerService struct {
	DB *gorm.DB
}

func NewLedgerService(db *gorm.DB) *LedgerService {
	return &LedgerService{DB: db}
}

// Post validates that a journal entry is balanced (Σ debit == Σ credit, both > 0)
// and persists it. It returns an error — and posts nothing — if unbalanced.
// Call within an outer transaction to keep the ledger atomic with the source event.
func (s *LedgerService) Post(tx *gorm.DB, entry *domain.JournalEntry) error {
	if len(entry.Lines) < 2 {
		return fmt.Errorf("journal entry must have at least 2 lines")
	}
	totalDebit := zero
	totalCredit := zero
	for i := range entry.Lines {
		l := &entry.Lines[i]
		if l.Debit.IsNegative() || l.Credit.IsNegative() {
			return fmt.Errorf("journal line amounts must be non-negative")
		}
		if l.Debit.IsPositive() && l.Credit.IsPositive() {
			return fmt.Errorf("a journal line cannot be both a debit and a credit")
		}
		if l.Debit.IsZero() && l.Credit.IsZero() {
			return fmt.Errorf("journal line must have a debit or credit amount")
		}
		totalDebit = totalDebit.Add(l.Debit)
		totalCredit = totalCredit.Add(l.Credit)
	}
	if !totalDebit.Equal(totalCredit) {
		return fmt.Errorf("unbalanced entry: debits %s != credits %s", totalDebit, totalCredit)
	}
	if totalDebit.IsZero() {
		return fmt.Errorf("journal entry has zero total")
	}
	if entry.Date.IsZero() {
		entry.Date = time.Now()
	}
	if err := ensurePostingOpen(tx, entry.Date); err != nil {
		return err
	}
	return tx.Create(entry).Error
}

// ManualJournalInput is an operator-supplied balanced journal entry.
type ManualJournalInput struct {
	Date        time.Time
	Reference   string
	Description string
	Lines       []domain.JournalLine
}

// PostManualJournal validates and posts a balanced manual entry. The same
// period lock and double-entry checks apply as to system-generated entries.
func (s *LedgerService) PostManualJournal(ctx context.Context, input ManualJournalInput, userID uint) (*domain.JournalEntry, error) {
	entry := &domain.JournalEntry{
		Date:        input.Date,
		Reference:   input.Reference,
		Description: input.Description,
		SourceType:  "MANUAL",
		PostedBy:    userID,
		Lines:       input.Lines,
	}
	if entry.Date.IsZero() {
		entry.Date = time.Now()
	}
	if entry.Reference == "" {
		entry.Reference = fmt.Sprintf("JE-%d", time.Now().UnixNano())
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.Post(tx, entry); err != nil {
			return err
		}
		return repository.WriteAudit(ctx, tx, &domain.AuditLog{
			Action:   "MANUAL_JOURNAL_POST",
			Entity:   "JournalEntry",
			EntityID: fmt.Sprintf("%d", entry.ID),
			UserID:   userID,
			Changes:  fmt.Sprintf(`{"reference":%q,"lines":%d}`, entry.Reference, len(entry.Lines)),
		})
	})
	if err != nil {
		return nil, err
	}
	return entry, nil
}

// ReverseJournalEntry creates an immutable mirror journal entry inverting all
// debits and credits of an existing posted entry. Double-reversal is rejected.
func (s *LedgerService) ReverseJournalEntry(ctx context.Context, entryID uint, reason string, userID uint) (*domain.JournalEntry, error) {
	var reversal *domain.JournalEntry
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		reversal, err = s.reverseJournalEntryTx(ctx, tx, entryID, reason, userID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return reversal, nil
}

func (s *LedgerService) reverseJournalEntryTx(ctx context.Context, tx *gorm.DB, entryID uint, reason string, userID uint) (*domain.JournalEntry, error) {
	var orig domain.JournalEntry
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("Lines").First(&orig, entryID).Error; err != nil {
		return nil, appErrors.NewAppError("Journal entry not found", 404, err)
	}
	var existingCount int64
	if err := tx.Model(&domain.JournalEntry{}).Where("reversed_entry_id = ?", orig.ID).Count(&existingCount).Error; err != nil {
		return nil, err
	}
	if existingCount > 0 {
		return nil, appErrors.NewAppError("Journal entry has already been reversed", 409, nil)
	}
	if len(orig.Lines) < 2 {
		return nil, appErrors.NewAppError("Journal entry has insufficient lines to reverse", 400, nil)
	}

	revLines := make([]domain.JournalLine, 0, len(orig.Lines))
	for _, l := range orig.Lines {
		revLines = append(revLines, domain.JournalLine{
			AccountID:   l.AccountID,
			Debit:       l.Credit,
			Credit:      l.Debit,
			Description: "Reversal: " + l.Description,
		})
	}
	ref := orig.Reference
	if ref == "" {
		ref = fmt.Sprintf("JE-%05d", orig.ID)
	}
	desc := fmt.Sprintf("Reversal of %s", ref)
	if r := strings.TrimSpace(reason); r != "" {
		desc += ": " + r
	}
	origID := orig.ID
	rev := &domain.JournalEntry{
		Date:            time.Now(),
		Reference:       "REV-" + ref,
		Description:     desc,
		SourceType:      "REVERSAL",
		SourceID:        orig.ID,
		PostedBy:        userID,
		ReversedEntryID: &origID,
		Lines:           revLines,
	}
	if err := s.Post(tx, rev); err != nil {
		return nil, appErrors.NewAppError(err.Error(), 400, err)
	}
	if err := repository.WriteAudit(ctx, tx, &domain.AuditLog{
		Action:   "JOURNAL_ENTRY_REVERSED",
		Entity:   "JournalEntry",
		EntityID: fmt.Sprintf("%d", orig.ID),
		UserID:   userID,
		Changes:  fmt.Sprintf(`{"reversal_id":%d,"reference":%q,"reason":%q}`, rev.ID, rev.Reference, strings.TrimSpace(reason)),
	}); err != nil {
		return nil, err
	}
	return rev, nil
}

// OpeningAccountBalance is one balance line for initial shop setup.
type OpeningAccountBalance struct {
	AccountID   uint
	AccountCode string
	Amount      decimal.Decimal
	Description string
}

// OpeningBalanceInput posts initial Cash/Bank/bKash/AR/AP balances and
// automatically balances the net difference into 3200 Opening Balance Equity.
type OpeningBalanceInput struct {
	Date        time.Time
	Reference   string
	Description string
	Balances    []OpeningAccountBalance
}

// PostOpeningBalances posts initial asset/liability/equity opening balances
// with automatic balancing into 3200 Opening Balance Equity so a shopkeeper
// never has to manually calculate equity offsets.
func (s *LedgerService) PostOpeningBalances(ctx context.Context, input OpeningBalanceInput, userID uint) (*domain.JournalEntry, error) {
	if len(input.Balances) == 0 {
		return nil, appErrors.NewAppError("At least one opening balance line is required", 400, nil)
	}
	postDate := input.Date
	if postDate.IsZero() {
		postDate = time.Now()
	}
	ref := strings.TrimSpace(input.Reference)
	if ref == "" {
		ref = fmt.Sprintf("OB-%d", time.Now().UnixNano())
	}
	desc := strings.TrimSpace(input.Description)
	if desc == "" {
		desc = "Opening account balances"
	}

	var entry *domain.JournalEntry
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var lines []domain.JournalLine
		totalDebit := zero
		totalCredit := zero
		for _, b := range input.Balances {
			amt := units.RoundMoney(b.Amount)
			if amt.IsZero() {
				continue
			}
			if amt.IsNegative() {
				return appErrors.NewAppError("Opening balance amounts must be non-negative", 400, nil)
			}
			var acc domain.Account
			if b.AccountID > 0 {
				if err := tx.First(&acc, b.AccountID).Error; err != nil {
					return appErrors.NewAppError(fmt.Sprintf("Account %d not found", b.AccountID), 404, err)
				}
			} else if strings.TrimSpace(b.AccountCode) != "" {
				if err := tx.Where("code = ?", strings.TrimSpace(b.AccountCode)).First(&acc).Error; err != nil {
					return appErrors.NewAppError(fmt.Sprintf("Account %s not found", b.AccountCode), 404, err)
				}
			} else {
				return appErrors.NewAppError("AccountID or AccountCode is required on opening balance line", 400, nil)
			}
			lineDesc := strings.TrimSpace(b.Description)
			if lineDesc == "" {
				lineDesc = "Opening balance: " + acc.Name
			}
			if acc.Type == domain.AccountAsset || acc.Type == domain.AccountExpense {
				lines = append(lines, domain.JournalLine{AccountID: acc.ID, Debit: amt, Description: lineDesc})
				totalDebit = totalDebit.Add(amt)
			} else {
				lines = append(lines, domain.JournalLine{AccountID: acc.ID, Credit: amt, Description: lineDesc})
				totalCredit = totalCredit.Add(amt)
			}
		}
		if len(lines) == 0 {
			return appErrors.NewAppError("At least one positive opening balance is required", 400, nil)
		}
		netDiff := totalDebit.Sub(totalCredit).Round(4)
		if !netDiff.IsZero() {
			obID, err := s.accountID(tx, domain.AccountCodeOpeningBalanceEquity)
			if err != nil {
				return appErrors.NewAppError("Opening Balance Equity account (3200) not found", 500, err)
			}
			if netDiff.IsPositive() {
				lines = append(lines, domain.JournalLine{AccountID: obID, Credit: netDiff, Description: "Opening Balance Equity"})
			} else {
				lines = append(lines, domain.JournalLine{AccountID: obID, Debit: netDiff.Abs(), Description: "Opening Balance Equity"})
			}
		}
		entry = &domain.JournalEntry{
			Date:        postDate,
			Reference:   ref,
			Description: desc,
			SourceType:  "OPENING",
			PostedBy:    userID,
			Lines:       lines,
		}
		if err := s.Post(tx, entry); err != nil {
			return appErrors.NewAppError(err.Error(), 400, err)
		}
		return repository.WriteAudit(ctx, tx, &domain.AuditLog{
			Action:   "OPENING_BALANCES_POSTED",
			Entity:   "JournalEntry",
			EntityID: fmt.Sprintf("%d", entry.ID),
			UserID:   userID,
			Changes:  fmt.Sprintf(`{"reference":%q,"lines":%d}`, entry.Reference, len(entry.Lines)),
		})
	})
	if err != nil {
		return nil, err
	}
	return entry, nil
}

// JournalFilter selects journal entries for the audit feed.
type JournalFilter struct {
	From       *time.Time
	To         *time.Time
	SourceType string
	AccountID  *uint
	Page       int
	Limit      int
}

func (s *LedgerService) ListJournalEntries(ctx context.Context, filter JournalFilter) ([]domain.JournalEntry, int64, error) {
	query := s.DB.WithContext(ctx).Model(&domain.JournalEntry{})
	if filter.From != nil {
		query = query.Where("date >= ?", *filter.From)
	}
	if filter.To != nil {
		query = query.Where("date <= ?", *filter.To)
	}
	if filter.SourceType != "" {
		query = query.Where("source_type = ?", filter.SourceType)
	}
	if filter.AccountID != nil {
		query = query.Where("id IN (?)", s.DB.Model(&domain.JournalLine{}).
			Select("journal_entry_id").Where("account_id = ?", *filter.AccountID))
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.Limit < 1 || filter.Limit > 200 {
		filter.Limit = 50
	}
	var entries []domain.JournalEntry
	if err := query.Preload("Lines.Account").
		Order("date DESC, id DESC").
		Offset((filter.Page - 1) * filter.Limit).
		Limit(filter.Limit).
		Find(&entries).Error; err != nil {
		return nil, 0, err
	}
	return entries, total, nil
}

// accountID resolves a system account code to its ID.
func (s *LedgerService) accountID(tx *gorm.DB, code string) (uint, error) {
	var acc domain.Account
	if err := tx.Where("code = ?", code).First(&acc).Error; err != nil {
		return 0, fmt.Errorf("account %s not found: %w", code, err)
	}
	return acc.ID, nil
}

// tenderAccountID maps a tender method (cash, safe, bank, card, bkash, credit,
// advance) to its GL account ID. Minimal test DBs without dedicated clearing
// accounts fall back safely to 1000 Cash for non-AR/non-Advance tenders.
func (s *LedgerService) tenderAccountID(tx *gorm.DB, method string) (uint, string, error) {
	code := domain.TenderAccountCode(strings.ToLower(strings.TrimSpace(method)))
	id, err := s.accountID(tx, code)
	if err == nil {
		return id, code, nil
	}
	if code != domain.AccountCodeCash &&
		code != domain.AccountCodeAccountsReceivable &&
		code != domain.AccountCodeCustomerAdvances {
		if cashID, cashErr := s.accountID(tx, domain.AccountCodeCash); cashErr == nil {
			return cashID, domain.AccountCodeCash, nil
		}
	}
	return 0, "", err
}

// PostSale records a completed sale. For a cash sale, cash is debited; for a
// credit (unpaid) sale, accounts receivable is debited instead.
//
//	DR Cash / AR / Bank / Card / bKash   total (incl. tax)
//	DR Sales Discounts                   manualDiscount + loyaltyDiscount (contra-revenue)
//	CR Sales Revenue                     subtotal + manualDiscount (gross of manual, net of promotions)
//	CR Sales Tax Payable                 tax
//	DR COGS                              cost
//	CR Inventory                         cost
func (s *LedgerService) PostSale(tx *gorm.DB, order *domain.Order, cost float64, manualDiscount float64, loyaltyDiscount float64, onCredit bool, postedBy uint) (*domain.JournalEntry, error) {
	total := decimal.NewFromFloat(order.TotalAmount).Round(4)
	tax := decimal.NewFromFloat(order.TaxAmount).Round(4)
	manual := decimal.NewFromFloat(manualDiscount).Round(4)
	loyalty := decimal.NewFromFloat(loyaltyDiscount).Round(4)
	subtotal := decimal.NewFromFloat(order.Subtotal).Round(4)
	if subtotal.IsZero() && !total.IsZero() {
		subtotal = total.Sub(tax).Add(loyalty)
	}
	costDec := decimal.NewFromFloat(cost).Round(4)
	return s.PostSaleDecimal(tx, order, subtotal, tax, total, costDec, manual, loyalty, onCredit, postedBy)
}

// PostSaleDecimal posts a completed single-tender sale using exact decimals.
func (s *LedgerService) PostSaleDecimal(
	tx *gorm.DB,
	order *domain.Order,
	subtotal, tax, total, costDec, manual, loyalty decimal.Decimal,
	onCredit bool,
	postedBy uint,
) (*domain.JournalEntry, error) {
	method := order.PaymentMethod
	if onCredit {
		method = "credit"
	} else if method == "" {
		method = "cash"
	}
	var tenders []TenderLeg
	if total.Round(4).IsPositive() {
		tenders = []TenderLeg{{Method: method, Amount: total.Round(4)}}
	}
	return s.PostSaleWithTenders(tx, order, subtotal, tax, total, costDec, manual, loyalty, tenders, postedBy)
}

// PostSaleWithTenders posts a completed single- or split-tender sale (including
// cash, card clearing, mobile money/bKash, bank, credit/AR, and customer advance
// redemptions) using exact decimal amounts.
func (s *LedgerService) PostSaleWithTenders(
	tx *gorm.DB,
	order *domain.Order,
	subtotal, tax, total, costDec, manual, loyalty decimal.Decimal,
	tenders []TenderLeg,
	postedBy uint,
) (*domain.JournalEntry, error) {
	subtotal = subtotal.Round(4)
	tax = tax.Round(4)
	total = total.Round(4)
	costDec = costDec.Round(4)
	manual = manual.Round(4)
	loyalty = loyalty.Round(4)
	if subtotal.IsZero() && !total.IsZero() {
		subtotal = total.Sub(tax).Add(loyalty)
	}
	grossRevenue := subtotal.Add(manual)

	refPrefix := "RCPT"
	if len(tenders) == 1 && strings.EqualFold(tenders[0].Method, "credit") {
		refPrefix = "SO"
	} else if order.PaymentMethod == "credit" && len(tenders) == 0 {
		refPrefix = "SO"
	}

	revenueID, err := s.accountID(tx, domain.AccountCodeSalesRevenue)
	if err != nil {
		return nil, err
	}
	cogsID, err := s.accountID(tx, domain.AccountCodeCOGS)
	if err != nil {
		return nil, err
	}
	inventoryID, err := s.accountID(tx, domain.AccountCodeInventory)
	if err != nil {
		return nil, err
	}

	entry := &domain.JournalEntry{
		Date:        time.Now(),
		Reference:   fmt.Sprintf("%s-%05d", refPrefix, order.ID),
		Description: fmt.Sprintf("Sale %s", order.OrderNumber),
		SourceType:  "SALE",
		SourceID:    order.ID,
		PostedBy:    postedBy,
		Lines:       []domain.JournalLine{},
	}

	// Merge tender debit legs by resolved GL account ID in deterministic order.
	if total.IsPositive() {
		if len(tenders) == 0 {
			m := order.PaymentMethod
			if m == "" {
				m = "cash"
			}
			tenders = []TenderLeg{{Method: m, Amount: total}}
		}
		type accSum struct {
			accountID uint
			code      string
			amount    decimal.Decimal
		}
		var orderAccs []*accSum
		byAcc := map[uint]*accSum{}
		for _, leg := range tenders {
			amt := leg.Amount.Round(4)
			if !amt.IsPositive() {
				continue
			}
			accID, code, err := s.tenderAccountID(tx, leg.Method)
			if err != nil {
				return nil, err
			}
			if existing, ok := byAcc[accID]; ok {
				existing.amount = existing.amount.Add(amt)
			} else {
				item := &accSum{accountID: accID, code: code, amount: amt}
				byAcc[accID] = item
				orderAccs = append(orderAccs, item)
			}
		}
		for _, item := range orderAccs {
			entry.Lines = append(entry.Lines, domain.JournalLine{
				AccountID:   item.accountID,
				Debit:       item.amount,
				Description: item.code,
			})
		}
	}

	if grossRevenue.IsPositive() {
		entry.Lines = append(entry.Lines,
			domain.JournalLine{AccountID: revenueID, Credit: grossRevenue, Description: "Sales Revenue"},
		)
	}
	// Manual and loyalty discounts are contra-revenue.
	discountTotal := manual.Add(loyalty)
	if discountTotal.IsPositive() {
		discountID, err := s.accountID(tx, domain.AccountCodeSalesDiscounts)
		if err != nil {
			return nil, err
		}
		entry.Lines = append(entry.Lines,
			domain.JournalLine{AccountID: discountID, Debit: discountTotal, Description: "Sales Discounts"},
		)
	}
	// Tax is a liability, never revenue.
	if tax.IsPositive() {
		taxID, err := s.accountID(tx, domain.AccountCodeSalesTaxPayable)
		if err != nil {
			return nil, err
		}
		entry.Lines = append(entry.Lines,
			domain.JournalLine{AccountID: taxID, Credit: tax, Description: "Sales Tax Payable"},
		)
	}
	// Recognize cost of goods sold only if we have a cost figure.
	if costDec.IsPositive() {
		entry.Lines = append(entry.Lines,
			domain.JournalLine{AccountID: cogsID, Debit: costDec, Description: "COGS"},
			domain.JournalLine{AccountID: inventoryID, Credit: costDec, Description: "Inventory"},
		)
	}
	if len(entry.Lines) < 2 {
		return nil, nil
	}
	if err := s.Post(tx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// PostReturn reverses a customer sale:
//
//	DR Sales Returns        net refund (contra-revenue)
//	DR Sales Tax Payable    tax refund
//	CR Cash / AR / Advances total refund
//	DR Inventory            cost of GOOD items returned to stock
//	CR COGS                 same cost
func (s *LedgerService) PostReturn(tx *gorm.DB, ret *domain.Return, order *domain.Order, netRefund, taxRefund, restockCost float64, postedBy uint) (*domain.JournalEntry, error) {
	net := decimal.NewFromFloat(netRefund).Round(4)
	tax := decimal.NewFromFloat(taxRefund).Round(4)
	cost := decimal.NewFromFloat(restockCost).Round(4)
	total := net.Add(tax)
	arCredit := zero
	if order.PaymentMethod == "credit" {
		arCredit = total
	}
	return s.PostReturnWithCredit(tx, ret, order, net, tax, cost, arCredit, zero, postedBy)
}

// PostReturnWithCredit posts a customer return using exact decimals and splits
// credit-order refunds between Accounts Receivable (up to open AR) and Customer
// Advances (any excess credit when the invoice was already paid).
func (s *LedgerService) PostReturnWithCredit(
	tx *gorm.DB,
	ret *domain.Return,
	order *domain.Order,
	net, tax, cost, arCredit, advanceCredit decimal.Decimal,
	postedBy uint,
) (*domain.JournalEntry, error) {
	net = net.Round(4)
	tax = tax.Round(4)
	cost = cost.Round(4)
	arCredit = arCredit.Round(4)
	advanceCredit = advanceCredit.Round(4)
	total := net.Add(tax)

	entry := &domain.JournalEntry{
		Date:        time.Now(),
		Reference:   fmt.Sprintf("RET-%05d", ret.ID),
		Description: fmt.Sprintf("Return #%d for order %s", ret.ID, order.OrderNumber),
		SourceType:  "RETURN",
		SourceID:    ret.ID,
		PostedBy:    postedBy,
		Lines:       []domain.JournalLine{},
	}

	if net.IsPositive() {
		returnsID, err := s.accountID(tx, domain.AccountCodeSalesReturns)
		if err != nil {
			return nil, err
		}
		entry.Lines = append(entry.Lines,
			domain.JournalLine{AccountID: returnsID, Debit: net, Description: "Sales Returns"},
		)
	}
	if tax.IsPositive() {
		taxID, err := s.accountID(tx, domain.AccountCodeSalesTaxPayable)
		if err != nil {
			return nil, err
		}
		entry.Lines = append(entry.Lines,
			domain.JournalLine{AccountID: taxID, Debit: tax, Description: "Sales Tax Payable"},
		)
	}
	if total.IsPositive() {
		nonCashCovered := arCredit.Add(advanceCredit).Round(4)
		if arCredit.IsPositive() {
			arID, err := s.accountID(tx, domain.AccountCodeAccountsReceivable)
			if err != nil {
				return nil, err
			}
			entry.Lines = append(entry.Lines,
				domain.JournalLine{AccountID: arID, Credit: arCredit, Description: "Accounts Receivable"},
			)
		}
		if advanceCredit.IsPositive() {
			advID, err := s.accountID(tx, domain.AccountCodeCustomerAdvances)
			if err != nil {
				return nil, err
			}
			entry.Lines = append(entry.Lines,
				domain.JournalLine{AccountID: advID, Credit: advanceCredit, Description: "Customer Advances"},
			)
		}
		cashRefund := total.Sub(nonCashCovered).Round(4)
		if cashRefund.IsPositive() {
			refundMethod := order.PaymentMethod
			if refundMethod == "" || refundMethod == "split" || refundMethod == "credit" || refundMethod == "advance" {
				refundMethod = "cash"
			}
			cashID, code, err := s.tenderAccountID(tx, refundMethod)
			if err != nil {
				return nil, err
			}
			entry.Lines = append(entry.Lines,
				domain.JournalLine{AccountID: cashID, Credit: cashRefund, Description: code},
			)
		}
	}
	if cost.IsPositive() {
		inventoryID, err := s.accountID(tx, domain.AccountCodeInventory)
		if err != nil {
			return nil, err
		}
		cogsID, err := s.accountID(tx, domain.AccountCodeCOGS)
		if err != nil {
			return nil, err
		}
		entry.Lines = append(entry.Lines,
			domain.JournalLine{AccountID: inventoryID, Debit: cost, Description: "Inventory returned"},
			domain.JournalLine{AccountID: cogsID, Credit: cost, Description: "COGS reversed"},
		)
	}

	if len(entry.Lines) < 2 {
		return nil, nil
	}
	if err := s.Post(tx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// PostVendorReturn removes returned stock from inventory and reduces the
// supplier liability at the batch cost.
//
//	DR Accounts Payable / Vendor Prepayments   cost
//	CR Inventory                               cost
func (s *LedgerService) PostVendorReturn(tx *gorm.DB, ret *domain.PurchaseReturn, cost float64, postedBy uint) (*domain.JournalEntry, error) {
	amount := decimal.NewFromFloat(cost).Round(4)
	return s.PostVendorReturnWithCredit(tx, ret, amount, zero, postedBy)
}

// PostVendorReturnWithCredit posts a vendor return splitting the debit between
// open Accounts Payable and Vendor Prepayments (when returned value exceeds open AP).
func (s *LedgerService) PostVendorReturnWithCredit(tx *gorm.DB, ret *domain.PurchaseReturn, apDebit, prepaymentDebit decimal.Decimal, postedBy uint) (*domain.JournalEntry, error) {
	apDebit = apDebit.Round(4)
	prepaymentDebit = prepaymentDebit.Round(4)
	total := apDebit.Add(prepaymentDebit)
	if !total.IsPositive() {
		return nil, nil
	}
	inventoryID, err := s.accountID(tx, domain.AccountCodeInventory)
	if err != nil {
		return nil, err
	}
	lines := make([]domain.JournalLine, 0, 3)
	if apDebit.IsPositive() {
		apID, err := s.accountID(tx, domain.AccountCodeAccountsPayable)
		if err != nil {
			return nil, err
		}
		lines = append(lines, domain.JournalLine{AccountID: apID, Debit: apDebit, Description: "Accounts Payable"})
	}
	if prepaymentDebit.IsPositive() {
		prepID, err := s.accountID(tx, domain.AccountCodeVendorPrepayments)
		if err != nil {
			return nil, err
		}
		lines = append(lines, domain.JournalLine{AccountID: prepID, Debit: prepaymentDebit, Description: "Vendor Prepayments"})
	}
	lines = append(lines, domain.JournalLine{AccountID: inventoryID, Credit: total, Description: "Inventory"})

	entry := &domain.JournalEntry{
		Date:        time.Now(),
		Reference:   fmt.Sprintf("PRET-%05d", ret.ID),
		Description: fmt.Sprintf("Vendor return #%d", ret.ID),
		SourceType:  "PURCHASE_RETURN",
		SourceID:    ret.ID,
		PostedBy:    postedBy,
		Lines:       lines,
	}
	if err := s.Post(tx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// PostStockAdjustment values a manual stock move.
func (s *LedgerService) PostStockAdjustment(tx *gorm.DB, adj *domain.StockAdjustment, cost float64, postedBy uint) (*domain.JournalEntry, error) {
	return s.PostStockAdjustmentDecimal(tx, adj, decimal.NewFromFloat(cost), postedBy)
}

// PostStockAdjustmentDecimal posts a stock adjustment using exact decimal
// valuation and reason-driven account mapping:
//   - STOCK_IN:  OPENING_STOCK / OPENING_BALANCE → 3200 Opening Balance Equity; else 4900 Gain
//   - STOCK_OUT: OWNER_USE / OWNER_DRAWINGS → 3100 Owner's Drawings;
//     FREE_SAMPLE / PROMO_GIVEAWAY / MARKETING → 5400 Marketing & Samples; else 5100 Shrinkage
func (s *LedgerService) PostStockAdjustmentDecimal(tx *gorm.DB, adj *domain.StockAdjustment, cost decimal.Decimal, postedBy uint) (*domain.JournalEntry, error) {
	amount := cost.Round(4)
	if !amount.IsPositive() {
		return nil, nil
	}
	inventoryID, err := s.accountID(tx, domain.AccountCodeInventory)
	if err != nil {
		return nil, err
	}

	reason := strings.ToUpper(strings.TrimSpace(adj.ReasonCode))
	var counterAccount string
	switch adj.Type {
	case "STOCK_IN":
		switch reason {
		case "OPENING_STOCK", "OPENING_BALANCE":
			counterAccount = domain.AccountCodeOpeningBalanceEquity
		default:
			counterAccount = domain.AccountCodeInventoryAdjustmentGain
		}
	case "STOCK_OUT":
		switch reason {
		case "OWNER_USE", "OWNER_DRAWINGS", "OWNER_PERSONAL_USE":
			counterAccount = domain.AccountCodeOwnerDrawings
		case "FREE_SAMPLE", "PROMO_GIVEAWAY", "MARKETING":
			counterAccount = domain.AccountCodeMarketingExpense
		default:
			counterAccount = domain.AccountCodeShrinkageExpense
		}
	default:
		return nil, nil
	}
	counterID, err := s.accountID(tx, counterAccount)
	if err != nil {
		return nil, err
	}

	lines := []domain.JournalLine{
		{AccountID: inventoryID, Debit: amount, Description: "Inventory"},
		{AccountID: counterID, Credit: amount, Description: counterAccount},
	}
	if adj.Type == "STOCK_OUT" {
		lines = []domain.JournalLine{
			{AccountID: counterID, Debit: amount, Description: counterAccount},
			{AccountID: inventoryID, Credit: amount, Description: "Inventory"},
		}
	}

	entry := &domain.JournalEntry{
		Date:        adj.AdjustedAt,
		Reference:   fmt.Sprintf("ADJ-%05d", adj.ID),
		Description: fmt.Sprintf("Stock adjustment %s (%s)", adj.Type, adj.ReasonCode),
		SourceType:  "ADJUSTMENT",
		SourceID:    adj.ID,
		PostedBy:    postedBy,
		Lines:       lines,
	}
	if entry.Date.IsZero() {
		entry.Date = time.Now()
	}
	if err := s.Post(tx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// PostPayment records money received from a customer against accounts receivable
// and, for any unapplied overpayment, customer advances.
func (s *LedgerService) PostPayment(tx *gorm.DB, payment *domain.Payment) (*domain.JournalEntry, error) {
	amount := payment.Amount.Round(4)
	unapplied := payment.UnappliedAmount.Round(4)
	if unapplied.IsNegative() {
		unapplied = zero
	}
	if unapplied.GreaterThan(amount) {
		unapplied = amount
	}
	applied := amount.Sub(unapplied)

	tenderID, tenderCode, err := s.tenderAccountID(tx, payment.Method)
	if err != nil {
		return nil, err
	}
	lines := []domain.JournalLine{
		{AccountID: tenderID, Debit: amount, Description: tenderCode},
	}
	if applied.IsPositive() {
		arID, err := s.accountID(tx, domain.AccountCodeAccountsReceivable)
		if err != nil {
			return nil, err
		}
		lines = append(lines, domain.JournalLine{AccountID: arID, Credit: applied, Description: "Accounts Receivable"})
	}
	if unapplied.IsPositive() {
		advID, err := s.accountID(tx, domain.AccountCodeCustomerAdvances)
		if err != nil {
			return nil, err
		}
		lines = append(lines, domain.JournalLine{AccountID: advID, Credit: unapplied, Description: "Customer Advances"})
	}

	entry := &domain.JournalEntry{
		Date:        payment.ReceivedAt,
		Reference:   fmt.Sprintf("PMT-%05d", payment.ID),
		Description: fmt.Sprintf("Payment received (customer %d)", payment.CustomerID),
		SourceType:  "PAYMENT",
		SourceID:    payment.ID,
		PostedBy:    payment.ReceivedBy,
		Lines:       lines,
	}
	if err := s.Post(tx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// PostPurchaseReceipt records stock received from a supplier on credit.
func (s *LedgerService) PostPurchaseReceipt(tx *gorm.DB, po *domain.PurchaseOrder, value float64, postedBy uint) (*domain.JournalEntry, error) {
	return s.PostPurchaseReceiptDecimal(tx, po, decimal.NewFromFloat(value), postedBy)
}

// PostPurchaseReceiptDecimal posts goods received using exact decimal valuation.
func (s *LedgerService) PostPurchaseReceiptDecimal(tx *gorm.DB, po *domain.PurchaseOrder, value decimal.Decimal, postedBy uint) (*domain.JournalEntry, error) {
	return s.PostPurchaseReceiptWithExtras(tx, po, value, zero, zero, "ap", postedBy)
}

// PostPurchaseReceiptWithExtras posts a PO goods receipt with optional Input VAT
// (DR 1400 Input VAT Receivable) and Landed Cost capitalization (DR 1200 Inventory,
// credited to Accounts Payable or the selected payment method).
func (s *LedgerService) PostPurchaseReceiptWithExtras(
	tx *gorm.DB,
	po *domain.PurchaseOrder,
	goodsValue, inputVAT, landedCost decimal.Decimal,
	landedCostMethod string,
	postedBy uint,
) (*domain.JournalEntry, error) {
	goodsValue = goodsValue.Round(4)
	inputVAT = inputVAT.Round(4)
	landedCost = landedCost.Round(4)
	if goodsValue.IsNegative() || inputVAT.IsNegative() || landedCost.IsNegative() {
		return nil, fmt.Errorf("purchase receipt amounts must be non-negative")
	}
	inventoryDebit := goodsValue.Add(landedCost).Round(4)
	if !inventoryDebit.IsPositive() && !inputVAT.IsPositive() {
		return nil, fmt.Errorf("purchase receipt value must be positive")
	}

	var lines []domain.JournalLine
	if inventoryDebit.IsPositive() {
		inventoryID, err := s.accountID(tx, domain.AccountCodeInventory)
		if err != nil {
			return nil, err
		}
		lines = append(lines, domain.JournalLine{AccountID: inventoryID, Debit: inventoryDebit, Description: "Inventory"})
	}
	if inputVAT.IsPositive() {
		vatID, err := s.accountID(tx, domain.AccountCodeInputVATReceivable)
		if err != nil {
			return nil, err
		}
		lines = append(lines, domain.JournalLine{AccountID: vatID, Debit: inputVAT, Description: "Input VAT Receivable"})
	}

	method := strings.ToLower(strings.TrimSpace(landedCostMethod))
	if method == "" {
		method = "ap"
	}
	apTotal := goodsValue.Add(inputVAT).Round(4)
	if landedCost.IsPositive() && method == "ap" {
		apTotal = apTotal.Add(landedCost).Round(4)
	}
	if apTotal.IsPositive() {
		apID, err := s.accountID(tx, domain.AccountCodeAccountsPayable)
		if err != nil {
			return nil, err
		}
		lines = append(lines, domain.JournalLine{AccountID: apID, Credit: apTotal, Description: "Accounts Payable"})
	}
	if landedCost.IsPositive() && method != "ap" {
		tenderID, tenderCode, err := s.tenderAccountID(tx, method)
		if err != nil {
			return nil, err
		}
		lines = append(lines, domain.JournalLine{AccountID: tenderID, Credit: landedCost, Description: tenderCode + " (landed cost)"})
	}

	entry := &domain.JournalEntry{
		Date:        time.Now(),
		Reference:   fmt.Sprintf("GRN-%05d", po.ID),
		Description: fmt.Sprintf("Goods received (PO #%d)", po.ID),
		SourceType:  "PURCHASE",
		SourceID:    po.ID,
		PostedBy:    postedBy,
		Lines:       lines,
	}
	if err := s.Post(tx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// PostSupplierPayment records money paid to a supplier against accounts payable
// and, for any unapplied overpayment, vendor prepayments.
func (s *LedgerService) PostSupplierPayment(tx *gorm.DB, payment *domain.SupplierPayment) (*domain.JournalEntry, error) {
	amount := payment.Amount.Round(4)
	unapplied := payment.UnappliedAmount.Round(4)
	if unapplied.IsNegative() {
		unapplied = zero
	}
	if unapplied.GreaterThan(amount) {
		unapplied = amount
	}
	applied := amount.Sub(unapplied)

	tenderID, tenderCode, err := s.tenderAccountID(tx, payment.Method)
	if err != nil {
		return nil, err
	}
	lines := make([]domain.JournalLine, 0, 3)
	if applied.IsPositive() {
		apID, err := s.accountID(tx, domain.AccountCodeAccountsPayable)
		if err != nil {
			return nil, err
		}
		lines = append(lines, domain.JournalLine{AccountID: apID, Debit: applied, Description: "Accounts Payable"})
	}
	if unapplied.IsPositive() {
		prepID, err := s.accountID(tx, domain.AccountCodeVendorPrepayments)
		if err != nil {
			return nil, err
		}
		lines = append(lines, domain.JournalLine{AccountID: prepID, Debit: unapplied, Description: "Vendor Prepayments"})
	}
	lines = append(lines, domain.JournalLine{AccountID: tenderID, Credit: amount, Description: tenderCode})

	entry := &domain.JournalEntry{
		Date:        payment.PaidAt,
		Reference:   fmt.Sprintf("SPMT-%05d", payment.ID),
		Description: fmt.Sprintf("Payment to supplier %d", payment.SupplierID),
		SourceType:  "SUPPLIER_PAYMENT",
		SourceID:    payment.ID,
		PostedBy:    payment.PaidBy,
		Lines:       lines,
	}
	if err := s.Post(tx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// PostCashDrop posts a cash drawer safe drop: DR 1010 Safe Cash / CR 1000 Cash.
func (s *LedgerService) PostCashDrop(tx *gorm.DB, drop *domain.CashDrop, postedBy uint) (*domain.JournalEntry, error) {
	amount := units.RoundMoney(units.Dec(drop.Amount))
	if !amount.IsPositive() {
		return nil, nil
	}
	safeID, safeCode, err := s.tenderAccountID(tx, "safe")
	if err != nil {
		return nil, err
	}
	cashID, err := s.accountID(tx, domain.AccountCodeCash)
	if err != nil {
		return nil, err
	}
	if safeID == cashID {
		// Minimal DB without 1010 Safe Cash: skip no-op self-transfer.
		return nil, nil
	}
	desc := "Cash safe drop"
	if strings.TrimSpace(drop.Reason) != "" {
		desc += ": " + strings.TrimSpace(drop.Reason)
	}
	entry := &domain.JournalEntry{
		Date:        drop.DroppedAt,
		Reference:   fmt.Sprintf("DROP-%05d", drop.ID),
		Description: desc,
		SourceType:  "CASH_DROP",
		SourceID:    drop.ID,
		PostedBy:    postedBy,
		Lines: []domain.JournalLine{
			{AccountID: safeID, Debit: amount, Description: safeCode},
			{AccountID: cashID, Credit: amount, Description: domain.AccountCodeCash},
		},
	}
	if err := s.Post(tx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// PostCashDrawerVariance posts shift closing over/short variances into 5200 Cash Over/Short.
func (s *LedgerService) PostCashDrawerVariance(tx *gorm.DB, session *domain.CashDrawerSession, varianceDec decimal.Decimal, postedBy uint) (*domain.JournalEntry, error) {
	variance := units.RoundMoney(varianceDec)
	if variance.IsZero() {
		return nil, nil
	}
	cashID, err := s.accountID(tx, domain.AccountCodeCash)
	if err != nil {
		return nil, err
	}
	overShortID, err := s.accountID(tx, domain.AccountCodeCashOverShort)
	if err != nil {
		return nil, err
	}
	absAmt := variance.Abs()
	var lines []domain.JournalLine
	if variance.IsNegative() {
		// Shortage: actual cash < system cash -> DR Cash Over/Short, CR Cash
		lines = []domain.JournalLine{
			{AccountID: overShortID, Debit: absAmt, Description: "Cash drawer shortage"},
			{AccountID: cashID, Credit: absAmt, Description: "Cash drawer shortage"},
		}
	} else {
		// Overage: actual cash > system cash -> DR Cash, CR Cash Over/Short
		lines = []domain.JournalLine{
			{AccountID: cashID, Debit: absAmt, Description: "Cash drawer overage"},
			{AccountID: overShortID, Credit: absAmt, Description: "Cash drawer overage"},
		}
	}
	entry := &domain.JournalEntry{
		Date:        time.Now(),
		Reference:   fmt.Sprintf("CDVAR-%05d", session.ID),
		Description: fmt.Sprintf("Cash drawer #%d closing variance", session.ID),
		SourceType:  "CASH_VARIANCE",
		SourceID:    session.ID,
		PostedBy:    postedBy,
		Lines:       lines,
	}
	if err := s.Post(tx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// PostExpense posts an operating expense: DR expense account / CR tender account.
func (s *LedgerService) PostExpense(tx *gorm.DB, exp *domain.Expense) (*domain.JournalEntry, error) {
	amount := units.RoundMoney(exp.Amount)
	if !amount.IsPositive() {
		return nil, fmt.Errorf("expense amount must be positive")
	}
	tenderID, tenderCode, err := s.tenderAccountID(tx, exp.PaymentMethod)
	if err != nil {
		return nil, err
	}
	desc := fmt.Sprintf("Expense (%s)", exp.Category)
	if strings.TrimSpace(exp.VendorName) != "" {
		desc += " - " + strings.TrimSpace(exp.VendorName)
	}
	entry := &domain.JournalEntry{
		Date:        exp.Date,
		Reference:   exp.Reference,
		Description: desc,
		SourceType:  "EXPENSE",
		SourceID:    exp.ID,
		PostedBy:    exp.RecordedBy,
		Lines: []domain.JournalLine{
			{AccountID: exp.AccountID, Debit: amount, Description: exp.Category},
			{AccountID: tenderID, Credit: amount, Description: tenderCode},
		},
	}
	if err := s.Post(tx, entry); err != nil {
		return nil, err
	}
	return entry, nil
}

// TrialBalanceRow is one account's summed debits and credits across all posted entries.
type TrialBalanceRow struct {
	AccountID   uint            `json:"AccountID"`
	Code        string          `json:"Code"`
	Name        string          `json:"Name"`
	Type        string          `json:"Type"`
	TotalDebit  decimal.Decimal `json:"TotalDebit"`
	TotalCredit decimal.Decimal `json:"TotalCredit"`
	// Balance is the net (debit-positive for asset/expense, credit-positive otherwise).
	Balance decimal.Decimal `json:"Balance"`
}

// TrialBalance aggregates all posted journal lines per account. The grand total
// of debits must equal the grand total of credits — the books balance.
func (s *LedgerService) TrialBalance(from, to *time.Time) ([]TrialBalanceRow, error) {
	return s.trialBalanceWithDB(s.DB, from, to)
}

func (s *LedgerService) trialBalanceWithDB(db *gorm.DB, from, to *time.Time) ([]TrialBalanceRow, error) {
	q := db.Table("journal_lines").
		Select(`accounts.id as account_id, accounts.code, accounts.name, accounts.type,
			COALESCE(SUM(journal_lines.debit), 0) as total_debit,
			COALESCE(SUM(journal_lines.credit), 0) as total_credit`).
		Joins("JOIN accounts ON accounts.id = journal_lines.account_id").
		Joins("JOIN journal_entries ON journal_entries.id = journal_lines.journal_entry_id").
		Where("journal_lines.deleted_at IS NULL AND journal_entries.deleted_at IS NULL AND accounts.deleted_at IS NULL")
	if from != nil {
		q = q.Where("journal_entries.date >= ?", *from)
	}
	if to != nil {
		q = q.Where("journal_entries.date <= ?", *to)
	}
	q = q.Group("accounts.id, accounts.code, accounts.name, accounts.type").
		Order("accounts.code")

	var rows []TrialBalanceRow
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].TotalDebit = rows[i].TotalDebit.Round(4)
		rows[i].TotalCredit = rows[i].TotalCredit.Round(4)
		if rows[i].Type == string(domain.AccountAsset) || rows[i].Type == string(domain.AccountExpense) {
			rows[i].Balance = rows[i].TotalDebit.Sub(rows[i].TotalCredit).Round(4)
		} else {
			rows[i].Balance = rows[i].TotalCredit.Sub(rows[i].TotalDebit).Round(4)
		}
	}
	return rows, nil
}

// IncomeStatement summarizes revenue and expenses for a period.
type IncomeStatement struct {
	Revenue     decimal.Decimal `json:"Revenue"`
	COGS        decimal.Decimal `json:"COGS"`
	GrossProfit decimal.Decimal `json:"GrossProfit"`
	Expenses    decimal.Decimal `json:"Expenses"` // non-COGS expenses
	NetIncome   decimal.Decimal `json:"NetIncome"`
}

// IncomeStatement computes revenue, COGS, and net income for the period.
func (s *LedgerService) IncomeStatement(from, to *time.Time) (*IncomeStatement, error) {
	rows, err := s.TrialBalance(from, to)
	if err != nil {
		return nil, err
	}
	stmt := &IncomeStatement{}
	cogs := decimal.Zero
	expenses := decimal.Zero
	for _, r := range rows {
		switch r.Type {
		case string(domain.AccountRevenue):
			stmt.Revenue = stmt.Revenue.Add(r.Balance)
		case string(domain.AccountExpense):
			if r.Code == domain.AccountCodeCOGS {
				cogs = cogs.Add(r.Balance)
			} else {
				expenses = expenses.Add(r.Balance)
			}
		}
	}
	stmt.COGS = cogs
	stmt.Expenses = expenses
	stmt.GrossProfit = stmt.Revenue.Sub(stmt.COGS)
	stmt.NetIncome = stmt.GrossProfit.Sub(stmt.Expenses)
	return stmt, nil
}

// BalanceSheet summarizes the accounting equation: Assets = Liabilities + Equity.
type BalanceSheet struct {
	AsOf                      *time.Time      `json:"AsOf,omitempty"`
	Assets                    decimal.Decimal `json:"Assets"`
	Liabilities               decimal.Decimal `json:"Liabilities"`
	Equity                    decimal.Decimal `json:"Equity"`
	RetainedEarnings          decimal.Decimal `json:"RetainedEarnings"` // cumulative unclosed net income rolled into equity
	TotalLiabilitiesAndEquity decimal.Decimal `json:"TotalLiabilitiesAndEquity"`
	Balanced                  bool            `json:"Balanced"`
}

// BalanceSheet computes cumulative point-in-time assets, liabilities, equity,
// and unclosed retained earnings as of the `to` date.
func (s *LedgerService) BalanceSheet(_ *time.Time, to *time.Time) (*BalanceSheet, error) {
	rows, err := s.TrialBalance(nil, to)
	if err != nil {
		return nil, err
	}
	bs := &BalanceSheet{AsOf: to}
	for _, r := range rows {
		switch r.Type {
		case string(domain.AccountAsset):
			bs.Assets = bs.Assets.Add(r.Balance)
		case string(domain.AccountLiability):
			bs.Liabilities = bs.Liabilities.Add(r.Balance)
		case string(domain.AccountEquity):
			bs.Equity = bs.Equity.Add(r.Balance)
		}
	}
	income, err := s.IncomeStatement(nil, to)
	if err != nil {
		return nil, err
	}
	bs.RetainedEarnings = income.NetIncome
	bs.Equity = bs.Equity.Add(income.NetIncome)
	bs.TotalLiabilitiesAndEquity = bs.Liabilities.Add(bs.Equity)
	bs.Balanced = bs.Assets.Equal(bs.TotalLiabilitiesAndEquity)
	return bs, nil
}
