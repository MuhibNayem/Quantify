package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/services"
	"inventory/backend/internal/units"
)

type PricingHandler struct {
	DB       *gorm.DB
	Pricing  *services.PricingService
	Settings services.SettingsService
}

func NewPricingHandler(db *gorm.DB, pricing *services.PricingService, settings services.SettingsService) *PricingHandler {
	return &PricingHandler{DB: db, Pricing: pricing, Settings: settings}
}

type priceBookRequest struct {
	Code        string     `json:"code" binding:"required"`
	Name        string     `json:"name" binding:"required"`
	Description string     `json:"description"`
	Currency    string     `json:"currency"`
	Priority    int        `json:"priority"`
	IsActive    *bool      `json:"isActive"`
	ValidFrom   *time.Time `json:"validFrom"`
	ValidTo     *time.Time `json:"validTo"`
}

type priceRuleRequest struct {
	ProductID     *uint      `json:"productId"`
	CategoryID    *uint      `json:"categoryId"`
	SubCategoryID *uint      `json:"subCategoryId"`
	UnitID        *uint      `json:"unitId"`
	MinQuantity   float64    `json:"minQuantity"`
	MaxQuantity   *float64   `json:"maxQuantity"`
	Price         float64    `json:"price"`
	Priority      int        `json:"priority"`
	IsActive      *bool      `json:"isActive"`
	ValidFrom     *time.Time `json:"validFrom"`
	ValidTo       *time.Time `json:"validTo"`
}

type customerPriceBookRequest struct {
	PriceBookID uint       `json:"priceBookId" binding:"required"`
	Priority    int        `json:"priority"`
	IsActive    *bool      `json:"isActive"`
	ValidFrom   *time.Time `json:"validFrom"`
	ValidTo     *time.Time `json:"validTo"`
}

type customerPriceRequest struct {
	ProductID   uint       `json:"productId" binding:"required"`
	UnitID      *uint      `json:"unitId"`
	MinQuantity float64    `json:"minQuantity"`
	MaxQuantity *float64   `json:"maxQuantity"`
	Price       float64    `json:"price"`
	Priority    int        `json:"priority"`
	IsActive    *bool      `json:"isActive"`
	ValidFrom   *time.Time `json:"validFrom"`
	ValidTo     *time.Time `json:"validTo"`
}

type pricingQuoteItem struct {
	ProductID uint    `json:"productId" binding:"required"`
	Quantity  float64 `json:"quantity" binding:"required,gt=0"`
	UnitID    *uint   `json:"unitId"`
}

type pricingQuoteRequest struct {
	CustomerID *uint              `json:"customerId"`
	Currency   string             `json:"currency"`
	Items      []pricingQuoteItem `json:"items" binding:"required,dive"`
}

type pricingQuoteLine struct {
	ProductID        uint    `json:"productId"`
	UnitID           *uint   `json:"unitId,omitempty"`
	UnitFactor       float64 `json:"unitFactor"`
	Quantity         float64 `json:"quantity"`
	BaseQuantity     float64 `json:"baseQuantity"`
	UnitPrice        float64 `json:"unitPrice"`
	CatalogUnitPrice float64 `json:"catalogUnitPrice"`
	Source           string  `json:"source"`
	Label            string  `json:"label"`
	PromotionID      *uint   `json:"promotionId,omitempty"`
	PromotionName    string  `json:"promotionName,omitempty"`
	PriceBookID      *uint   `json:"priceBookId,omitempty"`
	PriceRuleID      *uint   `json:"priceRuleId,omitempty"`
	CustomerPriceID  *uint   `json:"customerPriceId,omitempty"`
}

func (h *PricingHandler) defaultCurrency() string {
	if h.Settings != nil {
		if v, err := h.Settings.GetSetting("currency_code"); err == nil {
			if code := strings.ToUpper(strings.TrimSpace(v)); len(code) == 3 {
				return code
			}
		}
	}
	return "USD"
}

func (h *PricingHandler) ListPriceBooks(c *gin.Context) {
	var books []domain.PriceBook
	if err := h.DB.Order("priority DESC, id DESC").Find(&books).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to list price books", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"priceBooks": books})
}

