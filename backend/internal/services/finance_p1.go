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

// ChartOfAccountsService manages the general ledger chart of accounts.
type ChartOfAccountsService struct {
	DB *gorm.DB
}

func NewChartOfAccountsService(db *gorm.DB) *ChartOfAccountsService {
	return &ChartOfAccountsService{DB: db}
}

type CreateAccountInput struct {
	Code        string
	Name        string
	Type        domain.AccountType
	Description string
}

type UpdateAccountInput struct {
	Name        *string
	Description *string
	IsActive    *bool
}

func (s *ChartOfAccountsService) List(ctx context.Context, activeOnly bool) ([]domain.Account, error) {
	q := s.DB.WithContext(ctx).Order("code ASC")
	if activeOnly {
		q = q.Where("is_active = ?", true)
	}
	var accounts []domain.Account
	if err := q.Find(&accounts).Error; err != nil {
		return nil, appErrors.NewAppError("Failed to list accounts", 500, err)
	}
	return accounts, nil
}

func (s *ChartOfAccountsService) Create(ctx context.Context, input CreateAccountInput) (*domain.Account, error) {
	code := strings.TrimSpace(input.Code)
	name := strings.TrimSpace(input.Name)
	if code == "" || name == "" {
		return nil, appErrors.NewAppError("Account code and name are required", 400, nil)
	}
	accType := domain.AccountType(strings.ToUpper(strings.TrimSpace(string(input.Type))))
	switch accType {
	case domain.AccountAsset, domain.AccountLiability, domain.AccountEquity, domain.AccountRevenue, domain.AccountExpense:
	default:
		return nil, appErrors.NewAppError("Invalid account type (must be ASSET, LIABILITY, EQUITY, REVENUE, or EXPENSE)", 400, nil)
	}

	var acc domain.Account
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing domain.Account
		if err := tx.Unscoped().Where("code = ?", code).First(&existing).Error; err == nil {
			if !existing.DeletedAt.Valid {
				return appErrors.NewAppError("An account with this code already exists", 409, nil)
			}
			if err := tx.Unscoped().Model(&existing).Updates(map[string]interface{}{
				"deleted_at":  nil,
				"name":        name,
				"type":        accType,
				"description": strings.TrimSpace(input.Description),
				"is_active":   true,
				"system":      false,
			}).Error; err != nil {
				return err
			}
			return tx.First(&acc, existing.ID).Error
		}
		acc = domain.Account{
			Code:        code,
			Name:        name,
			Type:        accType,
			Description: strings.TrimSpace(input.Description),
			IsActive:    true,
			System:      false,
		}
		return tx.Create(&acc).Error
	})
	if err != nil {
		return nil, err
	}
	return &acc, nil
}

func (s *ChartOfAccountsService) Update(ctx context.Context, id uint, input UpdateAccountInput) (*domain.Account, error) {
	var acc domain.Account
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&acc, id).Error; err != nil {
			return appErrors.NewAppError("Account not found", 404, err)
		}
		updates := map[string]interface{}{}
		if input.Name != nil {
			n := strings.TrimSpace(*input.Name)
			if n == "" {
				return appErrors.NewAppError("Account name cannot be empty", 400, nil)
			}
			updates["name"] = n
		}
		if input.Description != nil {
			updates["description"] = strings.TrimSpace(*input.Description)
		}
		if input.IsActive != nil {
			if acc.System && !*input.IsActive {
				return appErrors.NewAppError("System accounts cannot be deactivated", 409, nil)
			}
			updates["is_active"] = *input.IsActive
		}
		if len(updates) == 0 {
			return nil
		}
		return tx.Model(&acc).Updates(updates).Error
	})
	if err != nil {
		return nil, err
	}
	if err := s.DB.WithContext(ctx).First(&acc, id).Error; err != nil {
		return nil, err
	}
	return &acc, nil
}

func (s *ChartOfAccountsService) Delete(ctx context.Context, id uint) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var acc domain.Account
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&acc, id).Error; err != nil {
			return appErrors.NewAppError("Account not found", 404, err)
		}
		if acc.System {
			return appErrors.NewAppError("System accounts cannot be deleted", 409, nil)
		}
		var lineCount int64
		if err := tx.Model(&domain.JournalLine{}).Where("account_id = ?", acc.ID).Count(&lineCount).Error; err != nil {
			return err
		}
		if lineCount > 0 {
			return appErrors.NewAppError("Cannot delete account with posted journal lines", 409, nil)
		}
		return tx.Delete(&acc).Error
	})
}

