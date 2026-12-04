package handlers

import (
	"context"
	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/pii"
	"inventory/backend/internal/requests"
	"inventory/backend/internal/services"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type CRMHandler struct {
	crmService services.CRMService
	db         *gorm.DB
}

func NewCRMHandler(crmService services.CRMService, db *gorm.DB) *CRMHandler {
	return &CRMHandler{crmService: crmService, db: db}
}

// ListCustomers godoc
// @Summary List customers
// @Description Get a paginated list of customers with optional search
// @Tags crm
// @Accept json
// @Produce json
// @Param page query int false "Page number" default(1)
// @Param limit query int false "Items per page" default(50)
// @Param q query string false "Search query"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/customers [get]
func (h *CRMHandler) ListCustomers(c *gin.Context) {
	page, limit, offset := parseGridPageLimit(c, 50, 200)
	search := strings.TrimSpace(c.Query("q"))
	nameFilter := strings.TrimSpace(c.Query("name"))
	emailFilter := strings.TrimSpace(c.Query("email"))
	phoneFilter := strings.TrimSpace(c.Query("phone"))
	tierFilter := strings.TrimSpace(c.Query("tier"))
	sortBy := strings.TrimSpace(c.Query("sortBy"))

	if h.db != nil && (nameFilter != "" || emailFilter != "" || phoneFilter != "" || tierFilter != "" || sortBy != "") {
		q := h.db.WithContext(c.Request.Context()).Model(&domain.User{}).
			Joins("JOIN roles ON roles.id = users.role_id").
			Joins("LEFT JOIN loyalty_accounts la ON la.user_id = users.id AND la.deleted_at IS NULL").
			Where("roles.name = ?", "Customer")
		if search != "" {
			like := "%" + strings.ToLower(search) + "%"
			q = q.Where("(LOWER(users.first_name) LIKE ? OR LOWER(users.last_name) LIKE ? OR LOWER(users.username) LIKE ? OR LOWER(users.email) LIKE ? OR LOWER(users.phone_number) LIKE ?)", like, like, like, like, like)
		}
		if nameFilter != "" {
			like := "%" + strings.ToLower(nameFilter) + "%"
			q = q.Where("(LOWER(users.first_name) LIKE ? OR LOWER(users.last_name) LIKE ? OR LOWER(users.username) LIKE ?)", like, like, like)
		}
		if tierFilter != "" {
			q = q.Where("UPPER(COALESCE(la.tier, 'Bronze')) = ?", strings.ToUpper(tierFilter))
		}

		orderClause := parseGridSort(c, map[string]string{
			"name":       "users.first_name",
			"email":      "users.email",
			"phone":      "users.phone_number",
			"tier":       "COALESCE(la.tier, 'Bronze')",
			"points":     "COALESCE(la.points, 0)",
			"createdat":  "users.created_at",
			"created_at": "users.created_at",
		}, "users.created_at DESC") + ", users.id DESC"

		// Email/Phone may be PII-encrypted at rest (decrypted in AfterFind); apply substring filter post-decrypt when requested
		if emailFilter != "" || phoneFilter != "" {
			var allUsers []domain.User
			if err := q.Preload("Role").Preload("LoyaltyAccount").Order(orderClause).Find(&allUsers).Error; err != nil {
				c.Error(appErrors.NewAppError("Failed to list customers", http.StatusInternalServerError, err))
				return
			}
			eNeedle := strings.ToLower(emailFilter)
			pNeedle := strings.ToLower(phoneFilter)
			filtered := make([]domain.User, 0, len(allUsers))
			for _, u := range allUsers {
				if eNeedle != "" && !strings.Contains(strings.ToLower(u.Email), eNeedle) {
					continue
				}
				if pNeedle != "" && !strings.Contains(strings.ToLower(u.PhoneNumber), pNeedle) {
					continue
				}
				filtered = append(filtered, u)
			}
			total := int64(len(filtered))
			start := offset
			if start > len(filtered) {
				start = len(filtered)
			}
			end := start + limit
			if end > len(filtered) {
				end = len(filtered)
			}
			c.JSON(http.StatusOK, gin.H{
				"users":        filtered[start:end],
				"totalItems":   total,
				"currentPage":  page,
				"totalPages":   (total + int64(limit) - 1) / int64(limit),
				"itemsPerPage": limit,
			})
			return
		}

		var total int64
		if err := q.Count(&total).Error; err != nil {
			c.Error(appErrors.NewAppError("Failed to count customers", http.StatusInternalServerError, err))
			return
		}

		var users []domain.User
		if err := q.Preload("Role").Preload("LoyaltyAccount").Order(orderClause).Limit(limit).Offset(offset).Find(&users).Error; err != nil {
			c.Error(appErrors.NewAppError("Failed to list customers", http.StatusInternalServerError, err))
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"users":        users,
			"totalItems":   total,
			"currentPage":  page,
			"totalPages":   (total + int64(limit) - 1) / int64(limit),
			"itemsPerPage": limit,
		})
		return
	}

	users, total, err := h.crmService.ListCustomers(page, limit, search)
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to list customers", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"users":        users,
		"totalItems":   total,
		"currentPage":  page,
		"totalPages":   (total + int64(limit) - 1) / int64(limit),
		"itemsPerPage": limit,
	})
}

