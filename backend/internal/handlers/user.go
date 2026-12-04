package handlers

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"inventory/backend/internal/auth"
	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/requests"
	"inventory/backend/internal/services"
)

type UserHandler struct {
	userRepo repository.UserRepository
	cfg      *config.Config
	identity *services.IdentityService
	roleSync *services.RoleSyncService
	db       *gorm.DB
}

func NewUserHandler(userRepo repository.UserRepository, cfg *config.Config, identity *services.IdentityService) *UserHandler {
	return &UserHandler{
		userRepo: userRepo,
		cfg:      cfg,
		identity: identity,
	}
}

func (h *UserHandler) WithRoleSync(sync *services.RoleSyncService) *UserHandler {
	h.roleSync = sync
	return h
}

func (h *UserHandler) WithDB(db *gorm.DB) *UserHandler {
	h.db = db
	return h
}

func (h *UserHandler) secureCookies() bool {
	if h.cfg == nil {
		return false
	}
	return auth.SecureCookies(h.cfg.AppEnv)
}

// ListUsers godoc
// @Summary List users with optional status and search filters
// @Description Retrieves all users, optionally filtered by status (approved/pending) and search query (username or ID). Supports pagination.
// @Tags users
// @Accept json
// @Produce json
// @Param status query string false "Filter by user status (approved, pending)"
// @Param q query string false "Search by username or ID"
// @Param page query int false "Page number (default: 1)"
// @Param limit query int false "Items per page (default: 50, max: 200)"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{} "Paginated list of users"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /users [get]
func (h *UserHandler) ListUsers(c *gin.Context) {
	page, limit, offset := parseGridPageLimit(c, 50, 200)
	status := strings.ToLower(strings.TrimSpace(c.Query("status")))
	search := strings.TrimSpace(c.Query("q"))
	usernameFilter := strings.TrimSpace(c.Query("username"))
	emailFilter := strings.TrimSpace(c.Query("email"))
	roleFilter := strings.TrimSpace(c.Query("role"))
	sortBy := strings.TrimSpace(c.Query("sortBy"))

	if h.db != nil && (usernameFilter != "" || emailFilter != "" || roleFilter != "" || sortBy != "") {
		q := h.db.WithContext(c.Request.Context()).Model(&domain.User{})
		if status == "approved" {
			q = q.Where("users.is_active = ?", true)
		} else if status == "pending" {
			q = q.Where("users.is_active = ?", false)
		}
		if search != "" {
			like := "%" + strings.ToLower(search) + "%"
			q = q.Where("(LOWER(users.username) LIKE ? OR LOWER(users.first_name) LIKE ? OR LOWER(users.last_name) LIKE ? OR LOWER(users.email) LIKE ?)", like, like, like, like)
		}
		if usernameFilter != "" {
			like := "%" + strings.ToLower(usernameFilter) + "%"
			q = q.Where("(LOWER(users.username) LIKE ? OR LOWER(users.first_name) LIKE ? OR LOWER(users.last_name) LIKE ?)", like, like, like)
		}
		if roleFilter != "" {
			q = q.Where("EXISTS (SELECT 1 FROM roles r WHERE r.id = users.role_id AND LOWER(r.name) = ?)", strings.ToLower(roleFilter))
		}

		orderClause := parseGridSort(c, map[string]string{
			"username":   "users.username",
			"email":      "users.email",
			"status":     "users.is_active",
			"createdat":  "users.created_at",
			"created_at": "users.created_at",
		}, "users.created_at DESC") + ", users.id DESC"

		// Email may be PII-encrypted at rest (decrypted in GORM AfterFind); filter in memory after decrypt when emailFilter is active
		if emailFilter != "" {
			var allUsers []domain.User
			if err := q.Preload("Role").Order(orderClause).Find(&allUsers).Error; err != nil {
				c.Error(appErrors.NewAppError("Failed to list users", http.StatusInternalServerError, err))
				return
			}
			needle := strings.ToLower(emailFilter)
			filtered := make([]domain.User, 0, len(allUsers))
			for _, u := range allUsers {
				if strings.Contains(strings.ToLower(u.Email), needle) {
					filtered = append(filtered, u)
				}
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
			c.Error(appErrors.NewAppError("Failed to count users", http.StatusInternalServerError, err))
			return
		}

		var users []domain.User
		if err := q.Preload("Role").Order(orderClause).Limit(limit).Offset(offset).Find(&users).Error; err != nil {
			c.Error(appErrors.NewAppError("Failed to list users", http.StatusInternalServerError, err))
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

	users, total, err := h.userRepo.ListUsers(page, limit, status, search)
	if err != nil {
		c.Error(appErrors.NewAppError("Failed to list users", http.StatusInternalServerError, err))
		return
	}

	// Return paginated response
	response := gin.H{
		"users":        users,
		"totalItems":   total,
		"currentPage":  page,
		"totalPages":   (total + int64(limit) - 1) / int64(limit),
		"itemsPerPage": limit,
	}

	c.JSON(http.StatusOK, response)
}

// GetCurrentUser godoc
// @Summary Get the authenticated user
// @Tags users
// @Produce json
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{} "Unauthorized"
// @Router /users/me [get]
func (h *UserHandler) GetCurrentUser(c *gin.Context) {
	userID, exists := c.Get("user_id")
	if !exists {
		c.Error(appErrors.NewAppError("Authenticated user not found", http.StatusUnauthorized, nil))
		return
	}
	uid, ok := userID.(uint)
	if !ok {
		c.Error(appErrors.NewAppError("Invalid user context", http.StatusInternalServerError, nil))
		return
	}

	user, err := h.userRepo.GetUserByID(strconv.FormatUint(uint64(uid), 10))
	if err != nil {
		c.Error(appErrors.NewAppError("User not found", http.StatusUnauthorized, err))
		return
	}

	permissions := make([]string, 0, len(user.Role.Permissions))
	for _, p := range user.Role.Permissions {
		permissions = append(permissions, p.Name)
	}

	// Ensure the SPA always has a usable CSRF token, even when the API and SPA
	// are on different subdomains and the cookie is not JS-readable.
	csrfToken := auth.CSRFTokenFromRequest(c)
	if csrfToken == "" {
		csrfToken, _ = auth.GenerateCSRFToken(uid)
	} else if valid, _ := auth.ValidateCSRFToken(csrfToken, uid); !valid {
		csrfToken, _ = auth.GenerateCSRFToken(uid)
	}
	if csrfToken != "" {
		auth.SetCSRFCookie(c, csrfToken, h.secureCookies())
	}

	c.JSON(http.StatusOK, gin.H{"user": user, "permissions": permissions, "csrfToken": csrfToken})
}

// GetUser godoc
// @Summary Get a user by ID
// @Tags users
// @Produce json
// @Security BearerAuth
// @Param id path string true "User ID"
// @Success 200 {object} map[string]interface{}
// @Failure 404 {object} map[string]interface{} "Not Found"
// @Router /users/{id} [get]
func (h *UserHandler) GetUser(c *gin.Context) {
	id := c.Param("id")
	user, err := h.userRepo.GetUserByID(id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("User not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch user", http.StatusInternalServerError, err))
		return
	}

	if !canAccessUser(c, user.ID) {
		c.Error(appErrors.NewAppError("Forbidden", http.StatusForbidden, nil))
		return
	}
	c.JSON(http.StatusOK, user)
}

// UpdateUser godoc
// @Summary Update user details
// @Description Update details of a specific user by ID
// @Tags users
// @Accept json
// @Produce json
// @Param id path int true "User ID"
// @Param user body requests.UserUpdateRequest true "User update request"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 401 {object} map[string]interface{} "Unauthorized"
// @Failure 404 {object} map[string]interface{} "User not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /users/{id} [put]
func (h *UserHandler) UpdateUser(c *gin.Context) {
	id := c.Param("id")
	var req requests.UserUpdateRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}

	user, err := h.userRepo.GetUserByID(id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("User not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch user", http.StatusInternalServerError, err))
		return
	}
	oldRoleName := user.Role.Name

	// Get the role of the authenticated user from the context
	authUserRoleVal, exists := c.Get("role")
	if !exists {
		c.Error(appErrors.NewAppError("User role not found in context", http.StatusInternalServerError, nil))
		return
	}

	authUserRole, _ := authUserRoleVal.(string)

	if !canAccessUser(c, user.ID) && authUserRole != "Admin" {
		c.Error(appErrors.NewAppError("Forbidden: cannot update this user", http.StatusForbidden, nil))
		return
	}

	// If the request includes a role change, ensure the authenticated user is an Admin
	if req.Role != "" && authUserRole != "Admin" {
		c.Error(appErrors.NewAppError("Only Admins can change user roles", http.StatusForbidden, nil))
		return
	}

	if req.Username != "" {
		user.Username = req.Username
	}
	if req.Role != "" {
		role, err := h.userRepo.GetRoleByName(req.Role)
		if err != nil {
			c.Error(appErrors.NewAppError("Invalid role", http.StatusBadRequest, err))
			return
		}
		if role.Name != oldRoleName && user.KeycloakSub == "" {
			c.Error(appErrors.NewAppError("Cannot change the role of a user that is not linked to Keycloak", http.StatusConflict, nil))
			return
		}
		user.RoleID = role.ID
		user.Role = *role
		user.RoleName = role.Name
	}
	if req.FirstName != "" {
		user.FirstName = req.FirstName
	}
	if req.LastName != "" {
		user.LastName = req.LastName
	}
	if req.Email != "" {
		user.Email = req.Email
	}
	if req.PhoneNumber != "" {
		user.PhoneNumber = req.PhoneNumber
	}
	if req.Address != "" {
		user.Address = req.Address
	}

	if err := h.userRepo.UpdateUser(user); err != nil {
		c.Error(appErrors.NewAppError("Failed to update user", http.StatusInternalServerError, err))
		return
	}

	if req.Role != "" && req.Role != oldRoleName {
		if h.roleSync != nil && h.roleSync.Enabled() {
			if _, err := h.roleSync.SyncAll(c.Request.Context()); err != nil {
				c.Error(appErrors.NewAppError("User role saved locally but Keycloak synchronization failed: "+err.Error(), http.StatusBadGateway, err))
				return
			}
			if err := h.roleSync.SyncUserRole(c.Request.Context(), user.KeycloakSub, user.Role.Name); err != nil {
				c.Error(appErrors.NewAppError("User role saved locally but Keycloak user-role synchronization failed: "+err.Error(), http.StatusBadGateway, err))
				return
			}
		}
		if h.identity != nil {
			_ = h.identity.InvalidateUserSessions(user.ID)
		}
	}

	c.JSON(http.StatusOK, user)
}