func (h *PricingHandler) CreatePriceBook(c *gin.Context) {
	var req priceBookRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid price book", http.StatusBadRequest, err))
		return
	}
	book, err := buildPriceBook(req, h.defaultCurrency())
	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	var existing domain.PriceBook
	if err := h.DB.Where("code = ?", book.Code).First(&existing).Error; err == nil {
		c.Error(appErrors.NewAppError("A price book with this code already exists", http.StatusConflict, nil))
		return
	}
	book.CreatedBy = pricingUserID(c)
	if err := h.DB.Create(book).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to create price book", http.StatusInternalServerError, err))
		return
	}
	h.audit(c, "PRICE_BOOK_CREATE", "PriceBook", book.ID, book)
	c.JSON(http.StatusCreated, book)
}

func (h *PricingHandler) UpdatePriceBook(c *gin.Context) {
	book, ok := h.loadPriceBook(c)
	if !ok {
		return
	}
	var req priceBookRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid price book", http.StatusBadRequest, err))
		return
	}
	updated, err := buildPriceBook(req, h.defaultCurrency())
	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	var dup domain.PriceBook
	if err := h.DB.Where("code = ? AND id <> ?", updated.Code, book.ID).First(&dup).Error; err == nil {
		c.Error(appErrors.NewAppError("A price book with this code already exists", http.StatusConflict, nil))
		return
	}
	book.Code = updated.Code
	book.Name = updated.Name
	book.Description = updated.Description
	book.Currency = updated.Currency
	book.Priority = updated.Priority
	book.IsActive = updated.IsActive
	book.ValidFrom = updated.ValidFrom
	book.ValidTo = updated.ValidTo
	if err := h.DB.Save(book).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to update price book", http.StatusInternalServerError, err))
		return
	}
	h.audit(c, "PRICE_BOOK_UPDATE", "PriceBook", book.ID, book)
	c.JSON(http.StatusOK, book)
}

func (h *PricingHandler) DeletePriceBook(c *gin.Context) {
	book, ok := h.loadPriceBook(c)
	if !ok {
		return
	}
	if err := h.DB.Delete(book).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to delete price book", http.StatusInternalServerError, err))
		return
	}
	h.audit(c, "PRICE_BOOK_DELETE", "PriceBook", book.ID, nil)
	c.Status(http.StatusNoContent)
}

func (h *PricingHandler) ListPriceRules(c *gin.Context) {
	book, ok := h.loadPriceBook(c)
	if !ok {
		return
	}
	var rules []domain.PriceRule
	if err := h.DB.Where("price_book_id = ?", book.ID).Order("priority DESC, min_quantity DESC, id DESC").Find(&rules).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to list price rules", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"rules": rules})
}

func (h *PricingHandler) CreatePriceRule(c *gin.Context) {
	book, ok := h.loadPriceBook(c)
	if !ok {
		return
	}
	var req priceRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid price rule", http.StatusBadRequest, err))
		return
	}
	if err := h.validateRuleTarget(req); err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	rule, err := buildPriceRule(book.ID, req)
	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	rule.CreatedBy = pricingUserID(c)
	if err := h.DB.Create(rule).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to create price rule", http.StatusInternalServerError, err))
		return
	}
	h.audit(c, "PRICE_RULE_CREATE", "PriceRule", rule.ID, rule)
	c.JSON(http.StatusCreated, rule)
}

func (h *PricingHandler) UpdatePriceRule(c *gin.Context) {
	rule, ok := h.loadPriceRule(c)
	if !ok {
		return
	}
	var req priceRuleRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid price rule", http.StatusBadRequest, err))
		return
	}
	if err := h.validateRuleTarget(req); err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	updated, err := buildPriceRule(rule.PriceBookID, req)
	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	rule.ProductID = updated.ProductID
	rule.CategoryID = updated.CategoryID
	rule.SubCategoryID = updated.SubCategoryID
	rule.UnitID = updated.UnitID
	rule.MinQuantity = updated.MinQuantity
	rule.MaxQuantity = updated.MaxQuantity
	rule.Price = updated.Price
	rule.Priority = updated.Priority
	rule.IsActive = updated.IsActive
	rule.ValidFrom = updated.ValidFrom
	rule.ValidTo = updated.ValidTo
	if err := h.DB.Save(rule).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to update price rule", http.StatusInternalServerError, err))
		return
	}
	h.audit(c, "PRICE_RULE_UPDATE", "PriceRule", rule.ID, rule)
	c.JSON(http.StatusOK, rule)
}

