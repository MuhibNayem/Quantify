package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/requests"
	"inventory/backend/internal/services"

	"gorm.io/gorm/clause"
)

type SalesHandler struct {
	DB                 *gorm.DB
	Settings           services.SettingsService
	ReportingService   *services.ReportingService
	SalesService       *services.SalesService
	OfflineIdempotency bool
}

func NewSalesHandler(db *gorm.DB, settings services.SettingsService, reportingService *services.ReportingService, salesService *services.SalesService) *SalesHandler {
	return &SalesHandler{
		DB:               db,
		Settings:         settings,
		ReportingService: reportingService,
		SalesService:     salesService,
	}
}

// userHasPermission reports whether the user's role grants the named permission.
// Consistent with middleware.RequirePermission, Admins always bypass permission checks.
func (h *SalesHandler) userHasPermission(userID uint, permission string) bool {
	if userID == 0 {
		return false
	}
	var user domain.User
	if err := h.DB.Preload("Role.Permissions").First(&user, userID).Error; err != nil {
		return false
	}
	if user.Role.Name == "Admin" {
		return true
	}
	for _, p := range user.Role.Permissions {
		if p.Name == permission {
			return true
		}
	}
	return false
}

// Checkout godoc
// @Summary Process a sales checkout
// @Description Creates a new sale transaction and deducts stock atomically
// @Tags sales
// @Accept json
// @Produce json
// @Param checkout body requests.CheckoutRequest true "Checkout request"
// @Security BearerAuth
// @Success 201 {object} map[string]interface{} "Sale completed"
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /sales/checkout [post]
func (h *SalesHandler) Checkout(c *gin.Context) {
	var req requests.CheckoutRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	if len(req.Items) == 0 {
		c.Error(appErrors.NewAppError("Cart is empty", http.StatusBadRequest, nil))
		return
	}
	if strings.TrimSpace(req.PaymentMethod) == "" && len(req.Payments) == 0 {
		c.Error(appErrors.NewAppError("Either paymentMethod or payments must be provided", http.StatusBadRequest, nil))
		return
	}

	// Get authenticated user ID
	authUserID, exists := c.Get("user_id")
	if !exists {
		c.Error(appErrors.NewAppError("Authenticated user not found", http.StatusUnauthorized, nil))
		return
	}
	userID := authUserID.(uint)

	// Manual discount requires the pos.discount permission (admin opt-in grant).
	if req.ManualDiscountType != "" && req.ManualDiscountValue > 0 {
		if !h.userHasPermission(userID, "pos.discount") {
			c.Error(appErrors.NewAppError("You do not have permission to apply manual discounts", http.StatusForbidden, nil))
			return
		}
	}

	// Per-line price overrides require pos.price_override; persisting a
	// negotiated price as a customer rate requires pricing.write.
	hasPriceOverride := false
	hasSaveCustomerPrice := false
	for _, it := range req.Items {
		if it.OverrideUnitPrice != nil {
			hasPriceOverride = true
		}
		if it.SaveAsCustomerPrice {
			hasSaveCustomerPrice = true
		}
	}
	if hasPriceOverride && !h.userHasPermission(userID, "pos.price_override") {
		c.Error(appErrors.NewAppError("You do not have permission to override line item prices", http.StatusForbidden, nil))
		return
	}
	if hasSaveCustomerPrice && !h.userHasPermission(userID, "pricing.write") {
		c.Error(appErrors.NewAppError("You do not have permission to save negotiated customer prices", http.StatusForbidden, nil))
		return
	}

	// Offline replay deduplicates by a client-generated key. It is opt-in so
	// existing integrations that omit the header are unchanged.
	idempotencyKey := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if strings.EqualFold(strings.TrimSpace(c.GetHeader("X-Offline-Replay")), "true") {
		req.OfflineReplay = true
	}
	if h.OfflineIdempotency && idempotencyKey != "" {
		if len(idempotencyKey) < 8 || len(idempotencyKey) > 128 {
			c.Error(appErrors.NewAppError("Idempotency-Key must be between 8 and 128 characters", http.StatusBadRequest, nil))
			return
		}
		order, replayed, err := h.SalesService.ProcessCheckoutOrder(req, userID, idempotencyKey)
		if err != nil {
			if errors.Is(err, services.ErrIdempotencyConflict) {
				c.Error(appErrors.NewAppError(err.Error(), http.StatusConflict, err))
				return
			}
			c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
			return
		}
		if replayed {
			c.Header("Idempotent-Replayed", "true")
			c.JSON(http.StatusOK, gin.H{
				"message":             "Checkout already completed",
				"replayed":            true,
				"oversold":            order.StockOversold,
				"reconciliationNotes": order.ReconciliationNotes,
				"order":               order,
			})
			return
		}
		c.Header("Idempotency-Key", idempotencyKey)
		c.JSON(http.StatusCreated, gin.H{
			"message":             "Checkout successful",
			"replayed":            false,
			"oversold":            order.StockOversold,
			"reconciliationNotes": order.ReconciliationNotes,
			"order":               order,
		})
		return
	}

	// Delegate to SalesService
	order, _, err := h.SalesService.ProcessCheckoutOrder(req, userID, "")
	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}

	// Trigger Real-Time Report Updates (Async)
	go func() {
		if h.ReportingService != nil {
			h.ReportingService.NotifyReportUpdate("HOURLY_HEATMAP")
			h.ReportingService.NotifyReportUpdate("SALES_BY_EMPLOYEE")
			h.ReportingService.NotifyReportUpdate("COGS_GMROI")
			h.ReportingService.NotifyReportUpdate("TAX_LIABILITY")
			h.ReportingService.NotifyReportUpdate("CATEGORY_DRILLDOWN")
			h.ReportingService.NotifyReportUpdate("CUSTOMER_INSIGHTS")
		}
	}()

	c.JSON(http.StatusCreated, gin.H{
		"message": "Checkout successful",
		"order":   order,
	})
}

