package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/services"
)

func setupPricingHandlerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&domain.User{},
		&domain.Role{},
		&domain.Product{},
		&domain.PriceBook{},
		&domain.PriceRule{},
		&domain.CustomerPriceBook{},
		&domain.CustomerPrice{},
		&domain.AuditLog{},
	))
	return db
}

func TestPricingQuoteReturnsCustomerContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupPricingHandlerTestDB(t)
	category := domain.Category{Name: "Quote category"}
	require.NoError(t, db.Create(&category).Error)
	product := domain.Product{
		SKU: "QUOTE-1", Name: "Quoted product", CategoryID: category.ID, SellingPrice: 20, Status: "Active",
	}
	require.NoError(t, db.Create(&product).Error)
	role := domain.Role{Name: "Customer"}
	require.NoError(t, db.Create(&role).Error)
	customer := domain.User{Username: "quote-customer", RoleID: role.ID, IsActive: true}
	require.NoError(t, db.Create(&customer).Error)
	require.NoError(t, db.Create(&domain.CustomerPrice{
		CustomerID: customer.ID, ProductID: product.ID, MinQuantity: 1, Price: 14, IsActive: true,
	}).Error)

	handler := NewPricingHandler(db, services.NewPricingService(db, true), newStubSettingsService())
	body, err := json.Marshal(map[string]any{
		"customerId": customer.ID,
		"items":      []map[string]any{{"productId": product.ID, "quantity": 3}},
	})
	require.NoError(t, err)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("POST", "/pricing/quote", bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	handler.Quote(c)

	assert.Equal(t, 200, w.Code)
	var response struct {
		Items []pricingQuoteLine `json:"items"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.Len(t, response.Items, 1)
	assert.Equal(t, 14.0, response.Items[0].UnitPrice)
	assert.Equal(t, 20.0, response.Items[0].CatalogUnitPrice)
	assert.Equal(t, domain.PriceSourceCustomerRate, response.Items[0].Source)
}
