package handlers

import (
	"encoding/json"
	"fmt"
	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/pii"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/services"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

// PublicPOHandler serves the unauthenticated, token-secured supplier portal
// where suppliers can view, print, and acknowledge Purchase Orders sent to them.
type PublicPOHandler struct {
	db               *gorm.DB
	settingsSvc      services.SettingsService
	notificationRepo repository.NotificationRepository
}

func NewPublicPOHandler(
	db *gorm.DB,
	settingsSvc services.SettingsService,
	notificationRepo repository.NotificationRepository,
) *PublicPOHandler {
	return &PublicPOHandler{
		db:               db,
		settingsSvc:      settingsSvc,
		notificationRepo: notificationRepo,
	}
}

type publicPOItemDTO struct {
	ID               uint    `json:"id"`
	ProductName      string  `json:"product_name"`
	SKU              string  `json:"sku"`
	OrderedQuantity  float64 `json:"ordered_quantity"`
	ReceivedQuantity float64 `json:"received_quantity"`
	UnitSymbol       string  `json:"unit_symbol"`
	UnitPrice        float64 `json:"unit_price"`
	LineTotal        float64 `json:"line_total"`
}

func (h *PublicPOHandler) GetPublicPurchaseOrder(c *gin.Context) {
	token := strings.TrimSpace(c.Param("token"))
	if len(token) < 16 {
		c.Error(appErrors.NewAppError("Invalid purchase order link", http.StatusNotFound, nil))
		return
	}

	var po domain.PurchaseOrder
	if err := h.db.Preload("Supplier").
		Preload("PurchaseOrderItems.Product.BaseUnit").
		Preload("PurchaseOrderItems.Unit").
		Where("share_token = ?", token).
		First(&po).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Purchase order link not found or expired", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to load purchase order", http.StatusInternalServerError, err))
		return
	}

	// Track first view by supplier.
	if po.SupplierViewedAt == nil {
		now := time.Now()
		_ = h.db.Model(&po).Update("supplier_viewed_at", now).Error
		po.SupplierViewedAt = &now
	}

	biz := map[string]string{
		"name":     "Quantify Commerce",
		"address":  "",
		"phone":    "",
		"email":    "",
		"currency": "BDT",
		"locale":   "en-US",
	}
	if h.settingsSvc != nil {
		if m, err := h.settingsSvc.GetPublicSettings(); err == nil {
			if v := strings.TrimSpace(m["business_name"]); v != "" {
				biz["name"] = v
			}
			biz["address"] = strings.TrimSpace(m["print_business_address"])
			biz["phone"] = strings.TrimSpace(m["print_business_phone"])
			biz["email"] = strings.TrimSpace(m["print_business_email"])
			if v := strings.TrimSpace(m["currency_code"]); v != "" {
				biz["currency"] = v
			}
			if v := strings.TrimSpace(m["locale"]); v != "" {
				biz["locale"] = v
			}
		}
	}

	var docTpl domain.DocumentTemplate
	var tplConfig map[string]interface{}
	if err := h.db.Where("code = ?", "invoice_purchase_order").First(&docTpl).Error; err == nil {
		_ = json.Unmarshal([]byte(docTpl.ConfigJSON), &tplConfig)
	}

	items := make([]publicPOItemDTO, 0, len(po.PurchaseOrderItems))
	var subtotal float64
	for _, it := range po.PurchaseOrderItems {
		lineTotal := it.OrderedQuantity * it.UnitPrice
		subtotal += lineTotal
		unitSym := "pcs"
		if it.Unit.Symbol != "" {
			unitSym = it.Unit.Symbol
		} else if it.Product.BaseUnit.Symbol != "" {
			unitSym = it.Product.BaseUnit.Symbol
		}
		name := it.Product.Name
		if name == "" {
			name = fmt.Sprintf("Product #%d", it.ProductID)
		}
		items = append(items, publicPOItemDTO{
			ID:               it.ID,
			ProductName:      name,
			SKU:              it.Product.SKU,
			OrderedQuantity:  it.OrderedQuantity,
			ReceivedQuantity: it.ReceivedQuantity,
			UnitSymbol:       unitSym,
			UnitPrice:        it.UnitPrice,
			LineTotal:        lineTotal,
		})
	}

	decryptField := func(v string) string {
		if strings.TrimSpace(v) == "" {
			return ""
		}
		if dec, err := pii.Decrypt(v); err == nil {
			// Guard against legacy double-encrypted values.
			if strings.HasPrefix(dec, "v1:") {
				if dec2, err2 := pii.Decrypt(dec); err2 == nil {
					return dec2
				}
			}
			return dec
		}
		return v
	}

	c.JSON(http.StatusOK, gin.H{
		"po_number":                fmt.Sprintf("PO-%06d", po.ID),
		"id":                       po.ID,
		"status":                   po.Status,
		"order_date":               po.OrderDate,
		"expected_delivery_date":   po.ExpectedDeliveryDate,
		"notes":                    po.Notes,
		"supplier_viewed_at":       po.SupplierViewedAt,
		"supplier_acknowledged_at": po.SupplierAcknowledgedAt,
		"supplier_note":            po.SupplierNote,
		"business":                 biz,
		"supplier": gin.H{
			"name":           po.Supplier.Name,
			"contact_person": decryptField(po.Supplier.ContactPerson),
			"email":          decryptField(po.Supplier.Email),
			"phone":          decryptField(po.Supplier.Phone),
			"address":        decryptField(po.Supplier.Address),
		},
		"items":           items,
		"subtotal":        subtotal,
		"total_amount":    subtotal,
		"template_accent": docTpl.AccentColor,
		"template_body":   docTpl.BodyHTML,
		"template_config": tplConfig,
	})
}