type approvePriceOverrideRequest struct {
	ProductID         uint             `json:"productId" binding:"required"`
	UnitID            *uint            `json:"unitId"`
	CustomerID        *uint            `json:"customerId"`
	ApprovedUnitPrice *decimal.Decimal `json:"approvedUnitPrice" binding:"required"`
	Reason            string           `json:"reason"`
	TTLMinutes        int              `json:"ttlMinutes"`
}

// ApprovePriceOverride issues a single-use manager approval code allowing a
// cashier to sell a specific product/unit at or above approvedUnitPrice even
// when that price breaches standard cashier discount or margin floors.
func (h *SalesHandler) ApprovePriceOverride(c *gin.Context) {
	var req approvePriceOverrideRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid approval request payload", http.StatusBadRequest, err))
		return
	}
	authUserID, exists := c.Get("user_id")
	if !exists {
		c.Error(appErrors.NewAppError("Authenticated user not found", http.StatusUnauthorized, nil))
		return
	}
	approverID := authUserID.(uint)

	ttl := 15 * time.Minute
	if req.TTLMinutes > 0 && req.TTLMinutes <= 120 {
		ttl = time.Duration(req.TTLMinutes) * time.Minute
	}

	approval, err := h.SalesService.CreatePriceOverrideApproval(
		c.Request.Context(),
		approverID,
		req.ProductID,
		req.UnitID,
		req.CustomerID,
		*req.ApprovedUnitPrice,
		req.Reason,
		ttl,
	)
	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}

	_ = repository.WriteAudit(c.Request.Context(), h.DB, &domain.AuditLog{
		Action:    "PRICE_OVERRIDE_APPROVED",
		Entity:    "PriceOverrideApproval",
		EntityID:  approval.Code,
		UserID:    approverID,
		Changes:   fmt.Sprintf(`{"product_id":%d,"approved_unit_price":%v,"reason":%q}`, approval.ProductID, approval.ApprovedUnitPrice, approval.Reason),
		Timestamp: time.Now(),
	})

	c.JSON(http.StatusCreated, approval)
}

