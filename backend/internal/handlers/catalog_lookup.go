package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/services"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CatalogLookupHandler identifies unknown barcodes from global product
// databases and maps their categories onto the store's own catalog.
type CatalogLookupHandler struct {
	db       *gorm.DB
	lookup   *services.ProductLookup
	settings services.SettingsService
}

func NewCatalogLookupHandler(db *gorm.DB, lookup *services.ProductLookup, settings services.SettingsService) *CatalogLookupHandler {
	return &CatalogLookupHandler{db: db, lookup: lookup, settings: settings}
}

// LocalCategoryMatch says how the global category lands in this catalog.
type LocalCategoryMatch struct {
	// Source: "mapping" (saved by the user), "suggested" (best guess), or "none".
	Source        string `json:"source"`
	MappingID     uint   `json:"mappingId,omitempty"`
	CategoryID    uint   `json:"categoryId,omitempty"`
	CategoryName  string `json:"categoryName,omitempty"`
	SubCategoryID uint   `json:"subCategoryId,omitempty"`
	SubName       string `json:"subCategoryName,omitempty"`
	// Names to offer for one-click creation when no local match exists.
	CreateCategoryName    string `json:"createCategoryName,omitempty"`
	CreateSubCategoryName string `json:"createSubCategoryName,omitempty"`
}

func (h *CatalogLookupHandler) lookupEnabled() bool {
	v, err := h.settings.GetSetting("barcode_online_lookup")
	return err != nil || !strings.EqualFold(strings.TrimSpace(v), "false")
}

// LookupBarcode godoc
// @Summary Identify a barcode from global product databases
// @Description For a barcode not in the catalog: name, brand, size, image and global category from public product databases (only the barcode is sent), plus the matching local category / sub-category (saved mapping, suggestion, or names to create).
// @Tags barcode
// @Produce json
// @Param code query string true "GTIN / EAN / UPC"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /barcode/catalog-lookup [get]
func (h *CatalogLookupHandler) LookupBarcode(c *gin.Context) {
	code := strings.TrimSpace(c.Query("code"))
	if code == "" {
		c.Error(appErrors.NewAppError("code is required", http.StatusBadRequest, nil))
		return
	}
	if !h.lookupEnabled() {
		c.JSON(http.StatusOK, gin.H{"product": gin.H{"found": false, "code": code, "sources": []any{}}, "disabled": true})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()
	res, err := h.lookup.Lookup(ctx, code)
	if err != nil {
		c.Error(appErrors.NewAppError("Barcode lookup failed", http.StatusBadGateway, err))
		return
	}
	match := LocalCategoryMatch{Source: "none"}
	if res.Found {
		match = h.matchLocal(res)
	}
	c.JSON(http.StatusOK, gin.H{"product": res, "local": match})
}

// GetLookupProviders returns commercial barcode API configuration status and
// permanent PostgreSQL cache metrics (never returns raw API keys).
func (h *CatalogLookupHandler) GetLookupProviders(c *gin.Context) {
	c.JSON(http.StatusOK, h.lookup.ProviderStatus())
}

// UpdateLookupProviders saves or clears encrypted commercial barcode API keys
// and updates the waterfall priority order.
func (h *CatalogLookupHandler) UpdateLookupProviders(c *gin.Context) {
	var req services.BarcodeLookupProvidersUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid provider configuration payload", http.StatusBadRequest, err))
		return
	}
	authUserID, exists := c.Get("user_id")
	if !exists {
		c.Error(appErrors.NewAppError("Authenticated user not found", http.StatusUnauthorized, nil))
		return
	}
	status, err := h.lookup.SaveCommercialProviders(req, authUserID.(uint))
	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	c.JSON(http.StatusOK, status)
}