func (h *PricingHandler) DeletePriceRule(c *gin.Context) {
	rule, ok := h.loadPriceRule(c)
	if !ok {
		return
	}
	if err := h.DB.Delete(rule).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to delete price rule", http.StatusInternalServerError, err))
		return
	}
	h.audit(c, "PRICE_RULE_DELETE", "PriceRule", rule.ID, nil)
	c.Status(http.StatusNoContent)
}

func (h *PricingHandler) ListCustomerBooks(c *gin.Context) {
	customerID, ok := parseUintParam(c, "customerId")
	if !ok {
		return
	}
	var assignments []domain.CustomerPriceBook
	if err := h.DB.Preload("PriceBook").Where("customer_id = ?", customerID).Order("priority DESC, id DESC").Find(&assignments).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to list customer price books", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"assignments": assignments})
}

func (h *PricingHandler) AssignCustomerBook(c *gin.Context) {
	customerID, ok := parseUintParam(c, "customerId")
	if !ok {
		return
	}
	if !h.userExists(customerID) {
		c.Error(appErrors.NewAppError("Customer not found", http.StatusNotFound, nil))
		return
	}
	var req customerPriceBookRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid customer price book", http.StatusBadRequest, err))
		return
	}
	var book domain.PriceBook
	if err := h.DB.First(&book, req.PriceBookID).Error; err != nil {
		c.Error(appErrors.NewAppError("Price book not found", http.StatusNotFound, err))
		return
	}
	var existingAssign domain.CustomerPriceBook
	if err := h.DB.Where("customer_id = ? AND price_book_id = ?", customerID, req.PriceBookID).First(&existingAssign).Error; err == nil {
		c.Error(appErrors.NewAppError("This price book is already assigned to the customer", http.StatusConflict, nil))
		return
	}
	assignment := &domain.CustomerPriceBook{
		CustomerID:  customerID,
		PriceBookID: req.PriceBookID,
		Priority:    req.Priority,
		IsActive:    boolValue(req.IsActive, true),
		ValidFrom:   req.ValidFrom,
		ValidTo:     req.ValidTo,
		CreatedBy:   pricingUserID(c),
	}
	if err := validateWindow(assignment.ValidFrom, assignment.ValidTo); err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	if err := h.DB.Create(assignment).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to assign customer price book", http.StatusInternalServerError, err))
		return
	}
	h.audit(c, "CUSTOMER_PRICE_BOOK_ASSIGN", "CustomerPriceBook", assignment.ID, assignment)
	c.JSON(http.StatusCreated, assignment)
}

func (h *PricingHandler) DeleteCustomerBook(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var assignment domain.CustomerPriceBook
	if err := h.DB.First(&assignment, id).Error; err != nil {
		c.Error(appErrors.NewAppError("Customer price book assignment not found", http.StatusNotFound, err))
		return
	}
	if err := h.DB.Delete(&assignment).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to delete customer price book", http.StatusInternalServerError, err))
		return
	}
	h.audit(c, "CUSTOMER_PRICE_BOOK_DELETE", "CustomerPriceBook", id, nil)
	c.Status(http.StatusNoContent)
}

func (h *PricingHandler) ListCustomerPrices(c *gin.Context) {
	customerID, ok := parseUintParam(c, "customerId")
	if !ok {
		return
	}
	var prices []domain.CustomerPrice
	if err := h.DB.Where("customer_id = ?", customerID).Order("priority DESC, min_quantity DESC, id DESC").Find(&prices).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to list customer prices", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"prices": prices})
}