// CreateCustomer godoc
// @Summary Create a new customer
// @Description Create a new customer account
// @Tags crm
// @Accept json
// @Produce json
// @Param customer body requests.CreateCustomerRequest true "Customer creation request"
// @Security BearerAuth
// @Success 201 {object} domain.User
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/customers [post]
func (h *CRMHandler) CreateCustomer(c *gin.Context) {
	var req requests.CreateCustomerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	user, err := h.crmService.CreateCustomer(c.Request.Context(), &req)
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to create customer", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusCreated, user)
}

// GetCustomer godoc
// @Summary Get customer by identifier
// @Description Get a customer by ID, email, phone, or username
// @Tags crm
// @Accept json
// @Produce json
// @Param identifier path string true "Customer identifier (ID, email, phone, or username)"
// @Security BearerAuth
// @Success 200 {object} domain.User
// @Failure 404 {object} map[string]interface{} "Customer not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/customers/{identifier} [get]
func (h *CRMHandler) GetCustomer(c *gin.Context) {
	identifier := c.Param("identifier")
	user, err := h.lookupCustomer(c.Request.Context(), identifier)
	if err != nil {
		// Always 404 for missing — no leak of which field matched
		c.Error(appErrors.NewAppError("Customer not found", http.StatusNotFound, err))
		return
	}
	c.JSON(http.StatusOK, user)
}

func (h *CRMHandler) customerQuery(ctx context.Context) *gorm.DB {
	return h.db.WithContext(ctx).
		Preload("Role").
		Joins("JOIN roles ON roles.id = users.role_id").
		Where("roles.name = ?", "Customer")
}

func (h *CRMHandler) lookupCustomerByID(ctx context.Context, id uint) (*domain.User, error) {
	var u domain.User
	if err := h.customerQuery(ctx).Where("users.id = ?", id).First(&u).Error; err != nil {
		return nil, err
	}
	return &u, nil
}

// lookupCustomer resolves natural identifiers only — email, phone, or
// username. Database IDs are resolved through the explicit /id/:id route so a
// numeric username or phone is never shadowed by an internal key.
func (h *CRMHandler) lookupCustomer(ctx context.Context, identifier string) (*domain.User, error) {
	identifier = strings.TrimSpace(identifier)
	if identifier == "" {
		return nil, gorm.ErrRecordNotFound
	}

	try := func(column string) (*domain.User, bool) {
		value := identifier
		if pii.Enabled() && (column == "email" || column == "phone_number") {
			var err error
			if column == "email" {
				value, err = pii.EncryptDeterministic(strings.ToLower(strings.TrimSpace(identifier)))
			} else {
				value, err = pii.EncryptDeterministic(strings.TrimSpace(identifier))
			}
			if err != nil {
				return nil, false
			}
		}
		var u domain.User
		err := h.customerQuery(ctx).Where("users."+column+" = ?", value).First(&u).Error
		return &u, err == nil
	}

	if strings.Contains(identifier, "@") {
		if user, ok := try("email"); ok {
			return user, nil
		}
	}
	if isPhone(identifier) {
		if user, ok := try("phone_number"); ok {
			return user, nil
		}
	}
	if user, ok := try("username"); ok {
		return user, nil
	}
	return nil, gorm.ErrRecordNotFound
}

// GetCustomerByID godoc
// @Summary Get customer by database ID
// @Description Explicit ID lookup for admin workflows.
// @Tags crm
// @Produce json
// @Param id path int true "Customer user ID"
// @Security BearerAuth
// @Success 200 {object} domain.User
// @Failure 404 {object} map[string]interface{} "Customer not found"
// @Router /crm/customers/id/{id} [get]
func (h *CRMHandler) GetCustomerByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.Error(appErrors.NewAppError("Invalid customer ID", http.StatusBadRequest, err))
		return
	}
	user, err := h.lookupCustomerByID(c.Request.Context(), uint(id))
	if err != nil {
		c.Error(appErrors.NewAppError("Customer not found", http.StatusNotFound, err))
		return
	}
	c.JSON(http.StatusOK, user)
}