// ── Shop Operating Expenses ───────────────────────────────────────────────

type ExpenseService struct {
	DB *gorm.DB
}

func NewExpenseService(db *gorm.DB) *ExpenseService {
	return &ExpenseService{DB: db}
}

type CreateExpenseInput struct {
	Date           *time.Time
	Category       string
	AccountID      uint
	PaymentMethod  string
	Amount         decimal.Decimal
	VendorName     string
	Notes          string
	FromCashDrawer bool
}

type ExpenseFilter struct {
	From     *time.Time
	To       *time.Time
	Category string
	Status   string
	Page     int
	Limit    int
}

func expenseAccountCodeForCategory(category string) string {
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "rent":
		return domain.AccountCodeRentExpense
	case "utilities", "electricity", "water", "internet", "phone":
		return domain.AccountCodeUtilitiesExpense
	case "salaries", "salary", "payroll", "wages", "labor":
		return domain.AccountCodeSalariesExpense
	case "transport", "delivery", "freight", "courier":
		return domain.AccountCodeTransportExpense
	case "marketing", "samples", "advertising", "promo":
		return domain.AccountCodeMarketingExpense
	default:
		return domain.AccountCodeGeneralExpense
	}
}

func (s *ExpenseService) List(ctx context.Context, filter ExpenseFilter) ([]domain.Expense, int64, error) {
	q := s.DB.WithContext(ctx).Model(&domain.Expense{})
	if filter.From != nil {
		q = q.Where("date >= ?", *filter.From)
	}
	if filter.To != nil {
		q = q.Where("date <= ?", *filter.To)
	}
	if filter.Category != "" {
		q = q.Where("LOWER(category) = LOWER(?)", filter.Category)
	}
	if filter.Status != "" {
		q = q.Where("status = ?", filter.Status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, appErrors.NewAppError("Failed to count expenses", 500, err)
	}
	if filter.Page < 1 {
		filter.Page = 1
	}
	if filter.Limit < 1 || filter.Limit > 200 {
		filter.Limit = 50
	}
	var expenses []domain.Expense
	if err := q.Preload("Account").
		Order("date DESC, id DESC").
		Offset((filter.Page - 1) * filter.Limit).
		Limit(filter.Limit).
		Find(&expenses).Error; err != nil {
		return nil, 0, appErrors.NewAppError("Failed to list expenses", 500, err)
	}
	return expenses, total, nil
}

func (s *ExpenseService) Create(ctx context.Context, input CreateExpenseInput, userID uint) (*domain.Expense, error) {
	amount := units.RoundMoney(input.Amount)
	if !amount.IsPositive() {
		return nil, appErrors.NewAppError("Expense amount must be positive", 400, nil)
	}
	category := strings.TrimSpace(input.Category)
	if category == "" {
		category = "general"
	}
	method := strings.ToLower(strings.TrimSpace(input.PaymentMethod))
	if method == "" {
		method = "cash"
	}
	switch method {
	case "cash", "safe", "bank", "card", "bkash":
	default:
		return nil, appErrors.NewAppError("Unsupported expense payment method", 400, nil)
	}

	expDate := time.Now()
	if input.Date != nil && !input.Date.IsZero() {
		expDate = *input.Date
	}

	var expense domain.Expense
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var acc domain.Account
		if input.AccountID > 0 {
			if err := tx.First(&acc, input.AccountID).Error; err != nil {
				return appErrors.NewAppError("Expense account not found", 404, err)
			}
			if !acc.IsActive {
				return appErrors.NewAppError("Expense account is inactive", 400, nil)
			}
		} else {
			code := expenseAccountCodeForCategory(category)
			if err := tx.Where("code = ?", code).First(&acc).Error; err != nil {
				if err := tx.Where("code = ?", domain.AccountCodeGeneralExpense).First(&acc).Error; err != nil {
					return appErrors.NewAppError("Default expense account not found", 500, err)
				}
			}
		}

		expense = domain.Expense{
			Reference:     fmt.Sprintf("EXP-%d", time.Now().UnixNano()),
			Date:          expDate,
			Category:      category,
			AccountID:     acc.ID,
			PaymentMethod: method,
			Amount:        amount,
			VendorName:    strings.TrimSpace(input.VendorName),
			Notes:         strings.TrimSpace(input.Notes),
			Status:        "POSTED",
			RecordedBy:    userID,
		}
		if err := tx.Create(&expense).Error; err != nil {
			return err
		}
		expense.Reference = fmt.Sprintf("EXP-%05d", expense.ID)

		ledger := NewLedgerService(s.DB)
		entry, err := ledger.PostExpense(tx, &expense)
		if err != nil {
			return err
		}
		expense.JournalEntryID = &entry.ID
		if err := tx.Save(&expense).Error; err != nil {
			return err
		}

		if input.FromCashDrawer && method == "cash" {
			var drawer domain.CashDrawerSession
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("user_id = ? AND status = ?", userID, "OPEN").
				Order("start_time DESC").First(&drawer).Error; err == nil {
				drop := domain.CashDrop{
					SessionID:      drawer.ID,
					Amount:         amount.InexactFloat64(),
					Reason:         fmt.Sprintf("Expense %s (%s)", expense.Reference, expense.Category),
					DroppedBy:      userID,
					DroppedAt:      time.Now(),
					JournalEntryID: &entry.ID,
				}
				if err := tx.Create(&drop).Error; err != nil {
					return err
				}
				drawer.TotalDrops = units.RoundMoney(units.Dec(drawer.TotalDrops).Add(amount)).InexactFloat64()
				drawer.SystemCash = units.RoundMoney(
					units.Dec(drawer.StartingCash).Add(units.Dec(drawer.TotalSales)).Sub(units.Dec(drawer.TotalRefunds)).Sub(units.Dec(drawer.TotalDrops)),
				).InexactFloat64()
				if err := tx.Save(&drawer).Error; err != nil {
					return err
				}
			}
		}

		return repository.WriteAudit(ctx, tx, &domain.AuditLog{
			Action:   "EXPENSE_CREATE",
			Entity:   "Expense",
			EntityID: fmt.Sprintf("%d", expense.ID),
			UserID:   userID,
			Changes:  fmt.Sprintf(`{"reference":%q,"category":%q,"amount":%q,"method":%q}`, expense.Reference, expense.Category, expense.Amount.String(), expense.PaymentMethod),
		})
	})
	if err != nil {
		return nil, err
	}
	_ = s.DB.WithContext(ctx).Preload("Account").First(&expense, expense.ID).Error
	return &expense, nil
}