func (h *PricingHandler) CreateCustomerPrice(c *gin.Context) {
	customerID, ok := parseUintParam(c, "customerId")
	if !ok {
		return
	}
	if !h.userExists(customerID) {
		c.Error(appErrors.NewAppError("Customer not found", http.StatusNotFound, nil))
		return
	}
	var req customerPriceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid customer price", http.StatusBadRequest, err))
		return
	}
	if !h.productExists(req.ProductID) {
		c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, nil))
		return
	}
	if req.UnitID != nil && !h.unitExists(*req.UnitID) {
		c.Error(appErrors.NewAppError("Unit not found", http.StatusNotFound, nil))
		return
	}
	price, err := buildCustomerPrice(customerID, req)
	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	price.CreatedBy = pricingUserID(c)
	if err := h.DB.Create(price).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to create customer price", http.StatusInternalServerError, err))
		return
	}
	h.audit(c, "CUSTOMER_PRICE_CREATE", "CustomerPrice", price.ID, price)
	c.JSON(http.StatusCreated, price)
}

func (h *PricingHandler) UpdateCustomerPrice(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var price domain.CustomerPrice
	if err := h.DB.First(&price, id).Error; err != nil {
		c.Error(appErrors.NewAppError("Customer price not found", http.StatusNotFound, err))
		return
	}
	var req customerPriceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid customer price", http.StatusBadRequest, err))
		return
	}
	if !h.productExists(req.ProductID) {
		c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, nil))
		return
	}
	if req.UnitID != nil && !h.unitExists(*req.UnitID) {
		c.Error(appErrors.NewAppError("Unit not found", http.StatusNotFound, nil))
		return
	}
	updated, err := buildCustomerPrice(price.CustomerID, req)
	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	price.ProductID = updated.ProductID
	price.UnitID = updated.UnitID
	price.MinQuantity = updated.MinQuantity
	price.MaxQuantity = updated.MaxQuantity
	price.Price = updated.Price
	price.Priority = updated.Priority
	price.IsActive = updated.IsActive
	price.ValidFrom = updated.ValidFrom
	price.ValidTo = updated.ValidTo
	if err := h.DB.Save(&price).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to update customer price", http.StatusInternalServerError, err))
		return
	}
	h.audit(c, "CUSTOMER_PRICE_UPDATE", "CustomerPrice", price.ID, price)
	c.JSON(http.StatusOK, &price)
}

func (h *PricingHandler) DeleteCustomerPrice(c *gin.Context) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return
	}
	var price domain.CustomerPrice
	if err := h.DB.First(&price, id).Error; err != nil {
		c.Error(appErrors.NewAppError("Customer price not found", http.StatusNotFound, err))
		return
	}
	if err := h.DB.Delete(&price).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to delete customer price", http.StatusInternalServerError, err))
		return
	}
	h.audit(c, "CUSTOMER_PRICE_DELETE", "CustomerPrice", id, nil)
	c.Status(http.StatusNoContent)
}

// ListBookCustomers returns all customer assignments for a specific price book.
func (h *PricingHandler) ListBookCustomers(c *gin.Context) {
	book, ok := h.loadPriceBook(c)
	if !ok {
		return
	}
	var assignments []domain.CustomerPriceBook
	if err := h.DB.Preload("Customer").
		Where("price_book_id = ?", book.ID).
		Order("priority DESC, id DESC").
		Find(&assignments).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to list assigned customers", http.StatusInternalServerError, err))
		return
	}
	type bookCustomerDTO struct {
		ID               uint       `json:"ID"`
		CustomerID       uint       `json:"CustomerID"`
		PriceBookID      uint       `json:"PriceBookID"`
		Priority         int        `json:"Priority"`
		IsActive         bool       `json:"IsActive"`
		ValidFrom        *time.Time `json:"ValidFrom"`
		ValidTo          *time.Time `json:"ValidTo"`
		CustomerName     string     `json:"CustomerName"`
		CustomerUsername string     `json:"CustomerUsername"`
		CustomerPhone    string     `json:"CustomerPhone"`
		CustomerEmail    string     `json:"CustomerEmail"`
	}
	out := make([]bookCustomerDTO, 0, len(assignments))
	for _, a := range assignments {
		fullName := strings.TrimSpace(a.Customer.FirstName + " " + a.Customer.LastName)
		if fullName == "" {
			fullName = a.Customer.Username
		}
		out = append(out, bookCustomerDTO{
			ID:               a.ID,
			CustomerID:       a.CustomerID,
			PriceBookID:      a.PriceBookID,
			Priority:         a.Priority,
			IsActive:         a.IsActive,
			ValidFrom:        a.ValidFrom,
			ValidTo:          a.ValidTo,
			CustomerName:     fullName,
			CustomerUsername: a.Customer.Username,
			CustomerPhone:    a.Customer.PhoneNumber,
			CustomerEmail:    a.Customer.Email,
		})
	}
	c.JSON(http.StatusOK, gin.H{"assignments": out})
}

