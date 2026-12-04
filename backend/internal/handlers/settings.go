package handlers

import (
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/services"

	"github.com/gin-gonic/gin"
)

type SettingsHandler struct {
	service services.SettingsService
}

func NewSettingsHandler(service services.SettingsService) *SettingsHandler {
	return &SettingsHandler{service: service}
}

type SettingDescriptor struct {
	Type     string
	Validate func(v string) error
}

var settingDescriptors = map[string]SettingDescriptor{
	"tax_rate_percentage": {
		Type:     "number",
		Validate: numericRange(0, 100),
	},
	"currency": {
		Type: "string",
		Validate: func(v string) error {
			if len(v) != 3 {
				return errors.New("must be a 3-letter code")
			}
			return nil
		},
	},
	"currency_code": {
		Type: "string",
		Validate: func(v string) error {
			if len(v) != 3 {
				return errors.New("must be a 3-letter code")
			}
			return nil
		},
	},
	"currency_symbol":                     {Type: "string"},
	"business_name":                       {Type: "string"},
	"timezone":                            {Type: "string"},
	"locale":                              {Type: "string"},
	"loyalty.tier_silver":                 {Type: "number", Validate: numericRange(0, 1000000)},
	"loyalty.tier_gold":                   {Type: "number", Validate: numericRange(0, 1000000)},
	"loyalty.tier_platinum":               {Type: "number", Validate: numericRange(0, 1000000)},
	"loyalty.earning_rate":                {Type: "number", Validate: numericRange(0, 1)},
	"loyalty.redemption_rate":             {Type: "number", Validate: numericRange(0, 1)},
	"loyalty.points_earning_rate":         {Type: "number", Validate: numericRange(0, 1)},
	"loyalty.points_redemption_rate":      {Type: "number", Validate: numericRange(0, 1)},
	"return_window_days":                  {Type: "number", Validate: numericRange(0, 365)},
	"manual_discount_enabled":             {Type: "boolean", Validate: booleanValue},
	"manual_discount_max_percent":         {Type: "number", Validate: numericRange(0, 100)},
	"manual_discount_max_amount":          {Type: "number", Validate: numericRange(0, 100000000)},
	"manual_discount_require_reason":      {Type: "boolean", Validate: booleanValue},
	"price_override_enabled":              {Type: "boolean", Validate: booleanValue},
	"price_override_require_reason":       {Type: "boolean", Validate: booleanValue},
	"price_override_max_discount_percent": {Type: "number", Validate: numericRange(0, 100)},
	"price_override_min_margin_percent":   {Type: "number", Validate: numericRange(0, 100)},
	"price_override_allow_below_cost":     {Type: "boolean", Validate: booleanValue},
	// Keys the settings screen writes with underscore names. The dotted
	// loyalty.* aliases above are kept for older API clients.
	"loyalty_points_earning_rate":    {Type: "number", Validate: numericRange(0, 1000)},
	"loyalty_points_redemption_rate": {Type: "number", Validate: numericRange(0, 1000)},
	"loyalty_tier_silver":            {Type: "number", Validate: numericRange(0, 100000000)},
	"loyalty_tier_gold":              {Type: "number", Validate: numericRange(0, 100000000)},
	"loyalty_tier_platinum":          {Type: "number", Validate: numericRange(0, 100000000)},
	"privacy_policy":                 {Type: "long_text", Validate: maxLength(50000)},
	"terms_of_service":               {Type: "long_text", Validate: maxLength(50000)},
	"ai_wake_up_time":                {Type: "string", Validate: clockTime},
	// Look up unknown barcodes in public & optional commercial product databases.
	"barcode_online_lookup": {Type: "boolean", Validate: booleanValue},
	// Receipt & invoice printing preferences (supports both Thermal and Normal/PDF).
	"print_default_format":     {Type: "string", Validate: oneOf("thermal", "pdf")},
	"print_thermal_width":      {Type: "string", Validate: oneOf("58mm", "80mm")},
	"print_pdf_paper_size":     {Type: "string", Validate: oneOf("A4", "Letter")},
	"print_auto_open_pos":      {Type: "boolean", Validate: booleanValue},
	"print_show_sku":           {Type: "boolean", Validate: booleanValue},
	"print_show_tax_breakdown": {Type: "boolean", Validate: booleanValue},
	"print_business_address":   {Type: "string", Validate: maxLength(300)},
	"print_business_phone":     {Type: "string", Validate: maxLength(80)},
	"print_tax_id":             {Type: "string", Validate: maxLength(80)},
	"print_header_note":        {Type: "string", Validate: maxLength(200)},
	"print_footer_note":        {Type: "string", Validate: maxLength(500)},
	// Scheduled sales & purchase reports.
	"report_schedule_enabled": {Type: "boolean", Validate: booleanValue},
	"report_frequency":        {Type: "string", Validate: oneOf("daily", "weekly", "monthly")},
	"report_send_time":        {Type: "string", Validate: clockTime},
	"report_weekday":          {Type: "number", Validate: numericRange(1, 7)},
	"report_month_day":        {Type: "number", Validate: numericRange(1, 28)},
	"report_channel_in_app":   {Type: "boolean", Validate: booleanValue},
	"report_channel_email":    {Type: "boolean", Validate: booleanValue},
	"report_email_recipients": {Type: "string", Validate: emailList},
	// Batch pricing & inventory costing (IAS 2: FIFO/FEFO or weighted average; LIFO not permitted).
	"batch_pricing_mode":          {Type: "string", Validate: oneOf("catalog", "batch")},
	"batch_price_enforce_mrp":     {Type: "boolean", Validate: booleanValue},
	"batch_reprice_prompt":        {Type: "boolean", Validate: booleanValue},
	"inventory_costing_method":    {Type: "string", Validate: oneOf("fefo", "fifo", "wac")},
	"inventory_costing_effective": {Type: "string", Validate: maxLength(40)},
	// Warranty & serial tracking.
	"warranty_enabled":          {Type: "boolean", Validate: booleanValue},
	"warranty_default_days":     {Type: "number", Validate: numericRange(0, 3650)},
	"warranty_print_on_receipt": {Type: "boolean", Validate: booleanValue},
	"warranty_terms_footer":     {Type: "long_text", Validate: maxLength(2000)},
}

