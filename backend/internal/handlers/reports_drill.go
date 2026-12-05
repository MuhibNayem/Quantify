package handlers

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	appErrors "inventory/backend/internal/errors"

	"github.com/gin-gonic/gin"
)

// DrillOrder is one order behind an analytics figure. When the drill is
// scoped to a product or category, Revenue/Units/Profit cover only the
// matching lines, so they add up to the number the user clicked.
type DrillOrder struct {
	OrderID       uint      `json:"orderId"`
	OrderNumber   string    `json:"orderNumber"`
	OrderDate     time.Time `json:"orderDate"`
	Status        string    `json:"status"`
	PaymentMethod string    `json:"paymentMethod"`
	Cashier       string    `json:"cashier"`
	Customer      string    `json:"customer"`
	OrderTotal    float64   `json:"orderTotal"`
	Revenue       float64   `json:"revenue"`
	Units         float64   `json:"units"`
	Profit        float64   `json:"profit"`
	Tax           float64   `json:"tax"`
	Discount      float64   `json:"discount"`
}

func uintQuery(c *gin.Context, key string) (uint, bool) {
	v := strings.TrimSpace(c.Query(key))
	if v == "" {
		return 0, false
	}
	n, err := strconv.ParseUint(v, 10, 64)
	if err != nil || n == 0 {
		return 0, false
	}
	return uint(n), true
}

// GetReportDrillOrders godoc
// @Summary Orders behind an analytics figure
// @Description Lists the orders that make up a report number, using the same rules as the reports (completed and pending orders in the period). Optional filters narrow it to a day, weekday/hour, payment method, product, product pair, category, cashier, customer, or taxed orders.
// @Tags reports
// @Produce json
// @Param startDate query string true "Start (RFC3339)"
// @Param endDate query string true "End (RFC3339)"
// @Param timezone query string false "IANA timezone for day/hour filters"
// @Param day query string false "YYYY-MM-DD in the timezone"
// @Param dow query int false "Weekday 0=Sunday (with hour)"
// @Param hour query int false "Hour 0-23 (with dow)"
// @Param paymentMethod query string false "Payment method"
// @Param productId query int false "Product ID"
// @Param withProductId query int false "Second product (bought together)"
// @Param categoryId query int false "Category ID"
// @Param userId query int false "Cashier user ID"
// @Param customerId query int false "Customer user ID"
// @Param hasCustomer query bool false "Only orders linked to a customer profile"
// @Param taxed query bool false "Only orders with tax"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /reports/drill/orders [get]
func (h *ReportHandler) GetReportDrillOrders(c *gin.Context) {
	start, end, err := parseDateRange(c)
	if err != nil {
		c.Error(err)
		return
	}
	tz := c.DefaultQuery("timezone", "UTC")
	if !validTZ(tz) {
		tz = "UTC"
	}
	local := "(o.order_date AT TIME ZONE '" + tz + "')"

	// Line-level filters decide which order lines count toward the figures.
	lines := h.db.Table("order_items oi").Where("oi.deleted_at IS NULL")
	if pid, ok := uintQuery(c, "productId"); ok {
		if other, ok2 := uintQuery(c, "withProductId"); ok2 {
			// Bought together: count both products' lines.
			lines = lines.Where("oi.product_id IN ?", []uint{pid, other})
		} else {
			lines = lines.Where("oi.product_id = ?", pid)
		}
	}
	if cid, ok := uintQuery(c, "categoryId"); ok {
		lines = lines.Where("oi.product_id IN (SELECT id FROM products WHERE category_id = ?)", cid)
	}

	q := h.db.Table("orders o").
		Select(`o.id AS order_id, o.order_number, o.order_date, o.status, o.payment_method,
			COALESCE(u.username, '') AS cashier, COALESCE(cu.username, '') AS customer,
			o.total_amount AS order_total, o.tax_amount AS tax,
			(o.discount_amount + o.manual_discount_amount) AS discount,
			COALESCE(SUM(oi.total_price), 0) AS revenue,
			COALESCE(SUM(oi.quantity), 0) AS units,
			COALESCE(SUM(oi.total_price - oi.base_quantity * oi.unit_cost), 0) AS profit`).
		Joins("JOIN (?) oi ON oi.order_id = o.id", lines.Select("oi.*")).
		Joins("LEFT JOIN users u ON u.id = o.user_id").
		Joins("LEFT JOIN users cu ON cu.id = o.customer_id").
		Where("o.deleted_at IS NULL AND o.status IN ? AND o.order_date BETWEEN ? AND ?", overviewStatuses, start, end)

	if day := strings.TrimSpace(c.Query("day")); day != "" {
		if _, err := time.Parse("2006-01-02", day); err == nil {
			q = q.Where("DATE("+local+") = ?", day)
		}
	}
	if dowStr, hourStr := c.Query("dow"), c.Query("hour"); dowStr != "" && hourStr != "" {
		dow, e1 := strconv.Atoi(dowStr)
		hour, e2 := strconv.Atoi(hourStr)
		if e1 == nil && e2 == nil && dow >= 0 && dow <= 6 && hour >= 0 && hour <= 23 {
			q = q.Where("EXTRACT(DOW FROM "+local+") = ? AND EXTRACT(HOUR FROM "+local+") = ?", dow, hour)
		}
	}
	if pm := strings.TrimSpace(c.Query("paymentMethod")); pm != "" {
		q = q.Where(`(LOWER(o.payment_method) = LOWER(?) OR EXISTS (
			SELECT 1 FROM order_payments op WHERE op.order_id = o.id AND op.deleted_at IS NULL AND LOWER(op.method) = LOWER(?)))`, pm, pm)
	}
	if other, ok := uintQuery(c, "withProductId"); ok {
		q = q.Where("EXISTS (SELECT 1 FROM order_items x WHERE x.order_id = o.id AND x.deleted_at IS NULL AND x.product_id = ?)", other)
	}
	if uid, ok := uintQuery(c, "userId"); ok {
		q = q.Where("o.user_id = ?", uid)
	}
	if cid, ok := uintQuery(c, "customerId"); ok {
		q = q.Where("o.customer_id = ?", cid)
	}
	if c.Query("hasCustomer") == "true" {
		q = q.Where("o.customer_id IS NOT NULL")
	}
	if c.Query("taxed") == "true" {
		q = q.Where("o.tax_amount > 0")
	}

	var rows []DrillOrder
	err = q.Group("o.id, o.order_number, o.order_date, o.status, o.payment_method, u.username, cu.username, o.total_amount, o.tax_amount, o.discount_amount, o.manual_discount_amount").
		Order("o.order_date DESC").Limit(300).
		Scan(&rows).Error
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to load orders for this figure", http.StatusInternalServerError, err))
		return
	}
	if rows == nil {
		rows = []DrillOrder{}
	}
	var sum struct {
		Revenue, Units, Profit, Tax float64
	}
	for _, r := range rows {
		sum.Revenue += r.Revenue
		sum.Units += r.Units
		sum.Profit += r.Profit
		sum.Tax += r.Tax
	}
	c.JSON(http.StatusOK, gin.H{
		"orders":    rows,
		"count":     len(rows),
		"truncated": len(rows) == 300,
		"totals":    gin.H{"revenue": sum.Revenue, "units": sum.Units, "profit": sum.Profit, "tax": sum.Tax},
	})
}
