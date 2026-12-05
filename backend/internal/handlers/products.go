package handlers

import (
	"encoding/json"
	"fmt"
	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/message_broker"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/requests"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

// ProductHandler holds the repository dependencies for product-related handlers.
type ProductHandler struct {
	productRepo repository.ProductRepository
	db          *gorm.DB // Keep db for now for existing functions
}

// NewProductHandler creates a new ProductHandler with the given repository.
func NewProductHandler(productRepo repository.ProductRepository, db *gorm.DB) *ProductHandler {
	return &ProductHandler{
		productRepo: productRepo,
		db:          db,
	}
}

// ProductEventPayload defines the payload for product-related events.
type ProductEventPayload struct {
	ProductID uint   `json:"productId"`
	SKU       string `json:"sku"`
	Name      string `json:"name"`
}

// CreateProduct godoc
// @Summary Create a new product
// @Description Create a new product with the provided details
// @Tags products
// @Accept json
// @Produce json
// @Param product body requests.ProductCreateRequest true "Product creation request"
// @Security BearerAuth
// @Success 201 {object} domain.Product
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products [post]
func (h *ProductHandler) CreateProduct(c *gin.Context) {
	var req requests.ProductCreateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	var subCategoryID *uint
	if req.SubCategoryID != nil && *req.SubCategoryID > 0 {
		var sub domain.SubCategory
		if err := h.db.First(&sub, *req.SubCategoryID).Error; err != nil {
			c.Error(appErrors.NewAppError("Invalid sub-category ID", http.StatusBadRequest, err))
			return
		}
		sid := *req.SubCategoryID
		subCategoryID = &sid
	}

	var baseUnitID *uint
	if req.BaseUnitID != nil && *req.BaseUnitID > 0 {
		var unit domain.Unit
		if err := h.db.First(&unit, *req.BaseUnitID).Error; err != nil {
			c.Error(appErrors.NewAppError("Invalid base unit ID", http.StatusBadRequest, err))
			return
		}
		uid := *req.BaseUnitID
		baseUnitID = &uid
	}

	var taxClassID *uint
	if req.TaxClassID != nil && *req.TaxClassID > 0 {
		var tc domain.TaxClass
		if err := h.db.First(&tc, *req.TaxClassID).Error; err != nil {
			c.Error(appErrors.NewAppError("Invalid tax class ID", http.StatusBadRequest, err))
			return
		}
		tid := *req.TaxClassID
		taxClassID = &tid
	}

	allowFractional := false
	if req.AllowFractional != nil {
		allowFractional = *req.AllowFractional
	}

	status := req.Status
	if status == "" {
		status = "Active"
	}

	product := domain.Product{
		SKU:             req.SKU,
		Name:            req.Name,
		Description:     req.Description,
		CategoryID:      req.CategoryID,
		SubCategoryID:   subCategoryID,
		SupplierID:      req.SupplierID,
		Brand:           req.Brand,
		PurchasePrice:   req.PurchasePrice,
		SellingPrice:    req.SellingPrice,
		BarcodeUPC:      req.BarcodeUPC,
		ImageURLs:       req.ImageURLs,
		Status:          status,
		LocationID:      req.LocationID,
		BaseUnitID:      baseUnitID,
		AllowFractional: allowFractional,
		TaxClassID:      taxClassID,
		SerialTracking:  "none",
	}
	applyWarrantyPolicy(&product, req.WarrantyDays, req.WarrantyType, req.WarrantyProvider, req.WarrantyTerms, req.SerialTracking)

	if err := h.productRepo.CreateProduct(&product); err != nil {
		// Check for unique constraint violation (e.g., SKU, BarcodeUPC)
		if strings.Contains(err.Error(), "duplicate key value violates unique constraint") {
			c.Error(appErrors.NewAppError("Product with this SKU or BarcodeUPC already exists", http.StatusConflict, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to create product", http.StatusInternalServerError, err))
		return
	}

	// Optional Opening Stock: atomically post an initial FIFO batch so the new product is immediately sellable.
	if req.OpeningStock != nil && req.OpeningStock.Quantity > 0 {
		locID := product.LocationID
		if req.OpeningStock.LocationID != nil && *req.OpeningStock.LocationID > 0 {
			locID = *req.OpeningStock.LocationID
		}
		unitCost := product.PurchasePrice
		if req.OpeningStock.UnitCost != nil && *req.OpeningStock.UnitCost >= 0 {
			unitCost = *req.OpeningStock.UnitCost
		}
		batchNum := strings.TrimSpace(req.OpeningStock.BatchNumber)
		if batchNum == "" {
			batchNum = fmt.Sprintf("OPEN-%s-%s", strings.ToUpper(product.SKU), time.Now().Format("20060102"))
			if len(batchNum) > 64 {
				batchNum = batchNum[:64]
			}
		}
		var expiry *time.Time
		if rawExp := strings.TrimSpace(req.OpeningStock.ExpiryDate); rawExp != "" {
			if parsed, perr := time.Parse("2006-01-02", rawExp); perr == nil {
				expiry = &parsed
			}
		}
		remVal := decimal.NewFromFloat(req.OpeningStock.Quantity).Mul(decimal.NewFromFloat(unitCost)).Round(4)
		var supID *uint
		if product.SupplierID > 0 {
			sid := product.SupplierID
			supID = &sid
		}
		batch := domain.Batch{
			ProductID:        product.ID,
			LocationID:       locID,
			BatchNumber:      batchNum,
			Quantity:         req.OpeningStock.Quantity,
			UnitCost:         unitCost,
			ReceivedUnitCost: unitCost,
			RemainingValue:   &remVal,
			ExpiryDate:       expiry,
			SupplierID:       supID,
		}
		if bErr := h.db.Create(&batch).Error; bErr != nil {
			logrus.WithError(bErr).WithField("product_id", product.ID).Warn("Failed to post opening stock batch")
		} else {
			product.OnHand = req.OpeningStock.Quantity
			product.BatchCount = 1
			var adjustedBy uint
			if uidVal, exists := c.Get("userID"); exists {
				if uid, ok := uidVal.(uint); ok {
					adjustedBy = uid
				}
			}
			adj := domain.StockAdjustment{
				ProductID:      product.ID,
				LocationID:     locID,
				Type:           "STOCK_IN",
				Quantity:       req.OpeningStock.Quantity,
				ReasonCode:     "OPENING_STOCK",
				Notes:          fmt.Sprintf("Opening stock batch %s posted on product creation", batchNum),
				AdjustedBy:     adjustedBy,
				AdjustedAt:     time.Now(),
				UnitCost:         unitCost,
				PreviousQuantity: 0,
				NewQuantity:      req.OpeningStock.Quantity,
			}
			if aErr := h.db.Create(&adj).Error; aErr != nil {
				logrus.WithError(aErr).WithField("product_id", product.ID).Warn("Failed to record opening stock adjustment")
			}
		}
	}

	// Invalidate relevant caches
	repository.DeleteCache(fmt.Sprintf("product:%d", product.ID))
	repository.DeleteCachePattern("products:*")
	repository.DeleteCachePattern("pos:products:*")

	// Publish ProductCreatedEvent
	payload := ProductEventPayload{
		ProductID: product.ID,
		SKU:       product.SKU,
		Name:      product.Name,
	}
	if err := message_broker.Publish(c.Request.Context(), message_broker.ExchangeName, message_broker.RoutingProductCreated, payload); err != nil {
		logrus.Errorf("Failed to publish product created event: %v", err)
	}

	c.JSON(http.StatusCreated, product)
}

// ListProducts godoc
// @Summary Get a list of products
// @Description Get a paginated, searchable, and filterable list of products
// @Tags products
// @Accept json
// @Produce json
// @Param page query int false "Page number" default(1)
// @Param limit query int false "Number of items per page" default(10)
// @Param search query string false "Search term for Product Name, SKU, or Barcode"
// @Param category query int false "Filter by Category ID"
// @Param supplier query int false "Filter by Supplier ID"
// @Param status query string false "Filter by Status (Active, Archived, Discontinued)"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{} "List of products"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products [get]
func (h *ProductHandler) ListProducts(c *gin.Context) {
	var products []domain.Product
	db := h.db.Preload("Category").Preload("SubCategory").Preload("Supplier").Preload("Location").Preload("BaseUnit.Dimension").Preload("TaxClass")

	// Pagination
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 10
	}
	offset := (page - 1) * limit

	// Search
	if search := strings.TrimSpace(c.Query("search")); search != "" {
		like := "%" + strings.ToLower(search) + "%"
		db = db.Where("LOWER(name) LIKE ? OR LOWER(sku) LIKE ? OR LOWER(barcode_upc) LIKE ?", like, like, like)
	}

	// Column & faceted filters (server-side)
	if sku := strings.TrimSpace(c.Query("sku")); sku != "" {
		db = applyTextLikeFilter(db, "sku", sku)
	}
	if name := strings.TrimSpace(c.Query("name")); name != "" {
		db = applyTextLikeFilter(db, "name", name)
	}
	if sellingPrice := strings.TrimSpace(c.Query("sellingPrice")); sellingPrice != "" {
		db = applyNumericFilter(db, "selling_price", sellingPrice)
	}
	if purchasePrice := strings.TrimSpace(c.Query("purchasePrice")); purchasePrice != "" {
		db = applyNumericFilter(db, "purchase_price", purchasePrice)
	}
	if categoryID := c.Query("category"); categoryID != "" {
		db = db.Where("category_id = ?", categoryID)
	}
	if supplierID := c.Query("supplier"); supplierID != "" {
		db = db.Where("supplier_id = ?", supplierID)
	}
	if status := strings.TrimSpace(c.Query("status")); status != "" {
		db = db.Where("LOWER(status) = ?", strings.ToLower(status))
	}
	if locationID := c.Query("location"); locationID != "" {
		db = db.Where("location_id = ?", locationID)
	}
	stockStatus := strings.ToLower(strings.TrimSpace(c.Query("stock_status")))
	if stockStatus != "" {
		onHandExpr := "COALESCE((SELECT SUM(b.quantity) FROM batches b WHERE b.product_id = products.id AND b.deleted_at IS NULL), 0)"
		switch stockStatus {
		case "out_of_stock":
			db = db.Where(onHandExpr + " <= 0")
		case "low_stock":
			db = db.Where(onHandExpr + " > 0 AND " + onHandExpr + " <= 10")
		case "in_stock":
			db = db.Where(onHandExpr + " > 0")
		}
	}

	orderClause := parseGridSort(c, map[string]string{
		"sku":            "sku",
		"name":           "name",
		"sellingprice":   "selling_price",
		"selling_price":  "selling_price",
		"purchaseprice":  "purchase_price",
		"purchase_price": "purchase_price",
		"status":         "status",
		"createdat":      "created_at",
		"created_at":     "created_at",
	}, "id DESC")

	cacheKey := fmt.Sprintf("products:page:%d:limit:%d:search:%s:sku:%s:name:%s:sp:%s:pp:%s:category:%s:supplier:%s:status:%s:location:%s:stock:%s:order:%s",
		page, limit, c.Query("search"), c.Query("sku"), c.Query("name"), c.Query("sellingPrice"), c.Query("purchasePrice"),
		c.Query("category"), c.Query("supplier"), c.Query("status"), c.Query("location"), stockStatus, orderClause)

	// Try to get from cache first
	if cachedProducts, err := repository.GetCache(cacheKey); err == nil && cachedProducts != "" {
		var cachedResponse gin.H
		if err := json.Unmarshal([]byte(cachedProducts), &cachedResponse); err == nil {
			c.JSON(http.StatusOK, cachedResponse)
			return
		}
		logrus.Errorf("Failed to unmarshal cached products for key %s: %v", cacheKey, err)
	}

	// Count with filters applied (GORM safely ignores Preloads for Count)
	var total int64
	if err := db.Model(&domain.Product{}).Count(&total).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to count products", http.StatusInternalServerError, err))
		return
	}

	if err := db.Order(orderClause).Limit(limit).Offset(offset).Find(&products).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch products", http.StatusInternalServerError, err))
		return
	}

	// Hydrate live OnHand & BatchCount in a single aggregated query.
	h.hydrateProductStock(products)

	response := gin.H{
		"products":     products,
		"totalItems":   total,
		"currentPage":  page,
		"totalPages":   (total + int64(limit) - 1) / int64(limit),
		"itemsPerPage": limit,
	}

	// Set to cache
	if responseJSON, err := json.Marshal(response); err == nil {
		repository.SetCache(cacheKey, responseJSON, time.Minute*5) // Cache for 5 minutes
	} else {
		logrus.Errorf("Failed to marshal products response for cache key %s: %v", cacheKey, err)
	}

	c.JSON(http.StatusOK, response)
}

// GetProduct godoc
// @Summary Get a product by ID
// @Description Get a single product by its ID
// @Tags products
// @Accept json
// @Produce json
// @Param id path int true "Product ID"
// @Security BearerAuth
// @Success 200 {object} domain.Product
// @Failure 404 {object} map[string]interface{} "Product not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products/{id} [get]
func (h *ProductHandler) GetProduct(c *gin.Context) {
	id := c.Param("productId")
	var product domain.Product
	cacheKey := fmt.Sprintf("product:%s", id)

	// Try to get from cache first
	if cachedProduct, err := repository.GetCache(cacheKey); err == nil && cachedProduct != "" {
		if err := json.Unmarshal([]byte(cachedProduct), &product); err == nil {
			c.JSON(http.StatusOK, product)
			return
		}
		logrus.Errorf("Failed to unmarshal cached product for key %s: %v", cacheKey, err)
	}

	if err := h.db.Preload("Category").Preload("SubCategory").Preload("Supplier").Preload("Location").Preload("BaseUnit.Dimension").Preload("ProductUnits.Unit").Preload("TaxClass").First(&product, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch product", http.StatusInternalServerError, err))
		return
	}

	single := []domain.Product{product}
	h.hydrateProductStock(single)
	product = single[0]

	// Set to cache
	if productJSON, err := json.Marshal(product); err == nil {
		repository.SetCache(cacheKey, productJSON, time.Minute*10) // Cache for 10 minutes
	} else {
		logrus.Errorf("Failed to marshal product for cache key %s: %v", cacheKey, err)
	}

	c.JSON(http.StatusOK, product)
}

// GetProductBySKU godoc
// @Summary Get a product by SKU
// @Description Get a single product by its SKU
// @Tags products
// @Accept json
// @Produce json
// @Param sku path string true "Product SKU"
// @Security BearerAuth
// @Success 200 {object} domain.Product
// @Failure 404 {object} map[string]interface{} "Product not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products/sku/{sku} [get]
func (h *ProductHandler) GetProductBySKU(c *gin.Context) {
	sku := c.Param("sku")
	product, err := h.productRepo.GetProductBySKU(sku)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch product", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, product)
}

// GetProductByBarcode godoc
// @Summary Get a product by Barcode
// @Description Get a single product by its Barcode
// @Tags products
// @Accept json
// @Produce json
// @Param barcode path string true "Product Barcode"
// @Security BearerAuth
// @Success 200 {object} domain.Product
// @Failure 404 {object} map[string]interface{} "Product not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products/barcode/{barcode} [get]
func (h *ProductHandler) GetProductByBarcode(c *gin.Context) {
	barcode := c.Param("barcode")
	product, err := h.productRepo.GetProductByBarcode(barcode)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch product", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, product)
}

// UpdateProduct godoc
// @Summary Update an existing product
// @Description Update an existing product with the provided details
// @Tags products
// @Accept json
// @Produce json
// @Param id path int true "Product ID"
// @Param product body requests.ProductUpdateRequest true "Product update request"
// @Security BearerAuth
// @Success 200 {object} domain.Product
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 404 {object} map[string]interface{} "Product not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products/{id} [put]
func (h *ProductHandler) UpdateProduct(c *gin.Context) {
	id := c.Param("productId")
	var req requests.ProductUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	// Find the product first
	var product domain.Product
	if err := h.db.First(&product, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch product for update", http.StatusInternalServerError, err))
		return
	}

	if req.SubCategoryID != nil && *req.SubCategoryID > 0 {
		var sub domain.SubCategory
		if err := h.db.First(&sub, *req.SubCategoryID).Error; err != nil {
			c.Error(appErrors.NewAppError("Invalid sub-category ID", http.StatusBadRequest, err))
			return
		}
	}
	if req.BaseUnitID != nil && *req.BaseUnitID > 0 {
		var unit domain.Unit
		if err := h.db.First(&unit, *req.BaseUnitID).Error; err != nil {
			c.Error(appErrors.NewAppError("Invalid base unit ID", http.StatusBadRequest, err))
			return
		}
	}
	if req.TaxClassID != nil && *req.TaxClassID > 0 {
		var tc domain.TaxClass
		if err := h.db.First(&tc, *req.TaxClassID).Error; err != nil {
			c.Error(appErrors.NewAppError("Invalid tax class ID", http.StatusBadRequest, err))
			return
		}
	}

	// Build updates safely (supporting both full edits and partial field updates like inline price edits).
	updates := map[string]interface{}{}
	if req.Name != "" {
		updates["Name"] = req.Name
	}
	if req.Description != "" {
		updates["Description"] = req.Description
	}
	if req.CategoryID > 0 {
		updates["CategoryID"] = req.CategoryID
	}
	if req.SupplierID > 0 {
		updates["SupplierID"] = req.SupplierID
	}
	if req.Brand != "" {
		updates["Brand"] = req.Brand
	}
	if req.PurchasePrice > 0 {
		updates["PurchasePrice"] = req.PurchasePrice
	}
	if req.SellingPrice > 0 {
		updates["SellingPrice"] = req.SellingPrice
	}
	if req.BarcodeUPC != "" {
		updates["BarcodeUPC"] = req.BarcodeUPC
	}
	if req.ImageURLs != "" {
		updates["ImageURLs"] = req.ImageURLs
	}
	if req.Status != "" {
		updates["Status"] = req.Status
	}
	if req.LocationID > 0 {
		updates["LocationID"] = req.LocationID
	}
	if req.SubCategoryID != nil {
		if *req.SubCategoryID == 0 {
			updates["sub_category_id"] = nil
		} else {
			updates["sub_category_id"] = *req.SubCategoryID
		}
	}
	if req.WarrantyDays != nil {
		updates["warranty_days"] = *req.WarrantyDays
	}
	if req.WarrantyType != nil {
		updates["warranty_type"] = *req.WarrantyType
	}
	if req.WarrantyProvider != nil {
		updates["warranty_provider"] = *req.WarrantyProvider
	}
	if req.WarrantyTerms != nil {
		updates["warranty_terms"] = *req.WarrantyTerms
	}
	if req.SerialTracking != nil {
		updates["serial_tracking"] = *req.SerialTracking
	}
	if req.BaseUnitID != nil {
		if *req.BaseUnitID == 0 {
			updates["base_unit_id"] = nil
		} else {
			updates["base_unit_id"] = *req.BaseUnitID
		}
	}
	if req.TaxClassID != nil {
		if *req.TaxClassID == 0 {
			updates["tax_class_id"] = nil
		} else {
			updates["tax_class_id"] = *req.TaxClassID
		}
	}
	if req.AllowFractional != nil {
		updates["allow_fractional"] = *req.AllowFractional
	}

	// Update fields using the repository method
	if err := h.productRepo.UpdateProduct(&product, updates); err != nil {
		c.Error(appErrors.NewAppError("Failed to update product", http.StatusInternalServerError, err))
		return
	}

	// Invalidate relevant caches
	repository.DeleteCache(fmt.Sprintf("product:%d", product.ID))
	repository.DeleteCachePattern("products:*")
	repository.DeleteCachePattern("pos:products:*")

	// Publish ProductUpdatedEvent
	payload := ProductEventPayload{
		ProductID: product.ID,
		SKU:       product.SKU,
		Name:      product.Name,
	}
	if err := message_broker.Publish(c.Request.Context(), message_broker.ExchangeName, message_broker.RoutingProductUpdated, payload); err != nil {
		logrus.Errorf("Failed to publish product updated event: %v", err)
	}

	c.JSON(http.StatusOK, product)
}

// DeleteProduct godoc
// @Summary Delete a product
// @Description Delete a product by its ID. Restricted if product has associated sales or stock history.
// @Tags products
// @Accept json
// @Produce json
// @Param id path int true "Product ID"
// @Security BearerAuth
// @Success 204 "No Content"
// @Failure 404 {object} map[string]interface{} "Product not found"
// @Failure 409 {object} map[string]interface{} "Conflict: Product has associated data"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products/{id} [delete]
func (h *ProductHandler) DeleteProduct(c *gin.Context) {
	id := c.Param("productId")
	var product domain.Product
	if err := h.db.First(&product, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch product", http.StatusInternalServerError, err))
		return
	}

	// Check for associated batches
	var batchCount int64
	h.db.Model(&domain.Batch{}).Where("product_id = ?", id).Count(&batchCount)
	if batchCount > 0 {
		c.Error(appErrors.NewAppError("Cannot delete product: associated stock batches exist", http.StatusConflict, nil))
		return
	}

	// Check for associated stock adjustments
	var adjustmentCount int64
	h.db.Model(&domain.StockAdjustment{}).Where("product_id = ?", id).Count(&adjustmentCount)
	if adjustmentCount > 0 {
		c.Error(appErrors.NewAppError("Cannot delete product: associated stock adjustments exist", http.StatusConflict, nil))
		return
	}

	// Use the repository method to delete the product and update the index
	if err := h.productRepo.DeleteProduct(&product); err != nil {
		c.Error(appErrors.NewAppError("Failed to delete product", http.StatusInternalServerError, err))
		return
	}

	// Invalidate relevant caches
	repository.DeleteCache(fmt.Sprintf("product:%d", product.ID))
	repository.DeleteCachePattern("products:*") // Invalidate all product list caches

	// Publish ProductDeletedEvent
	payload := ProductEventPayload{
		ProductID: product.ID,
		SKU:       product.SKU,
		Name:      product.Name,
	}
	if err := message_broker.Publish(c.Request.Context(), message_broker.ExchangeName, message_broker.RoutingProductDeleted, payload); err != nil {
		logrus.Errorf("Failed to publish product deleted event: %v", err)
	}

	c.Status(http.StatusNoContent)
}

// ArchiveProduct godoc
// @Summary Archive a product
// @Description Archive a product by setting its status to 'Archived'
// @Tags products
// @Accept json
// @Produce json
// @Param id path int true "Product ID"
// @Security BearerAuth
// @Success 200 {object} domain.Product
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 404 {object} map[string]interface{} "Product not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /products/{id}/archive [patch]
func (h *ProductHandler) ArchiveProduct(c *gin.Context) {
	id := c.Param("id")
	var req requests.ProductArchiveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	var product domain.Product
	if err := h.db.First(&product, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch product", http.StatusInternalServerError, err))
		return
	}

	if err := h.db.Model(&product).Update("Status", req.Status).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to archive product", http.StatusInternalServerError, err))
		return
	}

	// Invalidate relevant caches
	repository.DeleteCache(fmt.Sprintf("product:%d", product.ID))
	repository.DeleteCachePattern("products:*") // Invalidate all product list caches

	c.JSON(http.StatusOK, product)
}