// ListProducts godoc
// @Summary List products with stock for POS
// @Description Retrieves all products with their current aggregated stock quantity
// @Tags sales
// @Accept json
// @Produce json
// @Security BearerAuth
// @Success 200 {array} map[string]interface{}
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /sales/products [get]
func (h *SalesHandler) ListProducts(c *gin.Context) {
	type ProductWithStock struct {
		ID              uint    `json:"ID"`
		Name            string  `json:"Name"`
		SKU             string  `json:"SKU"`
		BarcodeUPC      string  `json:"BarcodeUPC"`
		PurchasePrice   float64 `json:"PurchasePrice"`
		SellingPrice    float64 `json:"SellingPrice"`
		StockQuantity   float64 `json:"StockQuantity"`
		CategoryID      uint    `json:"CategoryID"`
		SubCategoryID   *uint   `json:"SubCategoryID"`
		BaseUnitID      *uint   `json:"BaseUnitID"`
		BaseUnitName    string  `json:"BaseUnitName"`
		BaseUnitSymbol  string  `json:"BaseUnitSymbol"`
		AllowFractional bool    `json:"AllowFractional"`
		TaxClassID      *uint   `json:"TaxClassID"`
		TaxRate         float64 `json:"TaxRate"`
		TaxInclusive    bool    `json:"TaxInclusive"`
		SerialTracking  string  `json:"SerialTracking"`
		WarrantyDays    int     `json:"WarrantyDays"`
	}

	var results []ProductWithStock

	// Optimized query: Get products, base unit metadata, optional tax class, and sum their batch quantities.
	// Using LEFT JOIN to ensure products with 0 stock, no base unit, or no tax class are returned.
	selectCols := `products.id, products.name, products.sku, products.barcode_upc, products.purchase_price, products.selling_price, products.category_id, products.sub_category_id, products.base_unit_id, products.allow_fractional, COALESCE(units.name, '') as base_unit_name, COALESCE(units.symbol, '') as base_unit_symbol, COALESCE(SUM(batches.quantity), 0) as stock_quantity, COALESCE(products.serial_tracking, 'none') as serial_tracking, COALESCE(products.warranty_days, 0) as warranty_days`
	groupCols := "products.id, products.name, products.sku, products.barcode_upc, products.purchase_price, products.selling_price, products.category_id, products.sub_category_id, products.base_unit_id, products.allow_fractional, units.name, units.symbol, products.serial_tracking, products.warranty_days"
	hasTaxClasses := h.DB.Migrator().HasTable(&domain.TaxClass{})
	if hasTaxClasses {
		selectCols += `, products.tax_class_id, COALESCE(CASE WHEN tax_classes.is_active THEN tax_classes.rate ELSE 0 END, 0) as tax_rate, COALESCE(CASE WHEN tax_classes.is_active THEN tax_classes.is_inclusive ELSE false END, false) as tax_inclusive`
		groupCols += ", products.tax_class_id, tax_classes.rate, tax_classes.is_inclusive, tax_classes.is_active"
	}

	query := h.DB.Table("products").
		Select(selectCols).
		Joins("LEFT JOIN batches ON batches.product_id = products.id AND batches.deleted_at IS NULL").
		Joins("LEFT JOIN units ON units.id = products.base_unit_id AND units.deleted_at IS NULL")
	if hasTaxClasses {
		query = query.Joins("LEFT JOIN tax_classes ON tax_classes.id = products.tax_class_id AND tax_classes.deleted_at IS NULL")
	}
	query = query.
		Where("products.deleted_at IS NULL"). // Respect soft delete
		Group(groupCols)

	// Pagination & Search
	type ProductQuery struct {
		Page   int    `form:"page,default=1"`
		Limit  int    `form:"limit,default=50"`
		Q      string `form:"q"`
		Status string `form:"status"` // "IN_STOCK", "OUT_OF_STOCK", "LOW_STOCK"
	}

	var pq ProductQuery
	if err := c.ShouldBindQuery(&pq); err == nil {
		if pq.Page < 1 {
			pq.Page = 1
		}
		if pq.Limit < 1 {
			pq.Limit = 50
		}
		if pq.Limit > 1000 {
			pq.Limit = 1000
		}

		offset := (pq.Page - 1) * pq.Limit
		query = query.Limit(pq.Limit).Offset(offset)

		if pq.Q != "" {
			// Natural keys only: name, SKU, or barcode. Internal database IDs
			// are never valid cashier search terms.
			searchPattern := "%" + pq.Q + "%"
			query = query.Where(
				"products.name ILIKE ? OR products.sku ILIKE ? OR products.barcode_upc ILIKE ?",
				searchPattern, searchPattern, searchPattern,
			)
			// Exact SKU/barcode match first, then prefix matches, then names.
			query = query.Order(clause.Expr{
				SQL: `CASE
					WHEN LOWER(products.sku) = LOWER(?) OR LOWER(products.barcode_upc) = LOWER(?) THEN 0
					WHEN products.sku ILIKE ? OR products.barcode_upc ILIKE ? THEN 1
					ELSE 2
				END, products.name`,
				Vars: []interface{}{pq.Q, pq.Q, pq.Q + "%", pq.Q + "%"},
			})
		}
	}

	// Filter by Stock Status (HAVING clause)
	if pq.Status != "" {
		switch pq.Status {
		case "IN_STOCK":
			query = query.Having("COALESCE(SUM(batches.quantity), 0) > 0")
		case "OUT_OF_STOCK":
			query = query.Having("COALESCE(SUM(batches.quantity), 0) <= 0")
		case "LOW_STOCK":
			// Assuming low stock threshold is < 10 (or configurable, but hardcoded for now per standard POS logic)
			query = query.Having("COALESCE(SUM(batches.quantity), 0) > 0 AND COALESCE(SUM(batches.quantity), 0) < 10")
		}
	}

	cacheKey := fmt.Sprintf("pos:products:v5:page:%d:limit:%d:q:%s:status:%s",
		pq.Page, pq.Limit, pq.Q, pq.Status)
	if cached, err := repository.GetCache(cacheKey); err == nil && cached != "" {
		var response gin.H
		if json.Unmarshal([]byte(cached), &response) == nil {
			c.JSON(http.StatusOK, response)
			return
		}
	}

	if err := query.Scan(&results).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch products", http.StatusInternalServerError, err))
		return
	}

	response := gin.H{"products": results}
	if encoded, err := json.Marshal(response); err == nil {
		_ = repository.SetCache(cacheKey, string(encoded), 5*time.Second)
	}
	c.JSON(http.StatusOK, response)
}

