package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"inventory/backend/internal/config"
)

type FeatureHandler struct {
	cfg *config.Config
}

func NewFeatureHandler(cfg *config.Config) *FeatureHandler {
	return &FeatureHandler{cfg: cfg}
}

// GetFeatures godoc
// @Summary Effective feature flags
// @Tags system
// @Produce json
// @Success 200 {object} map[string]interface{}
// @Router /features [get]
func (h *FeatureHandler) GetFeatures(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"pricingEngine":      h.cfg.PricingEngine,
		"uomPurchasing":      h.cfg.UOMPurchasing,
		"offlineIdempotency": h.cfg.OfflineIdempotency,
	})
}
