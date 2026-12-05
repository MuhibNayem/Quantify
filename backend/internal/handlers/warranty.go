package handlers

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/services"
	"inventory/backend/internal/units"
)

// CommerceHandler serves warranty, serial, supplier price list and batch
// pricing endpoints.
type CommerceHandler struct {
	DB       *gorm.DB
	Warranty *services.WarrantyService
}

func NewCommerceHandler(db *gorm.DB) *CommerceHandler {
	return &CommerceHandler{DB: db, Warranty: services.NewWarrantyService(db)}
}

func ctxUserID(c *gin.Context) uint {
	id, _ := currentUserID(c)
	return id
}

func uintParam(c *gin.Context, name string) (uint, bool) {
	v, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || v == 0 {
		c.Error(appErrors.NewAppError("Invalid "+name, http.StatusBadRequest, err))
		return 0, false
	}
	return uint(v), true
}

func intQuery(c *gin.Context, key string, def int) int {
	if v, err := strconv.Atoi(c.Query(key)); err == nil {
		return v
	}
	return def
}

// ---------------------------------------------------------------- warranty

// LookupWarranties godoc
// @Summary Find or list warranties
// @Description With q, finds certificates by warranty number, invoice number, serial/IMEI or customer phone. Without q, lists certificates filtered by status (active, expiring, expired, claimed).
// @Tags warranty
// @Produce json
// @Param q query string false "Warranty no., invoice no., serial/IMEI or phone"
// @Param status query string false "active|expiring|expired|claimed"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /warranties [get]
func (h *CommerceHandler) LookupWarranties(c *gin.Context) {
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		ws, err := h.Warranty.Lookup(q, intQuery(c, "limit", 50))
		if err != nil {
			c.Error(appErrors.NewAppError("Warranty lookup failed", http.StatusInternalServerError, err))
			return
		}
		c.JSON(http.StatusOK, gin.H{"warranties": ws, "total": len(ws)})
		return
	}
	ws, total, err := h.Warranty.ListWarranties(c.Query("status"), intQuery(c, "page", 1), intQuery(c, "limit", 25))
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to list warranties", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"warranties": ws, "total": total})
}

// GetWarranty godoc
// @Summary Warranty certificate with its claims
// @Tags warranty
// @Produce json
// @Param id path int true "Warranty ID"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /warranties/{id} [get]
func (h *CommerceHandler) GetWarranty(c *gin.Context) {
	id, ok := uintParam(c, "id")
	if !ok {
		return
	}
	w, claims, err := h.Warranty.Get(id)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"warranty": w, "claims": claims})
}

// ListClaims godoc
// @Summary Warranty claims desk
// @Tags warranty
// @Produce json
// @Param status query string false "open|all|received|diagnosing|sent_to_vendor|in_repair|repaired|replaced|rejected|handed_over|cancelled"
// @Param q query string false "Claim no., serial, vendor ref or issue text"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /warranty-claims [get]
func (h *CommerceHandler) ListClaims(c *gin.Context) {
	claims, total, counts, err := h.Warranty.ListClaims(c.Query("status"), c.Query("q"), intQuery(c, "page", 1), intQuery(c, "limit", 25))
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to list claims", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"claims": claims, "total": total, "counts": counts})
}

// CreateClaim godoc
// @Summary Open a warranty claim
// @Tags warranty
// @Accept json
// @Produce json
// @Param body body services.CreateClaimInput true "Claim"
// @Security BearerAuth
// @Success 201 {object} domain.WarrantyClaim
// @Router /warranty-claims [post]
func (h *CommerceHandler) CreateClaim(c *gin.Context) {
	var in services.CreateClaimInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.Error(appErrors.NewAppError("Invalid claim", http.StatusBadRequest, err))
		return
	}
	claim, err := h.Warranty.CreateClaim(in, ctxUserID(c))
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, claim)
}

// GetClaim godoc
// @Summary Warranty claim with history and next allowed steps
// @Tags warranty
// @Produce json
// @Param id path int true "Claim ID"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /warranty-claims/{id} [get]
func (h *CommerceHandler) GetClaim(c *gin.Context) {
	id, ok := uintParam(c, "id")
	if !ok {
		return
	}
	claim, err := h.Warranty.GetClaim(id)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"claim": claim, "next": services.AllowedClaimTransitions(claim.Status)})
}