// ListOrders godoc
// @Summary List orders for the authenticated user
// @Description Retrieves all orders placed by the current user
// @Tags sales
// @Accept json
// @Produce json
// @Security BearerAuth
// @Success 200 {array} domain.Order
// @Failure 401 {object} map[string]interface{} "Unauthorized"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /sales/orders [get]
func (h *SalesHandler) ListOrders(c *gin.Context) {
	// Get authenticated user ID
	authUserID, exists := c.Get("user_id")
	if !exists {
		c.Error(appErrors.NewAppError("Authenticated user not found", http.StatusUnauthorized, nil))
		return
	}
	userID := authUserID.(uint)
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	if limit < 1 || limit > 200 {
		limit = 100
	}

	var orders []domain.Order
	// Preload items and their products, AND Returns
	if err := h.DB.Preload("OrderItems.Product").Preload("Returns").Where("user_id = ?", userID).Order("created_at desc").Limit(limit).Find(&orders).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch orders", http.StatusInternalServerError, err))
		return
	}

	// Compute transient fields
	for i := range orders {
		orders[i].AdjustedTotal = orders[i].TotalAmount
		for _, r := range orders[i].Returns {
			if r.Status == "PENDING" {
				orders[i].HasPendingReturn = true
			}
			if r.Status == "APPROVED" || r.Status == "COMPLETED" {
				orders[i].AdjustedTotal -= r.RefundAmount
			}
		}
		if orders[i].AdjustedTotal < 0 {
			orders[i].AdjustedTotal = 0
		}
	}

	c.JSON(http.StatusOK, gin.H{"orders": orders})
}

// ListAllOrders godoc
// @Summary List all sales orders (Admin/Manager)
// @Description Retrieves all sales orders in the system
// @Tags sales
// @Accept json
// @Produce json
// @Param page query int false "Page number" default(1)
// @Param limit query int false "Items per page" default(50)
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{} "Unauthorized"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /sales/history [get]
// OrderResponseDTO reduces payload size and includes computed fields
type OrderResponseDTO struct {
	ID               uint            `json:"ID"`
	OrderNumber      string          `json:"OrderNumber"`
	OrderDate        time.Time       `json:"OrderDate"`
	TotalAmount      float64         `json:"TotalAmount"`
	Status           string          `json:"Status"`
	PaymentMethod    string          `json:"PaymentMethod"`
	User             UserSummaryDTO  `json:"User"`     // Staff
	Customer         *UserSummaryDTO `json:"Customer"` // Actual Customer
	OrderItems       []OrderItemDTO  `json:"OrderItems"`
	HasPendingReturn bool            `json:"HasPendingReturn"`
	AdjustedTotal    float64         `json:"AdjustedTotal"`
}

type UserSummaryDTO struct {
	ID        uint   `json:"ID"`
	Username  string `json:"Username"`
	FirstName string `json:"FirstName"`
	LastName  string `json:"LastName"`
}

type OrderItemDTO struct {
	ID         uint           `json:"ID"`
	ProductID  uint           `json:"ProductID"`
	Product    ProductSummary `json:"Product"`
	Quantity   float64        `json:"Quantity"`
	UnitPrice  float64        `json:"UnitPrice"`
	TotalPrice float64        `json:"TotalPrice"`
}