func (s *ExpenseService) Void(ctx context.Context, id uint, reason string, userID uint) (*domain.Expense, error) {
	var expense domain.Expense
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&expense, id).Error; err != nil {
			return appErrors.NewAppError("Expense not found", 404, err)
		}
		if expense.Status == "VOIDED" {
			return appErrors.NewAppError("Expense is already voided", 409, nil)
		}
		if expense.JournalEntryID != nil && *expense.JournalEntryID > 0 {
			ledger := NewLedgerService(s.DB)
			rev, err := ledger.reverseJournalEntryTx(ctx, tx, *expense.JournalEntryID, "Void expense "+expense.Reference+": "+reason, userID)
			if err != nil {
				return err
			}
			expense.ReversalJournalEntryID = &rev.ID

			// If this expense deducted cash from an open POS drawer via CashDrop, restore the open drawer balance.
			if tx.Migrator().HasTable(&domain.CashDrop{}) && tx.Migrator().HasTable(&domain.CashDrawerSession{}) {
				var drop domain.CashDrop
				if err := tx.Where("journal_entry_id = ?", *expense.JournalEntryID).First(&drop).Error; err == nil {
					var drawer domain.CashDrawerSession
					if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&drawer, drop.SessionID).Error; err == nil && drawer.Status == "OPEN" {
						newDrops := units.RoundMoney(units.Dec(drawer.TotalDrops).Sub(units.Dec(drop.Amount)))
						if newDrops.IsNegative() {
							newDrops = decimal.Zero
						}
						drawer.TotalDrops = newDrops.InexactFloat64()
						drawer.SystemCash = units.RoundMoney(
							units.Dec(drawer.StartingCash).Add(units.Dec(drawer.TotalSales)).Sub(units.Dec(drawer.TotalRefunds)).Sub(newDrops),
						).InexactFloat64()
						if err := tx.Save(&drawer).Error; err != nil {
							return err
						}
						if err := tx.Delete(&drop).Error; err != nil {
							return err
						}
					}
				}
			}
		}
		expense.Status = "VOIDED"
		if strings.TrimSpace(reason) != "" {
			if expense.Notes != "" {
				expense.Notes += " | "
			}
			expense.Notes += "Voided: " + strings.TrimSpace(reason)
		}
		if err := tx.Save(&expense).Error; err != nil {
			return err
		}
		return repository.WriteAudit(ctx, tx, &domain.AuditLog{
			Action:   "EXPENSE_VOID",
			Entity:   "Expense",
			EntityID: fmt.Sprintf("%d", expense.ID),
			UserID:   userID,
			Changes:  fmt.Sprintf(`{"reference":%q,"reason":%q}`, expense.Reference, reason),
		})
	})
	if err != nil {
		return nil, err
	}
	_ = s.DB.WithContext(ctx).Preload("Account").First(&expense, expense.ID).Error
	return &expense, nil
}

