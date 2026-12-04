package handlers

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/services"
)

// UnitsHandler exposes the unit-of-measure catalog and per-product selling units.
type UnitsHandler struct {
	DB *gorm.DB
}

func NewUnitsHandler(db *gorm.DB) *UnitsHandler {
	return &UnitsHandler{DB: db}
}

// CreateUnitRequest creates a custom unit (physical or packaging).
type CreateUnitRequest struct {
	Code          string  `json:"code" binding:"required"`
	Name          string  `json:"name" binding:"required"`
	Symbol        string  `json:"symbol"`
	DimensionID   uint    `json:"dimensionId"`
	DimensionCode string  `json:"dimensionCode"`
	Factor        float64 `json:"factor"`
}

// UpdateUnitRequest updates an existing custom unit.
type UpdateUnitRequest struct {
	Name        string   `json:"name"`
	Symbol      string   `json:"symbol"`
	DimensionID *uint    `json:"dimensionId"`
	Factor      *float64 `json:"factor"`
}

func normalizeUnitCode(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, "-", "_")
	return s
}

// ListUnits returns all units with their dimension.
func (h *UnitsHandler) ListUnits(c *gin.Context) {
	var units []domain.Unit
	if err := h.DB.Preload("Dimension").Order("dimension_id, code").Find(&units).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, units)
}

// ListDimensions returns all unit dimensions.
func (h *UnitsHandler) ListDimensions(c *gin.Context) {
	var dims []domain.UnitDimension
	if err := h.DB.Order("code").Find(&dims).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, dims)
}

// CreateUnit creates a custom unit of measure (e.g. coil, bundle, roll, tray,
// or a domain-specific physical unit). Packaging units default to factor 1 and
// can be mapped to any product's base unit via ProductUnit.Factor.
func (h *UnitsHandler) CreateUnit(c *gin.Context) {
	var req CreateUnitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	code := normalizeUnitCode(req.Code)
	name := strings.TrimSpace(req.Name)
	symbol := strings.TrimSpace(req.Symbol)
	if code == "" || name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "code and name are required"})
		return
	}
	if symbol == "" {
		symbol = code
	}

	// Resolve target dimension: explicit ID > explicit code > packaging default.
	var dim domain.UnitDimension
	switch {
	case req.DimensionID > 0:
		if err := h.DB.First(&dim, req.DimensionID).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unit dimension not found"})
			return
		}
	case strings.TrimSpace(req.DimensionCode) != "":
		dimCode := normalizeUnitCode(req.DimensionCode)
		if err := h.DB.Where("code = ?", dimCode).First(&dim).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unit dimension not found"})
			return
		}
	default:
		if err := h.DB.Where("code = ?", domain.UnitDimensionPackaging).First(&dim).Error; err != nil {
			// Lazily create packaging dimension if DB was initialized without seeder.
			dim = domain.UnitDimension{Code: domain.UnitDimensionPackaging, Name: "Packaging / Container"}
			if createErr := h.DB.Create(&dim).Error; createErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": createErr.Error()})
				return
			}
		}
	}

	factor := req.Factor
	if factor <= 0 {
		if dim.Code == domain.UnitDimensionPackaging {
			factor = 1
		} else {
			c.JSON(http.StatusBadRequest, gin.H{"error": "factor must be greater than 0"})
			return
		}
	}

	var existing domain.Unit
	if err := h.DB.Unscoped().Where("code = ?", code).First(&existing).Error; err == nil {
		if !existing.DeletedAt.Valid {
			c.JSON(http.StatusConflict, gin.H{"error": "a unit with this code already exists"})
			return
		}
		// Restore previously soft-deleted custom unit cleanly instead of hitting unique index conflict.
		if err := h.DB.Unscoped().Model(&existing).Updates(map[string]interface{}{
			"deleted_at":   nil,
			"name":         name,
			"symbol":       symbol,
			"dimension_id": dim.ID,
			"factor":       factor,
			"is_base":      false,
			"is_custom":    true,
		}).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		_ = h.DB.Preload("Dimension").First(&existing, existing.ID).Error
		c.JSON(http.StatusCreated, existing)
		return
	}

	unit := domain.Unit{
		Code:        code,
		Name:        name,
		Symbol:      symbol,
		DimensionID: dim.ID,
		Factor:      factor,
		IsBase:      false,
		IsCustom:    true,
	}
	if err := h.DB.Create(&unit).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = h.DB.Preload("Dimension").First(&unit, unit.ID).Error
	c.JSON(http.StatusCreated, unit)
}

