package handlers

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/message_broker"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/requests"
	"inventory/backend/internal/services"
	"inventory/backend/internal/units"
)

// StockAdjustedEventPayload defines the payload for stock adjustment events.
type StockAdjustedEventPayload struct {
	ProductID uint    `json:"productId"`
	Quantity  float64 `json:"quantity"`
	Type      string  `json:"type"`
	Reason    string  `json:"reason"`
}

// CreateBatch godoc
// @Summary Add new stock with batch information
// @Description Adds a new batch of stock for a specific product
// @Tags stock
// @Accept json
// @Produce json
// @Param productId path int true "Product ID"
// @Param batch body requests.StockInBatchRequest true "Batch creation request"
// @Security BearerAuth
// @Success 201 {object} domain.Batch
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 404 {object} map[string]interface{} "Product not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products/{productId}/stock/batches [post]
func CreateBatch(c *gin.Context) {
	productID, err := strconv.ParseUint(c.Param("productId"), 10, 64)
	if err != nil {
		c.Error(appErrors.NewAppError("Invalid product ID", http.StatusBadRequest, err))
		return
	}

	var req requests.StockInBatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	var product domain.Product
	if err := repository.DB().Preload("BaseUnit").First(&product, productID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch product", http.StatusInternalServerError, err))
		return
	}

	userIDVal, _ := c.Get("user_id")
	userID, _ := userIDVal.(uint)

	if product.LocationID == 0 {
		var fallback domain.Location
		if err := repository.DB().First(&fallback).Error; err == nil {
			product.LocationID = fallback.ID
		}
	}

	factorDec := decimal.NewFromInt(1)
	unitCostBaseDec := units.RoundPrice(units.Dec(product.PurchasePrice))
	unitNote := ""
	if req.UnitID != nil && *req.UnitID > 0 {
		pu, uerr := services.ResolveProductUnit(repository.DB(), product, *req.UnitID)
		if uerr != nil {
			c.Error(appErrors.NewAppError(uerr.Error(), http.StatusBadRequest, uerr))
			return
		}
		factorDec = units.Dec(pu.Factor)
		if pu.PurchasePrice > 0 {
			unitCostBaseDec = units.RoundPrice(units.Dec(pu.PurchasePrice).Div(factorDec))
		}
		sym := pu.Unit.Symbol
		if sym == "" {
			sym = pu.Unit.Name
		}
		baseSym := product.BaseUnit.Symbol
		unitNote = fmt.Sprintf(" (%s %s = %s %s)",
			units.RoundQtyDec(units.Dec(req.Quantity)).String(),
			sym,
			units.StockDeductionDec(units.Dec(req.Quantity), factorDec).String(),
			baseSym,
		)
	}
	if req.UnitCost != nil {
		if *req.UnitCost < 0 {
			c.Error(appErrors.NewAppError("unitCost must be non-negative", http.StatusBadRequest, nil))
			return
		}
		unitCostBaseDec = units.RoundPrice(units.Dec(*req.UnitCost).Div(factorDec))
	}

	reqQtyDec := units.StockDeductionDec(units.Dec(req.Quantity), factorDec)
	if !reqQtyDec.IsPositive() {
		c.Error(appErrors.NewAppError("Converted base quantity must be positive", http.StatusBadRequest, nil))
		return
	}

	batch := domain.Batch{
		ProductID:   uint(productID),
		BatchNumber: req.BatchNumber,
		Quantity:    reqQtyDec.InexactFloat64(),
		UnitCost:    unitCostBaseDec.InexactFloat64(),
		ExpiryDate:  req.ExpiryDate,
		LocationID:  product.LocationID, // Inherit from product's default location
	}

	err = repository.DB().Transaction(func(tx *gorm.DB) error {
		var lockedProduct domain.Product
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedProduct, productID).Error; err != nil {
			return err
		}
		var existingBatches []domain.Batch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("product_id = ?", productID).
			Find(&existingBatches).Error; err != nil {
			return err
		}
		currentQtyDec := decimal.Zero
		for _, b := range existingBatches {
			currentQtyDec = units.AddQtyDec(currentQtyDec, units.Dec(b.Quantity))
		}
		batchValDec := unitCostBaseDec.Mul(reqQtyDec).Round(4)
		batch.Quantity = reqQtyDec.InexactFloat64()
		batch.UnitCost = unitCostBaseDec.InexactFloat64()
		batch.ReceivedUnitCost = unitCostBaseDec.InexactFloat64()
		batch.RemainingValue = &batchValDec
		batch.SellingPrice = services.BasePricePerUnit(req.SellingPrice, factorDec)
		batch.MRP = services.BasePricePerUnit(req.MRP, factorDec)
		if req.SupplierID != nil && *req.SupplierID != 0 {
			sid := *req.SupplierID
			batch.SupplierID = &sid
		}

		if err := tx.Create(&batch).Error; err != nil {
			return err
		}

		newQtyDec := units.AddQtyDec(currentQtyDec, reqQtyDec)
		reasonCode := "BATCH_CREATE"
		if req.FundingSource == "opening_balance" {
			reasonCode = "OPENING_STOCK"
		}
		adjustment := domain.StockAdjustment{
			ProductID:        uint(productID),
			LocationID:       product.LocationID,
			Type:             "STOCK_IN",
			Quantity:         reqQtyDec.InexactFloat64(),
			UnitCost:         unitCostBaseDec.InexactFloat64(),
			ReasonCode:       reasonCode,
			Notes:            fmt.Sprintf("Batch %s%s", req.BatchNumber, unitNote),
			AdjustedBy:       userID,
			AdjustedAt:       time.Now(),
			PreviousQuantity: currentQtyDec.InexactFloat64(),
			NewQuantity:      newQtyDec.InexactFloat64(),
		}
		if err := tx.Create(&adjustment).Error; err != nil {
			return err
		}

		ledger := services.NewLedgerService(repository.DB())
		if _, err := ledger.PostStockAdjustmentDecimal(tx, &adjustment, batchValDec, userID); err != nil {
			return err
		}
		if len(req.SerialNumbers) > 0 {
			for _, sn := range req.SerialNumbers {
				sn = strings.TrimSpace(sn)
				if sn == "" {
					continue
				}
				bid := batch.ID
				ps := domain.ProductSerial{ProductID: batch.ProductID, SerialNumber: sn, BatchID: &bid, SupplierID: batch.SupplierID, Status: domain.SerialInStock}
				if err := tx.Where("product_id = ? AND UPPER(serial_number) = UPPER(?)", batch.ProductID, sn).FirstOrCreate(&ps).Error; err != nil {
					return err
				}
			}
		}
		return services.PoolIfWAC(tx, batch.ProductID)
	})
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to create batch", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusCreated, batch)
}