// ListAllCustomerPrices returns direct negotiated customer prices across all
// customers (or filtered by ?customerId=), enriched with safe display metadata.
func (h *PricingHandler) ListAllCustomerPrices(c *gin.Context) {
	q := h.DB.Preload("Customer").Preload("Product.BaseUnit").Preload("Unit").
		Order("updated_at DESC, id DESC")
	if rawCust := strings.TrimSpace(c.Query("customerId")); rawCust != "" {
		cid, err := strconv.ParseUint(rawCust, 10, 64)
		if err != nil || cid == 0 {
			c.Error(appErrors.NewAppError("Invalid customerId", http.StatusBadRequest, nil))
			return
		}
		q = q.Where("customer_id = ?", cid)
	}
	var prices []domain.CustomerPrice
	if err := q.Find(&prices).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to list customer prices", http.StatusInternalServerError, err))
		return
	}
	type customerPriceDTO struct {
		ID               uint       `json:"ID"`
		CustomerID       uint       `json:"CustomerID"`
		CustomerName     string     `json:"CustomerName"`
		CustomerPhone    string     `json:"CustomerPhone"`
		ProductID        uint       `json:"ProductID"`
		ProductName      string     `json:"ProductName"`
		ProductSKU       string     `json:"ProductSKU"`
		CatalogPrice     float64    `json:"CatalogPrice"`
		BaseUnitSymbol   string     `json:"BaseUnitSymbol"`
		UnitID           *uint      `json:"UnitID"`
		UnitName         string     `json:"UnitName"`
		UnitSymbol       string     `json:"UnitSymbol"`
		MinQuantity      float64    `json:"MinQuantity"`
		MaxQuantity      *float64   `json:"MaxQuantity"`
		Price            float64    `json:"Price"`
		Priority         int        `json:"Priority"`
		IsActive         bool       `json:"IsActive"`
		ValidFrom        *time.Time `json:"ValidFrom"`
		ValidTo          *time.Time `json:"ValidTo"`
		UpdatedAt        time.Time  `json:"UpdatedAt"`
	}
	out := make([]customerPriceDTO, 0, len(prices))
	for _, p := range prices {
		fullName := strings.TrimSpace(p.Customer.FirstName + " " + p.Customer.LastName)
		if fullName == "" {
			fullName = p.Customer.Username
		}
		baseSym := p.Product.BaseUnit.Symbol
		unitName := ""
		unitSym := ""
		if p.Unit != nil {
			unitName = p.Unit.Name
			unitSym = p.Unit.Symbol
		}
		out = append(out, customerPriceDTO{
			ID:             p.ID,
			CustomerID:     p.CustomerID,
			CustomerName:   fullName,
			CustomerPhone:  p.Customer.PhoneNumber,
			ProductID:      p.ProductID,
			ProductName:    p.Product.Name,
			ProductSKU:     p.Product.SKU,
			CatalogPrice:   p.Product.SellingPrice,
			BaseUnitSymbol: baseSym,
			UnitID:         p.UnitID,
			UnitName:       unitName,
			UnitSymbol:     unitSym,
			MinQuantity:    p.MinQuantity,
			MaxQuantity:    p.MaxQuantity,
			Price:          p.Price,
			Priority:       p.Priority,
			IsActive:       p.IsActive,
			ValidFrom:      p.ValidFrom,
			ValidTo:        p.ValidTo,
			UpdatedAt:      p.UpdatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"prices": out})
}

