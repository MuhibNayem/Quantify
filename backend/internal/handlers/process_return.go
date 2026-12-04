package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/services"
	"inventory/backend/internal/units"
)

// ProcessReturn godoc
// @Summary Process a return request (Approve/Reject)
// @Description Approves or rejects a return request. If approved, updates stock and refunds.
// @Tags returns
// @Accept json
// @Produce json
// @Param id path int true "Return ID"
// @Param action body map[string]string true "Action (approve/reject)"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{} "Return processed"
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /returns/{id}/process [post]
func (h *ReturnHandler) ProcessReturn(c *gin.Context) {
	returnID := c.Param("id")
	var req struct {
		Action string `json:"action" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	authUserID, exists := c.Get("user_id")
	if !exists {
		c.Error(appErrors.NewAppError("Authenticated user not found", http.StatusUnauthorized, nil))
		return
	}
	approverID := authUserID.(uint)

	currency := "USD"
	if v, err := h.Settings.GetSetting("currency_code"); err == nil {
		if code := strings.ToUpper(strings.TrimSpace(v)); len(code) == 3 {
			currency = code
		}
	}

	err := h.DB.Transaction(func(tx *gorm.DB) error {
		var returnRecord domain.Return
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("ReturnItems").First(&returnRecord, returnID).Error; err != nil {
			return fmt.Errorf("return request not found")
		}

		if returnRecord.Status != "PENDING" {
			return fmt.Errorf("return request is already processed")
		}

		if req.Action == "reject" {
			returnRecord.Status = "REJECTED"
			now := time.Now()
			returnRecord.ApprovedAt = &now
			returnRecord.ApprovedBy = &approverID
			return tx.Save(&returnRecord).Error
		} else if req.Action != "approve" {
			return fmt.Errorf("invalid action")
		}

		returnRecord.Status = "APPROVED"
		now := time.Now()
		returnRecord.ApprovedAt = &now
		returnRecord.ApprovedBy = &approverID

		productIDs := make([]uint, 0)
		for _, item := range returnRecord.ReturnItems {
			if item.Condition == "GOOD" {
				productIDs = append(productIDs, item.ProductID)
			}
		}

		productMap := make(map[uint]domain.Product)
		if len(productIDs) > 0 {
			var products []domain.Product
			if err := tx.Where("id IN ?", productIDs).Find(&products).Error; err != nil {
				return fmt.Errorf("failed to fetch products: %w", err)
			}
			for _, p := range products {
				productMap[p.ID] = p
			}
		}

		var order domain.Order
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&order, returnRecord.OrderID).Error; err != nil {
			return fmt.Errorf("order not found")
		}

		var allOrderItems []domain.OrderItem
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("order_id = ?", returnRecord.OrderID).Find(&allOrderItems).Error; err != nil {
			return fmt.Errorf("failed to fetch order items: %w", err)
		}
		orderItemByID := make(map[uint]domain.OrderItem, len(allOrderItems))
		grossOrderDec := decimal.Zero
		for _, oi := range allOrderItems {
			orderItemByID[oi.ID] = oi
			grossOrderDec = grossOrderDec.Add(units.Dec(oi.UnitPrice).Mul(units.Dec(oi.Quantity)))
		}

		// Re-validate cumulative return quantities under row locks so concurrent
		// requests can never refund or restock more than the ordered quantity.
		returnQtyByOrderItem := make(map[uint]decimal.Decimal, len(returnRecord.ReturnItems))
		for _, item := range returnRecord.ReturnItems {
			oi, ok := orderItemByID[item.OrderItemID]
			if !ok {
				return fmt.Errorf("order item %d not found in order", item.OrderItemID)
			}
			itemQtyDec := units.RoundQtyDec(units.Dec(item.Quantity))
			if !itemQtyDec.IsPositive() {
				return fmt.Errorf("invalid return quantity for item %d", item.OrderItemID)
			}
			cumReq := units.AddQtyDec(returnQtyByOrderItem[item.OrderItemID], itemQtyDec)
			available := units.SubQtyDec(units.Dec(oi.Quantity), units.Dec(oi.ReturnedQty))
			if cumReq.GreaterThan(available) {
				return fmt.Errorf("return quantity %s exceeds remaining returnable quantity %s for item %d", cumReq.String(), available.String(), item.OrderItemID)
			}
			returnQtyByOrderItem[item.OrderItemID] = cumReq
		}

		allItemsFullyReturned := len(allOrderItems) > 0
		for _, oi := range allOrderItems {
			afterReturned := units.AddQtyDec(units.Dec(oi.ReturnedQty), returnQtyByOrderItem[oi.ID])
			if afterReturned.LessThan(units.Dec(oi.Quantity)) {
				allItemsFullyReturned = false
				break
			}
		}

		var stockAdjustments []domain.StockAdjustment
		restockCostDec := decimal.Zero
		returnedGrossDec := decimal.Zero

		// Track remaining unreturned quantity and remaining unreturned carrying cost
		// per order item so sequential or split-condition returns on the same line
		// reverse the exact original 4dp COGS with zero rounding drift.
		remQtyByOrderItem := make(map[uint]decimal.Decimal, len(allOrderItems))
		remCostByOrderItem := make(map[uint]decimal.Decimal, len(allOrderItems))
		hasLineCostByOrderItem := make(map[uint]bool, len(allOrderItems))
		for _, oi := range allOrderItems {
			remQty := units.SubQtyDec(units.Dec(oi.Quantity), units.Dec(oi.ReturnedQty))
			if remQty.IsNegative() {
				remQty = decimal.Zero
			}
			remQtyByOrderItem[oi.ID] = remQty
			if oi.LineCost != nil {
				hasLineCostByOrderItem[oi.ID] = true
				remCost := oi.LineCost.Round(4).Sub(oi.ReturnedCost.Round(4)).Round(4)
				if remCost.IsNegative() {
					remCost = decimal.Zero
				}
				remCostByOrderItem[oi.ID] = remCost
			}
		}

		for _, item := range returnRecord.ReturnItems {
			// Load the original line so the return restocks the same physical
			// quantity that was deducted (selling units → base units).
			orderItem, ok := orderItemByID[item.OrderItemID]
			if !ok {
				if err := tx.First(&orderItem, item.OrderItemID).Error; err != nil {
					return fmt.Errorf("order item %d not found", item.OrderItemID)
				}
			}

			itemQtyDec := units.RoundQtyDec(units.Dec(item.Quantity))
			returnedGrossDec = returnedGrossDec.Add(units.Dec(orderItem.UnitPrice).Mul(itemQtyDec))

			restockQtyDec := itemQtyDec
			if orderItem.Quantity > 0 && orderItem.BaseQuantity > 0 {
				restockQtyDec = units.RoundQtyDec(itemQtyDec.Mul(units.Dec(orderItem.BaseQuantity)).Div(units.Dec(orderItem.Quantity)))
			}

			// Compute exact carrying cost share for this returned line before
			// branching on condition, so a DAMAGED line still consumes its share
			// of LineCost rather than inflating a later GOOD return on the same item.
			lineCostShareDec := decimal.Zero
			usedTrackedLineCost := false
			if hasLineCostByOrderItem[orderItem.ID] {
				usedTrackedLineCost = true
				remQty := remQtyByOrderItem[orderItem.ID]
				remCost := remCostByOrderItem[orderItem.ID]
				if remQty.IsPositive() {
					if itemQtyDec.GreaterThanOrEqual(remQty) {
						lineCostShareDec = remCost
					} else {
						lineCostShareDec = remCost.Mul(itemQtyDec).Div(remQty).Round(4)
						if lineCostShareDec.GreaterThan(remCost) {
							lineCostShareDec = remCost
						}
						if lineCostShareDec.IsNegative() {
							lineCostShareDec = decimal.Zero
						}
					}
					nextRemQty := units.SubQtyDec(remQty, itemQtyDec)
					if nextRemQty.IsNegative() {
						nextRemQty = decimal.Zero
					}
					nextRemCost := remCost.Sub(lineCostShareDec).Round(4)
					if nextRemCost.IsNegative() {
						nextRemCost = decimal.Zero
					}
					remQtyByOrderItem[orderItem.ID] = nextRemQty
					remCostByOrderItem[orderItem.ID] = nextRemCost
				}
			}

			if item.Condition == "GOOD" {
				product, ok := productMap[item.ProductID]
				if !ok {
					return fmt.Errorf("product %d not found", item.ProductID)
				}

				locationID := orderItem.LocationID
				if locationID == 0 {
					locationID = product.LocationID
				}
				unitCostDec := units.Dec(orderItem.UnitCost)
				if !usedTrackedLineCost && !unitCostDec.IsPositive() {
					unitCostDec = units.Dec(product.PurchasePrice)
				}
				unitCostDec = units.RoundPrice(unitCostDec)
				var lineRestockCostDec decimal.Decimal
				if usedTrackedLineCost {
					lineRestockCostDec = lineCostShareDec
				} else {
					lineRestockCostDec = restockQtyDec.Mul(unitCostDec).Round(4)
				}
				restockCostDec = restockCostDec.Add(lineRestockCostDec)

				// Only merge into an existing batch whose UnitCost matches the
				// returned item's original cost. Otherwise create a distinct
				// return batch so existing batch inventory valuation is never
				// corrupted relative to GL 1200 Inventory.
				var batch domain.Batch
				err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("product_id = ? AND location_id = ? AND unit_cost = ?", item.ProductID, locationID, unitCostDec.InexactFloat64()).
					Order("created_at desc, id desc").
					First(&batch).Error
				if err == nil {
					previousQtyDec := units.Dec(batch.Quantity)
					newQtyDec := units.AddQtyDec(previousQtyDec, restockQtyDec)
					var existingValDec decimal.Decimal
					if batch.RemainingValue != nil {
						existingValDec = batch.RemainingValue.Round(4)
					} else {
						existingValDec = previousQtyDec.Mul(units.RoundPrice(units.Dec(batch.UnitCost))).Round(4)
					}
					nextRem := existingValDec.Add(lineRestockCostDec).Round(4)
					batch.Quantity = newQtyDec.InexactFloat64()
					batch.RemainingValue = &nextRem
					if err := tx.Save(&batch).Error; err != nil {
						return fmt.Errorf("failed to update batch")
					}
					stockAdjustments = append(stockAdjustments, domain.StockAdjustment{
						ProductID:        item.ProductID,
						LocationID:       locationID,
						Type:             "STOCK_IN",
						Quantity:         restockQtyDec.InexactFloat64(),
						UnitCost:         unitCostDec.InexactFloat64(),
						ReasonCode:       "RETURN",
						Notes:            fmt.Sprintf("Return ID: %d", returnRecord.ID),
						AdjustedBy:       approverID,
						AdjustedAt:       time.Now(),
						PreviousQuantity: previousQtyDec.InexactFloat64(),
						NewQuantity:      newQtyDec.InexactFloat64(),
					})
				} else {
					remVal := lineRestockCostDec
					batch = domain.Batch{
						ProductID:        item.ProductID,
						LocationID:       locationID,
						BatchNumber:      fmt.Sprintf("RET-%d-%d", returnRecord.ID, item.ID),
						Quantity:         restockQtyDec.InexactFloat64(),
						UnitCost:         unitCostDec.InexactFloat64(),
						ReceivedUnitCost: unitCostDec.InexactFloat64(),
						RemainingValue:   &remVal,
					}
					if err := tx.Create(&batch).Error; err != nil {
						return fmt.Errorf("failed to create batch")
					}
					stockAdjustments = append(stockAdjustments, domain.StockAdjustment{
						ProductID:        item.ProductID,
						LocationID:       locationID,
						Type:             "STOCK_IN",
						Quantity:         restockQtyDec.InexactFloat64(),
						UnitCost:         unitCostDec.InexactFloat64(),
						ReasonCode:       "RETURN",
						Notes:            fmt.Sprintf("Return ID: %d", returnRecord.ID),
						AdjustedBy:       approverID,
						AdjustedAt:       time.Now(),
						PreviousQuantity: 0,
						NewQuantity:      batch.Quantity,
					})
				}
			}

			updates := map[string]interface{}{
				"returned_qty": gorm.Expr("returned_qty + ?", itemQtyDec.InexactFloat64()),
				"is_returned":  true,
			}
			if usedTrackedLineCost && lineCostShareDec.IsPositive() {
				updates["returned_cost"] = gorm.Expr("returned_cost + ?", lineCostShareDec)
			}
			if err := tx.Model(&domain.OrderItem{}).Where("id = ?", item.OrderItemID).
				Updates(updates).Error; err != nil {
				return fmt.Errorf("failed to update order item")
			}
		}

		if len(stockAdjustments) > 0 {
			if err := tx.Create(&stockAdjustments).Error; err != nil {
				return fmt.Errorf("failed to create stock adjustments")
			}
		}

		// Split the refund into net revenue reversal and tax reversal using exact
		// decimal proration against the original order's tax collected. On the
		// final return completing 100% of the order, clamp tax reversal to the
		// exact remaining unrefunded tax so Sales Tax Payable (2100) zeroes out
		// with zero ±$0.01 rounding drift across sequential partial returns.
		totalRefundDec := units.RoundMoney(units.Dec(returnRecord.RefundAmount))
		taxRefundDec := decimal.Zero
		orderTaxDec := units.RoundMoney(units.Dec(order.TaxAmount))
		if orderTaxDec.IsPositive() && totalRefundDec.IsPositive() {
			priorTaxRefunded := decimal.Zero
			var priorTaxStr string
			err := tx.Table("journal_lines").
				Select("COALESCE(SUM(journal_lines.debit), 0)").
				Joins("JOIN accounts ON accounts.id = journal_lines.account_id").
				Joins("JOIN returns ON returns.journal_entry_id = journal_lines.journal_entry_id").
				Where("returns.order_id = ? AND returns.id != ? AND returns.status IN ? AND accounts.code = ? AND journal_lines.deleted_at IS NULL",
					order.ID, returnRecord.ID, []string{"APPROVED", "COMPLETED"}, domain.AccountCodeSalesTaxPayable).
				Row().Scan(&priorTaxStr)
			if err == nil && priorTaxStr != "" {
				if parsed, parseErr := decimal.NewFromString(priorTaxStr); parseErr == nil {
					priorTaxRefunded = units.RoundMoney(parsed)
				}
			}
			remainingTax := orderTaxDec.Sub(priorTaxRefunded)
			if remainingTax.IsNegative() {
				remainingTax = decimal.Zero
			}

			if allItemsFullyReturned {
				taxRefundDec = remainingTax
			} else if grossOrderDec.IsPositive() && returnedGrossDec.IsPositive() {
				taxRefundDec = units.RoundMoney(orderTaxDec.Mul(returnedGrossDec).Div(grossOrderDec))
			} else if order.Subtotal > 0 {
				subDec := units.Dec(order.Subtotal)
				taxRefundDec = units.RoundMoney(totalRefundDec.Mul(orderTaxDec).Div(subDec.Add(orderTaxDec)))
			}
			if taxRefundDec.GreaterThan(remainingTax) {
				taxRefundDec = remainingTax
			}
			if taxRefundDec.GreaterThan(totalRefundDec) {
				taxRefundDec = totalRefundDec
			}
		}
		netRefundDec := totalRefundDec.Sub(taxRefundDec)

		// For credit, split, or advance orders, reconcile the AR subledger first so GL 1100 AR
		// stays equal to SUM(AR.Outstanding()). Any refund exceeding remaining open AR
		// (plus the original cash-paid portion on split orders) credits 2200 Customer Advances.
		arCreditDec := decimal.Zero
		advanceCreditDec := decimal.Zero
		cashRefundDec := decimal.Zero
		switch order.PaymentMethod {
		case "cash":
			cashRefundDec = totalRefundDec
		case "credit":
			remaining := totalRefundDec
			var ars []domain.AccountsReceivable
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("order_id = ? AND status != ? AND status != ?", order.ID, "PAID", "WRITTEN_OFF").
				Order("created_at ASC, id ASC").Find(&ars).Error; err != nil {
				return fmt.Errorf("failed to load accounts receivable for order: %w", err)
			}
			for i := range ars {
				if !remaining.IsPositive() {
					break
				}
				outstanding := ars[i].Outstanding()
				if !outstanding.IsPositive() {
					continue
				}
				credit := outstanding
				if credit.GreaterThan(remaining) {
					credit = remaining
				}
				ars[i].CreditedAmount = ars[i].CreditedAmount.Add(credit).Round(4)
				if !ars[i].Outstanding().IsPositive() {
					ars[i].Status = "PAID"
				} else {
					ars[i].Status = "PARTIAL"
				}
				if err := tx.Save(&ars[i]).Error; err != nil {
					return fmt.Errorf("failed to update accounts receivable: %w", err)
				}
				arCreditDec = arCreditDec.Add(credit)
				remaining = remaining.Sub(credit)
			}
			advanceCreditDec = remaining.Round(4)
		case "split":
			remaining := totalRefundDec
			var ars []domain.AccountsReceivable
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("order_id = ? AND status != ? AND status != ?", order.ID, "PAID", "WRITTEN_OFF").
				Order("created_at ASC, id ASC").Find(&ars).Error; err != nil {
				return fmt.Errorf("failed to load accounts receivable for order: %w", err)
			}
			for i := range ars {
				if !remaining.IsPositive() {
					break
				}
				outstanding := ars[i].Outstanding()
				if !outstanding.IsPositive() {
					continue
				}
				credit := outstanding
				if credit.GreaterThan(remaining) {
					credit = remaining
				}
				ars[i].CreditedAmount = ars[i].CreditedAmount.Add(credit).Round(4)
				if !ars[i].Outstanding().IsPositive() {
					ars[i].Status = "PAID"
				} else {
					ars[i].Status = "PARTIAL"
				}
				if err := tx.Save(&ars[i]).Error; err != nil {
					return fmt.Errorf("failed to update accounts receivable: %w", err)
				}
				arCreditDec = arCreditDec.Add(credit)
				remaining = remaining.Sub(credit)
			}
			var payments []domain.OrderPayment
			if err := tx.Where("order_id = ?", order.ID).Find(&payments).Error; err != nil {
				return fmt.Errorf("failed to load order payments: %w", err)
			}
			cashPaidDec := decimal.Zero
			for _, p := range payments {
				if p.Method == "cash" {
					cashPaidDec = cashPaidDec.Add(p.Amount)
				}
			}
			if cashPaidDec.IsPositive() && remaining.IsPositive() {
				if remaining.GreaterThan(cashPaidDec) {
					cashRefundDec = cashPaidDec.Round(4)
					advanceCreditDec = remaining.Sub(cashPaidDec).Round(4)
				} else {
					cashRefundDec = remaining.Round(4)
				}
			}
		case "advance":
			advanceCreditDec = totalRefundDec
		}
		returnRecord.AdvanceCredit = advanceCreditDec.Round(4)

		ledger := services.NewLedgerService(h.DB)
		entry, err := ledger.PostReturnWithCredit(tx, &returnRecord, &order, netRefundDec, taxRefundDec, restockCostDec.Round(4), arCreditDec, advanceCreditDec, approverID)
		if err != nil {
			return fmt.Errorf("failed to post return to ledger: %w", err)
		}
		if entry != nil {
			returnRecord.JournalEntryID = &entry.ID
		}

		// A cash refund reduces the active cashier's open drawer (approver first,
		// falling back to the original cashier's open drawer).
		if cashRefundDec.IsPositive() {
			var drawer domain.CashDrawerSession
			drawerErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("user_id = ? AND status = ?", approverID, "OPEN").
				Order("start_time DESC").First(&drawer).Error
			if drawerErr != nil && approverID != order.UserID {
				drawerErr = tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("user_id = ? AND status = ?", order.UserID, "OPEN").
					Order("start_time DESC").First(&drawer).Error
			}
			if drawerErr == nil {
				drawer.TotalRefunds = units.RoundMoney(units.Dec(drawer.TotalRefunds).Add(cashRefundDec)).InexactFloat64()
				recalcSystemCash(&drawer)
				if err := tx.Save(&drawer).Error; err != nil {
					return fmt.Errorf("failed to update cash drawer for refund: %w", err)
				}
			}
		}

		transaction := domain.Transaction{
			OrderID:              order.OrderNumber,
			Amount:               units.ToCents(totalRefundDec),
			Currency:             currency,
			PaymentMethod:        order.PaymentMethod,
			Status:               "REFUNDED",
			GatewayTransactionID: fmt.Sprintf("REF-%d", time.Now().UnixNano()),
		}
		if err := tx.Create(&transaction).Error; err != nil {
			return fmt.Errorf("failed to create refund transaction")
		}

		if order.PointsRedeemed > 0 {
			totalPointsToDeduct := 0
			if grossOrderDec.IsPositive() && returnedGrossDec.IsPositive() {
				totalPointsToDeduct = int(decimal.NewFromInt(int64(order.PointsRedeemed)).Mul(returnedGrossDec).Div(grossOrderDec).IntPart())
			} else {
				for _, item := range returnRecord.ReturnItems {
					if oi, ok := orderItemByID[item.OrderItemID]; ok {
						totalPointsToDeduct += computeLoyaltyReversal(order.PointsRedeemed, oi.Quantity, item.Quantity)
					}
				}
			}
			if totalPointsToDeduct > 0 {
				loyaltyUserID := returnRecord.UserID
				if order.CustomerID != nil && *order.CustomerID != 0 {
					loyaltyUserID = *order.CustomerID
				}
				var loyalty domain.LoyaltyAccount
				if err := tx.Where("user_id = ?", loyaltyUserID).First(&loyalty).Error; err == nil {
					if loyalty.Points < totalPointsToDeduct {
						return fmt.Errorf("insufficient loyalty points balance to reverse")
					}
					loyalty.Points -= totalPointsToDeduct
					if err := tx.Save(&loyalty).Error; err != nil {
						return fmt.Errorf("failed to update loyalty points")
					}
				}
			}
		}

		return tx.Save(&returnRecord).Error
	})

	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}

	var updatedReturn domain.Return
	if err := h.DB.Preload("ReturnItems.OrderItem.Product").Preload("Order").First(&updatedReturn, returnID).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch updated return", http.StatusInternalServerError, err))
		return
	}

	h.Hub.BroadcastToPermission("returns.manage", gin.H{
		"event": "RETURN_UPDATED",
		"type":  "CUSTOMER_RETURN",
		"data":  updatedReturn,
	})

	managerNotif := domain.Notification{
		Type:        "RETURN_UPDATED",
		Title:       "Return Processed",
		Message:     fmt.Sprintf("Return #%d has been %s.", updatedReturn.ID, updatedReturn.Status),
		Payload:     notificationRoute(fmt.Sprintf("/returns?return=%d", updatedReturn.ID), "return", updatedReturn.ID),
		TriggeredAt: time.Now(),
	}
	h.NotificationRepo.CreateNotificationsForPermission("returns.manage", managerNotif)

	salesNotif := domain.Notification{
		Type:        "RETURN_UPDATED",
		Title:       "Return Update",
		Message:     fmt.Sprintf("Return #%d for Order #%s is now %s.", updatedReturn.ID, updatedReturn.Order.OrderNumber, updatedReturn.Status),
		Payload:     notificationRoute(fmt.Sprintf("/returns?return=%d", updatedReturn.ID), "return", updatedReturn.ID),
		TriggeredAt: time.Now(),
	}
	h.NotificationRepo.CreateNotificationsForPermission("pos.view", salesNotif)

	go func() {
		if h.ReportingService != nil {
			h.ReportingService.NotifyReportUpdate("RETURNS_ANALYSIS")
			h.ReportingService.NotifyReportUpdate("SHRINKAGE")
			h.ReportingService.NotifyReportUpdate("COGS_GMROI")
		}
	}()

	c.JSON(http.StatusOK, gin.H{"message": "Return processed successfully", "return": updatedReturn})
}