// matchLocal records the global category (so it shows up for mapping later)
// and resolves it to a local category / sub-category.
func (h *CatalogLookupHandler) matchLocal(res *services.LookupResult) LocalCategoryMatch {
	m := LocalCategoryMatch{Source: "none"}
	var mapping *domain.CategoryMapping
	if res.GlobalCategory != "" {
		mapping = h.recordSeen(res)
	}
	if mapping != nil {
		m.MappingID = mapping.ID
		if mapping.CategoryID != nil {
			m.Source = "mapping"
			m.CategoryID = *mapping.CategoryID
			if mapping.Category != nil {
				m.CategoryName = mapping.Category.Name
			}
			if mapping.SubCategoryID != nil {
				m.SubCategoryID = *mapping.SubCategoryID
				if mapping.SubCategory != nil {
					m.SubName = mapping.SubCategory.Name
				}
			}
			return m
		}
	}

	var cats []domain.Category
	h.db.Find(&cats)
	local := map[uint]string{}
	for _, ct := range cats {
		local[ct.ID] = ct.Name
	}
	// Exact name match on the global category first, then the theme match.
	for _, ct := range cats {
		if res.GlobalCategory != "" && strings.EqualFold(ct.Name, res.GlobalCategory) {
			m.CategoryID, m.CategoryName = ct.ID, ct.Name
		}
	}
	if m.CategoryID == 0 {
		if id := services.SuggestCategory(res, local); id != 0 {
			m.CategoryID, m.CategoryName = id, local[id]
		}
	}
	if m.CategoryID != 0 {
		m.Source = "suggested"
		if res.GlobalSubCategory != "" {
			var sub domain.SubCategory
			if err := h.db.Where("category_id = ? AND LOWER(name) = LOWER(?)", m.CategoryID, res.GlobalSubCategory).First(&sub).Error; err == nil {
				m.SubCategoryID, m.SubName = sub.ID, sub.Name
			} else {
				m.CreateSubCategoryName = res.GlobalSubCategory
			}
		}
		return m
	}
	m.CreateCategoryName = res.GlobalCategory
	m.CreateSubCategoryName = res.GlobalSubCategory
	return m
}

func (h *CatalogLookupHandler) recordSeen(res *services.LookupResult) *domain.CategoryMapping {
	key := services.GlobalCategoryKey(res.GlobalCategory, res.GlobalSubCategory)
	row := domain.CategoryMapping{
		GlobalKey:      key,
		GlobalCategory: truncate(res.GlobalCategory, 150),
		GlobalSub:      truncate(res.GlobalSubCategory, 150),
		GlobalPath:     strings.Join(res.GlobalPath, " > "),
		SeenCount:      1,
		LastSeenAt:     time.Now(),
		ExampleProduct: truncate(res.Name, 200),
	}
	err := h.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "global_key"}},
		DoUpdates: clause.Assignments(map[string]any{
			"seen_count":      gorm.Expr("category_mappings.seen_count + 1"),
			"last_seen_at":    row.LastSeenAt,
			"example_product": row.ExampleProduct,
			"deleted_at":      nil,
		}),
	}).Create(&row).Error
	if err != nil {
		return nil
	}
	var out domain.CategoryMapping
	if err := h.db.Preload("Category").Preload("SubCategory").Where("global_key = ?", key).First(&out).Error; err != nil {
		return nil
	}
	return &out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// ListCategoryMappings godoc
// @Summary Global category mappings
// @Description Global categories seen by barcode scans and the local category / sub-category each is mapped to. status=unmapped lists only those still to map.
// @Tags categories
// @Produce json
// @Param status query string false "all | unmapped | mapped"
// @Security BearerAuth
// @Success 200 {array} domain.CategoryMapping
// @Router /catalog/category-mappings [get]
func (h *CatalogLookupHandler) ListCategoryMappings(c *gin.Context) {
	q := h.db.Preload("Category").Preload("SubCategory").Order("category_id IS NOT NULL, seen_count DESC, last_seen_at DESC")
	switch c.Query("status") {
	case "unmapped":
		q = q.Where("category_id IS NULL")
	case "mapped":
		q = q.Where("category_id IS NOT NULL")
	}
	var rows []domain.CategoryMapping
	if err := q.Limit(500).Find(&rows).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to list category mappings", http.StatusInternalServerError, err))
		return
	}
	if rows == nil {
		rows = []domain.CategoryMapping{}
	}
	c.JSON(http.StatusOK, rows)
}

type mappingUpdate struct {
	// Map to existing records…
	CategoryID    *uint `json:"categoryId"`
	SubCategoryID *uint `json:"subCategoryId"`
	// …or create them by name (an existing one with the same name is reused).
	CategoryName    string `json:"categoryName"`
	SubCategoryName string `json:"subCategoryName"`
}

func mappingID(c *gin.Context) (uint, bool) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		c.Error(appErrors.NewAppError("Invalid mapping ID", http.StatusBadRequest, err))
		return 0, false
	}
	return uint(id), true
}