// LookupCustomer godoc
// @Summary Look up a customer by natural identifier
// @Description Exact lookup by email, phone, or username (no ID).
// @Tags crm
// @Produce json
// @Param q query string true "Email, phone, or username"
// @Security BearerAuth
// @Success 200 {object} domain.User
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 404 {object} map[string]interface{} "Customer not found"
// @Router /crm/customers/lookup [get]
func (h *CRMHandler) LookupCustomer(c *gin.Context) {
	query := strings.TrimSpace(c.Query("q"))
	if query == "" {
		c.Error(appErrors.NewAppError("Query parameter 'q' is required", http.StatusBadRequest, nil))
		return
	}
	user, err := h.lookupCustomer(c.Request.Context(), query)
	if err != nil {
		c.Error(appErrors.NewAppError("Customer not found", http.StatusNotFound, err))
		return
	}
	c.JSON(http.StatusOK, user)
}

// GetChurnRiskByID godoc
// @Summary Get customer churn risk by database ID
// @Tags crm
// @Produce json
// @Param id path int true "Customer user ID"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 404 {object} map[string]interface{} "Customer not found"
// @Router /crm/customers/id/{id}/churn-risk [get]
func (h *CRMHandler) GetChurnRiskByID(c *gin.Context) {
	id, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.Error(appErrors.NewAppError("Invalid customer ID", http.StatusBadRequest, err))
		return
	}
	if _, err := h.lookupCustomerByID(c.Request.Context(), uint(id)); err != nil {
		c.Error(appErrors.NewAppError("Customer not found", http.StatusNotFound, err))
		return
	}
	risk, err := h.crmService.GetChurnRisk(uint(id))
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to analyze churn risk", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, risk)
}

func isPhone(s string) bool {
	for _, r := range s {
		if !(r >= '0' && r <= '9') && r != '-' && r != '+' && r != ' ' && r != '(' && r != ')' {
			return false
		}
	}
	return len(s) >= 7 && len(s) <= 20
}

// GetCustomerByUsername godoc
// @Summary Get customer by username
// @Description Get a customer by their username
// @Tags crm
// @Accept json
// @Produce json
// @Param username path string true "Username"
// @Security BearerAuth
// @Success 200 {object} domain.User
// @Failure 404 {object} map[string]interface{} "Customer not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/customers/username/{username} [get]
func (h *CRMHandler) GetCustomerByUsername(c *gin.Context) {
	username := c.Param("username")
	user, err := h.crmService.GetCustomerByUsername(username)
	if err != nil {
		c.Error(appErrors.NewAppError("Customer not found", http.StatusNotFound, err))
		return
	}
	c.JSON(http.StatusOK, user)
}

// GetCustomerByEmail godoc
// @Summary Get customer by email
// @Description Get a customer by their email address
// @Tags crm
// @Accept json
// @Produce json
// @Param email path string true "Email address"
// @Security BearerAuth
// @Success 200 {object} domain.User
// @Failure 404 {object} map[string]interface{} "Customer not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/customers/email/{email} [get]
func (h *CRMHandler) GetCustomerByEmail(c *gin.Context) {
	email := c.Param("email")
	user, err := h.crmService.GetCustomerByEmail(email)
	if err != nil {
		c.Error(appErrors.NewAppError("Customer not found", http.StatusNotFound, err))
		return
	}
	c.JSON(http.StatusOK, user)
}

// GetCustomerByPhone godoc
// @Summary Get customer by phone
// @Description Get a customer by their phone number
// @Tags crm
// @Accept json
// @Produce json
// @Param phone path string true "Phone number"
// @Security BearerAuth
// @Success 200 {object} domain.User
// @Failure 404 {object} map[string]interface{} "Customer not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/customers/phone/{phone} [get]
func (h *CRMHandler) GetCustomerByPhone(c *gin.Context) {
	phone := c.Param("phone")
	user, err := h.crmService.GetCustomerByPhone(phone)
	if err != nil {
		c.Error(appErrors.NewAppError("Customer not found", http.StatusNotFound, err))
		return
	}
	c.JSON(http.StatusOK, user)
}

