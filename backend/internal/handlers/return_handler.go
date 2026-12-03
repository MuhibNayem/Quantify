package handlers

import (
	"net/http"
	"strconv"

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
	status := c.Query("status")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "100"))
	if limit < 1 || limit > 200 {
		limit = 100
	}
	var returns []domain.Return

	query := h.DB.Preload("ReturnItems").Preload("ReturnItems.Product").Order("created_at desc").Limit(limit)
	if status != "" {
		query = query.Where("status = ?", status)
	}

	if err := query.Find(&returns).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch returns", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusOK, gin.H{"returns": returns})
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

	if err := h.DB.Preload("ReturnItems.Product").Preload("Order").Preload("User").First(&returnRecord, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Return request not found", http.StatusNotFound, err))
		} else {
			c.Error(appErrors.NewAppError("Failed to fetch return details", http.StatusInternalServerError, err))
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{"return": returnRecord})
}
