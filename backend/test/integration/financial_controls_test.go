//go:build integration

package integration

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/services"
)

func TestAccountingPeriodLocksJournalPosting(t *testing.T) {
	db := SetupPostgres(t)
	Migrate(t, db)

	role := domain.Role{Name: "Finance Admin"}
	require.NoError(t, db.Create(&role).Error)
	user := domain.User{Username: "finance-integration-admin", RoleID: role.ID, IsActive: true}
	require.NoError(t, db.Create(&user).Error)

	var cash, revenue domain.Account
	require.NoError(t, db.Where("code = ?", domain.AccountCodeCash).First(&cash).Error)
	require.NoError(t, db.Where("code = ?", domain.AccountCodeSalesRevenue).First(&revenue).Error)

	periods := services.NewAccountingPeriodService(db)
	ledger := services.NewLedgerService(db)
	now := time.Now()
	period, err := periods.Create(context.Background(), services.CreateAccountingPeriodInput{
		Name: "Integration period", StartDate: now, EndDate: now, CreatedBy: user.ID,
	})
	require.NoError(t, err)
	_, err = periods.Close(context.Background(), period.ID, user.ID)
	require.NoError(t, err)

	entry := &domain.JournalEntry{
		Date: now, Reference: "INT-LOCKED", SourceType: "MANUAL",
		Lines: []domain.JournalLine{
			{AccountID: cash.ID, Debit: decimal.NewFromInt(10)},
			{AccountID: revenue.ID, Credit: decimal.NewFromInt(10)},
		},
	}
	err = ledger.Post(db, entry)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "closed")

	_, err = periods.Reopen(context.Background(), period.ID, user.ID)
	require.NoError(t, err)
	created, err := ledger.PostManualJournal(context.Background(), services.ManualJournalInput{
		Description: "Unlocked entry",
		Lines: []domain.JournalLine{
			{AccountID: cash.ID, Debit: decimal.NewFromInt(10)},
			{AccountID: revenue.ID, Credit: decimal.NewFromInt(10)},
		},
	}, user.ID)
	require.NoError(t, err)
	assert.NotZero(t, created.ID)
}
