package handlers

import (
	"net/http"
	"sort"
	"strconv"
	"strings"

	appErrors "inventory/backend/internal/errors"

	"github.com/gin-gonic/gin"
)

type itemsSoldRow struct {
	ProductID     uint    `json:"productId"`
	SKU           string  `json:"sku"`
	Name          string  `json:"name"`
	Category      string  `json:"category"`
	Unit          string  `json:"unit"`
	Orders        int64   `json:"orders"`
	QtySold       float64 `json:"qtySold"` // base units, net of returns
	QtyReturned   float64 `json:"qtyReturned"`
	AvgSellPrice  float64 `json:"avgSellPrice"` // per base unit
	AvgBuyCost    float64 `json:"avgBuyCost"`   // per base unit
	Revenue       float64 `json:"revenue"`      // net of returns, before order-level discounts and tax
	COGS          float64 `json:"cogs"`
	Profit        float64 `json:"profit"`
	MarginPercent float64 `json:"marginPercent"`
	BatchPriced   float64 `json:"batchPricedQty"` // units sold at a batch-specific price
}

type itemsSoldTotals struct {
	Products      int     `json:"products"`
	Orders        int64   `json:"orders"`
	Revenue       float64 `json:"revenue"`
	COGS          float64 `json:"cogs"`
	Profit        float64 `json:"profit"`
	MarginPercent float64 `json:"marginPercent"`
	// Order-level adjustments not allocated to items, shown so the table
	// reconciles to the sales total.
	OrderDiscounts float64 `json:"orderDiscounts"`
	Tax            float64 `json:"tax"`
}

