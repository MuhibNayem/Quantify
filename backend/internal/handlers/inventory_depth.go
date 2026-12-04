package handlers

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/services"
)

type InventoryDepthHandler struct {
	DB      *gorm.DB
	Service *services.InventoryDepthService
}

func NewInventoryDepthHandler(db *gorm.DB, service *services.InventoryDepthService) *InventoryDepthHandler {
	return &InventoryDepthHandler{DB: db, Service: service}
}

type createStocktakeRequest struct {
	LocationID uint   `json:"locationId" binding:"required"`
	ProductIDs []uint `json:"productIds"`
	Notes      string `json:"notes"`
}

type stocktakeCountRequest struct {
	LineID          uint    `json:"lineId" binding:"required"`
	CountedQuantity float64 `json:"countedQuantity" binding:"gte=0"`
	Notes           string  `json:"notes"`
}

type submitCountsRequest struct {
	Counts []stocktakeCountRequest `json:"counts" binding:"required,min=1,dive"`
}

type splitBatchRequest struct {
	Quantity    float64 `json:"quantity" binding:"required,gt=0"`
	BatchNumber string  `json:"batchNumber" binding:"required"`
	Reason      string  `json:"reason"`
}

func (h *InventoryDepthHandler) CreateStocktake(c *gin.Context) {
	var req createStocktakeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}
	userID, ok := inventoryUserID(c)
	if !ok {
		return
	}
	stocktake, err := h.Service.CreateStocktake(c.Request.Context(), services.CreateStocktakeInput{
		LocationID: req.LocationID,
		ProductIDs: req.ProductIDs,
		Notes:      req.Notes,
		CreatedBy:  userID,
	})
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusCreated, stocktake)
}

func (h *InventoryDepthHandler) ListStocktakes(c *gin.Context) {
	locationID, _ := strconv.ParseUint(c.Query("locationId"), 10, 64)
	stocktakes, err := h.Service.ListStocktakes(c.Request.Context(), uint(locationID))
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"stocktakes": stocktakes})
}

func (h *InventoryDepthHandler) GetStocktake(c *gin.Context) {
	id, ok := inventoryParam(c, "id")
	if !ok {
		return
	}
	stocktake, err := h.Service.GetStocktake(c.Request.Context(), id)
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusOK, stocktake)
}

func (h *InventoryDepthHandler) SubmitCounts(c *gin.Context) {
	id, ok := inventoryParam(c, "id")
	if !ok {
		return
	}
	var req submitCountsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}
	counts := make([]services.StocktakeCount, 0, len(req.Counts))
	for _, count := range req.Counts {
		counts = append(counts, services.StocktakeCount{
			LineID:          count.LineID,
			CountedQuantity: count.CountedQuantity,
			Notes:           count.Notes,
		})
	}
	stocktake, err := h.Service.SubmitCounts(c.Request.Context(), id, counts)
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusOK, stocktake)
}

func (h *InventoryDepthHandler) FinalizeStocktake(c *gin.Context) {
	id, ok := inventoryParam(c, "id")
	if !ok {
		return
	}
	userID, ok := inventoryUserID(c)
	if !ok {
		return
	}
	stocktake, err := h.Service.FinalizeStocktake(c.Request.Context(), id, userID)
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusOK, stocktake)
}

func (h *InventoryDepthHandler) CancelStocktake(c *gin.Context) {
	id, ok := inventoryParam(c, "id")
	if !ok {
		return
	}
	userID, ok := inventoryUserID(c)
	if !ok {
		return
	}
	stocktake, err := h.Service.CancelStocktake(c.Request.Context(), id, userID)
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusOK, stocktake)
}

func (h *InventoryDepthHandler) SplitBatch(c *gin.Context) {
	batchID, ok := inventoryParam(c, "batchId")
	if !ok {
		return
	}
	userID, ok := inventoryUserID(c)
	if !ok {
		return
	}
	var req splitBatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}
	batch, err := h.Service.SplitBatch(c.Request.Context(), batchID, req.Quantity, req.BatchNumber, req.Reason, userID)
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusCreated, batch)
}

func (h *InventoryDepthHandler) ListBatches(c *gin.Context) {
	locationID, _ := strconv.ParseUint(c.Query("locationId"), 10, 64)
	productID, _ := strconv.ParseUint(c.Query("productId"), 10, 64)
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	res, err := h.Service.ListBatches(c.Request.Context(), services.BatchFilter{
		LocationID:   uint(locationID),
		ProductID:    uint(productID),
		Expiry:       c.Query("expiry"),
		Search:       c.Query("search"),
		BatchNumber:  c.Query("batchNumber"),
		Product:      c.Query("product"),
		Location:     c.Query("location"),
		SortBy:       c.Query("sortBy"),
		SortDir:      c.Query("sortDir"),
		IncludeEmpty: c.Query("includeEmpty") == "true",
		Page:         page,
		Limit:        limit,
	})
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *InventoryDepthHandler) ListMovements(c *gin.Context) {
	locationID, _ := strconv.ParseUint(c.Query("locationId"), 10, 64)
	productID, _ := strconv.ParseUint(c.Query("productId"), 10, 64)
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	res, err := h.Service.ListMovements(c.Request.Context(), services.MovementFilter{
		LocationID: uint(locationID),
		ProductID:  uint(productID),
		Type:       c.Query("type"),
		ReasonCode: c.Query("reasonCode"),
		Search:     c.Query("search"),
		Product:    c.Query("product"),
		Location:   c.Query("location"),
		SortBy:     c.Query("sortBy"),
		SortDir:    c.Query("sortDir"),
		Page:       page,
		Limit:      limit,
	})
	if err != nil {
		writeInventoryError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func inventoryParam(c *gin.Context, name string) (uint, bool) {
	id, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || id == 0 {
		c.Error(appErrors.NewAppError("Invalid "+name, http.StatusBadRequest, nil))
		return 0, false
	}
	return uint(id), true
}

func inventoryUserID(c *gin.Context) (uint, bool) {
	value, exists := c.Get("user_id")
	if !exists {
		c.Error(appErrors.NewAppError("Authenticated user not found", http.StatusUnauthorized, nil))
		return 0, false
	}
	id, ok := value.(uint)
	if !ok {
		c.Error(appErrors.NewAppError("Invalid user context", http.StatusInternalServerError, nil))
		return 0, false
	}
	return id, true
}

func writeInventoryError(c *gin.Context, err error) {
	if appErr, ok := err.(*appErrors.AppError); ok {
		c.Error(appErr)
		return
	}
	c.Error(appErrors.NewAppError("Inventory operation failed", http.StatusInternalServerError, err))
}
