package services

import (
	"fmt"
	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/notifications"
	"strings"
)

type EmailService interface {
	SendPurchaseOrderEmail(po domain.PurchaseOrder) error
	SendRawHTMLEmail(to []string, subject, textBody, htmlBody string) error
}

type emailService struct {
	cfg *config.Config
}

func NewEmailService(cfg *config.Config) EmailService {
	return &emailService{cfg: cfg}
}

func (s *emailService) SendRawHTMLEmail(to []string, subject, textBody, htmlBody string) error {
	return notifications.SendHTMLEmail(s.cfg, to, subject, textBody, htmlBody)
}

func (s *emailService) SendPurchaseOrderEmail(po domain.PurchaseOrder) error {
	if s.cfg.SMTPHost == "" {
		return fmt.Errorf("SMTP host not configured")
	}

	recipient := strings.TrimSpace(po.SentToEmail)
	if recipient == "" {
		recipient = strings.TrimSpace(po.Supplier.Email)
	}
	if recipient == "" {
		return fmt.Errorf("supplier email not found")
	}

	poNum := fmt.Sprintf("PO-%05d", po.ID)
	subject := fmt.Sprintf("Purchase Order %s from Quantify", poNum)

	var body strings.Builder
	contact := strings.TrimSpace(po.Supplier.ContactPerson)
	if contact == "" {
		contact = strings.TrimSpace(po.Supplier.Name)
	}
	if contact == "" {
		contact = "Supplier Partner"
	}
	body.WriteString(fmt.Sprintf("Dear %s,\n\n", contact))
	body.WriteString(fmt.Sprintf("Please find Purchase Order %s dated %s.\n\n", poNum, po.OrderDate.Format("2006-01-02")))
	body.WriteString("Items:\n")

	for _, item := range po.PurchaseOrderItems {
		productName := item.Product.Name
		if productName == "" {
			productName = fmt.Sprintf("Product ID %d", item.ProductID)
		}
		unit := "units"
		if item.Unit.Symbol != "" {
			unit = item.Unit.Symbol
		}
		body.WriteString(fmt.Sprintf("- %s (SKU: %s): %v %s @ %.2f per %s\n", productName, item.Product.SKU, item.OrderedQuantity, unit, item.UnitPrice, unit))
	}

	body.WriteString("\nExpected Delivery: ")
	if po.ExpectedDeliveryDate != nil {
		body.WriteString(po.ExpectedDeliveryDate.Format("2006-01-02"))
	} else {
		body.WriteString("ASAP")
	}
	body.WriteString("\n\nThank you,\nQuantify Commerce")

	htmlBody := wrapEmailShell("Quantify Commerce", "", "", "#4f46e5", subject, "<pre style=\"font-family:inherit;white-space:pre-wrap;margin:0;\">"+body.String()+"</pre>")
	return notifications.SendHTMLEmail(s.cfg, []string{recipient}, subject, body.String(), htmlBody)
}