// TransitionClaim godoc
// @Summary Move a claim to its next status
// @Description Replaced issues one unit from stock and posts its cost to Warranty Expense (or Vendor Claims Receivable when charged to the vendor). Repaired can record a repair cost paid in cash.
// @Tags warranty
// @Accept json
// @Produce json
// @Param id path int true "Claim ID"
// @Param body body services.TransitionClaimInput true "Transition"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /warranty-claims/{id}/transition [post]
func (h *CommerceHandler) TransitionClaim(c *gin.Context) {
	id, ok := uintParam(c, "id")
	if !ok {
		return
	}
	var in services.TransitionClaimInput
	if err := c.ShouldBindJSON(&in); err != nil {
		c.Error(appErrors.NewAppError("Invalid transition", http.StatusBadRequest, err))
		return
	}
	claim, err := h.Warranty.TransitionClaim(id, in, ctxUserID(c))
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"claim": claim, "next": services.AllowedClaimTransitions(claim.Status)})
}

// ---------------------------------------------------------------- serials

type registerSerialsRequest struct {
	BatchID *uint    `json:"batchId"`
	Serials []string `json:"serials" binding:"required,min=1,max=5000,dive,max=80"`
}

// ListSerials godoc
// @Summary Serial/IMEI numbers of a product
// @Tags warranty
// @Produce json
// @Param productId path int true "Product ID"
// @Param status query string false "in_stock|sold|returned|under_claim|replaced|scrapped"
// @Param q query string false "Serial search"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /products/{productId}/serials [get]
func (h *CommerceHandler) ListSerials(c *gin.Context) {
	pid, ok := uintParam(c, "productId")
	if !ok {
		return
	}
	out, err := h.Warranty.ListSerials(pid, c.Query("status"), c.Query("q"), intQuery(c, "limit", 200))
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to list serials", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"serials": out})
}

// RegisterSerials godoc
// @Summary Add serial/IMEI numbers to stock
// @Tags warranty
// @Accept json
// @Produce json
// @Param productId path int true "Product ID"
// @Param body body registerSerialsRequest true "Serials"
// @Security BearerAuth
// @Success 201 {object} map[string]interface{}
// @Router /products/{productId}/serials [post]
func (h *CommerceHandler) RegisterSerials(c *gin.Context) {
	pid, ok := uintParam(c, "productId")
	if !ok {
		return
	}
	var req registerSerialsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid serials", http.StatusBadRequest, err))
		return
	}
	added, skipped, err := h.Warranty.RegisterSerials(pid, req.BatchID, req.Serials)
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"added": added, "skipped": skipped})
}

// ---------------------------------------------------------- supplier prices

type productSupplierRequest struct {
	SupplierID   uint     `json:"supplierId" binding:"required"`
	SupplierSKU  string   `json:"supplierSku" binding:"max=80"`
	UnitID       *uint    `json:"unitId"`
	UnitFactor   *float64 `json:"unitFactor" binding:"omitempty,gt=0"`
	Price        float64  `json:"price" binding:"gte=0"`
	MinOrderQty  float64  `json:"minOrderQty" binding:"gte=0"`
	LeadTimeDays int      `json:"leadTimeDays" binding:"gte=0,lte=365"`
	IsPreferred  bool     `json:"isPreferred"`
	Notes        string   `json:"notes" binding:"max=1000"`
}

type supplierOffer struct {
	domain.ProductSupplier
	SupplierName  string   `json:"SupplierName"`
	UnitName      string   `json:"UnitName"`
	BaseUnitPrice float64  `json:"BaseUnitPrice"` // price ÷ unit factor, for like-for-like comparison
	IsCheapest    bool     `json:"IsCheapest"`
	IsFastest     bool     `json:"IsFastest"`
	PriceChange   *float64 `json:"PriceChange,omitempty"` // last purchase vs list price, %
}

