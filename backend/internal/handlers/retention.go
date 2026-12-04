package handlers

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/services"
)

type RetentionHandler struct {
	service *services.RetentionService
	db      *gorm.DB
	enabled bool
}

func NewRetentionHandler(service *services.RetentionService, db *gorm.DB, enabled bool) *RetentionHandler {
	return &RetentionHandler{service: service, db: db, enabled: enabled}
}

// RunRetention godoc
// @Summary Run the deactivated-user retention pass
// @Tags operations
// @Security BearerAuth
// @Success 200 {object} services.RetentionResult
// @Failure 500 {object} map[string]interface{}
// @Router /operations/retention/run [post]
func (h *RetentionHandler) RunRetention(c *gin.Context) {
	result, err := h.service.PurgeDeactivatedUsers(c.Request.Context(), time.Now().UTC())
	if err != nil {
		c.Error(appErrors.NewAppError("Retention pass failed: "+err.Error(), http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, result)
}

// RetentionStatus godoc
// @Summary Report the retention policy and eligible user count
// @Tags operations
// @Security BearerAuth
// @Success 200 {object} map[string]interface{}
// @Router /operations/retention/status [get]
func (h *RetentionHandler) RetentionStatus(c *gin.Context) {
	eligible, err := h.service.EligibleCount(c.Request.Context(), time.Now().UTC())
	if err != nil {
		c.Error(appErrors.NewAppError("Retention status failed", http.StatusInternalServerError, err))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"enabled":  h.enabled,
		"eligible": eligible,
	})
}
