package services

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/domain"
)

func TestAccountingPeriodBlocksPostingUntilReopened(t *testing.T) {
	db := setupLedgerTestDB(t)
	periods := NewAccountingPeriodService(db)
	ledger := NewLedgerService(db)
	now := time.Now()
	period, err := periods.Create(context.Background(), CreateAccountingPeriodInput{
		Name: "Current", StartDate: now, EndDate: now, CreatedBy: 1,
	})
	require.NoError(t, err)
	_, err = periods.Close(context.Background(), period.ID, 1)
	require.NoError(t, err)

	cash := accID(t, db, domain.AccountCodeCash)
	revenue := accID(t, db, domain.AccountCodeSalesRevenue)
	entry := &domain.JournalEntry{
		Date: now, Reference: "LOCKED-1", SourceType: "MANUAL",
		Lines: []domain.JournalLine{
			{AccountID: cash, Debit: decimal.NewFromInt(10)},
			{AccountID: revenue, Credit: decimal.NewFromInt(10)},
		},
	}
	err = ledger.Post(db, entry)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "closed")

	_, err = periods.Reopen(context.Background(), period.ID, 1)
	require.NoError(t, err)
	require.NoError(t, ledger.Post(db, entry))
}

func TestAccountingPeriodsRejectOverlap(t *testing.T) {
	db := setupLedgerTestDB(t)
	periods := NewAccountingPeriodService(db)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	_, err := periods.Create(context.Background(), CreateAccountingPeriodInput{StartDate: start, EndDate: end, CreatedBy: 1})
	require.NoError(t, err)
	_, err = periods.Create(context.Background(), CreateAccountingPeriodInput{
		StartDate: end, EndDate: end.AddDate(0, 1, 0), CreatedBy: 1,
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "overlap")
}

func TestManualJournalPostsAndLists(t *testing.T) {
	db := setupLedgerTestDB(t)
	ledger := NewLedgerService(db)
	cash := accID(t, db, domain.AccountCodeCash)
	revenue := accID(t, db, domain.AccountCodeSalesRevenue)
	entry, err := ledger.PostManualJournal(context.Background(), ManualJournalInput{
		Description: "Opening adjustment",
		Lines: []domain.JournalLine{
			{AccountID: cash, Debit: decimal.NewFromInt(25), Description: "Cash"},
			{AccountID: revenue, Credit: decimal.NewFromInt(25), Description: "Revenue"},
		},
	}, 9)
	require.NoError(t, err)
	assert.NotZero(t, entry.ID)

	entries, total, err := ledger.ListJournalEntries(context.Background(), JournalFilter{SourceType: "MANUAL", Page: 1, Limit: 10})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, entries, 1)
	assert.Equal(t, "MANUAL", entries[0].SourceType)
}

func TestManualJournalRejectsUnbalancedEntry(t *testing.T) {
	db := setupLedgerTestDB(t)
	ledger := NewLedgerService(db)
	cash := accID(t, db, domain.AccountCodeCash)
	revenue := accID(t, db, domain.AccountCodeSalesRevenue)
	_, err := ledger.PostManualJournal(context.Background(), ManualJournalInput{
		Description: "Bad entry",
		Lines: []domain.JournalLine{
			{AccountID: cash, Debit: decimal.NewFromInt(25)},
			{AccountID: revenue, Credit: decimal.NewFromInt(20)},
		},
	}, 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unbalanced")
}