// Quote returns effective commercial prices without creating an order.
// @Summary Quote customer pricing
// @Tags pricing
// @Accept json
// @Produce json
// @Security BearerAuth
// @Router /pricing/quote [post]
func (h *PricingHandler) Quote(c *gin.Context) {
	if h.Pricing == nil {
		c.Error(appErrors.NewAppError("Pricing engine unavailable", http.StatusServiceUnavailable, nil))
		return
	}
	var req pricingQuoteRequest
	if err := c.ShouldBindJSON(&req); err != nil || len(req.Items) == 0 {
		c.Error(appErrors.NewAppError("At least one quote item is required", http.StatusBadRequest, err))
		return
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = h.defaultCurrency()
	}

	var activePromos []domain.Promotion
	if h.DB.Migrator().HasTable(&domain.Promotion{}) {
		now := time.Now()
		_ = h.DB.Where("is_active = ? AND archived_at IS NULL AND start_date <= ? AND end_date >= ?", true, now, now).
			Find(&activePromos).Error
	}

	quotes := make([]pricingQuoteLine, 0, len(req.Items))
	for _, item := range req.Items {
		var product domain.Product
		if err := h.DB.First(&product, item.ProductID).Error; err != nil {
			c.Error(appErrors.NewAppError("Product not found", http.StatusNotFound, err))
			return
		}
		factor := 1.0
		catalog := product.SellingPrice
		if item.UnitID != nil {
			pu, uerr := services.ResolveProductUnit(h.DB, product, *item.UnitID)
			if uerr != nil {
				c.Error(appErrors.NewAppError(uerr.Error(), http.StatusBadRequest, uerr))
				return
			}
			factor = pu.Factor
			catalog = units.EffectivePrice(pu.Price, product.SellingPrice, factor)
		}
		resolved, err := h.Pricing.Resolve(c.Request.Context(), services.PriceQuery{
			CustomerID:       req.CustomerID,
			Product:          product,
			Quantity:         item.Quantity,
			UnitID:           item.UnitID,
			Factor:           factor,
			CatalogUnitPrice: catalog,
			Currency:         currency,
		})
		if err != nil {
			c.Error(appErrors.NewAppError("Failed to resolve price", http.StatusInternalServerError, err))
			return
		}

		unitPrice := resolved.UnitPrice
		source := resolved.Source
		label := resolved.Label
		var promoID *uint
		var promoName string
		if source == domain.PriceSourceCatalog && len(activePromos) > 0 {
			var subCatID uint
			if product.SubCategoryID != nil {
				subCatID = *product.SubCategoryID
			}
			if bestPromo := services.ResolvePromotion(activePromos, product.ID, subCatID, product.CategoryID); bestPromo != nil {
				baseDec := units.Dec(resolved.UnitPrice)
				promoVal := units.Dec(bestPromo.DiscountValue)
				factorDec := units.Dec(factor)
				if !factorDec.IsPositive() {
					factorDec = decimal.NewFromInt(1)
				}
				var promoPrice decimal.Decimal
				if bestPromo.DiscountType == "PERCENTAGE" {
					promoPrice = baseDec.Sub(baseDec.Mul(promoVal.Div(decimal.NewFromInt(100))))
				} else {
					promoPrice = baseDec.Sub(promoVal.Mul(factorDec))
				}
				if promoPrice.IsNegative() {
					promoPrice = decimal.Zero
				}
				promoPrice = units.RoundPrice(promoPrice)
				if promoPrice.LessThan(baseDec) {
					unitPrice = promoPrice.InexactFloat64()
					source = domain.PriceSourcePromotion
					label = bestPromo.Name
					pid := bestPromo.ID
					promoID = &pid
					promoName = bestPromo.Name
				}
			}
		}

		baseQty := units.StockDeductionDec(units.Dec(item.Quantity), units.Dec(factor)).InexactFloat64()
		quotes = append(quotes, pricingQuoteLine{
			ProductID:        product.ID,
			UnitID:           item.UnitID,
			UnitFactor:       factor,
			Quantity:         item.Quantity,
			BaseQuantity:     baseQty,
			UnitPrice:        unitPrice,
			CatalogUnitPrice: resolved.CatalogUnitPrice,
			Source:           source,
			Label:            label,
			PromotionID:      promoID,
			PromotionName:    promoName,
			PriceBookID:      resolved.PriceBookID,
			PriceRuleID:      resolved.PriceRuleID,
			CustomerPriceID:  resolved.CustomerPriceID,
		})
	}
	c.JSON(http.StatusOK, gin.H{"currency": currency, "items": quotes})
}

