package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/services"
	"inventory/backend/internal/units"
	"inventory/backend/internal/websocket"
)

func computeRefund(unitPrice float64, qty float64, taxRate float64) float64 {
	subtotal := units.Dec(unitPrice).Mul(units.Dec(qty))
	tax := subtotal.Mul(units.Dec(taxRate))
	return units.RoundMoney(subtotal.Add(tax)).InexactFloat64()
}

func computeLoyaltyReversal(pointsRedeemed int, itemQty, returnQty float64) int {
	if pointsRedeemed == 0 || itemQty == 0 {
		return 0
	}
	return int(decimal.NewFromInt(int64(pointsRedeemed)).Mul(units.Dec(returnQty)).Div(units.Dec(itemQty)).IntPart())
}

// canRequestReturnForOrder authorizes the order's customer, the cashier who
// rang up the sale, Admins (consistent with middleware.RequirePermission), or
// any authenticated staff member holding return/POS/order management permissions.
func (h *ReturnHandler) canRequestReturnForOrder(tx *gorm.DB, userID uint, order domain.Order) bool {
	if userID == 0 {
		return false
	}
	if order.UserID == userID {
		return true
	}
	if order.CustomerID != nil && *order.CustomerID == userID {
		return true
	}
	var user domain.User
	if err := tx.Preload("Role.Permissions").First(&user, userID).Error; err != nil {
		return false
	}
	if user.Role.Name == "Admin" {
		return true
	}
	for _, p := range user.Role.Permissions {
		if p.Name == "returns.manage" || p.Name == "orders.manage" || p.Name == "pos.access" {
			return true
		}
	}
	return false
}

// computeProratedRefundDec calculates the exact refundable amount for a set of
// return items on an order, accurately prorating manual discounts, loyalty
// discounts, and tax so cumulative refunds never exceed order.TotalAmount.
func computeProratedRefundDec(
	allOrderItems []domain.OrderItem,
	requestedQtyByItem map[uint]decimal.Decimal,
	order domain.Order,
	priorRefunded decimal.Decimal,
) decimal.Decimal {
	orderTotal := units.RoundMoney(units.Dec(order.TotalAmount))
	remainingRefundable := orderTotal.Sub(priorRefunded)
	if !remainingRefundable.IsPositive() {
		return decimal.Zero
	}

	grossOrder := decimal.Zero
	returnedGross := decimal.Zero
	allRemainingReturned := true

	for _, oi := range allOrderItems {
		oiQty := units.Dec(oi.Quantity)
		oiPrice := units.Dec(oi.UnitPrice)
		grossOrder = grossOrder.Add(oiPrice.Mul(oiQty))

		reqQty := requestedQtyByItem[oi.ID]
		if reqQty.IsPositive() {
			returnedGross = returnedGross.Add(oiPrice.Mul(reqQty))
		}
		alreadyReturned := units.Dec(oi.ReturnedQty)
		remainingItemQty := units.SubQtyDec(oiQty, alreadyReturned)
		if remainingItemQty.GreaterThan(reqQty) {
			allRemainingReturned = false
		}
	}

	if !returnedGross.IsPositive() {
		return decimal.Zero
	}
	if allRemainingReturned {
		return units.RoundMoney(remainingRefundable)
	}
	if !grossOrder.IsPositive() {
		return decimal.Zero
	}

	prorated := units.RoundMoney(orderTotal.Mul(returnedGross).Div(grossOrder))
	if prorated.GreaterThan(remainingRefundable) {
		return units.RoundMoney(remainingRefundable)
	}
	return prorated
}

type ReturnHandler struct {
	DB               *gorm.DB
	Cfg              *config.Config
	Settings         services.SettingsService
	Hub              *websocket.Hub
	NotificationRepo repository.NotificationRepository
	ReportingService *services.ReportingService
}

func NewReturnHandler(db *gorm.DB, cfg *config.Config, settings services.SettingsService, hub *websocket.Hub, notificationRepo repository.NotificationRepository, reportingService *services.ReportingService) *ReturnHandler {
	return &ReturnHandler{DB: db, Cfg: cfg, Settings: settings, Hub: hub, NotificationRepo: notificationRepo, ReportingService: reportingService}
}

