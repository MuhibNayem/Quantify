package services

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/repository"
)

type AccountingPeriodService struct {
	DB *gorm.DB
}

func NewAccountingPeriodService(db *gorm.DB) *AccountingPeriodService {
	return &AccountingPeriodService{DB: db}
}

type CreateAccountingPeriodInput struct {
	Name      string
	StartDate time.Time
	EndDate   time.Time
	Notes     string
	CreatedBy uint
}

func (s *AccountingPeriodService) List(ctx context.Context) ([]domain.AccountingPeriod, error) {
	var periods []domain.AccountingPeriod
	if err := s.DB.WithContext(ctx).Order("start_date DESC").Find(&periods).Error; err != nil {
		return nil, appErrors.NewAppError("Failed to list accounting periods", 500, err)
	}
	return periods, nil
}

func (s *AccountingPeriodService) Create(ctx context.Context, input CreateAccountingPeriodInput) (*domain.AccountingPeriod, error) {
	if input.StartDate.IsZero() || input.EndDate.IsZero() {
		return nil, appErrors.NewAppError("Period start and end dates are required", 400, nil)
	}
	start := startOfDay(input.StartDate)
	end := endOfDay(input.EndDate)
	if !start.Before(end) {
		return nil, appErrors.NewAppError("Period end must be after start", 400, nil)
	}
	var period domain.AccountingPeriod
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var overlap int64
		if err := tx.Model(&domain.AccountingPeriod{}).
			Where("start_date <= ? AND end_date >= ?", end, start).
			Count(&overlap).Error; err != nil {
			return err
		}
		if overlap > 0 {
			return appErrors.NewAppError("Accounting periods cannot overlap", 409, nil)
		}
		period = domain.AccountingPeriod{
			Name:      input.Name,
			StartDate: start,
			EndDate:   end,
			Status:    domain.AccountingPeriodOpen,
			Notes:     input.Notes,
		}
		if period.Name == "" {
			period.Name = start.Format("2006-01") + " period"
		}
		if err := tx.Create(&period).Error; err != nil {
			return err
		}
		return writePeriodAudit(ctx, tx, "ACCOUNTING_PERIOD_CREATE", period.ID, input.CreatedBy, period)
	})
	if err != nil {
		return nil, err
	}
	return &period, nil
}