// ListProductSuppliers godoc
// @Summary Supplier price list for a product, compared like-for-like
// @Tags suppliers
// @Produce json
// @Param productId path int true "Product ID"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /products/{productId}/suppliers [get]
func (h *CommerceHandler) ListProductSuppliers(c *gin.Context) {
	pid, ok := uintParam(c, "productId")
	if !ok {
		return
	}
	var rows []domain.ProductSupplier
	if err := h.DB.Preload("Supplier").Preload("Unit").Where("product_id = ?", pid).
		Order("is_preferred DESC, price ASC").Find(&rows).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to load supplier prices", http.StatusInternalServerError, err))
		return
	}
	out := make([]supplierOffer, 0, len(rows))
	minPrice, minLead := -1.0, -1
	for _, r := range rows {
		f := r.UnitFactor
		if f <= 0 {
			f = 1
		}
		o := supplierOffer{ProductSupplier: r, SupplierName: r.Supplier.Name, BaseUnitPrice: units.RoundPrice(units.Dec(r.Price / f)).InexactFloat64()}
		if r.Unit != nil {
			o.UnitName = r.Unit.Name
		}
		if r.LastPurchasePrice != nil && r.Price > 0 {
			pc := (*r.LastPurchasePrice - r.Price) / r.Price * 100
			o.PriceChange = &pc
		}
		if o.BaseUnitPrice > 0 && (minPrice < 0 || o.BaseUnitPrice < minPrice) {
			minPrice = o.BaseUnitPrice
		}
		if r.LeadTimeDays > 0 && (minLead < 0 || r.LeadTimeDays < minLead) {
			minLead = r.LeadTimeDays
		}
		o.ProductSupplier.Supplier = domain.Supplier{}
		out = append(out, o)
	}
	for i := range out {
		out[i].IsCheapest = minPrice > 0 && out[i].BaseUnitPrice == minPrice
		out[i].IsFastest = minLead > 0 && out[i].LeadTimeDays == minLead
	}
	c.JSON(http.StatusOK, gin.H{"suppliers": out})
}

func (h *CommerceHandler) applySupplierRequest(tx *gorm.DB, ps *domain.ProductSupplier, req productSupplierRequest) error {
	var sup domain.Supplier
	if err := tx.First(&sup, req.SupplierID).Error; err != nil {
		return appErrors.NewAppError("Supplier not found", http.StatusBadRequest, err)
	}
	factor := 1.0
	if req.UnitID != nil && *req.UnitID != 0 {
		var pu domain.ProductUnit
		if err := tx.Where("product_id = ? AND unit_id = ?", ps.ProductID, *req.UnitID).First(&pu).Error; err == nil && pu.Factor > 0 {
			factor = pu.Factor
		}
	} else {
		req.UnitID = nil
	}
	if req.UnitFactor != nil {
		factor = *req.UnitFactor
	}
	ps.SupplierID = req.SupplierID
	ps.SupplierSKU = strings.TrimSpace(req.SupplierSKU)
	ps.UnitID = req.UnitID
	ps.UnitFactor = factor
	ps.Price = req.Price
	ps.MinOrderQty = req.MinOrderQty
	ps.LeadTimeDays = req.LeadTimeDays
	ps.IsPreferred = req.IsPreferred
	ps.Notes = strings.TrimSpace(req.Notes)
	if req.IsPreferred {
		q := tx.Model(&domain.ProductSupplier{}).Where("product_id = ?", ps.ProductID)
		if ps.ID != 0 {
			q = q.Where("id <> ?", ps.ID)
		}
		if err := q.Update("is_preferred", false).Error; err != nil {
			return err
		}
		// The preferred supplier becomes the product's default supplier.
		if err := tx.Model(&domain.Product{}).Where("id = ?", ps.ProductID).Update("supplier_id", req.SupplierID).Error; err != nil {
			return err
		}
	}
	return nil
}

// CreateProductSupplier godoc
// @Summary Add a supplier price to a product
// @Tags suppliers
// @Accept json
// @Produce json
// @Param productId path int true "Product ID"
// @Param body body productSupplierRequest true "Supplier price"
// @Security BearerAuth
// @Success 201 {object} domain.ProductSupplier
// @Router /products/{productId}/suppliers [post]
func (h *CommerceHandler) CreateProductSupplier(c *gin.Context) {
	pid, ok := uintParam(c, "productId")
	if !ok {
		return
	}
	var req productSupplierRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid supplier price", http.StatusBadRequest, err))
		return
	}
	ps := domain.ProductSupplier{ProductID: pid}
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := h.applySupplierRequest(tx, &ps, req); err != nil {
			return err
		}
		var dup int64
		q := tx.Model(&domain.ProductSupplier{}).Where("product_id = ? AND supplier_id = ?", pid, req.SupplierID)
		if ps.UnitID != nil {
			q = q.Where("unit_id = ?", *ps.UnitID)
		} else {
			q = q.Where("unit_id IS NULL")
		}
		q.Count(&dup)
		if dup > 0 {
			return appErrors.NewAppError("This supplier already has a price for that unit — edit it instead", http.StatusConflict, nil)
		}
		return tx.Create(&ps).Error
	})
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, ps)
}