// ListReturns godoc
// @Summary List returns
// @Description Retrieves a list of returns, optionally filtered by status
// @Tags returns
// @Accept json
// @Produce json
// @Param status query string false "Filter by status (PENDING, APPROVED, REJECTED)"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{} "List of returns"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /returns [get]
func (h *ReturnHandler) ListReturns(c *gin.Context) {
	page, limit, offset := parseGridPageLimit(c, 50, 200)
	status := strings.TrimSpace(c.Query("status"))
	scope := strings.ToLower(strings.TrimSpace(c.Query("scope")))

	base := h.DB.Model(&domain.Return{})
	if scope == "mine" {
		if uid, ok := c.Get("user_id"); ok {
			base = base.Where("returns.user_id = ?", uid)
		}
	}

	if status != "" {
		up := strings.ToUpper(status)
		if up == "APPROVED" {
			base = base.Where("UPPER(returns.status) IN ?", []string{"APPROVED", "COMPLETED"})
		} else {
			base = base.Where("UPPER(returns.status) = ?", up)
		}
	}

	if qStr := strings.TrimSpace(c.Query("q")); qStr != "" {
		like := "%" + strings.ToLower(qStr) + "%"
		conds := []string{
			"LOWER(COALESCE(returns.reason, '')) LIKE ?",
			"LOWER(returns.status) LIKE ?",
			"EXISTS (SELECT 1 FROM orders o WHERE o.id = returns.order_id AND LOWER(o.order_number) LIKE ?)",
			"EXISTS (SELECT 1 FROM users u WHERE u.id = returns.user_id AND (LOWER(u.username) LIKE ? OR LOWER(u.first_name) LIKE ? OR LOWER(u.last_name) LIKE ?))",
			"EXISTS (SELECT 1 FROM orders o JOIN users cu ON cu.id = o.customer_id WHERE o.id = returns.order_id AND (LOWER(cu.first_name) LIKE ? OR LOWER(cu.last_name) LIKE ? OR LOWER(cu.email) LIKE ? OR LOWER(cu.username) LIKE ?))",
			"EXISTS (SELECT 1 FROM return_items ri LEFT JOIN products p ON p.id = ri.product_id WHERE ri.return_id = returns.id AND (LOWER(COALESCE(p.name, '')) LIKE ? OR LOWER(COALESCE(p.sku, '')) LIKE ? OR LOWER(COALESCE(ri.reason, '')) LIKE ?))",
		}
		args := []interface{}{like, like, like, like, like, like, like, like, like, like, like, like, like}
		digits := strings.TrimLeft(strings.TrimPrefix(strings.ToUpper(qStr), "RET-"), "0")
		if idNum, err := strconv.ParseUint(digits, 10, 64); err == nil && idNum > 0 {
			conds = append(conds, "returns.id = ?")
			args = append(args, idNum)
		}
		base = base.Where("("+strings.Join(conds, " OR ")+")", args...)
	}

	if retNum := strings.TrimSpace(c.Query("returnNumber")); retNum != "" {
		digits := strings.TrimLeft(strings.TrimPrefix(strings.ToUpper(retNum), "RET-"), "0")
		if idNum, err := strconv.ParseUint(digits, 10, 64); err == nil && idNum > 0 {
			base = base.Where("returns.id = ?", idNum)
		} else {
			base = base.Where("1 = 0")
		}
	}
	if orderNum := strings.TrimSpace(c.Query("orderNumber")); orderNum != "" {
		like := "%" + strings.ToLower(orderNum) + "%"
		base = base.Where("EXISTS (SELECT 1 FROM orders o WHERE o.id = returns.order_id AND LOWER(o.order_number) LIKE ?)", like)
	}
	if customer := strings.TrimSpace(c.Query("customer")); customer != "" {
		like := "%" + strings.ToLower(customer) + "%"
		if strings.Contains("walk-in customer", strings.ToLower(customer)) {
			base = base.Where("EXISTS (SELECT 1 FROM orders o LEFT JOIN users cu ON cu.id = o.customer_id WHERE o.id = returns.order_id AND (o.customer_id IS NULL OR LOWER(cu.first_name) LIKE ? OR LOWER(cu.last_name) LIKE ? OR LOWER(cu.email) LIKE ?))", like, like, like)
		} else {
			base = base.Where("EXISTS (SELECT 1 FROM orders o JOIN users cu ON cu.id = o.customer_id WHERE o.id = returns.order_id AND (LOWER(cu.first_name) LIKE ? OR LOWER(cu.last_name) LIKE ? OR LOWER(cu.email) LIKE ? OR LOWER(cu.username) LIKE ?))", like, like, like, like)
		}
	}
	if loggedBy := strings.TrimSpace(c.Query("loggedBy")); loggedBy != "" {
		like := "%" + strings.ToLower(loggedBy) + "%"
		base = base.Where("EXISTS (SELECT 1 FROM users u WHERE u.id = returns.user_id AND (LOWER(u.username) LIKE ? OR LOWER(u.first_name) LIKE ? OR LOWER(u.last_name) LIKE ?))", like, like, like)
	}
	if itemsQ := strings.TrimSpace(c.Query("items")); itemsQ != "" {
		like := "%" + strings.ToLower(itemsQ) + "%"
		base = base.Where("(LOWER(returns.reason) LIKE ? OR EXISTS (SELECT 1 FROM return_items ri JOIN products p ON p.id = ri.product_id WHERE ri.return_id = returns.id AND (LOWER(p.name) LIKE ? OR LOWER(p.sku) LIKE ? OR LOWER(ri.reason) LIKE ?)))", like, like, like, like)
	}
	if refundFilter := strings.TrimSpace(c.Query("refund")); refundFilter != "" {
		base = applyNumericFilter(base, "returns.refund_amount", refundFilter)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to count returns", http.StatusInternalServerError, err))
		return
	}

	var summary struct {
		Total         int64   `json:"total"`
		Pending       int64   `json:"pending"`
		Approved      int64   `json:"approved"`
		Rejected      int64   `json:"rejected"`
		RefundedTotal float64 `json:"refundedTotal"`
	}
	_ = h.DB.Model(&domain.Return{}).
		Select(`COUNT(*) AS total,
			SUM(CASE WHEN UPPER(status) = 'PENDING' THEN 1 ELSE 0 END) AS pending,
			SUM(CASE WHEN UPPER(status) IN ('APPROVED', 'COMPLETED') THEN 1 ELSE 0 END) AS approved,
			SUM(CASE WHEN UPPER(status) = 'REJECTED' THEN 1 ELSE 0 END) AS rejected,
			COALESCE(SUM(CASE WHEN UPPER(status) IN ('APPROVED', 'COMPLETED') THEN refund_amount ELSE 0 END), 0) AS refunded_total`).
		Scan(&summary).Error

	orderClause := parseGridSort(c, map[string]string{
		"returnnumber": "returns.id",
		"id":           "returns.id",
		"customer":     "COALESCE((SELECT LOWER(TRIM(COALESCE(cu.first_name, '') || ' ' || COALESCE(cu.last_name, ''))) FROM orders o LEFT JOIN users cu ON cu.id = o.customer_id WHERE o.id = returns.order_id), 'walk-in customer')",
		"loggedby":     "COALESCE((SELECT LOWER(u.username) FROM users u WHERE u.id = returns.user_id), '')",
		"order":        "COALESCE((SELECT LOWER(o.order_number) FROM orders o WHERE o.id = returns.order_id), '')",
		"items":        "COALESCE((SELECT SUM(ri.quantity) FROM return_items ri WHERE ri.return_id = returns.id), 0)",
		"refund":       "returns.refund_amount",
		"refundamount": "returns.refund_amount",
		"status":       "returns.status",
		"date":         "returns.created_at",
		"createdat":    "returns.created_at",
	}, "returns.created_at DESC") + ", returns.id DESC"

	var returns []domain.Return
	if err := base.
		Preload("ReturnItems").
		Preload("ReturnItems.Product").
		Preload("Order").
		Preload("Order.Customer").
		Preload("User").
		Order(orderClause).
		Limit(limit).
		Offset(offset).
		Find(&returns).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch returns", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"returns": returns,
		"total":   total,
		"page":    page,
		"limit":   limit,
		"summary": summary,
	})
}

// GetReturn godoc
// @Summary Get return details
// @Description Fetch details of a specific return request
// @Tags returns
// @Accept json
// @Produce json
// @Param id path int true "Return ID"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{} "Return details"
// @Failure 404 {object} map[string]interface{} "Return not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /returns/{id} [get]
func (h *ReturnHandler) GetReturn(c *gin.Context) {
	id := c.Param("id")
	var returnRecord domain.Return

	if err := h.DB.
		Preload("ReturnItems.Product").
		Preload("ReturnItems.OrderItem").
		Preload("Order").
		Preload("Order.Customer").
		Preload("User").
		First(&returnRecord, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Return request not found", http.StatusNotFound, err))
		} else {
			c.Error(appErrors.NewAppError("Failed to fetch return details", http.StatusInternalServerError, err))
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{"return": returnRecord})
}