func buildPriceBook(req priceBookRequest, defaultCurrency string) (*domain.PriceBook, error) {
	code := strings.TrimSpace(req.Code)
	name := strings.TrimSpace(req.Name)
	if code == "" || name == "" {
		return nil, appErrors.NewAppError("Code and name are required", http.StatusBadRequest, nil)
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = strings.ToUpper(strings.TrimSpace(defaultCurrency))
	}
	if currency == "" {
		currency = "USD"
	}
	if len(currency) != 3 {
		return nil, appErrors.NewAppError("Currency must be a three-letter code", http.StatusBadRequest, nil)
	}
	if err := validateWindow(req.ValidFrom, req.ValidTo); err != nil {
		return nil, err
	}
	return &domain.PriceBook{
		Code:        code,
		Name:        name,
		Description: strings.TrimSpace(req.Description),
		Currency:    currency,
		Priority:    req.Priority,
		IsActive:    boolValue(req.IsActive, true),
		ValidFrom:   req.ValidFrom,
		ValidTo:     req.ValidTo,
	}, nil
}

func buildPriceRule(bookID uint, req priceRuleRequest) (*domain.PriceRule, error) {
	targets := 0
	if req.ProductID != nil {
		targets++
	}
	if req.CategoryID != nil {
		targets++
	}
	if req.SubCategoryID != nil {
		targets++
	}
	if targets != 1 {
		return nil, appErrors.NewAppError("Exactly one of productId, categoryId, or subCategoryId is required", http.StatusBadRequest, nil)
	}
	if req.Price < 0 {
		return nil, appErrors.NewAppError("Price must be non-negative", http.StatusBadRequest, nil)
	}
	if req.MinQuantity < 0 {
		return nil, appErrors.NewAppError("Min quantity must be non-negative", http.StatusBadRequest, nil)
	}
	min := req.MinQuantity
	if req.MaxQuantity != nil && *req.MaxQuantity < min {
		return nil, appErrors.NewAppError("Max quantity must be at least min quantity", http.StatusBadRequest, nil)
	}
	if err := validateWindow(req.ValidFrom, req.ValidTo); err != nil {
		return nil, err
	}
	return &domain.PriceRule{
		PriceBookID:   bookID,
		ProductID:     req.ProductID,
		CategoryID:    req.CategoryID,
		SubCategoryID: req.SubCategoryID,
		UnitID:        req.UnitID,
		MinQuantity:   min,
		MaxQuantity:   req.MaxQuantity,
		Price:         req.Price,
		Priority:      req.Priority,
		IsActive:      boolValue(req.IsActive, true),
		ValidFrom:     req.ValidFrom,
		ValidTo:       req.ValidTo,
	}, nil
}

func buildCustomerPrice(customerID uint, req customerPriceRequest) (*domain.CustomerPrice, error) {
	if req.ProductID == 0 {
		return nil, appErrors.NewAppError("Product is required", http.StatusBadRequest, nil)
	}
	if req.Price < 0 {
		return nil, appErrors.NewAppError("Price must be non-negative", http.StatusBadRequest, nil)
	}
	if req.MinQuantity < 0 {
		return nil, appErrors.NewAppError("Min quantity must be non-negative", http.StatusBadRequest, nil)
	}
	min := req.MinQuantity
	if req.MaxQuantity != nil && *req.MaxQuantity < min {
		return nil, appErrors.NewAppError("Max quantity must be at least min quantity", http.StatusBadRequest, nil)
	}
	if err := validateWindow(req.ValidFrom, req.ValidTo); err != nil {
		return nil, err
	}
	return &domain.CustomerPrice{
		CustomerID:  customerID,
		ProductID:   req.ProductID,
		UnitID:      req.UnitID,
		MinQuantity: min,
		MaxQuantity: req.MaxQuantity,
		Price:       req.Price,
		Priority:    req.Priority,
		IsActive:    boolValue(req.IsActive, true),
		ValidFrom:   req.ValidFrom,
		ValidTo:     req.ValidTo,
	}, nil
}

