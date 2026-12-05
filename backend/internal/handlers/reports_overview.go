package handlers

import (
	"net/http"
	"strings"
	"time"

	appErrors "inventory/backend/internal/errors"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Sales counted in revenue reports: completed and pending (credit) orders.
var overviewStatuses = []string{"COMPLETED", "PENDING"}

type overviewTotals struct {
	Revenue       float64 `json:"revenue"`
	Cost          float64 `json:"cost"`
	GrossProfit   float64 `json:"grossProfit"`
	MarginPercent float64 `json:"marginPercent"`
	Orders        int64   `json:"orders"`
	Units         float64 `json:"units"`
	Customers     int64   `json:"customers"`
	AvgOrderValue float64 `json:"avgOrderValue"`
	Discounts     float64 `json:"discounts"`
	Tax           float64 `json:"tax"`
}

type overviewDay struct {
	Date    string  `json:"date"`
	Revenue float64 `json:"revenue"`
	Profit  float64 `json:"profit"`
	Orders  int64   `json:"orders"`
}

type overviewProduct struct {
	ProductID uint    `json:"productId"`
	Name      string  `json:"name"`
	SKU       string  `json:"sku"`
	Units     float64 `json:"units"`
	Revenue   float64 `json:"revenue"`
	Profit    float64 `json:"profit"`
}

type overviewPayment struct {
	Method string  `json:"method"`
	Amount float64 `json:"amount"`
	Count  int64   `json:"count"`
}

// validTZ accepts IANA names only (letters, digits, '/', '_', '-', '+').
func validTZ(tz string) bool {
	if tz == "" || len(tz) > 64 {
		return false
	}
	for _, r := range tz {
		if !(r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("/_-+", r)) {
			return false
		}
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}

func (h *ReportHandler) overviewTotals(start, end time.Time) (overviewTotals, error) {
	var t overviewTotals
	row := struct {
		Revenue float64
		Cost    float64
		Units   float64
	}{}
	err := h.db.Table("order_items").
		Select("COALESCE(SUM(order_items.total_price),0) AS revenue, COALESCE(SUM(order_items.base_quantity * order_items.unit_cost),0) AS cost, COALESCE(SUM(order_items.quantity),0) AS units").
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Where("orders.deleted_at IS NULL AND order_items.deleted_at IS NULL").
		Where("orders.status IN ? AND orders.order_date BETWEEN ? AND ?", overviewStatuses, start, end).
		Scan(&row).Error
	if err != nil {
		return t, err
	}
	orders := struct {
		Orders    int64
		Customers int64
		Discounts float64
		Tax       float64
	}{}
	err = h.db.Table("orders").
		Select("COUNT(*) AS orders, COUNT(DISTINCT customer_id) AS customers, COALESCE(SUM(discount_amount + manual_discount_amount),0) AS discounts, COALESCE(SUM(tax_amount),0) AS tax").
		Where("deleted_at IS NULL AND status IN ? AND order_date BETWEEN ? AND ?", overviewStatuses, start, end).
		Scan(&orders).Error
	if err != nil {
		return t, err
	}
	t.Revenue, t.Cost, t.Units = row.Revenue, row.Cost, row.Units
	t.GrossProfit = row.Revenue - row.Cost
	if row.Revenue > 0 {
		t.MarginPercent = t.GrossProfit / row.Revenue * 100
	}
	t.Orders, t.Customers, t.Discounts, t.Tax = orders.Orders, orders.Customers, orders.Discounts, orders.Tax
	if t.Orders > 0 {
		t.AvgOrderValue = t.Revenue / float64(t.Orders)
	}
	return t, nil
}

// GetSalesOverview godoc
// @Summary Sales overview
// @Description Revenue, profit, orders and customers for a period compared with the previous period of equal length, a daily series in the business timezone, top products by revenue, and the payment mix.
// @Tags reports
// @Produce json
// @Param startDate query string true "Start (RFC3339)"
// @Param endDate query string true "End (RFC3339)"
// @Param timezone query string false "IANA timezone for daily buckets (default UTC)"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /reports/overview [get]
func (h *ReportHandler) GetSalesOverview(c *gin.Context) {
	start, end, err := parseDateRange(c)
	if err != nil {
		c.Error(err)
		return
	}
	tz := c.DefaultQuery("timezone", "UTC")
	if !validTZ(tz) {
		tz = "UTC"
	}
	span := end.Sub(start)
	prevEnd := start.Add(-time.Nanosecond)
	prevStart := prevEnd.Add(-span)

	current, err := h.overviewTotals(start, end)
	if err == nil {
		var previous overviewTotals
		previous, err = h.overviewTotals(prevStart, prevEnd)
		if err == nil {
			series, e1 := h.overviewSeries(start, end, tz)
			products, e2 := h.overviewTopProducts(start, end)
			payments, e3 := h.overviewPayments(start, end)
			for _, e := range []error{e1, e2, e3} {
				if e != nil {
					err = e
				}
			}
			if err == nil {
				c.JSON(http.StatusOK, gin.H{
					"current":       current,
					"previous":      previous,
					"previousRange": gin.H{"start": prevStart, "end": prevEnd},
					"series":        series,
					"topProducts":   products,
					"payments":      payments,
					"timezone":      tz,
				})
				return
			}
		}
	}
	c.Error(appErrors.NewAppError("Failed to build sales overview", http.StatusInternalServerError, err))
}

func (h *ReportHandler) overviewSeries(start, end time.Time, tz string) ([]overviewDay, error) {
	type row struct {
		Day     time.Time
		Revenue float64
		Cost    float64
		Orders  int64
	}
	var rows []row
	day := "DATE_TRUNC('day', orders.order_date AT TIME ZONE '" + tz + "')"
	if h.db.Dialector.Name() == "sqlite" {
		day = "DATE(orders.order_date)"
	}
	err := h.db.Table("order_items").
		Select(day+" AS day, COALESCE(SUM(order_items.total_price),0) AS revenue, COALESCE(SUM(order_items.base_quantity * order_items.unit_cost),0) AS cost, COUNT(DISTINCT orders.id) AS orders").
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Where("orders.deleted_at IS NULL AND order_items.deleted_at IS NULL").
		Where("orders.status IN ? AND orders.order_date BETWEEN ? AND ?", overviewStatuses, start, end).
		Group(day).Order(day).
		Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	out := make([]overviewDay, 0, len(rows))
	for _, r := range rows {
		out = append(out, overviewDay{Date: r.Day.Format("2006-01-02"), Revenue: r.Revenue, Profit: r.Revenue - r.Cost, Orders: r.Orders})
	}
	return out, nil
}

func (h *ReportHandler) overviewTopProducts(start, end time.Time) ([]overviewProduct, error) {
	var out []overviewProduct
	err := h.db.Table("order_items").
		Select("products.id AS product_id, products.name AS name, products.sku AS sku, COALESCE(SUM(order_items.quantity),0) AS units, COALESCE(SUM(order_items.total_price),0) AS revenue, COALESCE(SUM(order_items.total_price - order_items.base_quantity * order_items.unit_cost),0) AS profit").
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Joins("JOIN products ON products.id = order_items.product_id").
		Where("orders.deleted_at IS NULL AND order_items.deleted_at IS NULL").
		Where("orders.status IN ? AND orders.order_date BETWEEN ? AND ?", overviewStatuses, start, end).
		Group("products.id, products.name, products.sku").
		Order("revenue DESC").Limit(8).
		Scan(&out).Error
	if out == nil {
		out = []overviewProduct{}
	}
	return out, err
}

func (h *ReportHandler) overviewPayments(start, end time.Time) ([]overviewPayment, error) {
	var out []overviewPayment
	// Split tenders live in order_payments; older single-tender orders only
	// have orders.payment_method.
	var q *gorm.DB
	if h.db.Migrator().HasTable("order_payments") {
		q = h.db.Raw(`
			SELECT method, SUM(amount) AS amount, COUNT(*) AS count FROM (
				SELECT op.method AS method, op.amount AS amount
				FROM order_payments op JOIN orders o ON o.id = op.order_id
				WHERE op.deleted_at IS NULL AND o.deleted_at IS NULL AND o.status IN ? AND o.order_date BETWEEN ? AND ?
				UNION ALL
				SELECT o.payment_method AS method, o.total_amount AS amount
				FROM orders o
				WHERE o.deleted_at IS NULL AND o.status IN ? AND o.order_date BETWEEN ? AND ?
				  AND NOT EXISTS (SELECT 1 FROM order_payments op WHERE op.order_id = o.id AND op.deleted_at IS NULL)
			) p GROUP BY method ORDER BY amount DESC`,
			overviewStatuses, start, end, overviewStatuses, start, end)
	} else {
		q = h.db.Table("orders").
			Select("payment_method AS method, SUM(total_amount) AS amount, COUNT(*) AS count").
			Where("deleted_at IS NULL AND status IN ? AND order_date BETWEEN ? AND ?", overviewStatuses, start, end).
			Group("payment_method").Order("amount DESC")
	}
	err := q.Scan(&out).Error
	if out == nil {
		out = []overviewPayment{}
	}
	return out, err
}
