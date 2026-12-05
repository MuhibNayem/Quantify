package handlers

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"

	"github.com/gin-gonic/gin"
)

type perfSummary struct {
	Orders        int64      `json:"orders"`
	Units         float64    `json:"units"`
	Revenue       float64    `json:"revenue"`
	Cost          float64    `json:"cost"`
	Profit        float64    `json:"profit"`
	MarginPercent float64    `json:"marginPercent"`
	AvgSellPrice  float64    `json:"avgSellPrice"`
	AvgUnitCost   float64    `json:"avgUnitCost"`
	FirstSale     *time.Time `json:"firstSale"`
	LastSale      *time.Time `json:"lastSale"`
}

type perfBatch struct {
	BatchID      uint       `json:"batchId"`
	BatchNumber  string     `json:"batchNumber"`
	ExpiryDate   *time.Time `json:"expiryDate"`
	ReceivedAt   *time.Time `json:"receivedAt"`
	Location     string     `json:"location"`
	BuyCost      float64    `json:"buyCost"`
	UnitsSold    float64    `json:"unitsSold"`
	Revenue      float64    `json:"revenue"`
	Cost         float64    `json:"cost"`
	Profit       float64    `json:"profit"`
	AvgSellPrice float64    `json:"avgSellPrice"`
	Remaining    float64    `json:"remaining"`
	Untracked    bool       `json:"untracked,omitempty"`
	// Purchase lineage and batch shelf pricing.
	SupplierID      *uint    `json:"supplierId,omitempty"`
	Supplier        string   `json:"supplier,omitempty"`
	PurchaseOrderID *uint    `json:"purchaseOrderId,omitempty"`
	ReceivedCost    float64  `json:"receivedCost"`
	SellingPrice    *float64 `json:"sellingPrice,omitempty"`
	MRP             *float64 `json:"mrp,omitempty"`
}

type perfPricePoint struct {
	UnitPrice   float64 `json:"unitPrice"`
	Unit        string  `json:"unit"`
	PriceSource string  `json:"priceSource"`
	Quantity    float64 `json:"quantity"`
	Revenue     float64 `json:"revenue"`
	Orders      int64   `json:"orders"`
}

type perfLine struct {
	OrderNumber string    `json:"orderNumber"`
	OrderDate   time.Time `json:"orderDate"`
	Quantity    float64   `json:"quantity"`
	Unit        string    `json:"unit"`
	BaseQty     float64   `json:"baseQty"`
	UnitPrice   float64   `json:"unitPrice"`
	Total       float64   `json:"total"`
	UnitCost    float64   `json:"unitCost"`
	Profit      float64   `json:"profit"`
	PriceSource string    `json:"priceSource"`
	Batches     string    `json:"batches"`
	Cashier     string    `json:"cashier"`
	Customer    string    `json:"customer"`
}

type perfReceipt struct {
	Date     time.Time `json:"date"`
	Reason   string    `json:"reason"`
	Quantity float64   `json:"quantity"`
	UnitCost float64   `json:"unitCost"`
	Total    float64   `json:"total"`
	Notes    string    `json:"notes"`
}