// GetProductStock godoc
// @Summary Get current stock levels for a product
// @Description Retrieves current stock levels and batch breakdown for a specific product
// @Tags stock
// @Accept json
// @Produce json
// @Param productId path int true "Product ID"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{} "Product stock details"
// @Failure 404 {object} map[string]interface{} "Product not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products/{productId}/stock [get]
func GetProductStock(c *gin.Context) {
	productID := c.Param("productId")
	var product domain.Product
	if err := repository.DB().First(&product, productID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch product", http.StatusInternalServerError, err))
		return
	}

	var batches []domain.Batch
	db := repository.DB().Where("product_id = ?", productID)

	if locationID := c.Query("locationId"); locationID != "" {
		db = db.Where("location_id = ?", locationID)
	}

	// Optimize total quantity calculation using DB aggregation
	var totalQuantity float64
	// Use a new session for aggregation to avoid polluting the base query or subsequent queries
	if err := db.Session(&gorm.Session{}).Model(&domain.Batch{}).Select("COALESCE(SUM(quantity), 0)").Row().Scan(&totalQuantity); err != nil {
		c.Error(appErrors.NewAppError("Failed to calculate total stock", http.StatusInternalServerError, err))
		return
	}

	// Fetch batches with a limit to prevent large payloads
	// Order by expiry date to show nearest expiry first (FEFO)
	// Use a new session for fetching batches
	if err := db.Session(&gorm.Session{}).Order("expiry_date asc").Limit(50).Find(&batches).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch batches", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"productId":       product.ID,
		"currentQuantity": totalQuantity,
		"batches":         batches,
	})
}