// GetItemsSold godoc
// @Summary Every product sold in a period
// @Description One row per product with quantity (net of returns), average selling price and buying cost per base unit, revenue, COGS, profit and margin.
// @Tags reports
// @Produce json
// @Param startDate query string true "Start (RFC3339)"
// @Param endDate query string true "End (RFC3339)"
// @Param q query string false "Search name or SKU"
// @Param categoryId query int false "Category filter"
// @Param sort query string false "revenue|profit|qty|margin|name"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /reports/items-sold [get]
func (h *ReportHandler) GetItemsSold(c *gin.Context) {
	start, end, err := parseDateRange(c)
	if err != nil {
		c.Error(err)
		return
	}
	where := "orders.deleted_at IS NULL AND order_items.deleted_at IS NULL AND orders.status IN ? AND orders.order_date BETWEEN ? AND ?"
	args := []any{overviewStatuses, start, end}
	filtered := false
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		where += " AND (LOWER(products.name) LIKE ? OR LOWER(products.sku) LIKE ?)"
		like := "%" + strings.ToLower(q) + "%"
		args = append(args, like, like)
		filtered = true
	}
	if cid, err := strconv.ParseUint(c.Query("categoryId"), 10, 64); err == nil && cid > 0 {
		where += " AND products.category_id = ?"
		args = append(args, cid)
		filtered = true
	}

	// Return share of a line, in base units and net line revenue (preserving line-level discounts).
	retBase := "CASE WHEN order_items.quantity > 0 THEN order_items.returned_qty * order_items.base_quantity / order_items.quantity ELSE 0 END"
	retRevenue := "CASE WHEN order_items.quantity > 0 THEN order_items.returned_qty * order_items.total_price / order_items.quantity ELSE 0 END"
	lineCost := "COALESCE(order_items.line_cost, order_items.base_quantity * order_items.unit_cost)"
	batchPriced := "CASE WHEN order_items.price_source = 'batch' THEN order_items.base_quantity ELSE 0 END"

	type agg struct {
		ProductID   uint
		SKU         string
		Name        string
		Category    string
		Unit        string
		Orders      int64
		Base        float64
		RetBase     float64
		Revenue     float64
		RetRevenue  float64
		Cost        float64
		RetCost     float64
		BatchPriced float64
	}
	var rows []agg
	if err := h.db.Table("order_items").
		Select(`order_items.product_id, products.sku, products.name, COALESCE(categories.name, '') AS category,
			COALESCE(NULLIF(units.symbol, ''), units.name, '') AS unit,
			COUNT(DISTINCT orders.id) AS orders,
			COALESCE(SUM(order_items.base_quantity), 0) AS base,
			COALESCE(SUM(`+retBase+`), 0) AS ret_base,
			COALESCE(SUM(order_items.total_price), 0) AS revenue,
			COALESCE(SUM(`+retRevenue+`), 0) AS ret_revenue,
			COALESCE(SUM(`+lineCost+`), 0) AS cost,
			COALESCE(SUM(order_items.returned_cost), 0) AS ret_cost,
			COALESCE(SUM(`+batchPriced+`), 0) AS batch_priced`).
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Joins("JOIN products ON products.id = order_items.product_id").
		Joins("LEFT JOIN categories ON categories.id = products.category_id").
		Joins("LEFT JOIN units ON units.id = products.base_unit_id").
		Where(where, args...).
		Group("order_items.product_id, products.sku, products.name, categories.name, units.symbol, units.name").
		Scan(&rows).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to load items sold", http.StatusInternalServerError, err))
		return
	}

	out := make([]itemsSoldRow, 0, len(rows))
	totals := itemsSoldTotals{}
	for _, r := range rows {
		qty := r.Base - r.RetBase
		rev := r.Revenue - r.RetRevenue
		cogs := r.Cost - r.RetCost
		row := itemsSoldRow{
			ProductID: r.ProductID, SKU: r.SKU, Name: r.Name, Category: r.Category, Unit: r.Unit,
			Orders: r.Orders, QtySold: round4(qty), QtyReturned: round4(r.RetBase),
			Revenue: round2f(rev), COGS: round2f(cogs), Profit: round2f(rev - cogs), BatchPriced: round4(r.BatchPriced),
		}
		if qty > 1e-9 {
			row.AvgSellPrice = round4(rev / qty)
			row.AvgBuyCost = round4(cogs / qty)
		}
		if rev > 0 {
			row.MarginPercent = round2f((rev - cogs) / rev * 100)
		}
		totals.Revenue += rev
		totals.COGS += cogs
		out = append(out, row)
	}
	switch c.DefaultQuery("sort", "revenue") {
	case "profit":
		sort.SliceStable(out, func(i, j int) bool { return out[i].Profit > out[j].Profit })
	case "qty":
		sort.SliceStable(out, func(i, j int) bool { return out[i].QtySold > out[j].QtySold })
	case "margin":
		sort.SliceStable(out, func(i, j int) bool { return out[i].MarginPercent > out[j].MarginPercent })
	case "name":
		sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	default:
		sort.SliceStable(out, func(i, j int) bool { return out[i].Revenue > out[j].Revenue })
	}

	// Order-level discounts (manual + loyalty) are not split across items;
	// derive them so item revenue + tax − discounts = collected sales total.
	var ord struct {
		Orders int64
		Total  float64
		Tax    float64
	}
	if filtered {
		sub := h.db.Table("order_items").
			Select("DISTINCT order_items.order_id").
			Joins("JOIN orders ON orders.id = order_items.order_id").
			Joins("JOIN products ON products.id = order_items.product_id").
			Where(where, args...)
		h.db.Table("orders").
			Select("COUNT(*) AS orders, COALESCE(SUM(total_amount),0) AS total, COALESCE(SUM(tax_amount),0) AS tax").
			Where("id IN (?)", sub).
			Scan(&ord)
	} else {
		h.db.Table("orders").
			Select("COUNT(*) AS orders, COALESCE(SUM(total_amount),0) AS total, COALESCE(SUM(tax_amount),0) AS tax").
			Where("deleted_at IS NULL AND status IN ? AND order_date BETWEEN ? AND ?", overviewStatuses, start, end).
			Scan(&ord)
	}
	grossItems := 0.0
	for _, r := range rows {
		grossItems += r.Revenue
	}
	if !filtered {
		if d := grossItems + ord.Tax - ord.Total; d > 0.005 {
			totals.OrderDiscounts = round2f(d)
		}
	}
	totals.Products = len(out)
	totals.Orders = ord.Orders
	totals.Tax = round2f(ord.Tax)
	totals.Revenue = round2f(totals.Revenue)
	totals.COGS = round2f(totals.COGS)
	totals.Profit = round2f(totals.Revenue - totals.COGS)
	if totals.Revenue > 0 {
		totals.MarginPercent = round2f(totals.Profit / totals.Revenue * 100)
	}
	c.JSON(http.StatusOK, gin.H{"items": out, "totals": totals, "from": start, "to": end})
}

func round2f(v float64) float64 { return float64(int64(v*100+sign(v)*0.5)) / 100 }
func round4(v float64) float64  { return float64(int64(v*10000+sign(v)*0.5)) / 10000 }
func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}