// UpdateUnit updates a custom unit's display attributes, dimension, or factor.
func (h *UnitsHandler) UpdateUnit(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid unit id"})
		return
	}
	var unit domain.Unit
	if err := h.DB.Preload("Dimension").First(&unit, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "unit not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var req UpdateUnitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if name := strings.TrimSpace(req.Name); name != "" {
		unit.Name = name
	}
	if symbol := strings.TrimSpace(req.Symbol); symbol != "" {
		unit.Symbol = symbol
	}
	if req.DimensionID != nil && *req.DimensionID > 0 && *req.DimensionID != unit.DimensionID {
		if unit.IsBase {
			c.JSON(http.StatusBadRequest, gin.H{"error": "cannot change dimension of a base unit"})
			return
		}
		var dim domain.UnitDimension
		if err := h.DB.First(&dim, *req.DimensionID).Error; err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "unit dimension not found"})
			return
		}
		unit.DimensionID = dim.ID
	}
	if req.Factor != nil {
		if *req.Factor <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "factor must be greater than 0"})
			return
		}
		if unit.IsBase && *req.Factor != 1 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "base unit factor must remain 1"})
			return
		}
		unit.Factor = *req.Factor
	}

	if err := h.DB.Save(&unit).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	_ = h.DB.Preload("Dimension").First(&unit, unit.ID).Error
	c.JSON(http.StatusOK, unit)
}

// DeleteUnit deletes a custom unit if it is not a base unit and not in use.
func (h *UnitsHandler) DeleteUnit(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid unit id"})
		return
	}
	var unit domain.Unit
	if err := h.DB.First(&unit, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "unit not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	if unit.IsBase {
		c.JSON(http.StatusConflict, gin.H{"error": "cannot delete a dimension base unit"})
		return
	}

	var refCount int64
	h.DB.Model(&domain.Product{}).Where("base_unit_id = ?", id).Count(&refCount)
	if refCount > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "unit is referenced as a product base unit"})
		return
	}
	h.DB.Model(&domain.ProductUnit{}).Where("unit_id = ?", id).Count(&refCount)
	if refCount > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "unit is configured as a product selling unit"})
		return
	}
	h.DB.Model(&domain.OrderItem{}).Where("unit_id = ?", id).Count(&refCount)
	if refCount > 0 {
		c.JSON(http.StatusConflict, gin.H{"error": "unit is referenced by historical sales orders"})
		return
	}
	if h.DB.Migrator().HasTable(&domain.PurchaseOrderItem{}) {
		h.DB.Model(&domain.PurchaseOrderItem{}).Where("unit_id = ?", id).Count(&refCount)
		if refCount > 0 {
			c.JSON(http.StatusConflict, gin.H{"error": "unit is referenced by purchase orders"})
			return
		}
	}

	if err := h.DB.Delete(&unit).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}

// ListProductUnits returns the selling units configured for a product.
// When ?includeCompatible=true is set, auto-convertible physical units in the
// product's base dimension (e.g. mm, cm, ft for a meter wire) are appended.
func (h *UnitsHandler) ListProductUnits(c *gin.Context) {
	productID, err := strconv.ParseUint(c.Param("productId"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}
	if strings.EqualFold(strings.TrimSpace(c.Query("includeCompatible")), "true") || c.Query("includeCompatible") == "1" {
		var product domain.Product
		if err := h.DB.First(&product, productID).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				c.JSON(http.StatusNotFound, gin.H{"error": "product not found"})
				return
			}
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		pus, err := services.ListCompatibleProductUnits(h.DB, product)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, pus)
		return
	}
	var pus []domain.ProductUnit
	if err := h.DB.Preload("Unit.Dimension").Where("product_id = ?", productID).Order("factor DESC, id ASC").Find(&pus).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, pus)
}