// applyWarrantyPolicy copies optional warranty/serial fields onto a product.
func applyWarrantyPolicy(p *domain.Product, days *int, typ, provider, terms, serial *string) {
	if days != nil {
		p.WarrantyDays = *days
	}
	if typ != nil {
		p.WarrantyType = *typ
	}
	if provider != nil {
		p.WarrantyProvider = *provider
	}
	if terms != nil {
		p.WarrantyTerms = *terms
	}
	if serial != nil && *serial != "" {
		p.SerialTracking = *serial
	}
}

func (h *ProductHandler) hydrateProductStock(products []domain.Product) {
	if len(products) == 0 || h.db == nil {
		return
	}
	ids := make([]uint, 0, len(products))
	for _, p := range products {
		ids = append(ids, p.ID)
	}
	type stockAgg struct {
		ProductID  uint
		OnHand     float64
		BatchCount int
	}
	var rows []stockAgg
	if err := h.db.Model(&domain.Batch{}).
		Select("product_id, COALESCE(SUM(quantity), 0) AS on_hand, SUM(CASE WHEN quantity > 0 THEN 1 ELSE 0 END) AS batch_count").
		Where("product_id IN ? AND deleted_at IS NULL", ids).
		Group("product_id").
		Scan(&rows).Error; err != nil {
		logrus.WithError(err).Warn("Failed to hydrate product stock totals")
		return
	}
	byID := make(map[uint]stockAgg, len(rows))
	for _, r := range rows {
		byID[r.ProductID] = r
	}
	for i := range products {
		if agg, ok := byID[products[i].ID]; ok {
			products[i].OnHand = agg.OnHand
			products[i].BatchCount = agg.BatchCount
		}
	}
}
