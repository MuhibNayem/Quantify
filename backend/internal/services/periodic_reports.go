package services

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/notifications"
	"inventory/backend/internal/repository"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

// Scheduled sales & purchase reports. Settings (Settings → Reports):
//
//	report_schedule_enabled  true/false
//	report_frequency         daily | weekly | monthly
//	report_send_time         HH:MM, business timezone
//	report_weekday           1..7 (Mon..Sun), weekly
//	report_month_day         1..28, monthly
//	report_channel_in_app    true/false (users with reports.sales)
//	report_channel_email     true/false
//	report_email_recipients  comma-separated addresses
//
// Each report covers the last *completed* period (yesterday, last week Mon–Sun,
// last month) and is stored, so it can be reopened from the notification.

type ReportSettings struct {
	Enabled    bool
	Frequency  string
	SendTime   string
	Weekday    int
	MonthDay   int
	InApp      bool
	Email      bool
	Recipients []string
	Timezone   *time.Location
}

type PeriodicReportService struct {
	db       *gorm.DB
	settings SettingsService
	notes    repository.NotificationRepository
	cfg      *config.Config
	now      func() time.Time
}

func NewPeriodicReportService(db *gorm.DB, settings SettingsService, notes repository.NotificationRepository, cfg *config.Config) *PeriodicReportService {
	return &PeriodicReportService{db: db, settings: settings, notes: notes, cfg: cfg, now: time.Now}
}

func (s *PeriodicReportService) get(key, def string) string {
	v, err := s.settings.GetSetting(key)
	if err != nil || strings.TrimSpace(v) == "" {
		return def
	}
	return strings.TrimSpace(v)
}

func (s *PeriodicReportService) LoadSettings() ReportSettings {
	rs := ReportSettings{
		Enabled:   s.get("report_schedule_enabled", "false") == "true",
		Frequency: s.get("report_frequency", "daily"),
		SendTime:  s.get("report_send_time", "08:00"),
		InApp:     s.get("report_channel_in_app", "true") == "true",
		Email:     s.get("report_channel_email", "false") == "true",
	}
	rs.Weekday, _ = strconv.Atoi(s.get("report_weekday", "1"))
	rs.MonthDay, _ = strconv.Atoi(s.get("report_month_day", "1"))
	for _, r := range strings.Split(s.get("report_email_recipients", ""), ",") {
		if a, err := mail.ParseAddress(strings.TrimSpace(r)); err == nil {
			rs.Recipients = append(rs.Recipients, a.Address)
		}
	}
	loc, err := time.LoadLocation(s.get("timezone", "UTC"))
	if err != nil {
		loc = time.UTC
	}
	rs.Timezone = loc
	return rs
}

// LastCompletedPeriod returns [start, end) of the most recent full period
// before `now` in the business timezone, and a human label.
func LastCompletedPeriod(freq string, now time.Time, loc *time.Location) (time.Time, time.Time, string) {
	n := now.In(loc)
	today := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	switch freq {
	case "weekly":
		// ISO weeks: Monday..Sunday.
		offset := (int(today.Weekday()) + 6) % 7
		thisMonday := today.AddDate(0, 0, -offset)
		start := thisMonday.AddDate(0, 0, -7)
		end := thisMonday
		last := end.AddDate(0, 0, -1)
		_, wk := start.ISOWeek()
		return start, end, fmt.Sprintf("Week %d · %s – %s", wk, start.Format("2 Jan"), last.Format("2 Jan 2006"))
	case "monthly":
		first := time.Date(n.Year(), n.Month(), 1, 0, 0, 0, 0, loc)
		start := first.AddDate(0, -1, 0)
		return start, first, start.Format("January 2006")
	default:
		start := today.AddDate(0, 0, -1)
		return start, today, start.Format("Monday, 2 January 2006")
	}
}