func (s *AccountingPeriodService) Close(ctx context.Context, id, userID uint) (*domain.AccountingPeriod, error) {
	var period domain.AccountingPeriod
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&period, id).Error; err != nil {
			return appErrors.NewAppError("Accounting period not found", 404, err)
		}
		if period.Status == domain.AccountingPeriodClosed {
			return appErrors.NewAppError("Accounting period is already closed", 409, nil)
		}
		now := time.Now()
		if err := tx.Model(&period).Updates(map[string]interface{}{
			"status":    domain.AccountingPeriodClosed,
			"closed_by": userID,
			"closed_at": now,
		}).Error; err != nil {
			return err
		}
		return writePeriodAudit(ctx, tx, "ACCOUNTING_PERIOD_CLOSE", period.ID, userID, map[string]interface{}{
			"name": period.Name, "start": period.StartDate, "end": period.EndDate,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

func (s *AccountingPeriodService) Reopen(ctx context.Context, id, userID uint) (*domain.AccountingPeriod, error) {
	var period domain.AccountingPeriod
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&period, id).Error; err != nil {
			return appErrors.NewAppError("Accounting period not found", 404, err)
		}
		if period.Status != domain.AccountingPeriodClosed {
			return appErrors.NewAppError("Only a closed accounting period can be reopened", 409, nil)
		}
		if err := tx.Model(&period).Updates(map[string]interface{}{
			"status": domain.AccountingPeriodOpen, "closed_by": nil, "closed_at": nil,
		}).Error; err != nil {
			return err
		}
		return writePeriodAudit(ctx, tx, "ACCOUNTING_PERIOD_REOPEN", period.ID, userID, map[string]interface{}{
			"name": period.Name, "start": period.StartDate, "end": period.EndDate,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, id)
}

// CloseFiscalYear posts a balanced year-end closing journal entry that zeroes
// all REVENUE and EXPENSE accounts into 3300 Retained Earnings as of the
// period's EndDate, then closes the accounting period. Because nominal accounts
// are zeroed into Retained Earnings on the ledger, BalanceSheet remains
// balanced without double-counting prior-year income.
func (s *AccountingPeriodService) CloseFiscalYear(ctx context.Context, id, userID uint) (*domain.AccountingPeriod, *domain.JournalEntry, error) {
	var closingEntry *domain.JournalEntry
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var period domain.AccountingPeriod
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&period, id).Error; err != nil {
			return appErrors.NewAppError("Accounting period not found", 404, err)
		}
		if period.Status == domain.AccountingPeriodClosed {
			return appErrors.NewAppError("Accounting period is already closed", 409, nil)
		}

		ledger := NewLedgerService(s.DB)
		rows, err := ledger.trialBalanceWithDB(tx, nil, &period.EndDate)
		if err != nil {
			return err
		}

		var lines []domain.JournalLine
		totalDebit := decimal.Zero
		totalCredit := decimal.Zero
		for _, r := range rows {
			if r.Balance.IsZero() {
				continue
			}
			switch r.Type {
			case string(domain.AccountRevenue):
				if r.Balance.IsPositive() {
					amt := r.Balance.Round(4)
					lines = append(lines, domain.JournalLine{
						AccountID:   r.AccountID,
						Debit:       amt,
						Description: "Year-end close: " + r.Name,
					})
					totalDebit = totalDebit.Add(amt)
				} else {
					amt := r.Balance.Abs().Round(4)
					lines = append(lines, domain.JournalLine{
						AccountID:   r.AccountID,
						Credit:      amt,
						Description: "Year-end close: " + r.Name,
					})
					totalCredit = totalCredit.Add(amt)
				}
			case string(domain.AccountExpense):
				if r.Balance.IsPositive() {
					amt := r.Balance.Round(4)
					lines = append(lines, domain.JournalLine{
						AccountID:   r.AccountID,
						Credit:      amt,
						Description: "Year-end close: " + r.Name,
					})
					totalCredit = totalCredit.Add(amt)
				} else {
					amt := r.Balance.Abs().Round(4)
					lines = append(lines, domain.JournalLine{
						AccountID:   r.AccountID,
						Debit:       amt,
						Description: "Year-end close: " + r.Name,
					})
					totalDebit = totalDebit.Add(amt)
				}
			}
		}

		if len(lines) > 0 {
			netIncome := totalDebit.Sub(totalCredit).Round(4)
			if !netIncome.IsZero() {
				reID, err := ledger.accountID(tx, domain.AccountCodeRetainedEarnings)
				if err != nil {
					return appErrors.NewAppError("Retained Earnings account (3300) not found", 500, err)
				}
				if netIncome.IsPositive() {
					lines = append(lines, domain.JournalLine{
						AccountID:   reID,
						Credit:      netIncome,
						Description: "Net income closed to Retained Earnings",
					})
				} else {
					lines = append(lines, domain.JournalLine{
						AccountID:   reID,
						Debit:       netIncome.Abs(),
						Description: "Net loss closed to Retained Earnings",
					})
				}
			}
			// Guard against degenerate zero-net single-line edge cases: at least 2 lines must exist.
			if len(lines) >= 2 {
				entry := &domain.JournalEntry{
					Date:        period.EndDate,
					Reference:   fmt.Sprintf("YEC-%s-%d", period.EndDate.Format("20060102"), period.ID),
					Description: fmt.Sprintf("Fiscal year-end closing for %s", period.Name),
					SourceType:  "CLOSING",
					SourceID:    period.ID,
					PostedBy:    userID,
					Lines:       lines,
				}
				if err := ledger.Post(tx, entry); err != nil {
					return err
				}
				closingEntry = entry
			}
		}

		now := time.Now()
		if err := tx.Model(&period).Updates(map[string]interface{}{
			"status":    domain.AccountingPeriodClosed,
			"closed_by": userID,
			"closed_at": now,
		}).Error; err != nil {
			return err
		}
		var entryID uint
		if closingEntry != nil {
			entryID = closingEntry.ID
		}
		return writePeriodAudit(ctx, tx, "FISCAL_YEAR_CLOSE", period.ID, userID, map[string]interface{}{
			"name": period.Name, "end": period.EndDate, "closing_journal_entry_id": entryID,
		})
	})
	if err != nil {
		return nil, nil, err
	}
	period, err := s.Get(ctx, id)
	return period, closingEntry, err
}

func (s *AccountingPeriodService) Get(ctx context.Context, id uint) (*domain.AccountingPeriod, error) {
	var period domain.AccountingPeriod
	if err := s.DB.WithContext(ctx).First(&period, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, appErrors.NewAppError("Accounting period not found", 404, err)
		}
		return nil, appErrors.NewAppError("Failed to fetch accounting period", 500, err)
	}
	return &period, nil
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

func endOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 23, 59, 59, int(999*time.Millisecond), t.Location())
}

func writePeriodAudit(ctx context.Context, tx *gorm.DB, action string, id, userID uint, changes interface{}) error {
	encoded, err := marshalAudit(changes)
	if err != nil {
		return err
	}
	entry := &domain.AuditLog{
		Action:   action,
		Entity:   "AccountingPeriod",
		EntityID: fmt.Sprintf("%d", id),
		UserID:   userID,
		Changes:  encoded,
	}
	return repository.WriteAudit(ctx, tx, entry)
}

func marshalAudit(value interface{}) (string, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// ensurePostingOpen rejects journal entries that fall in a closed period.
// Deployments that predate the period table remain permissive until the
// migration creates it.
func ensurePostingOpen(tx *gorm.DB, date time.Time) error {
	if !tx.Migrator().HasTable(&domain.AccountingPeriod{}) {
		return nil
	}
	var periods []domain.AccountingPeriod
	if err := tx.Where("start_date <= ? AND end_date >= ?", date, date).Find(&periods).Error; err != nil {
		return err
	}
	for _, period := range periods {
		if period.Status != domain.AccountingPeriodOpen {
			return fmt.Errorf("accounting period %q is closed", period.Name)
		}
	}
	return nil
}