// UpdateCategoryMapping godoc
// @Summary Map a global category to a local category / sub-category
// @Description Map to existing records by ID, or give names to create (or reuse) the category and sub-category in one step. Future scans with this global category fill them in automatically.
// @Tags categories
// @Accept json
// @Produce json
// @Param id path int true "Mapping ID"
// @Param body body object true "categoryId/subCategoryId or categoryName/subCategoryName"
// @Security BearerAuth
// @Success 200 {object} domain.CategoryMapping
// @Router /catalog/category-mappings/{id} [put]
func (h *CatalogLookupHandler) UpdateCategoryMapping(c *gin.Context) {
	id, ok := mappingID(c)
	if !ok {
		return
	}
	var req mappingUpdate
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid payload", http.StatusBadRequest, err))
		return
	}
	var mapping domain.CategoryMapping
	if err := h.db.First(&mapping, "id = ?", id).Error; err != nil {
		c.Error(appErrors.NewAppError("Mapping not found", http.StatusNotFound, err))
		return
	}

	err := h.db.Transaction(func(tx *gorm.DB) error {
		catID, err := resolveCategory(tx, req.CategoryID, req.CategoryName)
		if err != nil {
			return err
		}
		var subID *uint
		if catID != nil {
			subID, err = resolveSubCategory(tx, *catID, req.SubCategoryID, req.SubCategoryName)
			if err != nil {
				return err
			}
		}
		return tx.Model(&mapping).Updates(map[string]any{"category_id": catID, "sub_category_id": subID}).Error
	})
	if err != nil {
		status := http.StatusInternalServerError
		var bad badMappingInput
		if errors.As(err, &bad) {
			status = http.StatusBadRequest
		}
		c.Error(appErrors.NewAppError(err.Error(), status, err))
		return
	}
	var out domain.CategoryMapping
	h.db.Preload("Category").Preload("SubCategory").First(&out, "id = ?", id)
	c.JSON(http.StatusOK, out)
}

// DeleteCategoryMapping godoc
// @Summary Forget a category mapping
// @Description Removes the mapping; the global category reappears as unmapped the next time it is scanned.
// @Tags categories
// @Param id path int true "Mapping ID"
// @Security BearerAuth
// @Success 204
// @Router /catalog/category-mappings/{id} [delete]
func (h *CatalogLookupHandler) DeleteCategoryMapping(c *gin.Context) {
	id, ok := mappingID(c)
	if !ok {
		return
	}
	if err := h.db.Delete(&domain.CategoryMapping{}, "id = ?", id).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to delete mapping", http.StatusInternalServerError, err))
		return
	}
	c.Status(http.StatusNoContent)
	c.Writer.WriteHeaderNow()
}

type badMappingInput struct{ msg string }

func (e badMappingInput) Error() string { return e.msg }

func resolveCategory(tx *gorm.DB, id *uint, name string) (*uint, error) {
	if id != nil && *id > 0 {
		var ct domain.Category
		if err := tx.First(&ct, "id = ?", *id).Error; err != nil {
			return nil, badMappingInput{"category not found"}
		}
		return &ct.ID, nil
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil // unmap
	}
	if len(name) > 100 {
		return nil, badMappingInput{"category name is too long"}
	}
	var ct domain.Category
	if err := tx.Where("LOWER(name) = LOWER(?)", name).First(&ct).Error; err == nil {
		return &ct.ID, nil
	}
	ct = domain.Category{Name: name}
	if err := tx.Create(&ct).Error; err != nil {
		return nil, err
	}
	return &ct.ID, nil
}

func resolveSubCategory(tx *gorm.DB, categoryID uint, id *uint, name string) (*uint, error) {
	if id != nil && *id > 0 {
		var sub domain.SubCategory
		if err := tx.First(&sub, "id = ?", *id).Error; err != nil {
			return nil, badMappingInput{"sub-category not found"}
		}
		if sub.CategoryID != categoryID {
			return nil, badMappingInput{"sub-category belongs to a different category"}
		}
		return &sub.ID, nil
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	if len(name) > 100 {
		return nil, badMappingInput{"sub-category name is too long"}
	}
	var sub domain.SubCategory
	if err := tx.Where("category_id = ? AND LOWER(name) = LOWER(?)", categoryID, name).First(&sub).Error; err == nil {
		return &sub.ID, nil
	}
	sub = domain.SubCategory{Name: name, CategoryID: categoryID}
	if err := tx.Create(&sub).Error; err != nil {
		return nil, err
	}
	return &sub.ID, nil
}
