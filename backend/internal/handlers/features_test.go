package handlers

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/config"
)

func TestFeaturesReturnsConfiguredFlags(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{
		PricingEngine:      true,
		UOMPurchasing:      true,
		OfflineIdempotency: true,
	}
	handler := NewFeatureHandler(cfg)
	router := gin.New()
	router.GET("/features", handler.GetFeatures)

	req := httptest.NewRequest("GET", "/features", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	require.Equal(t, 200, w.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, true, body["pricingEngine"])
	assert.Equal(t, true, body["uomPurchasing"])
	assert.Equal(t, true, body["offlineIdempotency"])
}