// ResetUserPassword godoc
// @Summary Reset a user's password through the identity provider
// @Tags users
// @Accept json
// @Produce json
// @Param id path int true "User ID"
// @Param password body map[string]string true "New password"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 400 {object} map[string]interface{} "Bad Request"
// @Failure 401 {object} map[string]interface{} "Unauthorized"
// @Failure 404 {object} map[string]interface{} "User not found"
// @Failure 502 {object} map[string]interface{} "Identity provider error"
// @Router /users/{id}/password [put]
func (h *UserHandler) ResetUserPassword(c *gin.Context) {
	var req struct {
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(appErrors.NewAppError("Invalid request payload", http.StatusBadRequest, err))
		return
	}
	user, err := h.userRepo.GetUserByID(c.Param("id"))
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("User not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch user", http.StatusInternalServerError, err))
		return
	}
	if err := validatePassword(req.Password, user.Username, user.Email); err != nil {
		c.Error(appErrors.NewAppError(err.Error(), http.StatusBadRequest, err))
		return
	}
	if h.identity == nil {
		c.Error(appErrors.NewAppError("Identity service unavailable", http.StatusServiceUnavailable, nil))
		return
	}
	if err := h.identity.ResetPassword(c.Request.Context(), user.ID, req.Password); err != nil {
		c.Error(appErrors.NewAppError("Failed to reset password", http.StatusBadGateway, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "Password reset successfully"})
}