type ProductSummary struct {
	ID   uint   `json:"ID"`
	Name string `json:"Name"`
	SKU  string `json:"SKU"`
}

func (h *SalesHandler) ListAllOrders(c *gin.Context) {
	page, limit, offset := parseGridPageLimit(c, 50, 200)

	base := h.DB.Model(&domain.Order{})
	hasUsers := h.DB.Migrator().HasTable(&domain.User{})
	hasItems := h.DB.Migrator().HasTable(&domain.OrderItem{})
	hasProducts := h.DB.Migrator().HasTable(&domain.Product{})

	// Global search across order number, payment method, status, customer, and line item products
	if qStr := strings.TrimSpace(c.Query("q")); qStr != "" {
		like := "%" + strings.ToLower(qStr) + "%"
		conds := []string{
			"LOWER(orders.order_number) LIKE ?",
			"LOWER(orders.payment_method) LIKE ?",
			"LOWER(orders.status) LIKE ?",
		}
		args := []interface{}{like, like, like}
		if hasUsers {
			conds = append(conds, "EXISTS (SELECT 1 FROM users u WHERE u.id = orders.customer_id AND (LOWER(u.first_name) LIKE ? OR LOWER(u.last_name) LIKE ? OR LOWER(u.username) LIKE ? OR LOWER(u.email) LIKE ?))")
			args = append(args, like, like, like, like)
		}
		if hasItems && hasProducts {
			conds = append(conds, "EXISTS (SELECT 1 FROM order_items oi JOIN products p ON p.id = oi.product_id WHERE oi.order_id = orders.id AND (LOWER(p.name) LIKE ? OR LOWER(p.sku) LIKE ?))")
			args = append(args, like, like)
		}
		base = base.Where("("+strings.Join(conds, " OR ")+")", args...)
	}

	if orderNum := strings.TrimSpace(c.Query("orderNumber")); orderNum != "" {
		base = applyTextLikeFilter(base, "orders.order_number", orderNum)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		base = base.Where("UPPER(orders.status) = ?", strings.ToUpper(status))
	}
	if payment := strings.TrimSpace(c.Query("paymentMethod")); payment != "" {
		base = base.Where("UPPER(orders.payment_method) = ?", strings.ToUpper(payment))
	}
	if customer := strings.TrimSpace(c.Query("customer")); customer != "" && hasUsers {
		like := "%" + strings.ToLower(customer) + "%"
		if strings.Contains("walk-in customer", strings.ToLower(customer)) {
			base = base.Where("(orders.customer_id IS NULL OR EXISTS (SELECT 1 FROM users u WHERE u.id = orders.customer_id AND (LOWER(u.first_name) LIKE ? OR LOWER(u.last_name) LIKE ? OR LOWER(u.username) LIKE ? OR LOWER(u.email) LIKE ?)))", like, like, like, like)
		} else {
			base = base.Where("EXISTS (SELECT 1 FROM users u WHERE u.id = orders.customer_id AND (LOWER(u.first_name) LIKE ? OR LOWER(u.last_name) LIKE ? OR LOWER(u.username) LIKE ? OR LOWER(u.email) LIKE ?))", like, like, like, like)
		}
	}
	if itemQ := strings.TrimSpace(c.Query("items")); itemQ != "" && hasItems && hasProducts {
		like := "%" + strings.ToLower(itemQ) + "%"
		base = base.Where("EXISTS (SELECT 1 FROM order_items oi JOIN products p ON p.id = oi.product_id WHERE oi.order_id = orders.id AND (LOWER(p.name) LIKE ? OR LOWER(p.sku) LIKE ?))", like, like)
	}
	if totalFilter := strings.TrimSpace(c.Query("total")); totalFilter != "" {
		base = applyNumericFilter(base, "orders.total_amount", totalFilter)
	}
	if dateFilter := strings.TrimSpace(c.Query("date")); dateFilter != "" {
		base = applyDatePrefixFilter(base, "orders.order_date", dateFilter)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to count orders", http.StatusInternalServerError, err))
		return
	}

	// Global summary across all orders (so KPI strip reflects full dataset, not just 1 page)
	var summary struct {
		Total      int64   `json:"total"`
		Completed  int64   `json:"completed"`
		Pending    int64   `json:"pending"`
		GrossSales float64 `json:"grossSales"`
	}
	_ = h.DB.Model(&domain.Order{}).
		Select(`COUNT(*) AS total,
			SUM(CASE WHEN UPPER(status) = 'COMPLETED' THEN 1 ELSE 0 END) AS completed,
			SUM(CASE WHEN UPPER(status) = 'PENDING' THEN 1 ELSE 0 END) AS pending,
			COALESCE(SUM(CASE WHEN UPPER(status) <> 'CANCELLED' THEN total_amount ELSE 0 END), 0) AS gross_sales`).
		Scan(&summary).Error

	sortWhitelist := map[string]string{
		"ordernumber":   "orders.order_number",
		"order_number":  "orders.order_number",
		"payment":       "orders.payment_method",
		"paymentmethod": "orders.payment_method",
		"total":         "orders.total_amount",
		"totalamount":   "orders.total_amount",
		"status":        "orders.status",
		"date":          "orders.order_date",
		"orderdate":     "orders.order_date",
		"createdat":     "orders.created_at",
	}
	if hasUsers {
		sortWhitelist["customer"] = "COALESCE((SELECT LOWER(TRIM(COALESCE(u.first_name, '') || ' ' || COALESCE(u.last_name, ''))) FROM users u WHERE u.id = orders.customer_id), 'walk-in customer')"
	}
	if hasItems {
		sortWhitelist["items"] = "COALESCE((SELECT SUM(oi.quantity) FROM order_items oi WHERE oi.order_id = orders.id AND oi.deleted_at IS NULL), 0)"
	}
	orderClause := parseGridSort(c, sortWhitelist, "orders.created_at DESC") + ", orders.id DESC"

	orders := make([]domain.Order, 0)
	q := base
	if hasItems {
		q = q.Preload("OrderItems.Product").Preload("OrderItems.Unit")
	}
	if hasUsers {
		q = q.Preload("User").Preload("Customer")
	}
	if h.DB.Migrator().HasTable(&domain.Return{}) {
		q = q.Preload("Returns")
	}
	if h.DB.Migrator().HasTable(&domain.OrderPayment{}) {
		q = q.Preload("Payments")
	}
	if err := q.Order(orderClause).Limit(limit).Offset(offset).Find(&orders).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch all orders", http.StatusInternalServerError, err))
		return
	}
	for i := range orders {
		if orders[i].OrderItems == nil {
			orders[i].OrderItems = []domain.OrderItem{}
		}
		if orders[i].Returns == nil {
			orders[i].Returns = []domain.Return{}
		}
		orders[i].AdjustedTotal = orders[i].TotalAmount
		for _, r := range orders[i].Returns {
			if r.Status == "PENDING" {
				orders[i].HasPendingReturn = true
			}
			if r.Status == "APPROVED" || r.Status == "COMPLETED" {
				orders[i].AdjustedTotal -= r.RefundAmount
			}
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"data":    orders,
		"total":   total,
		"page":    page,
		"limit":   limit,
		"summary": summary,
	})
}

