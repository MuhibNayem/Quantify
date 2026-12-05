package handlers

import (
	"fmt"
	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/services"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

type TemplateHandler struct {
	db  *gorm.DB
	svc *services.TemplateService
}

func NewTemplateHandler(db *gorm.DB, svc *services.TemplateService) *TemplateHandler {
	return &TemplateHandler{db: db, svc: svc}
}

func (h *TemplateHandler) ListTemplates(c *gin.Context) {
	list, err := h.svc.ListTemplates(c.Query("kind"))
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to list templates", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"templates": list})
}

func (h *TemplateHandler) GetTemplate(c *gin.Context) {
	code := strings.TrimSpace(c.Param("code"))
	tpl, err := h.svc.GetTemplate(code)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Template not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to load template", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, tpl)
}

func (h *TemplateHandler) UpdateTemplate(c *gin.Context) {
	code := strings.TrimSpace(c.Param("code"))
	var req services.UpdateTemplateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid template payload", http.StatusBadRequest, err))
		return
	}
	var uid uint
	if v, ok := c.Get("userID"); ok {
		if id, ok := v.(uint); ok {
			uid = id
		}
	}
	tpl, err := h.svc.UpdateTemplate(code, req, uid)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Template not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to update template", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, tpl)
}

func (h *TemplateHandler) ResetTemplate(c *gin.Context) {
	code := strings.TrimSpace(c.Param("code"))
	tpl, err := h.svc.ResetTemplate(code)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Template not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to reset template", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, tpl)
}

func (h *TemplateHandler) PreviewTemplate(c *gin.Context) {
	var req services.RenderTemplateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid preview payload", http.StatusBadRequest, err))
		return
	}
	if req.BaseURL == "" {
		if origin := strings.TrimSpace(c.GetHeader("Origin")); origin != "" {
			req.BaseURL = origin
		}
	}
	rendered, err := h.svc.RenderTemplate(req)
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to render template preview", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, rendered)
}

type sendTemplatedEmailRequest struct {
	ToEmail      string `json:"to_email" binding:"required,email"`
	TemplateCode string `json:"template_code" binding:"required"`
	Subject      string `json:"subject"`
	BodyHTML     string `json:"body_html"`
	AccentColor  string `json:"accent_color"`
	ConfigJSON   string `json:"config_json"`
	POID         uint   `json:"po_id"`
	OrderID      uint   `json:"order_id"`
	Recipient    string `json:"recipient_name"`
	Notes        string `json:"notes"`
	BaseURL      string `json:"base_url"`
}

func (h *TemplateHandler) SendTemplatedEmail(c *gin.Context) {
	var req sendTemplatedEmailRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Valid recipient email and template code are required", http.StatusBadRequest, err))
		return
	}
	baseURL := req.BaseURL
	if baseURL == "" {
		baseURL = strings.TrimSpace(c.GetHeader("Origin"))
	}
	rendered, err := h.svc.RenderTemplate(services.RenderTemplateInput{
		Code:        req.TemplateCode,
		Subject:     req.Subject,
		BodyHTML:    req.BodyHTML,
		AccentColor: req.AccentColor,
		ConfigJSON:  req.ConfigJSON,
		POID:        req.POID,
		OrderID:     req.OrderID,
		Recipient:   req.Recipient,
		Notes:       req.Notes,
		BaseURL:     baseURL,
	})
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to render email", http.StatusInternalServerError, err))
		return
	}
	if err := h.svc.SendHTML([]string{req.ToEmail}, rendered.Subject, rendered.Text, rendered.HTML); err != nil {
		logrus.WithError(err).WithField("to", req.ToEmail).Error("SMTP send failed")
		c.Error(appErrors.NewAppError(fmt.Sprintf("Failed to send email via SMTP: %v", err), http.StatusBadGateway, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"sent":       true,
		"to":         req.ToEmail,
		"subject":    rendered.Subject,
		"public_url": rendered.PublicURL,
	})
}

func (h *TemplateHandler) SMTPStatus(c *gin.Context) {
	c.JSON(http.StatusOK, h.svc.SMTPStatus())
}

type updateSenderRequest struct {
	SenderName  string `json:"sender_name" binding:"max=120"`
	SenderEmail string `json:"sender_email" binding:"required,email"`
}

func (h *TemplateHandler) UpdateSender(c *gin.Context) {
	var req updateSenderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Please enter a valid sender email address", http.StatusBadRequest, err))
		return
	}
	var uid uint
	if v, ok := c.Get("userID"); ok {
		if id, ok := v.(uint); ok {
			uid = id
		}
	}
	if err := h.svc.UpdateSenderSettings(req.SenderName, req.SenderEmail, uid); err != nil {
		c.Error(appErrors.NewAppError("Failed to save sender settings", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, h.svc.SMTPStatus())
}

// SharePurchaseOrder ensures a cryptographically random share_token exists on a PO
// and returns the shareable public supplier link without sending an email.
func (h *TemplateHandler) SharePurchaseOrder(c *gin.Context) {
	poID := c.Param("poId")
	var po domain.PurchaseOrder
	if err := h.db.Preload("Supplier").
		Preload("PurchaseOrderItems.Product.BaseUnit").
		Preload("PurchaseOrderItems.Unit").
		First(&po, poID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Purchase order not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to load purchase order", http.StatusInternalServerError, err))
		return
	}
	tok, err := h.svc.EnsurePOShareToken(&po)
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to generate share link", http.StatusInternalServerError, err))
		return
	}
	origin := strings.TrimRight(strings.TrimSpace(c.GetHeader("Origin")), "/")
	if origin == "" {
		origin = "http://localhost:3000"
	}
	c.JSON(http.StatusOK, gin.H{
		"share_token":    tok,
		"share_url":      fmt.Sprintf("%s/po/%s", origin, tok),
		"purchase_order": po,
	})
}

