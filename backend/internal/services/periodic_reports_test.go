package services

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/repository"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func dhaka(t *testing.T) *time.Location {
	loc, err := time.LoadLocation("Asia/Dhaka")
	require.NoError(t, err)
	return loc
}

func TestLastCompletedPeriod(t *testing.T) {
	loc := dhaka(t)
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, loc) // Friday
	s, e, label := LastCompletedPeriod("daily", now, loc)
	assert.Equal(t, time.Date(2026, 12, 3, 0, 0, 0, 0, loc), s)
	assert.Equal(t, time.Date(2026, 12, 4, 0, 0, 0, 0, loc), e)
	assert.Equal(t, "Thursday, 3 December 2026", label)

	s, e, label = LastCompletedPeriod("weekly", now, loc)
	assert.Equal(t, time.Date(2026, 11, 23, 0, 0, 0, 0, loc), s, "previous Monday")
	assert.Equal(t, time.Date(2026, 11, 30, 0, 0, 0, 0, loc), e)
	assert.Equal(t, "Week 48 · 23 Nov – 29 Nov 2026", label)

	s, e, label = LastCompletedPeriod("monthly", now, loc)
	assert.Equal(t, time.Date(2026, 11, 1, 0, 0, 0, 0, loc), s)
	assert.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, loc), e)
	assert.Equal(t, "November 2026", label)
}

func TestIsDueUsesBusinessTime(t *testing.T) {
	loc := dhaka(t)
	rs := ReportSettings{Frequency: "daily", SendTime: "08:00", Timezone: loc}
	assert.False(t, IsDue(rs, time.Date(2026, 12, 4, 7, 59, 0, 0, loc)))
	assert.True(t, IsDue(rs, time.Date(2026, 12, 4, 8, 0, 0, 0, loc)))
	// 02:30 UTC is 08:30 in Dhaka.
	assert.True(t, IsDue(rs, time.Date(2026, 12, 4, 2, 30, 0, 0, time.UTC)))

	rs.Frequency, rs.Weekday = "weekly", 1 // Mondays
	assert.False(t, IsDue(rs, time.Date(2026, 12, 4, 9, 0, 0, 0, loc)), "Friday")
	assert.True(t, IsDue(rs, time.Date(2026, 12, 7, 9, 0, 0, 0, loc)), "Monday after 08:00")

	rs.Frequency, rs.MonthDay = "monthly", 1
	assert.True(t, IsDue(rs, time.Date(2026, 12, 1, 8, 5, 0, 0, loc)))
	assert.False(t, IsDue(rs, time.Date(2026, 12, 2, 8, 5, 0, 0, loc)))
}

type memNotes struct {
	repository.NotificationRepository
	sent []domain.Notification
	perm string
}

func (m *memNotes) CreateNotificationsForPermission(p string, n domain.Notification) error {
	m.perm = p
	m.sent = append(m.sent, n)
	return nil
}

type mapSettings struct{ m map[string]string }

func (s mapSettings) GetAllSettings() (map[string][]domain.SystemSetting, error) { return nil, nil }
func (s mapSettings) GetPublicSettings() (map[string]string, error)              { return nil, nil }
func (s mapSettings) UpdateSetting(string, string, uint) error                   { return nil }
func (s mapSettings) GetSetting(k string) (string, error) {
	if v, ok := s.m[k]; ok {
		return v, nil
	}
	return "", errors.New("missing")
}

func TestGenerateAndDeliverDailyReport(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&domain.Product{}, &domain.Order{}, &domain.OrderItem{}, &domain.StockAdjustment{}, &domain.PeriodicReport{}, &domain.Alert{}))
	loc := dhaka(t)
	yesterday := time.Date(2026, 12, 3, 15, 0, 0, 0, loc)
	require.NoError(t, db.Create(&domain.Product{Name: "Rice", SKU: "R1"}).Error)
	o := domain.Order{OrderNumber: "O1", TotalAmount: 1200, Status: "COMPLETED", PaymentMethod: "cash", OrderDate: yesterday}
	require.NoError(t, db.Create(&o).Error)
	require.NoError(t, db.Create(&domain.OrderItem{OrderID: o.ID, ProductID: 1, Quantity: 2, BaseQuantity: 2, UnitCost: 500, UnitPrice: 600, TotalPrice: 1200}).Error)
	require.NoError(t, db.Create(&domain.StockAdjustment{ProductID: 1, Type: "STOCK_IN", ReasonCode: "PURCHASE", Quantity: 10, UnitCost: 480, AdjustedAt: yesterday}).Error)
	require.NoError(t, db.Create(&domain.StockAdjustment{ProductID: 1, Type: "STOCK_IN", ReasonCode: "RETURN", Quantity: 1, UnitCost: 480, AdjustedAt: yesterday}).Error)

	notes := &memNotes{}
	svc := NewPeriodicReportService(db, mapSettings{m: map[string]string{"timezone": "Asia/Dhaka", "report_channel_in_app": "true"}}, notes, nil)
	svc.now = func() time.Time { return time.Date(2026, 12, 4, 9, 0, 0, 0, loc) }

	r, err := svc.GenerateAndDeliver("daily", "manual")
	require.NoError(t, err)
	var data PeriodicReportData
	require.NoError(t, json.Unmarshal([]byte(r.Data), &data))
	assert.InDelta(t, 1200, data.Sales.Revenue, 1e-9)
	assert.InDelta(t, 200, data.Sales.GrossProfit, 1e-9)
	assert.EqualValues(t, 1, data.Sales.Orders)
	assert.InDelta(t, 4800, data.Purchases.ReceivedValue, 1e-9, "returns are not purchases")
	require.Len(t, notes.sent, 1)
	assert.Equal(t, "reports.sales", notes.perm)
	var payload map[string]any
	require.NoError(t, json.Unmarshal([]byte(notes.sent[0].Payload), &payload))
	assert.Contains(t, payload["route"], "/reports?view=periodic&report=")
	assert.Contains(t, r.DeliveredVia, "in-app")

	// Re-running for the same period updates the same report, never duplicates.
	_, err = svc.GenerateAndDeliver("daily", "manual")
	require.NoError(t, err)
	var n int64
	db.Model(&domain.PeriodicReport{}).Count(&n)
	assert.EqualValues(t, 1, n)

	// The scheduler skips a period that was already sent.
	svc.settings = mapSettings{m: map[string]string{"timezone": "Asia/Dhaka", "report_schedule_enabled": "true", "report_frequency": "daily", "report_send_time": "08:00"}}
	before := len(notes.sent)
	svc.RunIfDue()
	assert.Equal(t, before, len(notes.sent))

	// HTML output escapes data.
	data.TopProducts = []NamedAmount{{Name: "<script>x</script>", Quantity: 1, Amount: 1}}
	assert.NotContains(t, data.HTML("BDT", "/r"), "<script>")
}