type acknowledgePORequest struct {
	Note                 string `json:"note" binding:"max=1000"`
	ExpectedDeliveryDate string `json:"expected_delivery_date"`
}

func (h *PublicPOHandler) AcknowledgePublicPurchaseOrder(c *gin.Context) {
	token := strings.TrimSpace(c.Param("token"))
	if len(token) < 16 {
		c.Error(appErrors.NewAppError("Invalid purchase order link", http.StatusNotFound, nil))
		return
	}

	var req acknowledgePORequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid acknowledgement payload", http.StatusBadRequest, err))
		return
	}

	var po domain.PurchaseOrder
	if err := h.db.Preload("Supplier").Where("share_token = ?", token).First(&po).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Purchase order not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to load purchase order", http.StatusInternalServerError, err))
		return
	}

	if po.Status == "CANCELLED" {
		c.Error(appErrors.NewAppError("This purchase order has been cancelled", http.StatusConflict, nil))
		return
	}

	now := time.Now()
	updates := map[string]interface{}{
		"supplier_acknowledged_at": now,
		"supplier_note":            strings.TrimSpace(req.Note),
	}
	if po.SupplierViewedAt == nil {
		updates["supplier_viewed_at"] = now
	}
	if rawDate := strings.TrimSpace(req.ExpectedDeliveryDate); rawDate != "" {
		if parsed, err := time.Parse("2006-01-02", rawDate); err == nil {
			updates["expected_delivery_date"] = parsed
		}
	}
	if err := h.db.Model(&po).Updates(updates).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to save confirmation", http.StatusInternalServerError, err))
		return
	}

	// Notify store owner / PO creator with deep-link highlight route.
	if h.notificationRepo != nil && po.CreatedBy > 0 {
		poNum := fmt.Sprintf("PO-%06d", po.ID)
		supplierName := po.Supplier.Name
		if supplierName == "" {
			supplierName = fmt.Sprintf("Supplier #%d", po.SupplierID)
		}
		msg := fmt.Sprintf("%s confirmed %s.", supplierName, poNum)
		if strings.TrimSpace(req.Note) != "" {
			msg = fmt.Sprintf("%s confirmed %s — \"%s\"", supplierName, poNum, strings.TrimSpace(req.Note))
		}
		payloadBytes, _ := json.Marshal(map[string]interface{}{
			"route": fmt.Sprintf("/purchase-orders?highlight=%d", po.ID),
			"poId":  po.ID,
		})
		notif := &domain.Notification{
			UserID:  po.CreatedBy,
			Type:    "SYSTEM",
			Title:   fmt.Sprintf("Supplier confirmed %s", poNum),
			Message: msg,
			Payload: string(payloadBytes),
		}
		if err := h.notificationRepo.CreateNotification(notif); err != nil {
			logrus.WithError(err).Warn("Failed to create supplier PO acknowledgement notification")
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"acknowledged":             true,
		"supplier_acknowledged_at": now,
		"supplier_note":            strings.TrimSpace(req.Note),
	})
}
