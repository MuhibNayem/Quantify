package services

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/notifications"
	"inventory/backend/internal/pii"
	"regexp"
	"strings"
	"time"

	"gorm.io/gorm"
)

// TemplateService manages maintainable email & invoice document templates,
// live preview rendering, and Brevo SMTP delivery.
type TemplateService struct {
	db          *gorm.DB
	cfg         *config.Config
	settingsSvc SettingsService
}

func NewTemplateService(db *gorm.DB, cfg *config.Config, settingsSvc SettingsService) *TemplateService {
	return &TemplateService{
		db:          db,
		cfg:         cfg,
		settingsSvc: settingsSvc,
	}
}

type UpdateTemplateInput struct {
	Name        *string `json:"name"`
	Description *string `json:"description"`
	Subject     *string `json:"subject"`
	BodyHTML    *string `json:"body_html"`
	AccentColor *string `json:"accent_color"`
	ConfigJSON  *string `json:"config_json"`
	IsActive    *bool   `json:"is_active"`
}

type RenderTemplateInput struct {
	Code        string `json:"code"`
	Subject     string `json:"subject"`
	BodyHTML    string `json:"body_html"`
	AccentColor string `json:"accent_color"`
	ConfigJSON  string `json:"config_json"`
	POID        uint   `json:"po_id"`
	OrderID     uint   `json:"order_id"`
	Recipient   string `json:"recipient_name"`
	Notes       string `json:"notes"`
	BaseURL     string `json:"base_url"`
}

type RenderedTemplate struct {
	Code      string            `json:"code"`
	Kind      string            `json:"kind"`
	Subject   string            `json:"subject"`
	HTML      string            `json:"html"`
	Text      string            `json:"text"`
	Variables map[string]string `json:"variables"`
	PublicURL string            `json:"public_url,omitempty"`
}

func GenerateShareToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func (s *TemplateService) EnsurePOShareToken(po *domain.PurchaseOrder) (string, error) {
	if po.ShareToken != nil && strings.TrimSpace(*po.ShareToken) != "" {
		return *po.ShareToken, nil
	}
	tok, err := GenerateShareToken()
	if err != nil {
		return "", fmt.Errorf("generate share token: %w", err)
	}
	now := time.Now()
	if err := s.db.Model(po).Updates(map[string]interface{}{
		"share_token": tok,
		"shared_at":   now,
	}).Error; err != nil {
		return "", fmt.Errorf("persist share token: %w", err)
	}
	po.ShareToken = &tok
	po.SharedAt = &now
	return tok, nil
}