func maxLength(n int) func(string) error {
	return func(v string) error {
		if len(v) > n {
			return fmt.Errorf("must be at most %d characters", n)
		}
		return nil
	}
}

func oneOf(values ...string) func(string) error {
	return func(v string) error {
		for _, x := range values {
			if v == x {
				return nil
			}
		}
		return fmt.Errorf("must be one of %s", strings.Join(values, ", "))
	}
}

// emailList accepts an empty value or comma-separated addresses (max 20).
func emailList(v string) error {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	if len(parts) > 20 {
		return errors.New("at most 20 recipients")
	}
	for _, p := range parts {
		if _, err := mail.ParseAddress(strings.TrimSpace(p)); err != nil {
			return fmt.Errorf("%q is not a valid email address", strings.TrimSpace(p))
		}
	}
	return nil
}

// clockTime accepts a 24-hour HH:MM value.
func clockTime(v string) error {
	if _, err := time.Parse("15:04", v); err != nil || len(v) != 5 {
		return errors.New("must be a time in HH:MM (24-hour) format")
	}
	return nil
}

func booleanValue(v string) error {
	if v != "true" && v != "false" && v != "1" && v != "0" {
		return errors.New("must be true or false")
	}
	return nil
}

func numericRange(min, max float64) func(string) error {
	return func(v string) error {
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return errors.New("not a number")
		}
		if f < min || f > max {
			return fmt.Errorf("must be between %v and %v", min, max)
		}
		return nil
	}
}

// GetSettings godoc
// @Summary Get all settings
// @Description Retrieves all system settings
// @Tags settings
// @Produce json
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /settings [get]
func (h *SettingsHandler) GetSettings(c *gin.Context) {
	settings, err := h.service.GetAllSettings()
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch settings", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, settings)
}

// UpdateSetting godoc
// @Summary Update a setting
// @Description Updates a system setting value
// @Tags settings
// @Accept json
// @Produce json
// @Param setting body object{key=string,value=string} true "Setting key and value"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /settings [put]
func (h *SettingsHandler) UpdateSetting(c *gin.Context) {
	var req struct {
		Key   string      `json:"key"`
		Value interface{} `json:"value"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid payload", http.StatusBadRequest, err))
		return
	}
	descriptor, ok := settingDescriptors[req.Key]
	if !ok {
		c.Error(appErrors.NewAppError("Unknown setting: "+req.Key, http.StatusBadRequest, nil))
		return
	}
	valueStr := fmt.Sprintf("%v", req.Value)
	if descriptor.Validate != nil {
		if err := descriptor.Validate(valueStr); err != nil {
			c.Error(appErrors.NewAppError("Invalid value: "+err.Error(), http.StatusBadRequest, err))
			return
		}
	}
	authUserID, exists := c.Get("user_id")
	if !exists {
		c.Error(appErrors.NewAppError("Authenticated user not found", http.StatusUnauthorized, nil))
		return
	}
	userID := authUserID.(uint)
	if err := h.service.UpdateSetting(req.Key, valueStr, userID); err != nil {
		c.Error(appErrors.NewAppError("Failed to update setting", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Setting updated"})
}

// GetPublicConfigurations godoc
// @Summary Get public configurations
// @Description Retrieves publicly accessible system configurations
// @Tags settings
// @Produce json
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /settings/configurations [get]
func (h *SettingsHandler) GetPublicConfigurations(c *gin.Context) {
	settings, err := h.service.GetPublicSettings()
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to fetch configurations", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, settings)
}
