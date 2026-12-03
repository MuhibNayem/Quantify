package handlers

import (
	"inventory/backend/internal/errors"
	"inventory/backend/internal/services"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
)

type RoleHandler struct {
	service services.RoleService
	sync    *services.RoleSyncService
}

func NewRoleHandler(service services.RoleService) *RoleHandler {
	return &RoleHandler{service: service}
}

func (h *RoleHandler) WithRoleSync(sync *services.RoleSyncService) *RoleHandler {
	h.sync = sync
	return h
}

func (h *RoleHandler) reconcile(c *gin.Context) error {
	if h.sync == nil || !h.sync.Enabled() {
		return nil
	}
	_, err := h.sync.SyncAll(c.Request.Context())
	return err
}

func (h *RoleHandler) syncError(c *gin.Context, err error) {
	c.Error(errors.NewAppError("Role saved locally but Keycloak synchronization failed: "+err.Error(), http.StatusBadGateway, err))
}

// ListRoles godoc
// @Summary List all roles
// @Tags roles
// @Produce json
// @Security BearerAuth
// @Success 200 {array} object
// @Router /roles [get]
func (h *RoleHandler) ListRoles(c *gin.Context) {
	roles, err := h.service.ListRoles()
	if err != nil {
		c.Error(errors.NewAppError("Failed to list roles", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, roles)
}

// CreateRole godoc
// @Summary Create a new role
// @Tags roles
// @Accept json
// @Produce json
// @Param role body object true "Role data"
// @Security BearerAuth
// @Success 201 {object} object
// @Router /roles [post]
func (h *RoleHandler) CreateRole(c *gin.Context) {
	var req struct {
		Name        string `json:"name" binding:"required"`
		Description string `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewAppError("Invalid request", http.StatusBadRequest, err))
		return
	}

	role, err := h.service.CreateRole(req.Name, req.Description)
	if err != nil {
		c.Error(errors.NewAppError("Failed to create role", http.StatusBadRequest, err))
		return
	}
	if err := h.reconcile(c); err != nil {
		h.syncError(c, err)
		return
	}
	c.JSON(http.StatusCreated, role)
}

// UpdateRole godoc
// @Summary Update role details
// @Tags roles
// @Accept json
// @Produce json
// @Param id path int true "Role ID"
// @Param role body object true "Role data"
// @Security BearerAuth
// @Success 200 {object} object
// @Router /roles/{id} [put]
func (h *RoleHandler) UpdateRole(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var req struct {
		Name        string `json:"name" binding:"required"`
		Description string `json:"description"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewAppError("Invalid request", http.StatusBadRequest, err))
		return
	}

	role, err := h.service.UpdateRole(uint(id), req.Name, req.Description)
	if err != nil {
		c.Error(errors.NewAppError("Failed to update role", http.StatusBadRequest, err))
		return
	}
	if err := h.reconcile(c); err != nil {
		h.syncError(c, err)
		return
	}
	c.JSON(http.StatusOK, role)
}

// DeleteRole godoc
// @Summary Delete a custom role
// @Tags roles
// @Param id path int true "Role ID"
// @Security BearerAuth
// @Success 204 "No content"
// @Router /roles/{id} [delete]
func (h *RoleHandler) DeleteRole(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	if err := h.service.DeleteRole(uint(id)); err != nil {
		c.Error(errors.NewAppError("Failed to delete role", http.StatusBadRequest, err))
		return
	}
	if err := h.reconcile(c); err != nil {
		h.syncError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

// ListPermissions godoc
// @Summary List all available system permissions
// @Tags roles
// @Produce json
// @Security BearerAuth
// @Success 200 {array} object
// @Router /permissions [get]
func (h *RoleHandler) ListPermissions(c *gin.Context) {
	perms, err := h.service.ListPermissions()
	if err != nil {
		c.Error(errors.NewAppError("Failed to list permissions", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, perms)
}

// UpdateRolePermissions godoc
// @Summary Assign permissions to a role
// @Tags roles
// @Accept json
// @Produce json
// @Param id path int true "Role ID"
// @Param body body object true "Permission IDs"
// @Security BearerAuth
// @Success 200 "OK"
// @Router /roles/{id}/permissions [put]
func (h *RoleHandler) UpdateRolePermissions(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var req struct {
		PermissionIDs []uint `json:"permission_ids"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.Error(errors.NewAppError("Invalid request", http.StatusBadRequest, err))
		return
	}

	authUserID, exists := c.Get("user_id")
	if !exists {
		c.Error(errors.NewAppError("Authenticated user not found", http.StatusUnauthorized, nil))
		return
	}
	userID := authUserID.(uint)

	if err := h.service.UpdateRolePermissions(uint(id), req.PermissionIDs, userID); err != nil {
		c.Error(errors.NewAppError("Failed to update permissions", http.StatusBadRequest, err))
		return
	}
	if err := h.reconcile(c); err != nil {
		h.syncError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// SyncRoles godoc
// @Summary Reconcile all local roles and permissions into Keycloak
// @Tags roles
// @Security BearerAuth
// @Success 200 {object} services.RoleSyncResult
// @Failure 502 {object} map[string]interface{} "Keycloak synchronization failed"
// @Router /roles/sync [post]
func (h *RoleHandler) SyncRoles(c *gin.Context) {
	if h.sync == nil || !h.sync.Enabled() {
		c.Error(errors.NewAppError("Keycloak role synchronization is not configured", http.StatusServiceUnavailable, services.ErrRoleSyncDisabled))
		return
	}
	result, err := h.sync.SyncAll(c.Request.Context())
	if err != nil {
		c.Error(errors.NewAppError("Role synchronization failed: "+err.Error(), http.StatusBadGateway, err))
		return
	}
	c.JSON(http.StatusOK, result)
}

// RoleSyncStatus godoc
// @Summary Report local-to-Keycloak role drift
// @Tags roles
// @Security BearerAuth
// @Success 200 {object} services.RoleSyncValidation
// @Router /roles/sync/status [get]
func (h *RoleHandler) RoleSyncStatus(c *gin.Context) {
	if h.sync == nil || !h.sync.Enabled() {
		c.JSON(http.StatusOK, gin.H{"enabled": false, "inSync": false})
		return
	}
	validation, err := h.sync.Validate(c.Request.Context())
	if err != nil {
		c.Error(errors.NewAppError("Role validation failed: "+err.Error(), http.StatusBadGateway, err))
		return
	}
	c.JSON(http.StatusOK, validation)
}