// UpdateCustomer godoc
// @Summary Update a customer
// @Description Update customer details by user ID
// @Tags crm
// @Accept json
// @Produce json
// @Param id path int true "Customer user ID"
// @Param customer body requests.UpdateCustomerRequest true "Customer update request"
// @Security BearerAuth
// @Success 200 {object} domain.User
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/customers/id/{id} [put]
func (h *CRMHandler) UpdateCustomer(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.Error(appErrors.NewAppError("Invalid user ID", http.StatusBadRequest, err))
		return
	}

	var req requests.UpdateCustomerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	user, err := h.crmService.UpdateCustomer(uint(userID), &req)
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to update customer", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusOK, user)
}

// DeleteCustomer godoc
// @Summary Delete a customer
// @Description Delete a customer by user ID
// @Tags crm
// @Accept json
// @Produce json
// @Param id path int true "Customer user ID"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/customers/id/{id} [delete]
func (h *CRMHandler) DeleteCustomer(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("id"), 10, 32)
	if err != nil {
		c.Error(appErrors.NewAppError("Invalid user ID", http.StatusBadRequest, err))
		return
	}

	if err := h.crmService.DeleteCustomer(c.Request.Context(), uint(userID)); err != nil {
		c.Error(appErrors.NewAppError("Failed to delete customer", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusOK, gin.H{"message": "Customer deleted successfully"})
}

// GetLoyaltyAccount godoc
// @Summary Get loyalty account
// @Description Get loyalty account details for a customer
// @Tags crm
// @Accept json
// @Produce json
// @Param userId path int true "User ID"
// @Security BearerAuth
// @Success 200 {object} domain.LoyaltyAccount
// @Failure 404 {object} map[string]interface{} "Loyalty account not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/loyalty/{userId} [get]
func (h *CRMHandler) GetLoyaltyAccount(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("userId"), 10, 32)
	if err != nil {
		c.Error(appErrors.NewAppError("Invalid user ID", http.StatusBadRequest, err))
		return
	}

	account, err := h.crmService.GetLoyaltyAccount(uint(userID))
	if err != nil {
		c.Error(appErrors.NewAppError("Loyalty account not found", http.StatusNotFound, err))
		return
	}
	c.JSON(http.StatusOK, account)
}

// AddLoyaltyPoints godoc
// @Summary Add loyalty points
// @Description Add loyalty points to a customer's account
// @Tags crm
// @Accept json
// @Produce json
// @Param userId path int true "User ID"
// @Param points body object{points=int} true "Points to add"
// @Security BearerAuth
// @Success 200 {object} domain.LoyaltyAccount
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/loyalty/{userId}/points [post]
func (h *CRMHandler) AddLoyaltyPoints(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("userId"), 10, 32)
	if err != nil {
		c.Error(appErrors.NewAppError("Invalid user ID", http.StatusBadRequest, err))
		return
	}

	var req struct {
		Points int `json:"points"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	account, err := h.crmService.AddLoyaltyPoints(uint(userID), req.Points)
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to add loyalty points", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, account)
}

// RedeemLoyaltyPoints godoc
// @Summary Redeem loyalty points
// @Description Redeem loyalty points from a customer's account
// @Tags crm
// @Accept json
// @Produce json
// @Param userId path int true "User ID"
// @Param points body object{points=int} true "Points to redeem"
// @Security BearerAuth
// @Success 200 {object} domain.LoyaltyAccount
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/loyalty/{userId}/redeem [post]
func (h *CRMHandler) RedeemLoyaltyPoints(c *gin.Context) {
	userID, err := strconv.ParseUint(c.Param("userId"), 10, 32)
	if err != nil {
		c.Error(appErrors.NewAppError("Invalid user ID", http.StatusBadRequest, err))
		return
	}

	var req struct {
		Points int `json:"points"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	account, err := h.crmService.RedeemLoyaltyPoints(uint(userID), req.Points)
	if err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	c.JSON(http.StatusOK, account)
}

// GetChurnRisk godoc
// @Summary Get customer churn risk
// @Description Analyze and return churn risk assessment for a customer
// @Tags crm
// @Accept json
// @Produce json
// @Param identifier path string true "Customer identifier"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 404 {object} map[string]interface{} "Customer not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /crm/customers/{identifier}/churn-risk [get]
func (h *CRMHandler) GetChurnRisk(c *gin.Context) {
	identifier := c.Param("identifier")
	user, err := h.lookupCustomer(c.Request.Context(), identifier)
	if err != nil {
		c.Error(appErrors.NewAppError("Customer not found", http.StatusNotFound, err))
		return
	}

	risk, err := h.crmService.GetChurnRisk(user.ID)
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to analyze churn risk", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusOK, risk)
}