// GetProductPerformance godoc
// @Summary Sales performance of one product
// @Description For the period: totals, sales broken down by the stock batch they came from (buy cost vs selling price), the selling prices used, a daily series, every sale line, and stock received.
// @Tags reports
// @Produce json
// @Param productId path int true "Product ID"
// @Param startDate query string true "Start (RFC3339)"
// @Param endDate query string true "End (RFC3339)"
// @Param timezone query string false "IANA timezone for the daily series"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /reports/products/{productId}/performance [get]
func (h *ReportHandler) GetProductPerformance(c *gin.Context) {
	pid64, err := strconv.ParseUint(c.Param("productId"), 10, 64)
	if err != nil || pid64 == 0 {
		c.Error(appErrors.NewAppError("Invalid product ID", http.StatusBadRequest, err))
		return
	}
	pid := uint(pid64)
	start, end, err := parseDateRange(c)
	if err != nil {
		c.Error(err)
		return
	}
	tz := c.DefaultQuery("timezone", "UTC")
	if !validTZ(tz) {
		tz = "UTC"
	}
	var product domain.Product
	if err := h.db.Preload("BaseUnit").First(&product, "id = ?", pid).Error; err != nil {
		c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
		return
	}

	inRange := "orders.deleted_at IS NULL AND order_items.deleted_at IS NULL AND orders.status IN ? AND orders.order_date BETWEEN ? AND ? AND order_items.product_id = ?"
	args := []any{overviewStatuses, start, end, pid}

	// --- summary ---
	var sum struct {
		Orders  int64
		Units   float64
		Base    float64
		Revenue float64
		Cost    float64
		First   *time.Time
		Last    *time.Time
	}
	if err := h.db.Table("order_items").
		Select(`COUNT(DISTINCT orders.id) AS orders, COALESCE(SUM(order_items.quantity),0) AS units,
			COALESCE(SUM(order_items.base_quantity),0) AS base, COALESCE(SUM(order_items.total_price),0) AS revenue,
			COALESCE(SUM(order_items.base_quantity * order_items.unit_cost),0) AS cost,
			MIN(orders.order_date) AS first, MAX(orders.order_date) AS last`).
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Where(inRange, args...).Scan(&sum).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to load product sales", http.StatusInternalServerError, err))
		return
	}
	summary := perfSummary{Orders: sum.Orders, Units: sum.Units, Revenue: sum.Revenue, Cost: sum.Cost, Profit: sum.Revenue - sum.Cost, FirstSale: sum.First, LastSale: sum.Last}
	if sum.Revenue > 0 {
		summary.MarginPercent = summary.Profit / sum.Revenue * 100
	}
	if sum.Base > 0 {
		summary.AvgSellPrice = sum.Revenue / sum.Base
		summary.AvgUnitCost = sum.Cost / sum.Base
	}

	// --- by batch: what each batch sold, at what buy cost and sell price ---
	type batchAgg struct {
		BatchID     uint
		BatchNumber string
		UnitCost    float64
		Units       float64
		Revenue     float64
	}
	var aggs []batchAgg
	if h.db.Migrator().HasTable(&domain.OrderItemBatch{}) {
		h.db.Table("order_item_batches oib").
			Select(`oib.batch_id, oib.batch_number, AVG(oib.unit_cost) AS unit_cost, SUM(oib.quantity) AS units,
				SUM(CASE WHEN order_items.base_quantity > 0 THEN order_items.total_price * oib.quantity / order_items.base_quantity ELSE 0 END) AS revenue`).
			Joins("JOIN order_items ON order_items.id = oib.order_item_id").
			Joins("JOIN orders ON orders.id = order_items.order_id").
			Where("oib.deleted_at IS NULL AND "+inRange, args...).
			Group("oib.batch_id, oib.batch_number").
			Scan(&aggs)
	}
	var batches []domain.Batch
	h.db.Preload("Location").Where("product_id = ?", pid).Find(&batches)
	byID := map[uint]domain.Batch{}
	supplierIDs := []uint{}
	for _, b := range batches {
		byID[b.ID] = b
		if b.SupplierID != nil {
			supplierIDs = append(supplierIDs, *b.SupplierID)
		}
	}
	supplierNames := map[uint]string{}
	if len(supplierIDs) > 0 {
		var sups []domain.Supplier
		h.db.Select("id, name").Where("id IN ?", supplierIDs).Find(&sups)
		for _, sp := range sups {
			supplierNames[sp.ID] = sp.Name
		}
	}
	lineage := func(pb *perfBatch, b domain.Batch) {
		pb.SupplierID, pb.PurchaseOrderID = b.SupplierID, b.PurchaseOrderID
		if b.SupplierID != nil {
			pb.Supplier = supplierNames[*b.SupplierID]
		}
		pb.ReceivedCost = b.ReceivedUnitCost
		if pb.ReceivedCost == 0 {
			pb.ReceivedCost = b.UnitCost
		}
		pb.SellingPrice, pb.MRP = b.SellingPrice, b.MRP
	}
	out := []perfBatch{}
	tracked := 0.0
	trackedRevenue, trackedCost := 0.0, 0.0
	seen := map[uint]bool{}
	for _, a := range aggs {
		b := byID[a.BatchID]
		pb := perfBatch{BatchID: a.BatchID, BatchNumber: a.BatchNumber, BuyCost: a.UnitCost, UnitsSold: a.Units, Revenue: a.Revenue, Cost: a.Units * a.UnitCost}
		pb.Profit = pb.Revenue - pb.Cost
		if a.Units > 0 {
			pb.AvgSellPrice = a.Revenue / a.Units
		}
		if b.ID != 0 {
			pb.ExpiryDate, pb.Remaining, pb.Location = b.ExpiryDate, b.Quantity, b.Location.Name
			created := b.CreatedAt
			pb.ReceivedAt = &created
			lineage(&pb, b)
		}
		tracked += a.Units
		trackedRevenue += a.Revenue
		trackedCost += pb.Cost
		seen[a.BatchID] = true
		out = append(out, pb)
	}
	// Sales made before batch tracking existed (or oversold offline) can't be
	// tied to a batch; show them as one honest bucket.
	if rest := sum.Base - tracked; rest > 1e-6 {
		pb := perfBatch{BatchNumber: "Not recorded", Untracked: true, UnitsSold: rest, Revenue: sum.Revenue - trackedRevenue, Cost: sum.Cost - trackedCost}
		pb.Profit = pb.Revenue - pb.Cost
		if rest > 0 {
			pb.AvgSellPrice = pb.Revenue / rest
			pb.BuyCost = pb.Cost / rest
		}
		out = append(out, pb)
	}
	// Batches still in stock that sold nothing this period.
	for _, b := range batches {
		if seen[b.ID] || b.Quantity <= 0 {
			continue
		}
		created := b.CreatedAt
		pb := perfBatch{BatchID: b.ID, BatchNumber: b.BatchNumber, ExpiryDate: b.ExpiryDate, ReceivedAt: &created, Location: b.Location.Name, BuyCost: b.UnitCost, Remaining: b.Quantity}
		lineage(&pb, b)
		out = append(out, pb)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].UnitsSold > out[j].UnitsSold })

	// --- price points ---
	var prices []perfPricePoint
	h.db.Table("order_items").
		Select(`order_items.unit_price, COALESCE(units.name, '') AS unit, order_items.price_source,
			SUM(order_items.quantity) AS quantity, SUM(order_items.total_price) AS revenue, COUNT(DISTINCT orders.id) AS orders`).
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Joins("LEFT JOIN units ON units.id = order_items.unit_id").
		Where(inRange, args...).
		Group("order_items.unit_price, units.name, order_items.price_source").
		Order("quantity DESC").Scan(&prices)
	if prices == nil {
		prices = []perfPricePoint{}
	}

	// --- daily series ---
	type day struct {
		Day     time.Time
		Units   float64
		Revenue float64
		Profit  float64
	}
	var days []day
	dayExpr := "DATE_TRUNC('day', orders.order_date AT TIME ZONE '" + tz + "')"
	if h.db.Dialector.Name() == "sqlite" {
		dayExpr = "DATE(orders.order_date)"
	}
	h.db.Table("order_items").
		Select(dayExpr+" AS day, SUM(order_items.quantity) AS units, SUM(order_items.total_price) AS revenue, SUM(order_items.total_price - order_items.base_quantity * order_items.unit_cost) AS profit").
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Where(inRange, args...).Group(dayExpr).Order(dayExpr).Scan(&days)
	series := make([]gin.H, 0, len(days))
	for _, d := range days {
		series = append(series, gin.H{"date": d.Day.Format("2006-01-02"), "units": d.Units, "revenue": d.Revenue, "profit": d.Profit})
	}

	// --- sale lines ---
	type lineRow struct {
		ID          uint
		OrderNumber string
		OrderDate   time.Time
		Quantity    float64
		Unit        string
		BaseQty     float64
		UnitPrice   float64
		Total       float64
		UnitCost    float64
		PriceSource string
		Cashier     string
		Customer    string
	}
	var lrows []lineRow
	h.db.Table("order_items").
		Select(`order_items.id, orders.order_number, orders.order_date, order_items.quantity, COALESCE(units.name,'') AS unit,
			order_items.base_quantity AS base_qty, order_items.unit_price, order_items.total_price AS total, order_items.unit_cost,
			order_items.price_source, COALESCE(u.username,'') AS cashier, COALESCE(cu.username,'') AS customer`).
		Joins("JOIN orders ON orders.id = order_items.order_id").
		Joins("LEFT JOIN units ON units.id = order_items.unit_id").
		Joins("LEFT JOIN users u ON u.id = orders.user_id").
		Joins("LEFT JOIN users cu ON cu.id = orders.customer_id").
		Where(inRange, args...).Order("orders.order_date DESC").Limit(200).Scan(&lrows)
	lineBatches := map[uint][]string{}
	if len(lrows) > 0 && h.db.Migrator().HasTable(&domain.OrderItemBatch{}) {
		ids := make([]uint, 0, len(lrows))
		for _, l := range lrows {
			ids = append(ids, l.ID)
		}
		var obs []domain.OrderItemBatch
		h.db.Where("order_item_id IN ?", ids).Order("id").Find(&obs)
		for _, ob := range obs {
			lineBatches[ob.OrderItemID] = append(lineBatches[ob.OrderItemID], ob.BatchNumber+" ×"+trimFloat(ob.Quantity))
		}
	}
	lines := make([]perfLine, 0, len(lrows))
	for _, l := range lrows {
		lines = append(lines, perfLine{
			OrderNumber: l.OrderNumber, OrderDate: l.OrderDate, Quantity: l.Quantity, Unit: l.Unit, BaseQty: l.BaseQty,
			UnitPrice: l.UnitPrice, Total: l.Total, UnitCost: l.UnitCost, Profit: l.Total - l.BaseQty*l.UnitCost,
			PriceSource: l.PriceSource, Batches: strings.Join(lineBatches[l.ID], ", "), Cashier: l.Cashier, Customer: l.Customer,
		})
	}

	// --- stock received in the period ---
	var receipts []perfReceipt
	h.db.Table("stock_adjustments").
		Select("adjusted_at AS date, reason_code AS reason, quantity, unit_cost, quantity * unit_cost AS total, notes").
		Where("deleted_at IS NULL AND product_id = ? AND type = 'STOCK_IN' AND adjusted_at BETWEEN ? AND ?", pid, start, end).
		Order("adjusted_at DESC").Limit(100).Scan(&receipts)
	if receipts == nil {
		receipts = []perfReceipt{}
	}

	c.JSON(http.StatusOK, gin.H{
		"product": gin.H{
			"id": product.ID, "name": product.Name, "sku": product.SKU,
			"sellingPrice": product.SellingPrice, "purchasePrice": product.PurchasePrice,
			"baseUnit": unitName(product),
		},
		"summary":     summary,
		"batches":     out,
		"pricePoints": prices,
		"series":      series,
		"lines":       lines,
		"receipts":    receipts,
	})
}

func unitName(p domain.Product) string {
	if p.BaseUnit.Name != "" {
		return p.BaseUnit.Name
	}
	return "unit"
}

func trimFloat(f float64) string {
	s := strconv.FormatFloat(f, 'f', 3, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}