// CreateStockAdjustment godoc
// @Summary Perform a manual stock adjustment
// @Description Performs a manual stock adjustment (stock-in or stock-out) for a product
// @Tags stock
// @Accept json
// @Produce json
// @Param productId path int true "Product ID"
// @Param adjustment body requests.StockAdjustmentRequest true "Stock adjustment request"
// @Security BearerAuth
// @Success 201 {object} domain.StockAdjustment
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 404 {object} map[string]interface{} "Product not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products/{productId}/stock/adjustments [post]
func CreateStockAdjustment(c *gin.Context) {
	productID, err := strconv.ParseUint(c.Param("productId"), 10, 64)
	if err != nil {
		c.Error(appErrors.NewAppError("Invalid product ID", http.StatusBadRequest, err))
		return
	}

	authUserID, exists := c.Get("user_id")
	if !exists {
		c.Error(appErrors.NewAppError("Authenticated user not found in context", http.StatusUnauthorized, nil))
		return
	}
	userID, ok := authUserID.(uint)
	if !ok {
		c.Error(appErrors.NewAppError("Invalid user ID type in context", http.StatusInternalServerError, nil))
		return
	}

	var adjustedBy domain.User
	if err := repository.DB().First(&adjustedBy, userID).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch authenticated user", http.StatusInternalServerError, err))
		return
	}

	var req requests.StockAdjustmentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	var product domain.Product
	if err := repository.DB().Preload("BaseUnit").First(&product, productID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch product", http.StatusInternalServerError, err))
		return
	}
	if product.LocationID == 0 {
		var fallback domain.Location
		if err := repository.DB().First(&fallback).Error; err == nil {
			product.LocationID = fallback.ID
		}
	}

	factorDec := decimal.NewFromInt(1)
	notesText := req.Notes
	if req.UnitID != nil && *req.UnitID > 0 {
		pu, uerr := services.ResolveProductUnit(repository.DB(), product, *req.UnitID)
		if uerr != nil {
			c.Error(appErrors.NewAppError(uerr.Error(), http.StatusBadRequest, uerr))
			return
		}
		factorDec = units.Dec(pu.Factor)
		sym := pu.Unit.Symbol
		if sym == "" {
			sym = pu.Unit.Name
		}
		baseSym := product.BaseUnit.Symbol
		convNote := fmt.Sprintf("[%s %s = %s %s]",
			units.RoundQtyDec(units.Dec(req.Quantity)).String(),
			sym,
			units.StockDeductionDec(units.Dec(req.Quantity), factorDec).String(),
			baseSym,
		)
		if notesText != "" {
			notesText = notesText + " " + convNote
		} else {
			notesText = convNote
		}
	}

	var adjustment domain.StockAdjustment
	adjustmentCostDec := decimal.Zero
	reqQtyDec := units.StockDeductionDec(units.Dec(req.Quantity), factorDec)
	if !reqQtyDec.IsPositive() {
		c.Error(appErrors.NewAppError("Adjustment quantity must be greater than zero", http.StatusBadRequest, nil))
		return
	}

	// Start a database transaction
	err = repository.DB().Transaction(func(tx *gorm.DB) error {
		// Lock the product row first to serialize concurrent adjustments even
		// when no batches exist yet, then lock the individual batch rows
		// (PostgreSQL forbids FOR UPDATE directly on aggregate SUM queries).
		var lockedProduct domain.Product
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&lockedProduct, productID).Error; err != nil {
			return fmt.Errorf("failed to lock product: %w", err)
		}

		var lockedBatches []domain.Batch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("product_id = ?", productID).
			Order("created_at asc, id asc").
			Find(&lockedBatches).Error; err != nil {
			return fmt.Errorf("failed to lock batches: %w", err)
		}

		currentQtyDec := decimal.Zero
		for _, b := range lockedBatches {
			currentQtyDec = units.AddQtyDec(currentQtyDec, units.Dec(b.Quantity))
		}

		adjustment = domain.StockAdjustment{
			ProductID:        uint(productID),
			LocationID:       product.LocationID, // Inherit from product's default location
			Type:             req.Type,
			Quantity:         reqQtyDec.InexactFloat64(),
			ReasonCode:       req.ReasonCode,
			Notes:            notesText,
			AdjustedBy:       userID,
			AdjustedAt:       time.Now(),
			PreviousQuantity: currentQtyDec.InexactFloat64(),
		}

		// Perform the actual stock adjustment in batches using exact decimal math.
		if req.Type == "STOCK_IN" {
			unitCostDec := units.RoundPrice(units.Dec(product.PurchasePrice))
			adjustmentCostDec = unitCostDec.Mul(reqQtyDec).Round(4)
			remVal := adjustmentCostDec
			batch := domain.Batch{
				ProductID:        uint(productID),
				LocationID:       product.LocationID,
				BatchNumber:      fmt.Sprintf("MANUAL-%d-%s", time.Now().UnixNano(), uuid.NewString()[:8]),
				Quantity:         reqQtyDec.InexactFloat64(),
				UnitCost:         unitCostDec.InexactFloat64(),
				ReceivedUnitCost: unitCostDec.InexactFloat64(),
				RemainingValue:   &remVal,
				ExpiryDate:       nil,
			}
			if err := tx.Create(&batch).Error; err != nil {
				return fmt.Errorf("failed to add stock for adjustment: %w", err)
			}
			adjustment.UnitCost = unitCostDec.InexactFloat64()
			adjustment.NewQuantity = units.AddQtyDec(currentQtyDec, reqQtyDec).InexactFloat64()
		} else if req.Type == "STOCK_OUT" {
			if currentQtyDec.LessThan(reqQtyDec) {
				return fmt.Errorf("not enough stock for adjustment")
			}

			// Prioritize batches at the product's default location, then any remaining locked batches.
			ordered := make([]*domain.Batch, 0, len(lockedBatches))
			for i := range lockedBatches {
				if lockedBatches[i].LocationID == product.LocationID && lockedBatches[i].Quantity > 0 {
					ordered = append(ordered, &lockedBatches[i])
				}
			}
			for i := range lockedBatches {
				if lockedBatches[i].LocationID != product.LocationID && lockedBatches[i].Quantity > 0 {
					ordered = append(ordered, &lockedBatches[i])
				}
			}

			remainingDec := reqQtyDec
			fallbackCost := units.RoundPrice(units.Dec(product.PurchasePrice))
			for _, b := range ordered {
				if !remainingDec.IsPositive() {
					break
				}
				bQtyDec := units.Dec(b.Quantity)
				consumedDec := bQtyDec
				if consumedDec.GreaterThan(remainingDec) {
					consumedDec = remainingDec
				}
				adjustmentCostDec = adjustmentCostDec.Add(services.ConsumeBatchCost(b, bQtyDec, consumedDec, fallbackCost))

				b.Quantity = units.SubQtyDec(bQtyDec, consumedDec).InexactFloat64()
				remainingDec = units.SubQtyDec(remainingDec, consumedDec)
				if err := tx.Save(b).Error; err != nil {
					return fmt.Errorf("failed to update batch quantity: %w", err)
				}
			}
			if remainingDec.IsPositive() {
				return fmt.Errorf("not enough stock for adjustment")
			}
			if reqQtyDec.IsPositive() {
				adjustment.UnitCost = units.RoundPrice(adjustmentCostDec.Div(reqQtyDec)).InexactFloat64()
			}
			adjustment.NewQuantity = units.SubQtyDec(currentQtyDec, reqQtyDec).InexactFloat64()
		}

		if err := tx.Create(&adjustment).Error; err != nil {
			return fmt.Errorf("failed to record stock adjustment: %w", err)
		}

		ledger := services.NewLedgerService(repository.DB())
		if _, err := ledger.PostStockAdjustmentDecimal(tx, &adjustment, adjustmentCostDec, userID); err != nil {
			return fmt.Errorf("failed to post stock adjustment to ledger: %w", err)
		}

		return nil
	})

	if err != nil {
		c.Error(appErrors.NewAppError("Stock adjustment failed", http.StatusInternalServerError, err))
		return
	}

	// Publish StockAdjustedEvent
	payload := StockAdjustedEventPayload{
		ProductID: uint(productID),
		Quantity:  reqQtyDec.InexactFloat64(),
		Type:      req.Type,
		Reason:    req.ReasonCode,
	}
	if err := message_broker.Publish(c.Request.Context(), message_broker.ExchangeName, message_broker.RoutingStockAdjusted, payload); err != nil {
		logrus.Errorf("Failed to publish stock adjusted event: %v", err)
	}

	c.JSON(http.StatusCreated, gin.H{
		"message":    "Stock adjustment successful",
		"adjustment": adjustment,
		"adjustedBy": gin.H{
			"id":        adjustedBy.ID,
			"username":  adjustedBy.Username,
			"firstName": adjustedBy.FirstName,
			"lastName":  adjustedBy.LastName,
			"role":      adjustedBy.Role,
		},
	})
}

// ListStockHistory godoc
// @Summary Get stock adjustment history for a product
// @Description Retrieves the stock adjustment history for a specific product
// @Tags stock
// @Accept json
// @Produce json
// @Param productId path int true "Product ID"
// @Security BearerAuth
// @Success 200 {array} domain.StockAdjustment
// @Failure 404 {object} map[string]interface{} "Product not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products/{productId}/stock/history [get]
func ListStockHistory(c *gin.Context) {
	productID := c.Param("productId")
	var product domain.Product
	if err := repository.DB().First(&product, productID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch product", http.StatusInternalServerError, err))
		return
	}

	var history []domain.StockAdjustment
	db := repository.DB().Where("product_id = ?", productID)

	if locationID := c.Query("locationId"); locationID != "" {
		db = db.Where("location_id = ?", locationID)
	}

	if err := db.Order("adjusted_at desc").Find(&history).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch stock history", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusOK, history)
}