// UpdateProductSupplier godoc
// @Summary Edit a supplier price
// @Tags suppliers
// @Accept json
// @Produce json
// @Param id path int true "Product supplier ID"
// @Param body body productSupplierRequest true "Supplier price"
// @Security BearerAuth
// @Success 200 {object} domain.ProductSupplier
// @Router /product-suppliers/{id} [put]
func (h *CommerceHandler) UpdateProductSupplier(c *gin.Context) {
	id, ok := uintParam(c, "id")
	if !ok {
		return
	}
	var req productSupplierRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid supplier price", http.StatusBadRequest, err))
		return
	}
	var ps domain.ProductSupplier
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&ps, id).Error; err != nil {
			return appErrors.NewAppError("Supplier price not found", http.StatusNotFound, err)
		}
		if err := h.applySupplierRequest(tx, &ps, req); err != nil {
			return err
		}
		return tx.Omit("Product", "Supplier", "Unit").Save(&ps).Error
	})
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, ps)
}

// DeleteProductSupplier godoc
// @Summary Remove a supplier price
// @Tags suppliers
// @Param id path int true "Product supplier ID"
// @Security BearerAuth
// @Success 204
// @Router /product-suppliers/{id} [delete]
func (h *CommerceHandler) DeleteProductSupplier(c *gin.Context) {
	id, ok := uintParam(c, "id")
	if !ok {
		return
	}
	if err := h.DB.Delete(&domain.ProductSupplier{}, id).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to remove supplier price", http.StatusInternalServerError, err))
		return
	}
	c.Status(http.StatusNoContent)
}

// ------------------------------------------------------------ batch pricing

type batchPricingRequest struct {
	// Per base unit. null clears the batch price (falls back to catalog).
	SellingPrice *float64 `json:"sellingPrice" binding:"omitempty,gte=0"`
	MRP          *float64 `json:"mrp" binding:"omitempty,gte=0"`
	// ApplyToCatalog also updates the product's catalog selling price.
	ApplyToCatalog bool `json:"applyToCatalog"`
}

// UpdateBatchPricing godoc
// @Summary Reprice one batch (shelf price and MRP)
// @Description Changes only the selling price of the stock in this batch. Cost and inventory value are untouched, so the books need no adjustment; the new price applies to sales from now on.
// @Tags stock
// @Accept json
// @Produce json
// @Param batchId path int true "Batch ID"
// @Param body body batchPricingRequest true "Prices per base unit"
// @Security BearerAuth
// @Success 200 {object} domain.Batch
// @Router /batches/{batchId}/pricing [patch]
func (h *CommerceHandler) UpdateBatchPricing(c *gin.Context) {
	id, ok := uintParam(c, "batchId")
	if !ok {
		return
	}
	var req batchPricingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid pricing", http.StatusBadRequest, err))
		return
	}
	if req.SellingPrice != nil && req.MRP != nil && *req.MRP > 0 && *req.SellingPrice > *req.MRP {
		c.Error(appErrors.NewAppError("Selling price cannot be above MRP", http.StatusBadRequest, nil))
		return
	}
	var b domain.Batch
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&b, id).Error; err != nil {
			return appErrors.NewAppError("Batch not found", http.StatusNotFound, err)
		}
		updates := map[string]interface{}{"selling_price": nil, "mrp": nil}
		if req.SellingPrice != nil && *req.SellingPrice > 0 {
			updates["selling_price"] = *req.SellingPrice
		}
		if req.MRP != nil && *req.MRP > 0 {
			updates["mrp"] = *req.MRP
		}
		if err := tx.Model(&b).Updates(updates).Error; err != nil {
			return err
		}
		if req.ApplyToCatalog && req.SellingPrice != nil && *req.SellingPrice > 0 {
			if err := tx.Model(&domain.Product{}).Where("id = ?", b.ProductID).Update("selling_price", *req.SellingPrice).Error; err != nil {
				return err
			}
		}
		return tx.First(&b, id).Error
	})
	if err != nil {
		c.Error(err)
		return
	}
	c.JSON(http.StatusOK, b)
}

type posBatch struct {
	ID           uint       `json:"id"`
	BatchNumber  string     `json:"batchNumber"`
	Quantity     float64    `json:"quantity"`
	ExpiryDate   *time.Time `json:"expiryDate"`
	ReceivedAt   time.Time  `json:"receivedAt"`
	SellingPrice float64    `json:"sellingPrice"` // effective, per base unit
	HasOwnPrice  bool       `json:"hasOwnPrice"`
	MRP          *float64   `json:"mrp"`
	LocationID   uint       `json:"locationId"`
	Location     string     `json:"location"`
	UnitCost     float64    `json:"unitCost,omitempty"`
}