type sendPOEmailRequest struct {
	ToEmail      string `json:"to_email"`
	TemplateCode string `json:"template_code"`
	Subject      string `json:"subject"`
	BodyHTML     string `json:"body_html"`
	Notes        string `json:"notes"`
	BaseURL      string `json:"base_url"`
	SendEmail    *bool  `json:"send_email"`
}

// SendPurchaseOrderWithTemplate issues or resends a PO to its supplier via Brevo SMTP,
// embedding the live public shareable link, and transitions DRAFT/APPROVED -> SENT.
func (h *TemplateHandler) SendPurchaseOrderWithTemplate(c *gin.Context) {
	poID := c.Param("poId")
	var req sendPOEmailRequest
	_ = c.ShouldBindJSON(&req) // optional body for backwards-compatibility with bare POST

	var po domain.PurchaseOrder
	if err := h.db.Preload("Supplier").
		Preload("PurchaseOrderItems.Product.BaseUnit").
		Preload("PurchaseOrderItems.Unit").
		First(&po, poID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("Purchase order not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to load purchase order", http.StatusInternalServerError, err))
		return
	}

	if po.Status == "CANCELLED" {
		c.Error(appErrors.NewAppError("Cannot send a cancelled purchase order", http.StatusConflict, nil))
		return
	}

	tok, err := h.svc.EnsurePOShareToken(&po)
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to generate share token", http.StatusInternalServerError, err))
		return
	}

	recipient := strings.TrimSpace(req.ToEmail)
	if recipient == "" {
		recipient = strings.TrimSpace(po.Supplier.Email)
	}

	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL == "" {
		baseURL = strings.TrimSpace(c.GetHeader("Origin"))
	}
	tplCode := strings.TrimSpace(req.TemplateCode)
	if tplCode == "" {
		tplCode = "email_po_supplier"
	}

	now := time.Now()
	updates := map[string]interface{}{
		"shared_at": now,
	}
	if req.Notes != "" {
		updates["notes"] = req.Notes
		po.Notes = req.Notes
	}
	if recipient != "" {
		updates["sent_to_email"] = recipient
		po.SentToEmail = recipient
	}
	if po.Status == "DRAFT" || po.Status == "APPROVED" {
		updates["status"] = "SENT"
		po.Status = "SENT"
		if po.ApprovedAt == nil {
			updates["approved_at"] = now
			if uidVal, exists := c.Get("userID"); exists {
				if uid, ok := uidVal.(uint); ok {
					updates["approved_by"] = uid
				}
			}
		}
	}
	if err := h.db.Model(&po).Updates(updates).Error; err != nil {
		c.Error(appErrors.NewAppError("Failed to update purchase order status", http.StatusInternalServerError, err))
		return
	}

	rendered, rErr := h.svc.RenderTemplate(services.RenderTemplateInput{
		Code:     tplCode,
		Subject:  req.Subject,
		BodyHTML: req.BodyHTML,
		POID:     po.ID,
		Notes:    po.Notes,
		BaseURL:  baseURL,
	})
	if rErr != nil {
		c.Error(appErrors.NewAppError("Failed to render purchase order email", http.StatusInternalServerError, rErr))
		return
	}

	shouldSend := true
	if req.SendEmail != nil {
		shouldSend = *req.SendEmail
	}

	emailSent := false
	emailErrMsg := ""
	if shouldSend {
		if recipient == "" {
			emailErrMsg = "Supplier has no email address configured; share link is ready to copy."
		} else if err := h.svc.SendHTML([]string{recipient}, rendered.Subject, rendered.Text, rendered.HTML); err != nil {
			logrus.WithError(err).WithFields(logrus.Fields{"po_id": po.ID, "to": recipient}).Error("Failed to dispatch PO email via Brevo")
			emailErrMsg = err.Error()
		} else {
			emailSent = true
		}
	}

	shareURL := rendered.PublicURL
	if shareURL == "" {
		origin := strings.TrimRight(baseURL, "/")
		if origin == "" {
			origin = "http://localhost:3000"
		}
		shareURL = fmt.Sprintf("%s/po/%s", origin, tok)
	}

	c.JSON(http.StatusOK, gin.H{
		"purchase_order": po,
		"share_token":    tok,
		"share_url":      shareURL,
		"email_sent":     emailSent,
		"email_error":    emailErrMsg,
		"sent_to":        recipient,
	})
}