// ProductUnitRequest is the body for creating/updating a product selling unit.
type ProductUnitRequest struct {
	UnitID        uint    `json:"unitId" binding:"required"`
	Factor        float64 `json:"factor" binding:"required,gt=0"`
	Price         float64 `json:"price"`
	PurchasePrice float64 `json:"purchasePrice"`
	Barcode       string  `json:"barcode"`
	IsActive      bool    `json:"isActive"`
}

// SaveProductUnit creates or updates a selling unit for a product (upsert by product+unit).
func (h *UnitsHandler) SaveProductUnit(c *gin.Context) {
	productID, err := strconv.ParseUint(c.Param("productId"), 10, 64)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid product id"})
		return
	}
	var req ProductUnitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if req.Price < 0 || req.PurchasePrice < 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "price and purchasePrice must be non-negative"})
		return
	}

	var product domain.Product
	if err := h.DB.First(&product, productID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.JSON(http.StatusNotFound, gin.H{"error": "product not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}

	var targetUnit domain.Unit
	if err := h.DB.Preload("Dimension").First(&targetUnit, req.UnitID).Error; err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unit not found"})
		return
	}

	// Enforce dimension compatibility: packaging units (coil, bundle, roll, box,
	// carton, custom packaging) may map to any base dimension via ProductUnit.Factor;
	// physical units must share the product's base dimension.
	if product.BaseUnitID != nil && targetUnit.Dimension.Code != domain.UnitDimensionPackaging {
		var baseUnit domain.Unit
		if err := h.DB.First(&baseUnit, *product.BaseUnitID).Error; err == nil {
			if targetUnit.DimensionID != baseUnit.DimensionID {
				c.JSON(http.StatusBadRequest, gin.H{"error": "unit dimension is incompatible with product base unit; use a matching dimension or a packaging unit"})
				return
			}
		}
	}

	pu := domain.ProductUnit{
		ProductID:     uint(productID),
		UnitID:        req.UnitID,
		Factor:        req.Factor,
		Price:         req.Price,
		PurchasePrice: req.PurchasePrice,
		Barcode:       strings.TrimSpace(req.Barcode),
		IsActive:      req.IsActive,
	}
	// Upsert on (product_id, unit_id), including restoring previously soft-deleted rows
	// so re-adding a removed selling unit never collides with idx_product_unit.
	var existing domain.ProductUnit
	result := h.DB.Unscoped().Where("product_id = ? AND unit_id = ?", productID, req.UnitID).First(&existing)
	if result.Error == gorm.ErrRecordNotFound {
		if err := h.DB.Create(&pu).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
	} else if result.Error != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": result.Error.Error()})
		return
	} else {
		if err := h.DB.Unscoped().Model(&existing).
			Updates(map[string]interface{}{
				"deleted_at":     nil,
				"factor":         req.Factor,
				"price":          req.Price,
				"purchase_price": req.PurchasePrice,
				"barcode":        strings.TrimSpace(req.Barcode),
				"is_active":      req.IsActive,
			}).Error; err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}
		pu.ID = existing.ID
	}

	_ = h.DB.Preload("Unit.Dimension").Where("product_id = ? AND unit_id = ?", productID, req.UnitID).First(&pu).Error
	repository.DeleteCache(fmt.Sprintf("product:%d", productID))
	repository.DeleteCachePattern("pos:products:*")
	c.JSON(http.StatusOK, pu)
}

// DeleteProductUnit removes a selling unit from a product.
func (h *UnitsHandler) DeleteProductUnit(c *gin.Context) {
	productID, _ := strconv.ParseUint(c.Param("productId"), 10, 64)
	unitID, _ := strconv.ParseUint(c.Param("unitId"), 10, 64)
	if err := h.DB.Where("product_id = ? AND unit_id = ?", productID, unitID).
		Delete(&domain.ProductUnit{}).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	repository.DeleteCache(fmt.Sprintf("product:%d", productID))
	repository.DeleteCachePattern("pos:products:*")
	c.JSON(http.StatusOK, gin.H{"status": "deleted"})
}