func validateWindow(from, to *time.Time) error {
	if from != nil && to != nil && to.Before(*from) {
		return appErrors.NewAppError("Valid-to must be after valid-from", http.StatusBadRequest, nil)
	}
	return nil
}

func boolValue(value *bool, fallback bool) bool {
	if value == nil {
		return fallback
	}
	return *value
}

func parseUintParam(c *gin.Context, name string) (uint, bool) {
	parsed, err := strconv.ParseUint(c.Param(name), 10, 64)
	if err != nil || parsed == 0 {
		c.Error(appErrors.NewAppError("Invalid "+name, http.StatusBadRequest, nil))
		return 0, false
	}
	return uint(parsed), true
}

func (h *PricingHandler) loadPriceBook(c *gin.Context) (*domain.PriceBook, bool) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return nil, false
	}
	var book domain.PriceBook
	if err := h.DB.First(&book, id).Error; err != nil {
		c.Error(appErrors.NewAppError("Price book not found", http.StatusNotFound, err))
		return nil, false
	}
	return &book, true
}

func (h *PricingHandler) loadPriceRule(c *gin.Context) (*domain.PriceRule, bool) {
	id, ok := parseUintParam(c, "id")
	if !ok {
		return nil, false
	}
	var rule domain.PriceRule
	if err := h.DB.First(&rule, id).Error; err != nil {
		c.Error(appErrors.NewAppError("Price rule not found", http.StatusNotFound, err))
		return nil, false
	}
	return &rule, true
}

func (h *PricingHandler) userExists(id uint) bool {
	var count int64
	return h.DB.Model(&domain.User{}).Where("id = ?", id).Count(&count).Error == nil && count > 0
}

func (h *PricingHandler) productExists(id uint) bool {
	var count int64
	return h.DB.Model(&domain.Product{}).Where("id = ?", id).Count(&count).Error == nil && count > 0
}

func (h *PricingHandler) unitExists(id uint) bool {
	var count int64
	return h.DB.Model(&domain.Unit{}).Where("id = ?", id).Count(&count).Error == nil && count > 0
}

func (h *PricingHandler) validateRuleTarget(req priceRuleRequest) error {
	if req.ProductID != nil {
		if !h.productExists(*req.ProductID) {
			return appErrors.NewAppError("Product not found", http.StatusNotFound, nil)
		}
	}
	if req.CategoryID != nil {
		var count int64
		if err := h.DB.Model(&domain.Category{}).Where("id = ?", *req.CategoryID).Count(&count).Error; err != nil || count == 0 {
			return appErrors.NewAppError("Category not found", http.StatusNotFound, err)
		}
	}
	if req.SubCategoryID != nil {
		var count int64
		if err := h.DB.Model(&domain.SubCategory{}).Where("id = ?", *req.SubCategoryID).Count(&count).Error; err != nil || count == 0 {
			return appErrors.NewAppError("Subcategory not found", http.StatusNotFound, err)
		}
	}
	if req.UnitID != nil {
		var count int64
		if err := h.DB.Model(&domain.Unit{}).Where("id = ?", *req.UnitID).Count(&count).Error; err != nil || count == 0 {
			return appErrors.NewAppError("Unit not found", http.StatusNotFound, err)
		}
	}
	return nil
}

func pricingUserID(c *gin.Context) uint {
	if value, ok := c.Get("user_id"); ok {
		if id, ok := value.(uint); ok {
			return id
		}
	}
	return 0
}

func (h *PricingHandler) audit(c *gin.Context, action, entity string, id uint, changes any) {
	encoded, err := json.Marshal(changes)
	if err != nil {
		encoded = []byte(`{}`)
	}
	entry := &domain.AuditLog{
		Action:   action,
		Entity:   entity,
		EntityID: fmt.Sprintf("%d", id),
		UserID:   pricingUserID(c),
		Changes:  string(encoded),
	}
	_ = repository.WriteAudit(c.Request.Context(), h.DB, entry)
}
