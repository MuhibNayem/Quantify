package handlers

import (
	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/requests"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type PromotionHandler struct {
	DB *gorm.DB
}

func NewPromotionHandler(db *gorm.DB) *PromotionHandler {
	return &PromotionHandler{DB: db}
}

// promotionID parses the :id path parameter. GORM treats a string primary-key
// argument as a raw SQL condition, so the ID must be an integer before use.
func promotionID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.Error(appErrors.NewAppError("Invalid promotion ID", http.StatusBadRequest, err))
		return 0, false
	}
	return uint(id), true
}

// CreatePromotion godoc
// @Summary Create a new promotion
// @Description Create a new discount rule
// @Tags promotions
// @Accept json
// @Produce json
// @Param promotion body requests.PromotionCreateRequest true "Promotion creation request"
// @Security BearerAuth
// @Success 201 {object} domain.Promotion
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /promotions [post]
func (h *PromotionHandler) CreatePromotion(c *gin.Context) {
	var req requests.PromotionCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	promotion := domain.Promotion{
		Name:          req.Name,
		Description:   req.Description,
		DiscountType:  req.DiscountType,
		DiscountValue: req.DiscountValue,
		StartDate:     req.StartDate,
		EndDate:       req.EndDate,
		Priority:      req.Priority,
		ProductID:     req.ProductID,
		CategoryID:    req.CategoryID,
		SubCategoryID: req.SubCategoryID,
		IsActive:      true,
	}

	if err := h.DB.Create(&promotion).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to create promotion", http.StatusInternalServerError, err))
		return
	}

	repository.DeleteCache("promotions:*")

	c.JSON(http.StatusCreated, promotion)
}

// ListPromotions godoc
// @Summary List promotions
// @Description Get promotions. Archived promotions are excluded unless archived=true, which returns only archived ones.
// @Tags promotions
// @Accept json
// @Produce json
// @Param active query bool false "Only promotions running right now"
// @Param archived query bool false "Return archived promotions instead of the working list"
// @Security BearerAuth
// @Success 200 {array} domain.Promotion
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /promotions [get]
func (h *PromotionHandler) ListPromotions(c *gin.Context) {
	var promotions []domain.Promotion

	query := h.DB.Preload("Product").Preload("Category").Preload("SubCategory").Order("priority desc, created_at desc")

	if c.Query("archived") == "true" {
		query = query.Where("archived_at IS NOT NULL").Order("archived_at desc")
	} else {
		query = query.Where("archived_at IS NULL")
	}

	if active := c.Query("active"); active == "true" {
		now := time.Now()
		query = query.Where("is_active = ? AND start_date <= ? AND end_date >= ?", true, now, now)
	}

	if err := query.Find(&promotions).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch promotions", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusOK, gin.H{"promotions": promotions})
}

// UpdatePromotion godoc
// @Summary Update a promotion
// @Description Update an existing promotion
// @Tags promotions
// @Accept json
// @Produce json
// @Param id path int true "Promotion ID"
// @Param promotion body requests.PromotionUpdateRequest true "Promotion update request"
// @Security BearerAuth
// @Success 200 {object} domain.Promotion
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 404 {object} map[string]interface{} "Not Found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /promotions/{id} [put]
func (h *PromotionHandler) UpdatePromotion(c *gin.Context) {
	id, ok := promotionID(c)
	if !ok {
		return
	}
	var req requests.PromotionUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	var promotion domain.Promotion
	if err := h.DB.First(&promotion, "id = ?", id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Promotion not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch promotion", http.StatusInternalServerError, err))
		return
	}

	updates := map[string]interface{}{
		"Priority": req.Priority,
	}
	if req.Name != "" {
		updates["Name"] = req.Name
	}
	if req.Description != "" {
		updates["Description"] = req.Description
	}
	if req.DiscountType != "" {
		updates["DiscountType"] = req.DiscountType
	}
	if req.DiscountValue > 0 {
		updates["DiscountValue"] = req.DiscountValue
	}
	if !req.StartDate.IsZero() {
		updates["StartDate"] = req.StartDate
	}
	if !req.EndDate.IsZero() {
		updates["EndDate"] = req.EndDate
	}
	if req.IsActive != nil {
		updates["IsActive"] = *req.IsActive
	}
	if req.ProductID != nil || req.CategoryID != nil || req.SubCategoryID != nil {
		updates["product_id"] = req.ProductID
		updates["category_id"] = req.CategoryID
		updates["sub_category_id"] = req.SubCategoryID
	}

	if err := h.DB.Model(&promotion).Updates(updates).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to update promotion", http.StatusInternalServerError, err))
		return
	}

	repository.DeleteCache("promotions:*")

	c.JSON(http.StatusOK, promotion)
}

// ArchivePromotion godoc
// @Summary Archive a promotion
// @Description Retire a promotion from the working list and stop it applying at checkout. It is kept for history and can be restored.
// @Tags promotions
// @Produce json
// @Param id path int true "Promotion ID"
// @Security BearerAuth
// @Success 200 {object} domain.Promotion
// @Failure 404 {object} map[string]interface{} "Not Found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /promotions/{id}/archive [post]
func (h *PromotionHandler) ArchivePromotion(c *gin.Context) {
	h.setArchived(c, true)
}

// RestorePromotion godoc
// @Summary Restore an archived promotion
// @Description Return an archived promotion to the working list. It comes back paused so it does not start applying unexpectedly.
// @Tags promotions
// @Produce json
// @Param id path int true "Promotion ID"
// @Security BearerAuth
// @Success 200 {object} domain.Promotion
// @Failure 404 {object} map[string]interface{} "Not Found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /promotions/{id}/restore [post]
func (h *PromotionHandler) RestorePromotion(c *gin.Context) {
	h.setArchived(c, false)
}

func (h *PromotionHandler) setArchived(c *gin.Context, archive bool) {
	id, ok := promotionID(c)
	if !ok {
		return
	}
	var promotion domain.Promotion
	if err := h.DB.First(&promotion, "id = ?", id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Promotion not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch promotion", http.StatusInternalServerError, err))
		return
	}

	// Both directions leave the promotion paused: archiving takes it out of
	// checkout, and restoring must not silently start discounting again.
	updates := map[string]interface{}{"is_active": false}
	if archive {
		now := time.Now()
		updates["archived_at"] = now
	} else {
		updates["archived_at"] = nil
	}
	if err := h.DB.Model(&promotion).Updates(updates).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to update promotion", http.StatusInternalServerError, err))
		return
	}
	if err := h.DB.Preload("Product").Preload("Category").Preload("SubCategory").First(&promotion, promotion.ID).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to reload promotion", http.StatusInternalServerError, err))
		return
	}

	repository.DeleteCache("promotions:*")

	c.JSON(http.StatusOK, promotion)
}

// DeletePromotion godoc
// @Summary Delete a promotion
// @Description Soft delete a promotion
// @Tags promotions
// @Accept json
// @Produce json
// @Param id path int true "Promotion ID"
// @Security BearerAuth
// @Success 204 "No Content"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /promotions/{id} [delete]
func (h *PromotionHandler) DeletePromotion(c *gin.Context) {
	id, ok := promotionID(c)
	if !ok {
		return
	}
	if err := h.DB.Delete(&domain.Promotion{}, "id = ?", id).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to delete promotion", http.StatusInternalServerError, err))
		return
	}

	repository.DeleteCache("promotions:*")

	c.Status(http.StatusNoContent)
}