// DeleteUser godoc
// @Summary Delete a user
// @Description Delete a specific user by ID
// @Tags users
// @Accept json
// @Produce json
// @Param id path int true "User ID"
// @Security BearerAuth
// @Success 204 "No Content"
// @Failure 401 {object} map[string]interface{} "Unauthorized"
// @Failure 404 {object} map[string]interface{} "User not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /users/{id} [delete]
func (h *UserHandler) DeleteUser(c *gin.Context) {
	id := c.Param("id")
	user, err := h.userRepo.GetUserByID(id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("User not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch user", http.StatusInternalServerError, err))
		return
	}

	if h.identity != nil {
		if err := h.identity.DeleteManagedUser(c.Request.Context(), user); err != nil {
			c.Error(appErrors.NewAppError("Failed to delete user", http.StatusInternalServerError, err))
			return
		}
	} else if err := h.userRepo.DeleteUser(user); err != nil {
		c.Error(appErrors.NewAppError("Failed to delete user", http.StatusInternalServerError, err))
		return
	}

	c.Status(http.StatusNoContent)
}

// ApproveUser godoc
// @Summary Approve a user
// @Description Activate a user's account by setting IsActive to true
// @Tags users
// @Accept json
// @Produce json
// @Param id path int true "User ID"
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Failure 401 {object} map[string]interface{} "Unauthorized"
// @Failure 404 {object} map[string]interface{} "User not found"
// @Failure 500 {object} map[string]interface{} "Internal Server Error"
// @Router /users/{id}/approve [put]
func (h *UserHandler) ApproveUser(c *gin.Context) {
	id := c.Param("id")
	user, err := h.userRepo.GetUserByID(id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("User not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch user", http.StatusInternalServerError, err))
		return
	}

	user.IsActive = true
	user.DeactivatedAt = nil
	if err := h.userRepo.UpdateUser(user); err != nil {
		c.Error(appErrors.NewAppError("Failed to approve user", http.StatusInternalServerError, err))
		return
	}

	c.JSON(http.StatusOK, user)
}