// GetOrderByNumber godoc
// @Summary Get order details by order number
// @Description Retrieves a specific order by its unique order number
// @Tags sales
// @Accept json
// @Produce json
// @Param orderNumber path string true "Order Number"
// @Security BearerAuth
// @Success 200 {object} domain.Order
// @Failure 404 {object} map[string]interface{} "Order not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /sales/orders/{orderNumber} [get]
func (h *SalesHandler) GetOrderByNumber(c *gin.Context) {
	orderNumber := c.Param("orderNumber")

	var order domain.Order
	// Preload items, units, product details, user, customer, payments, AND Returns
	q := h.DB.Preload("OrderItems.Product").Preload("OrderItems.Unit").Preload("User").Preload("Customer").Preload("Returns")
	if h.DB.Migrator().HasTable(&domain.OrderPayment{}) {
		q = q.Preload("Payments")
	}
	if err := q.Where("order_number = ?", orderNumber).First(&order).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Order not found", http.StatusNotFound, err))
		} else {
			c.Error(appErrors.NewAppError("Failed to fetch order", http.StatusInternalServerError, err))
		}
		return
	}

	services.AttachWarranties(h.DB, &order)

	// Compute transient fields
	order.AdjustedTotal = order.TotalAmount
	for _, r := range order.Returns {
		if r.Status == "PENDING" {
			order.HasPendingReturn = true
		}
		if r.Status == "APPROVED" || r.Status == "COMPLETED" {
			order.AdjustedTotal -= r.RefundAmount
		}
	}

	c.JSON(http.StatusOK, gin.H{"order": order})
}