// ── Per-Product Tax Classes ───────────────────────────────────────────────

type TaxClassService struct {
	DB *gorm.DB
}

func NewTaxClassService(db *gorm.DB) *TaxClassService {
	return &TaxClassService{DB: db}
}

type TaxClassInput struct {
	Code        string
	Name        string
	Rate        float64
	IsInclusive bool
	IsDefault   bool
	IsActive    *bool
}

func (s *TaxClassService) List(ctx context.Context) ([]domain.TaxClass, error) {
	var classes []domain.TaxClass
	if err := s.DB.WithContext(ctx).Order("is_default DESC, code ASC").Find(&classes).Error; err != nil {
		return nil, appErrors.NewAppError("Failed to list tax classes", 500, err)
	}
	return classes, nil
}

func (s *TaxClassService) Create(ctx context.Context, input TaxClassInput) (*domain.TaxClass, error) {
	code := strings.ToUpper(strings.TrimSpace(input.Code))
	name := strings.TrimSpace(input.Name)
	if code == "" || name == "" {
		return nil, appErrors.NewAppError("Tax class code and name are required", 400, nil)
	}
	if input.Rate < 0 || input.Rate > 100 {
		return nil, appErrors.NewAppError("Tax rate must be between 0 and 100", 400, nil)
	}
	active := true
	if input.IsActive != nil {
		active = *input.IsActive
	}

	var tc domain.TaxClass
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var existing domain.TaxClass
		if err := tx.Where("UPPER(code) = ?", code).First(&existing).Error; err == nil {
			return appErrors.NewAppError("A tax class with this code already exists", 409, nil)
		}
		if input.IsDefault {
			if err := tx.Model(&domain.TaxClass{}).Where("is_default = ?", true).Update("is_default", false).Error; err != nil {
				return err
			}
		}
		tc = domain.TaxClass{
			Code:        code,
			Name:        name,
			Rate:        input.Rate,
			IsInclusive: input.IsInclusive,
			IsDefault:   input.IsDefault,
			IsActive:    active,
		}
		return tx.Create(&tc).Error
	})
	if err != nil {
		return nil, err
	}
	return &tc, nil
}

func (s *TaxClassService) Update(ctx context.Context, id uint, input TaxClassInput) (*domain.TaxClass, error) {
	if input.Rate < 0 || input.Rate > 100 {
		return nil, appErrors.NewAppError("Tax rate must be between 0 and 100", 400, nil)
	}
	var tc domain.TaxClass
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&tc, id).Error; err != nil {
			return appErrors.NewAppError("Tax class not found", 404, err)
		}
		if name := strings.TrimSpace(input.Name); name != "" {
			tc.Name = name
		}
		if code := strings.ToUpper(strings.TrimSpace(input.Code)); code != "" && code != tc.Code {
			var dup domain.TaxClass
			if err := tx.Where("UPPER(code) = ? AND id != ?", code, tc.ID).First(&dup).Error; err == nil {
				return appErrors.NewAppError("A tax class with this code already exists", 409, nil)
			}
			tc.Code = code
		}
		tc.Rate = input.Rate
		tc.IsInclusive = input.IsInclusive
		if input.IsActive != nil {
			tc.IsActive = *input.IsActive
		}
		if input.IsDefault {
			if err := tx.Model(&domain.TaxClass{}).Where("id != ? AND is_default = ?", tc.ID, true).Update("is_default", false).Error; err != nil {
				return err
			}
			tc.IsDefault = true
		} else {
			tc.IsDefault = false
		}
		return tx.Save(&tc).Error
	})
	if err != nil {
		return nil, err
	}
	return &tc, nil
}

func (s *TaxClassService) Delete(ctx context.Context, id uint) error {
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var tc domain.TaxClass
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&tc, id).Error; err != nil {
			return appErrors.NewAppError("Tax class not found", 404, err)
		}
		var prodCount int64
		if err := tx.Model(&domain.Product{}).Where("tax_class_id = ?", tc.ID).Count(&prodCount).Error; err != nil {
			return err
		}
		if prodCount > 0 {
			return appErrors.NewAppError("Cannot delete tax class assigned to products", 409, nil)
		}
		return tx.Delete(&tc).Error
	})
}
