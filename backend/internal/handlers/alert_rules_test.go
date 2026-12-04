package handlers

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/domain"
)

func callAlertRuleHandler(t *testing.T, fn func(*gin.Context), method string, productID uint) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	if productID > 0 {
		c.Params = gin.Params{{Key: "productId", Value: fmt.Sprint(productID)}}
	}
	c.Request = httptest.NewRequest(method, "/alerts", nil)
	fn(c)
	c.Writer.WriteHeaderNow() // flush status-only responses (204) to the recorder
	return w
}

func TestAlertRulesReadAndRemove(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupAlertTestDB(t)
	withRule := seedAlertTestProduct(t, db, "RULE-1")
	withoutRule := seedAlertTestProduct(t, db, "RULE-2")
	require.NoError(t, db.Create(&domain.ProductAlertSettings{
		ProductID: withRule.ID, LowStockLevel: 10, OverStockLevel: 200, ExpiryAlertDays: 30,
	}).Error)

	w := callAlertRuleHandler(t, ListProductAlertSettings, "GET", 0)
	require.Equal(t, 200, w.Code)
	var list struct {
		Rules []domain.ProductAlertSettings `json:"rules"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &list))
	require.Len(t, list.Rules, 1)
	assert.Equal(t, "RULE-1", list.Rules[0].Product.SKU, "rules include the product for display")

	w = callAlertRuleHandler(t, GetProductAlertSettings, "GET", withRule.ID)
	var got domain.ProductAlertSettings
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, 10, got.LowStockLevel)
	assert.Equal(t, 30, got.ExpiryAlertDays)

	w = callAlertRuleHandler(t, GetProductAlertSettings, "GET", withoutRule.ID)
	require.Equal(t, 200, w.Code)
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, withoutRule.ID, got.ProductID)
	assert.Zero(t, got.LowStockLevel, "unconfigured products report every threshold as off")

	w = callAlertRuleHandler(t, DeleteProductAlertSettings, "DELETE", withRule.ID)
	assert.Equal(t, 204, w.Code)
	var remaining int64
	require.NoError(t, db.Unscoped().Model(&domain.ProductAlertSettings{}).Count(&remaining).Error)
	assert.Zero(t, remaining)
}