// DeactivateUser godoc
// @Summary Deactivate a user and start the retention clock
// @Tags users
// @Produce json
// @Param id path int true "User ID"
// @Security BearerAuth
// @Success 200 {object} domain.User
// @Failure 403 {object} map[string]interface{} "Only Admins may deactivate users"
// @Failure 404 {object} map[string]interface{} "User not found"
// @Router /users/{id}/deactivate [put]
func (h *UserHandler) DeactivateUser(c *gin.Context) {
	roleVal, _ := c.Get("role")
	if role, _ := roleVal.(string); role != "Admin" {
		c.Error(appErrors.NewAppError("Only Admins can deactivate users", http.StatusForbidden, nil))
		return
	}
	id := c.Param("id")
	user, err := h.userRepo.GetUserByID(id)
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			c.Error(appErrors.NewAppError("User not found", http.StatusNotFound, err))
			return
		}
		c.Error(appErrors.NewAppError("Failed to fetch user", http.StatusInternalServerError, err))
		return
	}
	user.IsActive = false
	if err := h.userRepo.UpdateUser(user); err != nil {
		c.Error(appErrors.NewAppError("Failed to deactivate user", http.StatusInternalServerError, err))
		return
	}
	if h.identity != nil {
		_ = h.identity.InvalidateUserSessions(user.ID)
	}
	actor, _ := c.Get("user_id")
	actorID, _ := actor.(uint)
	_ = repository.WriteAudit(c.Request.Context(), h.userRepoDB(), &domain.AuditLog{
		Action:   "USER_DEACTIVATE",
		Entity:   "User",
		EntityID: id,
		UserID:   actorID,
		Changes:  `{"isActive":false}`,
	})
	c.JSON(http.StatusOK, user)
}

func (h *UserHandler) userRepoDB() *gorm.DB {
	if h.db != nil {
		return h.db
	}
	return repository.DB()
}

func canAccessUser(c *gin.Context, targetUserID uint) bool {
	roleVal, roleExists := c.Get("role")
	requestorVal, userExists := c.Get("user_id")
	if !roleExists || !userExists {
		return false
	}

	role, _ := roleVal.(string)
	requestorID, _ := requestorVal.(uint)

	if role == "Admin" {
		return true
	}

	return requestorID == targetUserID
}