func (s *TemplateService) ListTemplates(kind string) ([]domain.DocumentTemplate, error) {
	var list []domain.DocumentTemplate
	q := s.db.Order("kind ASC, id ASC")
	if k := strings.TrimSpace(strings.ToLower(kind)); k != "" {
		q = q.Where("kind = ?", k)
	}
	if err := q.Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

func (s *TemplateService) GetTemplate(code string) (*domain.DocumentTemplate, error) {
	var tpl domain.DocumentTemplate
	if err := s.db.Where("code = ?", code).First(&tpl).Error; err != nil {
		return nil, err
	}
	return &tpl, nil
}

func (s *TemplateService) UpdateTemplate(code string, in UpdateTemplateInput, updatedBy uint) (*domain.DocumentTemplate, error) {
	var tpl domain.DocumentTemplate
	if err := s.db.Where("code = ?", code).First(&tpl).Error; err != nil {
		return nil, err
	}
	updates := map[string]interface{}{
		"updated_at": time.Now(),
	}
	if updatedBy > 0 {
		updates["updated_by"] = updatedBy
	}
	if in.Name != nil && strings.TrimSpace(*in.Name) != "" {
		updates["name"] = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		updates["description"] = strings.TrimSpace(*in.Description)
	}
	if in.Subject != nil {
		updates["subject"] = strings.TrimSpace(*in.Subject)
	}
	if in.BodyHTML != nil {
		updates["body_html"] = *in.BodyHTML
	}
	if in.AccentColor != nil && strings.TrimSpace(*in.AccentColor) != "" {
		updates["accent_color"] = strings.TrimSpace(*in.AccentColor)
	}
	if in.ConfigJSON != nil && strings.TrimSpace(*in.ConfigJSON) != "" {
		updates["config_json"] = *in.ConfigJSON
	}
	if in.IsActive != nil {
		updates["is_active"] = *in.IsActive
	}
	if err := s.db.Model(&tpl).Updates(updates).Error; err != nil {
		return nil, err
	}
	if err := s.db.Where("code = ?", code).First(&tpl).Error; err != nil {
		return nil, err
	}
	return &tpl, nil
}

func (s *TemplateService) ResetTemplate(code string) (*domain.DocumentTemplate, error) {
	defaults := defaultTemplatesMap()
	def, ok := defaults[code]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	var tpl domain.DocumentTemplate
	if err := s.db.Where("code = ?", code).First(&tpl).Error; err != nil {
		return nil, err
	}
	if err := s.db.Model(&tpl).Updates(map[string]interface{}{
		"name":         def.Name,
		"description":  def.Description,
		"subject":      def.Subject,
		"body_html":    def.BodyHTML,
		"accent_color": def.AccentColor,
		"config_json":  def.ConfigJSON,
		"is_active":    true,
		"updated_at":   time.Now(),
	}).Error; err != nil {
		return nil, err
	}
	_ = s.db.Where("code = ?", code).First(&tpl).Error
	return &tpl, nil
}

func (s *TemplateService) ResolveSender() (fromName string, fromEmail string, needsVerifiedSender bool) {
	fromName = "Quantify Commerce"
	fromEmail = strings.TrimSpace(s.cfg.SMTPSender)
	if s.settingsSvc != nil {
		if v, err := s.settingsSvc.GetSetting("email_from_name"); err == nil && strings.TrimSpace(v) != "" {
			fromName = strings.TrimSpace(v)
		} else if v, err := s.settingsSvc.GetSetting("business_name"); err == nil && strings.TrimSpace(v) != "" {
			fromName = strings.TrimSpace(v)
		}
		if v, err := s.settingsSvc.GetSetting("email_from_address"); err == nil && strings.TrimSpace(v) != "" {
			fromEmail = strings.TrimSpace(v)
		} else if v, err := s.settingsSvc.GetSetting("print_business_email"); err == nil && strings.TrimSpace(v) != "" {
			fromEmail = strings.TrimSpace(v)
		}
	}
	if fromEmail == "" {
		fromEmail = strings.TrimSpace(s.cfg.SMTPUser)
	}
	lower := strings.ToLower(fromEmail)
	needsVerifiedSender = fromEmail == "" ||
		strings.HasSuffix(lower, "@smtp-brevo.com") ||
		strings.HasSuffix(lower, ".local") ||
		strings.HasSuffix(lower, ".test")
	return
}

func (s *TemplateService) UpdateSenderSettings(fromName, fromEmail string, userID uint) error {
	if s.settingsSvc == nil {
		return fmt.Errorf("settings service unavailable")
	}
	if err := s.settingsSvc.UpdateSetting("email_from_name", strings.TrimSpace(fromName), userID); err != nil {
		return err
	}
	return s.settingsSvc.UpdateSetting("email_from_address", strings.TrimSpace(fromEmail), userID)
}

func (s *TemplateService) SMTPStatus() map[string]interface{} {
	configured := strings.TrimSpace(s.cfg.SMTPHost) != "" && strings.TrimSpace(s.cfg.SMTPUser) != ""
	fromName, fromEmail, needsVerified := s.ResolveSender()
	return map[string]interface{}{
		"configured":            configured,
		"host":                  s.cfg.SMTPHost,
		"port":                  s.cfg.SMTPPort,
		"sender":                fromEmail,
		"sender_name":           fromName,
		"needs_verified_sender": needsVerified,
		"provider":              detectProvider(s.cfg.SMTPHost),
	}
}

func detectProvider(host string) string {
	h := strings.ToLower(host)
	switch {
	case strings.Contains(h, "brevo"):
		return "Brevo"
	case strings.Contains(h, "sendgrid"):
		return "SendGrid"
	case strings.Contains(h, "postmark"):
		return "Postmark"
	case strings.Contains(h, "mailgun"):
		return "Mailgun"
	case strings.Contains(h, "ses"):
		return "Amazon SES"
	case h == "":
		return "Not configured"
	default:
		return "Custom SMTP"
	}
}

func (s *TemplateService) storeMeta() (bizName, currency, address, phone, email string) {
	bizName = "Quantify Commerce"
	currency = "BDT"
	if s.settingsSvc != nil {
		if m, err := s.settingsSvc.GetPublicSettings(); err == nil {
			if v := strings.TrimSpace(m["business_name"]); v != "" {
				bizName = v
			}
			if v := strings.TrimSpace(m["currency_code"]); v != "" {
				currency = v
			}
			address = strings.TrimSpace(m["print_business_address"])
			phone = strings.TrimSpace(m["print_business_phone"])
			email = strings.TrimSpace(m["print_business_email"])
		}
	}
	return
}

func formatMoneyCode(currency string, amount float64) string {
	return fmt.Sprintf("%s %.2f", currency, amount)
}

func (s *TemplateService) resolveBaseURL(override string) string {
	if u := strings.TrimRight(strings.TrimSpace(override), "/"); u != "" {
		return u
	}
	for _, origin := range s.cfg.CORSAllowedOrigins {
		if strings.HasPrefix(origin, "http://") || strings.HasPrefix(origin, "https://") {
			if strings.Contains(origin, ":3000") || !strings.Contains(origin, ":5173") {
				return strings.TrimRight(origin, "/")
			}
		}
	}
	return "http://localhost:3000"
}

func (s *TemplateService) RenderTemplate(in RenderTemplateInput) (*RenderedTemplate, error) {
	var tpl domain.DocumentTemplate
	if in.Code != "" {
		if err := s.db.Where("code = ?", in.Code).First(&tpl).Error; err != nil {
			if def, ok := defaultTemplatesMap()[in.Code]; ok {
				tpl = def
			} else {
				return nil, err
			}
		}
	}
	subjectTpl := tpl.Subject
	if in.Subject != "" {
		subjectTpl = in.Subject
	}
	bodyTpl := tpl.BodyHTML
	if in.BodyHTML != "" {
		bodyTpl = in.BodyHTML
	}
	accent := tpl.AccentColor
	if in.AccentColor != "" {
		accent = in.AccentColor
	}
	if accent == "" {
		accent = "#4f46e5"
	}

	bizName, currency, bizAddr, bizPhone, bizEmail := s.storeMeta()
	baseURL := s.resolveBaseURL(in.BaseURL)

	vars := map[string]string{
		"business_name":    html.EscapeString(bizName),
		"business_address": html.EscapeString(bizAddr),
		"business_phone":   html.EscapeString(bizPhone),
		"business_email":   html.EscapeString(bizEmail),
		"accent_color":     html.EscapeString(accent),
		"report_date":      time.Now().Format("02 Jan 2006"),
		"recipient_name":   html.EscapeString(firstNonEmpty(in.Recipient, "Store Manager")),
		"footer_note":      "Thank you for your business!",
		"notes":            html.EscapeString(in.Notes),
	}

	var publicURL string

	// Hydrate Purchase Order context
	if in.POID > 0 {
		var po domain.PurchaseOrder
		if err := s.db.Preload("Supplier").
			Preload("PurchaseOrderItems.Product.BaseUnit").
			Preload("PurchaseOrderItems.Unit").
			First(&po, in.POID).Error; err == nil {
			tok, _ := s.EnsurePOShareToken(&po)
			publicURL = fmt.Sprintf("%s/po/%s", baseURL, tok)
			poNum := fmt.Sprintf("PO-%06d", po.ID)
			expected := "As soon as possible"
			if po.ExpectedDeliveryDate != nil {
				expected = po.ExpectedDeliveryDate.Format("02 Jan 2006")
			}
			var total float64
			var rows strings.Builder
			rows.WriteString(`<table style="width:100%;border-collapse:collapse;margin:16px 0;font-size:13px;">`)
			rows.WriteString(`<thead><tr style="background:#f8fafc;border-bottom:2px solid #e2e8f0;text-align:left;">` +
				`<th style="padding:10px 8px;color:#475569;">Item</th>` +
				`<th style="padding:10px 8px;color:#475569;">SKU</th>` +
				`<th style="padding:10px 8px;text-align:right;color:#475569;">Qty</th>` +
				`<th style="padding:10px 8px;text-align:right;color:#475569;">Unit Price</th>` +
				`<th style="padding:10px 8px;text-align:right;color:#475569;">Line Total</th>` +
				`</tr></thead><tbody>`)
			for _, it := range po.PurchaseOrderItems {
				line := it.OrderedQuantity * it.UnitPrice
				total += line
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
				rows.WriteString(fmt.Sprintf(
					`<tr style="border-bottom:1px solid #e2e8f0;">`+
						`<td style="padding:10px 8px;font-weight:600;color:#0f172a;">%s</td>`+
						`<td style="padding:10px 8px;font-family:monospace;color:#64748b;">%s</td>`+
						`<td style="padding:10px 8px;text-align:right;color:#0f172a;">%g %s</td>`+
						`<td style="padding:10px 8px;text-align:right;color:#334155;">%s</td>`+
						`<td style="padding:10px 8px;text-align:right;font-weight:600;color:#0f172a;">%s</td>`+
						`</tr>`,
					html.EscapeString(name),
					html.EscapeString(it.Product.SKU),
					it.OrderedQuantity,
					html.EscapeString(unitSym),
					html.EscapeString(formatMoneyCode(currency, it.UnitPrice)),
					html.EscapeString(formatMoneyCode(currency, line)),
				))
			}
			rows.WriteString(`</tbody></table>`)

			rawContact := po.Supplier.ContactPerson
			if dec, err := pii.Decrypt(rawContact); err == nil {
				if strings.HasPrefix(dec, "v1:") {
					if dec2, err2 := pii.Decrypt(dec); err2 == nil {
						dec = dec2
					}
				}
				rawContact = dec
			}
			contact := firstNonEmpty(rawContact, po.Supplier.Name, "Supplier Partner")
			notesVal := firstNonEmpty(in.Notes, po.Notes)
			if notesVal != "" {
				notesVal = "<strong>Notes:</strong> " + html.EscapeString(notesVal)
			}
			vars["po_number"] = poNum
			vars["order_date"] = po.OrderDate.Format("02 Jan 2006")
			vars["expected_date"] = expected
			vars["supplier_name"] = html.EscapeString(firstNonEmpty(po.Supplier.Name, fmt.Sprintf("Supplier #%d", po.SupplierID)))
			vars["supplier_contact"] = html.EscapeString(contact)
			vars["total_amount"] = html.EscapeString(formatMoneyCode(currency, total))
			vars["items_table"] = rows.String()
			vars["public_po_url"] = publicURL
			vars["notes"] = notesVal
		}
	}

	// Hydrate Sales Order context
	if in.OrderID > 0 {
		var order domain.Order
		if err := s.db.Preload("User").Preload("OrderItems.Product").First(&order, in.OrderID).Error; err == nil {
			orderNum := order.OrderNumber
			if orderNum == "" {
				orderNum = fmt.Sprintf("ORD-%06d", order.ID)
			}
			custName := "Valued Customer"
			if order.User.Username != "" {
				custName = order.User.Username
			}
			var rows strings.Builder
			rows.WriteString(`<table style="width:100%;border-collapse:collapse;margin:16px 0;font-size:13px;">`)
			rows.WriteString(`<thead><tr style="background:#f8fafc;border-bottom:2px solid #e2e8f0;text-align:left;">` +
				`<th style="padding:10px 8px;color:#475569;">Item</th>` +
				`<th style="padding:10px 8px;text-align:right;color:#475569;">Qty</th>` +
				`<th style="padding:10px 8px;text-align:right;color:#475569;">Price</th>` +
				`<th style="padding:10px 8px;text-align:right;color:#475569;">Total</th>` +
				`</tr></thead><tbody>`)
			for _, it := range order.OrderItems {
				name := it.Product.Name
				if name == "" {
					name = fmt.Sprintf("Product #%d", it.ProductID)
				}
				line := it.Quantity * it.UnitPrice
				rows.WriteString(fmt.Sprintf(
					`<tr style="border-bottom:1px solid #e2e8f0;">`+
						`<td style="padding:10px 8px;font-weight:600;color:#0f172a;">%s</td>`+
						`<td style="padding:10px 8px;text-align:right;">%g</td>`+
						`<td style="padding:10px 8px;text-align:right;">%s</td>`+
						`<td style="padding:10px 8px;text-align:right;font-weight:600;">%s</td>`+
						`</tr>`,
					html.EscapeString(name),
					it.Quantity,
					html.EscapeString(formatMoneyCode(currency, it.UnitPrice)),
					html.EscapeString(formatMoneyCode(currency, line)),
				))
			}
			rows.WriteString(`</tbody></table>`)
			vars["order_number"] = orderNum
			vars["order_date"] = order.OrderDate.Format("02 Jan 2006")
			vars["customer_name"] = html.EscapeString(firstNonEmpty(in.Recipient, custName))
			vars["total_amount"] = html.EscapeString(formatMoneyCode(currency, order.TotalAmount))
			vars["payment_method"] = html.EscapeString(firstNonEmpty(order.PaymentMethod, "Cash"))
			vars["items_table"] = rows.String()
		}
	}

	// Populate rich sample defaults for any unset variables so live previews always look complete.
	applySampleDefaults(vars, currency, baseURL)

	// Merge saved config_json with any live preview config_json override.
	rawCfg := tpl.ConfigJSON
	if strings.TrimSpace(in.ConfigJSON) != "" {
		rawCfg = in.ConfigJSON
	}
	var cfg map[string]interface{}
	if strings.TrimSpace(rawCfg) != "" {
		_ = json.Unmarshal([]byte(rawCfg), &cfg)
	}
	if fn, ok := cfg["footerNote"].(string); ok && strings.TrimSpace(fn) != "" {
		vars["footer_note"] = html.EscapeString(strings.TrimSpace(fn))
	}

	renderedSubject := replacePlaceholders(subjectTpl, vars)

	// If structured CRM fields exist in config (and no raw body override was explicitly passed),
	// compile clean editorial email HTML from plain-English fields so owners never touch HTML.
	var renderedBody string
	if in.BodyHTML == "" && hasCRMFields(cfg) {
		renderedBody = compileCRMEmailBody(tpl.Code, cfg, vars, accent)
	} else {
		renderedBody = replacePlaceholders(bodyTpl, vars)
	}

	fullHTML := wrapEmailShell(bizName, bizAddr, bizPhone, accent, renderedSubject, renderedBody)
	plainText := stripHTML(renderedBody)

	return &RenderedTemplate{
		Code:      tpl.Code,
		Kind:      tpl.Kind,
		Subject:   renderedSubject,
		HTML:      fullHTML,
		Text:      plainText,
		Variables: vars,
		PublicURL: publicURL,
	}, nil
}

func (s *TemplateService) SendHTML(to []string, subject, textBody, htmlBody string) error {
	if s.cfg.SMTPHost == "" {
		return fmt.Errorf("SMTP host is not configured")
	}
	fromName, fromEmail, _ := s.ResolveSender()
	return notifications.SendHTMLEmailFrom(s.cfg, fromName, fromEmail, to, subject, textBody, htmlBody)
}

var htmlTagRe = regexp.MustCompile(`<[^>]+>`)

func stripHTML(in string) string {
	s := strings.ReplaceAll(in, "<br/>", "\n")
	s = strings.ReplaceAll(s, "<br>", "\n")
	s = strings.ReplaceAll(s, "</p>", "\n\n")
	s = strings.ReplaceAll(s, "</tr>", "\n")
	s = strings.ReplaceAll(s, "</td>", " | ")
	s = htmlTagRe.ReplaceAllString(s, "")
	return strings.TrimSpace(html.UnescapeString(s))
}

func replacePlaceholders(tpl string, vars map[string]string) string {
	out := tpl
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}

func hasCRMFields(cfg map[string]interface{}) bool {
	if len(cfg) == 0 {
		return false
	}
	for _, key := range []string{"greeting", "intro", "closing", "signOff"} {
		if v, ok := cfg[key].(string); ok && strings.TrimSpace(v) != "" {
			return true
		}
	}
	return false
}

func cfgString(cfg map[string]interface{}, key string) string {
	if v, ok := cfg[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func cfgBool(cfg map[string]interface{}, key string, fallback bool) bool {
	if v, ok := cfg[key].(bool); ok {
		return v
	}
	return fallback
}

func plainTextToParagraphs(raw string, vars map[string]string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	// Escape user plain text first, then substitute trusted placeholders.
	escaped := html.EscapeString(raw)
	substituted := replacePlaceholders(escaped, vars)
	blocks := strings.Split(substituted, "\n\n")
	var out strings.Builder
	for _, blk := range blocks {
		trimmed := strings.TrimSpace(blk)
		if trimmed == "" {
			continue
		}
		trimmed = strings.ReplaceAll(trimmed, "\n", "<br/>")
		out.WriteString(`<p style="margin:0 0 14px;color:#334155;font-size:14px;line-height:1.65;">` + trimmed + `</p>`)
	}
	return out.String()
}

func compileCRMEmailBody(code string, cfg map[string]interface{}, vars map[string]string, accent string) string {
	var b strings.Builder

	if g := cfgString(cfg, "greeting"); g != "" {
		b.WriteString(`<p style="margin:0 0 14px;color:#0f172a;font-size:14px;font-weight:600;">` +
			replacePlaceholders(html.EscapeString(g), vars) + `</p>`)
	}
	if intro := cfgString(cfg, "intro"); intro != "" {
		b.WriteString(plainTextToParagraphs(intro, vars))
	}

	if code == "email_daily_report" {
		if cfgBool(cfg, "showSummaryCards", true) {
			b.WriteString(vars["summary_cards"])
		}
	} else if cfgBool(cfg, "showItemsTable", true) {
		b.WriteString(vars["items_table"])
	}

	// Summary metadata line for PO / Customer Invoice
	if code == "email_po_supplier" {
		b.WriteString(fmt.Sprintf(
			`<div style="margin:18px 0;padding:14px 16px;background:#f8fafc;border:1px solid #e2e8f0;border-radius:10px;font-size:13px;color:#334155;">`+
				`<div style="display:flex;justify-content:space-between;margin-bottom:4px;"><span>Total Amount</span><strong style="color:#0f172a;">%s</strong></div>`+
				`<div style="display:flex;justify-content:space-between;"><span>Expected Delivery</span><strong style="color:#0f172a;">%s</strong></div>`+
				`</div>`,
			vars["total_amount"], vars["expected_date"],
		))
	} else if code == "email_customer_invoice" {
		b.WriteString(fmt.Sprintf(
			`<div style="margin:18px 0;padding:14px 16px;background:#f8fafc;border:1px solid #e2e8f0;border-radius:10px;font-size:13px;color:#334155;">`+
				`<div style="display:flex;justify-content:space-between;margin-bottom:4px;"><span>Total Paid</span><strong style="color:#0f172a;">%s</strong></div>`+
				`<div style="display:flex;justify-content:space-between;"><span>Payment Method</span><strong style="color:#0f172a;">%s</strong></div>`+
				`</div>`,
			vars["total_amount"], vars["payment_method"],
		))
	}

	if cfgBool(cfg, "showNotes", true) && strings.TrimSpace(vars["notes"]) != "" {
		b.WriteString(`<p style="margin:0 0 16px;font-size:13px;color:#475569;">` + vars["notes"] + `</p>`)
	}

	if code == "email_po_supplier" && cfgBool(cfg, "includePublicLink", true) {
		ctaLabel := cfgString(cfg, "ctaLabel")
		if ctaLabel == "" {
			ctaLabel = "View & Confirm Purchase Order"
		}
		b.WriteString(fmt.Sprintf(
			`<div style="margin:24px 0 18px;"><a href="%s" style="display:inline-block;padding:11px 22px;background:%s;color:#ffffff;text-decoration:none;border-radius:8px;font-size:14px;font-weight:600;">%s</a></div>`+
				`<p style="margin:0 0 18px;font-size:12px;color:#64748b;">Direct link: <a href="%s" style="color:%s;text-decoration:underline;">%s</a></p>`,
			vars["public_po_url"], html.EscapeString(accent), html.EscapeString(ctaLabel),
			vars["public_po_url"], html.EscapeString(accent), vars["public_po_url"],
		))
	}

	if closing := cfgString(cfg, "closing"); closing != "" {
		b.WriteString(plainTextToParagraphs(closing, vars))
	}
	if signOff := cfgString(cfg, "signOff"); signOff != "" {
		b.WriteString(`<p style="margin:18px 0 0;font-size:14px;color:#0f172a;font-weight:600;">` +
			replacePlaceholders(html.EscapeString(signOff), vars) + `</p>`)
	}
	return b.String()
}

func wrapEmailShell(bizName, bizAddr, bizPhone, accent, title, innerHTML string) string {
	_ = accent
	contactLine := ""
	parts := []string{}
	if bizAddr != "" {
		parts = append(parts, html.EscapeString(bizAddr))
	}
	if bizPhone != "" {
		parts = append(parts, html.EscapeString(bizPhone))
	}
	if len(parts) > 0 {
		contactLine = `<p style="margin:4px 0 0;font-size:12px;color:#94a3b8;">` + strings.Join(parts, " · ") + `</p>`
	}
	return fmt.Sprintf(`<!DOCTYPE html>
<html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"></head>
<body style="margin:0;padding:28px 16px;background:#f8fafc;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:#0f172a;">
  <div style="max-width:600px;margin:0 auto;background:#ffffff;border-radius:12px;border:1px solid #e2e8f0;overflow:hidden;">
    <div style="padding:28px 32px 20px;border-bottom:1px solid #f1f5f9;">
      <div style="font-size:12px;font-weight:600;letter-spacing:0.04em;color:#64748b;">%s</div>
      <h1 style="margin:8px 0 0;font-size:20px;font-weight:600;letter-spacing:-0.015em;color:#0f172a;">%s</h1>
    </div>
    <div style="padding:26px 32px;font-size:14px;line-height:1.65;color:#334155;">
      %s
    </div>
    <div style="padding:18px 32px;background:#f8fafc;border-top:1px solid #f1f5f9;">
      <p style="margin:0;font-size:12px;font-weight:600;color:#475569;">%s</p>
      %s
    </div>
  </div>
</body>
</html>`, html.EscapeString(bizName), html.EscapeString(title), innerHTML, html.EscapeString(bizName), contactLine)
}

func applySampleDefaults(vars map[string]string, currency, baseURL string) {
	setIfMissing := func(k, v string) {
		if strings.TrimSpace(vars[k]) == "" {
			vars[k] = v
		}
	}
	setIfMissing("po_number", "PO-00042")
	setIfMissing("order_number", "ORD-20261205-001")
	setIfMissing("order_date", time.Now().Format("02 Jan 2006"))
	setIfMissing("expected_date", time.Now().AddDate(0, 0, 5).Format("02 Jan 2006"))
	setIfMissing("supplier_name", "Dhaka Traders Wholesale")
	setIfMissing("supplier_contact", "Rahim Uddin")
	setIfMissing("customer_name", "Karim Mia")
	setIfMissing("payment_method", "Cash")
	setIfMissing("total_amount", formatMoneyCode(currency, 16250.00))
	setIfMissing("public_po_url", baseURL+"/po/sample-preview-token")
	setIfMissing("items_table", fmt.Sprintf(`<table style="width:100%%;border-collapse:collapse;margin:16px 0;font-size:13px;">
<thead><tr style="background:#f8fafc;border-bottom:2px solid #e2e8f0;text-align:left;"><th style="padding:10px 8px;color:#475569;">Item</th><th style="padding:10px 8px;color:#475569;">SKU</th><th style="padding:10px 8px;text-align:right;color:#475569;">Qty</th><th style="padding:10px 8px;text-align:right;color:#475569;">Total</th></tr></thead>
<tbody>
<tr style="border-bottom:1px solid #e2e8f0;"><td style="padding:10px 8px;font-weight:600;">Basmati Rice 5kg</td><td style="padding:10px 8px;font-family:monospace;color:#64748b;">RICE-5KG-01</td><td style="padding:10px 8px;text-align:right;">25 bag</td><td style="padding:10px 8px;text-align:right;font-weight:600;">%s</td></tr>
<tr style="border-bottom:1px solid #e2e8f0;"><td style="padding:10px 8px;font-weight:600;">Refined Sugar 1kg</td><td style="padding:10px 8px;font-family:monospace;color:#64748b;">SUGAR-1KG-01</td><td style="padding:10px 8px;text-align:right;">30 pk</td><td style="padding:10px 8px;text-align:right;font-weight:600;">%s</td></tr>
</tbody></table>`, formatMoneyCode(currency, 12500.00), formatMoneyCode(currency, 3750.00)))
	setIfMissing("summary_cards", fmt.Sprintf(`<table style="width:100%%;border-collapse:separate;border-spacing:8px;margin:12px -8px;"><tr>
<td style="background:#f8fafc;border:1px solid #e2e8f0;border-radius:10px;padding:12px;"><div style="font-size:11px;color:#64748b;">Revenue</div><div style="font-size:18px;font-weight:700;margin-top:4px;">%s</div></td>
<td style="background:#f8fafc;border:1px solid #e2e8f0;border-radius:10px;padding:12px;"><div style="font-size:11px;color:#64748b;">Gross Profit</div><div style="font-size:18px;font-weight:700;margin-top:4px;color:#059669;">%s</div></td>
</tr></table>`, formatMoneyCode(currency, 73045.00), formatMoneyCode(currency, 12335.00)))
}

func defaultTemplatesMap() map[string]domain.DocumentTemplate {
	return map[string]domain.DocumentTemplate{
		"email_po_supplier": {
			Code:        "email_po_supplier",
			Kind:        "email",
			Name:        "Purchase Order to Supplier",
			Description: "Sent to suppliers when issuing a Purchase Order, including a secure link to view and confirm the order.",
			Subject:     "Purchase Order {{po_number}} from {{business_name}}",
			BodyHTML: `<p>Dear {{supplier_contact}},</p>
<p>Please find our purchase order <strong>{{po_number}}</strong> dated <strong>{{order_date}}</strong> for <strong>{{supplier_name}}</strong>.</p>
{{items_table}}
<p style="margin-top:16px;"><strong>Total Amount:</strong> {{total_amount}}<br/><strong>Expected Delivery:</strong> {{expected_date}}</p>
<p>{{notes}}</p>
<p style="margin:24px 0;"><a href="{{public_po_url}}" style="display:inline-block;padding:12px 22px;background:{{accent_color}};color:#ffffff;text-decoration:none;border-radius:10px;font-weight:600;">View &amp; Confirm Purchase Order</a></p>
<p style="font-size:12px;color:#64748b;">Or open this link directly: <a href="{{public_po_url}}">{{public_po_url}}</a></p>
<p>Thank you,<br/><strong>{{business_name}}</strong></p>`,
			AccentColor: "#4f46e5",
			ConfigJSON:  `{"includePublicLink":true,"showUnitPrices":true,"showNotes":true}`,
			IsActive:    true,
		},
		"email_customer_invoice": {
			Code:        "email_customer_invoice",
			Kind:        "email",
			Name:        "Customer Sales Invoice",
			Description: "Digital receipt and sales invoice emailed to customers after checkout or on request.",
			Subject:     "Invoice {{order_number}} from {{business_name}}",
			BodyHTML: `<p>Hello {{customer_name}},</p>
<p>Thank you for shopping with <strong>{{business_name}}</strong>. Here is a summary of your order <strong>{{order_number}}</strong> placed on {{order_date}}.</p>
{{items_table}}
<p style="margin-top:16px;"><strong>Total Paid:</strong> {{total_amount}}<br/><strong>Payment Method:</strong> {{payment_method}}</p>
<p style="font-size:13px;color:#475569;">{{footer_note}}</p>
<p>Warm regards,<br/><strong>{{business_name}}</strong></p>`,
			AccentColor: "#0d9488",
			ConfigJSON:  `{"showTax":true,"showPaymentMethod":true,"footerNote":"Thank you for your business!"}`,
			IsActive:    true,
		},
		"email_low_stock": {
			Code:        "email_low_stock",
			Kind:        "email",
			Name:        "Low Stock Alert Digest",
			Description: "Automated alert sent to store managers when items fall below reorder threshold.",
			Subject:     "Action Needed: Low Stock Alert — {{business_name}}",
			BodyHTML: `<p>Hello {{recipient_name}},</p>
<p>The following products are running low on stock and may need replenishment soon:</p>
{{items_table}}
<p style="margin-top:16px;">Sign in to <strong>{{business_name}}</strong> to review stock levels and issue supplier purchase orders in one click.</p>`,
			AccentColor: "#d97706",
			ConfigJSON:  `{"showReorderSuggestion":true}`,
			IsActive:    true,
		},
		"email_daily_report": {
			Code:        "email_daily_report",
			Kind:        "email",
			Name:        "Daily Sales & Purchase Briefing",
			Description: "End-of-day summary of store revenue, gross profit, orders, and incoming stock.",
			Subject:     "Daily Briefing ({{report_date}}) — {{business_name}}",
			BodyHTML: `<p>Hello {{recipient_name}},</p>
<p>Here is your daily commerce summary for <strong>{{business_name}}</strong> on <strong>{{report_date}}</strong>:</p>
{{summary_cards}}
<p style="margin-top:16px;">Open your Reports workspace for full drill-downs and exports.</p>`,
			AccentColor: "#4f46e5",
			ConfigJSON:  `{"includeTopProducts":true,"includePayments":true}`,
			IsActive:    true,
		},
		"invoice_sales": {
			Code:        "invoice_sales",
			Kind:        "invoice",
			Name:        "Sales Invoice & Receipt Layout",
			Description: "Controls branding, columns, tax breakdown, and footer terms for printable A4/PDF sales invoices.",
			Subject:     "SALES INVOICE",
			BodyHTML:    `<p>Thank you for your business. Goods sold are covered under our standard store return and warranty policy.</p>`,
			AccentColor: "#4f46e5",
			ConfigJSON:  `{"paperSize":"A4","showLogo":true,"showSKU":true,"showTax":true,"showWarranty":true,"showSignature":false,"paymentTerms":"Due on receipt","footerNote":"Thank you for your business!"}`,
			IsActive:    true,
		},
		"invoice_purchase_order": {
			Code:        "invoice_purchase_order",
			Kind:        "invoice",
			Name:        "Supplier Purchase Order Document",
			Description: "Controls branding, terms, delivery instructions, and signature block on shareable & printable Purchase Orders.",
			Subject:     "PURCHASE ORDER",
			BodyHTML:    `<p>Please confirm receipt of this Purchase Order via the link above and notify us promptly of any backorders or pricing discrepancies.</p>`,
			AccentColor: "#4f46e5",
			ConfigJSON:  `{"paperSize":"A4","showLogo":true,"showSKU":true,"showUnitPrices":true,"showSignature":true,"paymentTerms":"Net 30","shippingInstructions":"Deliver to main receiving dock during business hours (9:00 AM – 6:00 PM).","footerNote":"Authorized Purchase Order — Quantify Commerce OS"}`,
			IsActive:    true,
		},
	}
}