// IsDue reports whether the scheduled send moment for the current cycle has
// passed (the caller also checks that the period wasn't sent already).
func IsDue(rs ReportSettings, now time.Time) bool {
	n := now.In(rs.Timezone)
	t, err := time.Parse("15:04", rs.SendTime)
	if err != nil {
		t, _ = time.Parse("15:04", "08:00")
	}
	sendToday := time.Date(n.Year(), n.Month(), n.Day(), t.Hour(), t.Minute(), 0, 0, rs.Timezone)
	switch rs.Frequency {
	case "weekly":
		wd := int(n.Weekday()) // Sunday = 0
		if wd == 0 {
			wd = 7
		}
		return wd == clamp(rs.Weekday, 1, 7) && !n.Before(sendToday)
	case "monthly":
		return n.Day() == clamp(rs.MonthDay, 1, 28) && !n.Before(sendToday)
	default:
		return !n.Before(sendToday)
	}
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// RunIfDue is called by the scheduler every few minutes.
func (s *PeriodicReportService) RunIfDue() {
	rs := s.LoadSettings()
	if !rs.Enabled || !IsDue(rs, s.now()) {
		return
	}
	start, _, _ := LastCompletedPeriod(rs.Frequency, s.now(), rs.Timezone)
	var count int64
	s.db.Model(&domain.PeriodicReport{}).Where("frequency = ? AND period_start = ?", rs.Frequency, start).Count(&count)
	if count > 0 {
		return
	}
	if _, err := s.GenerateAndDeliver(rs.Frequency, "schedule"); err != nil {
		logrus.WithError(err).Error("scheduled report failed")
	}
}

// GenerateAndDeliver builds the report for the last completed period, stores it
// (replacing an earlier copy of the same period) and delivers it.
func (s *PeriodicReportService) GenerateAndDeliver(freq, trigger string) (*domain.PeriodicReport, error) {
	if freq != "daily" && freq != "weekly" && freq != "monthly" {
		return nil, errors.New("frequency must be daily, weekly or monthly")
	}
	rs := s.LoadSettings()
	start, end, label := LastCompletedPeriod(freq, s.now(), rs.Timezone)
	data, err := s.Build(start, end, rs.Timezone)
	if err != nil {
		return nil, err
	}
	data.Label = label
	data.Frequency = freq
	encoded, _ := json.Marshal(data)

	report := domain.PeriodicReport{
		Frequency: freq, PeriodStart: start, PeriodEnd: end, Label: label,
		Data: string(encoded), Trigger: trigger,
	}
	var existing domain.PeriodicReport
	if err := s.db.Where("frequency = ? AND period_start = ?", freq, start).First(&existing).Error; err == nil {
		report.ID = existing.ID
		report.CreatedAt = existing.CreatedAt
	}
	if err := s.db.Save(&report).Error; err != nil {
		return nil, err
	}

	title := fmt.Sprintf("%s report · %s", strings.ToUpper(freq[:1])+freq[1:], label)
	summary := data.OneLine()
	route := fmt.Sprintf("/reports?view=periodic&report=%d", report.ID)
	var delivered []string
	if rs.InApp && s.notes != nil {
		payload, _ := json.Marshal(map[string]any{"route": route, "entity": "report", "id": report.ID})
		if err := s.notes.CreateNotificationsForPermission("reports.sales", domain.Notification{
			Type: "REPORT", Title: title, Message: summary, Payload: string(payload), TriggeredAt: s.now(),
		}); err == nil {
			delivered = append(delivered, "in-app")
		} else {
			logrus.WithError(err).Warn("report in-app delivery failed")
		}
	}
	if rs.Email && len(rs.Recipients) > 0 && s.cfg != nil {
		cur := s.get("currency_code", "USD")
		if err := notifications.SendHTMLEmail(s.cfg, rs.Recipients, title, data.Text(cur), data.HTML(cur, route)); err == nil {
			delivered = append(delivered, "email: "+strings.Join(rs.Recipients, ", "))
		} else {
			logrus.WithError(err).Warn("report email delivery failed")
			delivered = append(delivered, "email failed: "+err.Error())
		}
	}
	report.DeliveredVia = strings.Join(delivered, "; ")
	sent := s.now()
	report.SentAt = &sent
	s.db.Model(&report).Updates(map[string]any{"delivered_via": report.DeliveredVia, "sent_at": sent})
	return &report, nil
}

// ---- report content ------------------------------------------------------

type ReportTotals struct {
	Revenue       float64 `json:"revenue"`
	Cost          float64 `json:"cost"`
	GrossProfit   float64 `json:"grossProfit"`
	MarginPercent float64 `json:"marginPercent"`
	Orders        int64   `json:"orders"`
	Units         float64 `json:"units"`
	AvgOrderValue float64 `json:"avgOrderValue"`
	Discounts     float64 `json:"discounts"`
	Tax           float64 `json:"tax"`
}

type PurchaseTotals struct {
	ReceivedValue float64 `json:"receivedValue"`
	ReceivedUnits float64 `json:"receivedUnits"`
	Receipts      int64   `json:"receipts"`
	POsPlaced     int64   `json:"posPlaced"`
	POValue       float64 `json:"poValue"`
}

type NamedAmount struct {
	Name     string  `json:"name"`
	Quantity float64 `json:"quantity"`
	Amount   float64 `json:"amount"`
}

type PeriodicReportData struct {
	Label        string         `json:"label"`
	Frequency    string         `json:"frequency"`
	Start        time.Time      `json:"start"`
	End          time.Time      `json:"end"`
	Sales        ReportTotals   `json:"sales"`
	PrevSales    ReportTotals   `json:"prevSales"`
	Purchases    PurchaseTotals `json:"purchases"`
	PrevPurchase PurchaseTotals `json:"prevPurchases"`
	TopProducts  []NamedAmount  `json:"topProducts"`
	Purchased    []NamedAmount  `json:"purchasedProducts"`
	Payments     []NamedAmount  `json:"payments"`
	LowStock     int64          `json:"lowStock"`
	OutOfStock   int64          `json:"outOfStock"`
}

var reportStatuses = []string{"COMPLETED", "PENDING"}

// purchaseReasons: stock-in movements that are actual buying, not returns,
// transfers, opening balances or stock-take corrections.
var purchaseExcluded = []string{"RETURN", "TRANSFER", "STOCK_TAKE_CORRECTION", "OPENING_STOCK"}

func (s *PeriodicReportService) salesTotals(start, end time.Time) ReportTotals {
	var t ReportTotals
	var row struct{ Revenue, Cost, Units float64 }
	s.db.Table("order_items").
		Select("COALESCE(SUM(order_items.total_price),0) AS revenue, COALESCE(SUM(order_items.base_quantity*order_items.unit_cost),0) AS cost, COALESCE(SUM(order_items.quantity),0) AS units").
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Where("orders.deleted_at IS NULL AND order_items.deleted_at IS NULL AND orders.status IN ? AND orders.order_date >= ? AND orders.order_date < ?", reportStatuses, start, end).
		Scan(&row)
	var o struct {
		Orders         int64
		Discounts, Tax float64
	}
	s.db.Table("orders").
		Select("COUNT(*) AS orders, COALESCE(SUM(discount_amount + manual_discount_amount),0) AS discounts, COALESCE(SUM(tax_amount),0) AS tax").
		Where("deleted_at IS NULL AND status IN ? AND order_date >= ? AND order_date < ?", reportStatuses, start, end).
		Scan(&o)
	t.Revenue, t.Cost, t.Units = row.Revenue, row.Cost, row.Units
	t.GrossProfit = row.Revenue - row.Cost
	if row.Revenue > 0 {
		t.MarginPercent = t.GrossProfit / row.Revenue * 100
	}
	t.Orders, t.Discounts, t.Tax = o.Orders, o.Discounts, o.Tax
	if o.Orders > 0 {
		t.AvgOrderValue = t.Revenue / float64(o.Orders)
	}
	return t
}

func (s *PeriodicReportService) purchaseTotals(start, end time.Time) PurchaseTotals {
	var p PurchaseTotals
	var r struct {
		Value, Units float64
		Receipts     int64
	}
	s.db.Table("stock_adjustments").
		Select("COALESCE(SUM(quantity*unit_cost),0) AS value, COALESCE(SUM(quantity),0) AS units, COUNT(*) AS receipts").
		Where("deleted_at IS NULL AND type = 'STOCK_IN' AND reason_code NOT IN ? AND adjusted_at >= ? AND adjusted_at < ?", purchaseExcluded, start, end).
		Scan(&r)
	p.ReceivedValue, p.ReceivedUnits, p.Receipts = r.Value, r.Units, r.Receipts
	var po struct {
		Count int64
		Value float64
	}
	if s.db.Migrator().HasTable("purchase_orders") {
		s.db.Table("purchase_orders po").
			Select("COUNT(DISTINCT po.id) AS count, COALESCE(SUM(poi.ordered_quantity * poi.unit_price),0) AS value").
			Joins("LEFT JOIN purchase_order_items poi ON poi.purchase_order_id = po.id AND poi.deleted_at IS NULL").
			Where("po.deleted_at IS NULL AND po.status <> 'CANCELLED' AND po.order_date >= ? AND po.order_date < ?", start, end).
			Scan(&po)
	}
	p.POsPlaced, p.POValue = po.Count, po.Value
	return p
}

// Build assembles the report for [start, end) and the equal-length period before it.
func (s *PeriodicReportService) Build(start, end time.Time, loc *time.Location) (*PeriodicReportData, error) {
	d := &PeriodicReportData{Start: start, End: end}
	span := end.Sub(start)
	d.Sales = s.salesTotals(start, end)
	d.PrevSales = s.salesTotals(start.Add(-span), start)
	d.Purchases = s.purchaseTotals(start, end)
	d.PrevPurchase = s.purchaseTotals(start.Add(-span), start)

	s.db.Table("order_items").
		Select("products.name AS name, SUM(order_items.quantity) AS quantity, SUM(order_items.total_price) AS amount").
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Joins("JOIN products ON products.id = order_items.product_id").
		Where("orders.deleted_at IS NULL AND order_items.deleted_at IS NULL AND orders.status IN ? AND orders.order_date >= ? AND orders.order_date < ?", reportStatuses, start, end).
		Group("products.name").Order("amount DESC").Limit(5).Scan(&d.TopProducts)
	s.db.Table("stock_adjustments sa").
		Select("products.name AS name, SUM(sa.quantity) AS quantity, SUM(sa.quantity*sa.unit_cost) AS amount").
		Joins("JOIN products ON products.id = sa.product_id").
		Where("sa.deleted_at IS NULL AND sa.type = 'STOCK_IN' AND sa.reason_code NOT IN ? AND sa.adjusted_at >= ? AND sa.adjusted_at < ?", purchaseExcluded, start, end).
		Group("products.name").Order("amount DESC").Limit(5).Scan(&d.Purchased)
	s.db.Table("orders").
		Select("payment_method AS name, COUNT(*) AS quantity, SUM(total_amount) AS amount").
		Where("deleted_at IS NULL AND status IN ? AND order_date >= ? AND order_date < ?", reportStatuses, start, end).
		Group("payment_method").Order("amount DESC").Scan(&d.Payments)
	s.db.Table("alerts").Where("deleted_at IS NULL AND status = 'ACTIVE' AND type = 'LOW_STOCK'").Count(&d.LowStock)
	s.db.Table("alerts").Where("deleted_at IS NULL AND status = 'ACTIVE' AND type = 'OUT_OF_STOCK'").Count(&d.OutOfStock)
	if d.TopProducts == nil {
		d.TopProducts = []NamedAmount{}
	}
	if d.Purchased == nil {
		d.Purchased = []NamedAmount{}
	}
	if d.Payments == nil {
		d.Payments = []NamedAmount{}
	}
	return d, nil
}

func pctChange(cur, prev float64) string {
	if prev == 0 {
		if cur == 0 {
			return "no change"
		}
		return "new"
	}
	ch := (cur - prev) / prev * 100
	sign := "+"
	if ch < 0 {
		sign = ""
	}
	return fmt.Sprintf("%s%.1f%%", sign, ch)
}

func money(cur string, v float64) string {
	return fmt.Sprintf("%s %s", cur, commas(v))
}

func commas(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.FormatFloat(v, 'f', 2, 64)
	intPart, dec := s[:len(s)-3], s[len(s)-3:]
	var b strings.Builder
	for i, ch := range intPart {
		if i > 0 && (len(intPart)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(ch)
	}
	out := b.String() + dec
	if neg {
		out = "-" + out
	}
	return out
}

// OneLine is the notification text.
func (d *PeriodicReportData) OneLine() string {
	return fmt.Sprintf("Sales %s (%s) from %d orders, gross profit %s. Purchases received %s.",
		commas(d.Sales.Revenue), pctChange(d.Sales.Revenue, d.PrevSales.Revenue), d.Sales.Orders,
		commas(d.Sales.GrossProfit), commas(d.Purchases.ReceivedValue))
}

// Text is the plain-text email body.
func (d *PeriodicReportData) Text(cur string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s report: %s\n\n", strings.ToUpper(d.Frequency[:1])+d.Frequency[1:], d.Label)
	fmt.Fprintf(&b, "SALES\n  Revenue:       %s (%s vs previous)\n  Gross profit:  %s (%.1f%% margin)\n  Orders:        %d\n  Items sold:    %s\n  Average basket %s\n\n",
		money(cur, d.Sales.Revenue), pctChange(d.Sales.Revenue, d.PrevSales.Revenue), money(cur, d.Sales.GrossProfit), d.Sales.MarginPercent,
		d.Sales.Orders, trimNum(d.Sales.Units), money(cur, d.Sales.AvgOrderValue))
	fmt.Fprintf(&b, "PURCHASES\n  Stock received: %s (%s units, %d receipts)\n  POs placed:     %d worth %s\n\n",
		money(cur, d.Purchases.ReceivedValue), trimNum(d.Purchases.ReceivedUnits), d.Purchases.Receipts, d.Purchases.POsPlaced, money(cur, d.Purchases.POValue))
	if len(d.TopProducts) > 0 {
		b.WriteString("TOP PRODUCTS\n")
		for _, p := range d.TopProducts {
			fmt.Fprintf(&b, "  %s: %s units, %s\n", p.Name, trimNum(p.Quantity), money(cur, p.Amount))
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "STOCK\n  %d low on stock, %d out of stock\n", d.LowStock, d.OutOfStock)
	return b.String()
}

func trimNum(f float64) string {
	s := strconv.FormatFloat(f, 'f', 2, 64)
	return strings.TrimSuffix(strings.TrimRight(strings.TrimRight(s, "0"), "."), ".")
}

// HTML is the email body. All dynamic text is escaped.
func (d *PeriodicReportData) HTML(cur, route string) string {
	esc := html.EscapeString
	row := func(label, value, sub string) string {
		return fmt.Sprintf(`<tr><td style="padding:8px 0;color:#64748b">%s</td><td style="padding:8px 0;text-align:right;font-weight:600">%s<div style="font-weight:400;font-size:12px;color:#64748b">%s</div></td></tr>`, esc(label), esc(value), esc(sub))
	}
	list := func(title string, items []NamedAmount) string {
		if len(items) == 0 {
			return ""
		}
		var b strings.Builder
		fmt.Fprintf(&b, `<h3 style="margin:24px 0 8px;font-size:14px">%s</h3><table width="100%%" style="border-collapse:collapse;font-size:13px">`, esc(title))
		for _, it := range items {
			fmt.Fprintf(&b, `<tr style="border-top:1px solid #e2e8f0"><td style="padding:6px 0">%s</td><td style="padding:6px 0;text-align:right;color:#64748b">%s</td><td style="padding:6px 0;text-align:right;font-weight:600">%s</td></tr>`,
				esc(it.Name), esc(trimNum(it.Quantity)), esc(money(cur, it.Amount)))
		}
		b.WriteString(`</table>`)
		return b.String()
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<div style="font-family:-apple-system,Segoe UI,Roboto,sans-serif;max-width:560px;margin:0 auto;color:#0f172a">`)
	fmt.Fprintf(&b, `<p style="font-size:12px;letter-spacing:.08em;text-transform:uppercase;color:#4f46e5;margin:0">%s report</p><h2 style="margin:4px 0 16px">%s</h2>`, esc(d.Frequency), esc(d.Label))
	fmt.Fprintf(&b, `<h3 style="margin:16px 0 4px;font-size:14px">Sales</h3><table width="100%%" style="border-collapse:collapse;font-size:14px">%s%s%s%s</table>`,
		row("Revenue", money(cur, d.Sales.Revenue), pctChange(d.Sales.Revenue, d.PrevSales.Revenue)+" vs previous period"),
		row("Gross profit", money(cur, d.Sales.GrossProfit), fmt.Sprintf("%.1f%% margin", d.Sales.MarginPercent)),
		row("Orders", strconv.FormatInt(d.Sales.Orders, 10), "average basket "+money(cur, d.Sales.AvgOrderValue)),
		row("Items sold", trimNum(d.Sales.Units), pctChange(d.Sales.Units, d.PrevSales.Units)+" vs previous period"))
	fmt.Fprintf(&b, `<h3 style="margin:24px 0 4px;font-size:14px">Purchases</h3><table width="100%%" style="border-collapse:collapse;font-size:14px">%s%s</table>`,
		row("Stock received", money(cur, d.Purchases.ReceivedValue), fmt.Sprintf("%s units in %d receipts · %s vs previous", trimNum(d.Purchases.ReceivedUnits), d.Purchases.Receipts, pctChange(d.Purchases.ReceivedValue, d.PrevPurchase.ReceivedValue))),
		row("Purchase orders placed", strconv.FormatInt(d.Purchases.POsPlaced, 10), "worth "+money(cur, d.Purchases.POValue)))
	b.WriteString(list("Top products", d.TopProducts))
	b.WriteString(list("Most purchased", d.Purchased))
	fmt.Fprintf(&b, `<p style="margin:24px 0 0;font-size:13px;color:#64748b">Stock: %d low, %d out of stock. Open the full report in Quantify → Analytics → Scheduled reports (%s).</p></div>`,
		d.LowStock, d.OutOfStock, esc(route))
	return b.String()
}