// ListSellableBatches godoc
// @Summary Batches a cashier can sell from, in issue order
// @Description Open batches of a product in the order stock leaves the shelf under the configured costing method, with each batch's effective selling price and MRP, for the POS batch picker and price preview.
// @Tags sales
// @Produce json
// @Param productId path int true "Product ID"
// @Param locationId query int false "Register location"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /sales/products/{productId}/batches [get]
func (h *CommerceHandler) ListSellableBatches(c *gin.Context) {
	pid, ok := uintParam(c, "productId")
	if !ok {
		return
	}
	var product domain.Product
	if err := h.DB.First(&product, pid).Error; err != nil {
		c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
		return
	}
	q := h.DB.Preload("Location").Where("product_id = ? AND quantity > 0", pid)
	if lid, err := strconv.ParseUint(c.Query("locationId"), 10, 64); err == nil && lid > 0 {
		var n int64
		h.DB.Model(&domain.Batch{}).Where("product_id = ? AND quantity > 0 AND location_id = ?", pid, lid).Count(&n)
		if n > 0 {
			q = q.Where("location_id = ?", lid)
		}
	}
	var batches []domain.Batch
	if err := q.Find(&batches).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to load batches", http.StatusInternalServerError, err))
		return
	}
	ptrs := make([]*domain.Batch, len(batches))
	for i := range batches {
		ptrs[i] = &batches[i]
	}
	method := services.NormalizeCostingMethod(settingValue(h.DB, "inventory_costing_method", services.CostingFEFO))
	services.OrderBatchesForIssue(ptrs, method)
	showCost := false
	if uid := ctxUserID(c); uid != 0 {
		showCost = h.userCan(uid, "reports.financial")
	}
	out := make([]posBatch, 0, len(ptrs))
	for _, b := range ptrs {
		pb := posBatch{
			ID: b.ID, BatchNumber: b.BatchNumber, Quantity: b.Quantity, ExpiryDate: b.ExpiryDate, ReceivedAt: b.CreatedAt,
			SellingPrice: services.BatchBasePrice(b, product).InexactFloat64(),
			HasOwnPrice:  b.SellingPrice != nil && *b.SellingPrice > 0,
			MRP:          b.MRP, LocationID: b.LocationID, Location: b.Location.Name,
		}
		if showCost {
			pb.UnitCost = b.UnitCost
		}
		out = append(out, pb)
	}
	c.JSON(http.StatusOK, gin.H{
		"batches":       out,
		"costingMethod": method,
		"pricingMode":   services.NormalizeBatchPricingMode(settingValue(h.DB, "batch_pricing_mode", services.BatchPricingCatalog)),
		"enforceMRP":    settingValue(h.DB, "batch_price_enforce_mrp", "true") != "false",
		"catalogPrice":  product.SellingPrice,
	})
}

func (h *CommerceHandler) userCan(userID uint, perm string) bool {
	var user domain.User
	if err := h.DB.Preload("Role.Permissions").First(&user, userID).Error; err != nil {
		return false
	}
	if user.Role.Name == "Admin" {
		return true
	}
	for _, p := range user.Role.Permissions {
		if p.Name == perm {
			return true
		}
	}
	return false
}

func settingValue(db *gorm.DB, key, def string) string {
	var st domain.SystemSetting
	if err := db.Where("key = ?", key).First(&st).Error; err != nil || strings.TrimSpace(st.Value) == "" {
		return def
	}
	return strings.TrimSpace(st.Value)
}

// PoolWeightedAverage godoc
// @Summary Re-value all stock at weighted-average cost
// @Description Run once after switching the costing method to WAC. Inventory value (GL 1200) is unchanged; only how it is spread across batches changes.
// @Tags stock
// @Produce json
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /inventory/costing/pool [post]
func (h *CommerceHandler) PoolWeightedAverage(c *gin.Context) {
	if services.NormalizeCostingMethod(settingValue(h.DB, "inventory_costing_method", services.CostingFEFO)) != services.CostingWAC {
		c.Error(appErrors.NewAppError("Switch the costing method to weighted average first", http.StatusConflict, nil))
		return
	}
	n, err := services.PoolAllProductsWAC(h.DB)
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to pool costs", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"products": n})
}
