package handlers

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
)

func setupPromotionHandlerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&domain.Product{}, &domain.Category{}, &domain.SubCategory{}, &domain.Promotion{}))
	return db
}

func listPromotionNames(t *testing.T, h *PromotionHandler, query string) []string {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/promotions"+query, nil)
	h.ListPromotions(c)
	require.Equal(t, 200, w.Code)
	var body struct {
		Promotions []domain.Promotion `json:"promotions"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	names := make([]string, 0, len(body.Promotions))
	for _, p := range body.Promotions {
		names = append(names, p.Name)
	}
	return names
}

func callArchiveEndpoint(t *testing.T, fn func(*gin.Context), id uint) domain.Promotion {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(id)}}
	c.Request = httptest.NewRequest("POST", "/promotions", nil)
	fn(c)
	require.Equal(t, 200, w.Code, w.Body.String())
	var promo domain.Promotion
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &promo))
	return promo
}

func TestArchiveAndRestorePromotion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupPromotionHandlerTestDB(t)
	h := NewPromotionHandler(db)
	now := time.Now()
	running := domain.Promotion{Name: "Running", DiscountType: "PERCENTAGE", DiscountValue: 10,
		StartDate: now.Add(-time.Hour), EndDate: now.Add(time.Hour), IsActive: true}
	other := domain.Promotion{Name: "Other", DiscountType: "PERCENTAGE", DiscountValue: 5,
		StartDate: now.Add(-time.Hour), EndDate: now.Add(time.Hour), IsActive: true}
	require.NoError(t, db.Create(&running).Error)
	require.NoError(t, db.Create(&other).Error)

	archived := callArchiveEndpoint(t, h.ArchivePromotion, running.ID)
	assert.NotNil(t, archived.ArchivedAt)
	assert.False(t, archived.IsActive, "archiving pauses the promotion")

	assert.ElementsMatch(t, []string{"Other"}, listPromotionNames(t, h, ""))
	assert.ElementsMatch(t, []string{"Other"}, listPromotionNames(t, h, "?active=true"))
	assert.ElementsMatch(t, []string{"Running"}, listPromotionNames(t, h, "?archived=true"))

	restored := callArchiveEndpoint(t, h.RestorePromotion, running.ID)
	assert.Nil(t, restored.ArchivedAt)
	assert.False(t, restored.IsActive, "restored promotions come back paused")
	assert.ElementsMatch(t, []string{"Running", "Other"}, listPromotionNames(t, h, ""))
	assert.Empty(t, listPromotionNames(t, h, "?archived=true"))
}

func TestUpdatePromotionRetargets(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupPromotionHandlerTestDB(t)
	h := NewPromotionHandler(db)
	category := domain.Category{Name: "Groceries"}
	require.NoError(t, db.Create(&category).Error)
	product := domain.Product{SKU: "RT-1", Name: "Retarget", CategoryID: category.ID, Status: "Active"}
	require.NoError(t, db.Create(&product).Error)
	now := time.Now()
	promo := domain.Promotion{Name: "Retarget me", DiscountType: "PERCENTAGE", DiscountValue: 5,
		StartDate: now, EndDate: now.Add(time.Hour), IsActive: true, Priority: 3, CategoryID: &category.ID}
	require.NoError(t, db.Create(&promo).Error)

	body := fmt.Sprintf(`{"priority":3,"productId":%d}`, product.ID)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprint(promo.ID)}}
	c.Request = httptest.NewRequest("PUT", "/promotions", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	h.UpdatePromotion(c)
	require.Equal(t, 200, w.Code, w.Body.String())

	var reloaded domain.Promotion
	require.NoError(t, db.First(&reloaded, promo.ID).Error)
	require.NotNil(t, reloaded.ProductID)
	assert.Equal(t, product.ID, *reloaded.ProductID)
	assert.Nil(t, reloaded.CategoryID, "retargeting clears the previous target")
	assert.Equal(t, 3, reloaded.Priority)
}

func TestPromotionEndpointsRejectNonNumericID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupPromotionHandlerTestDB(t)
	h := NewPromotionHandler(db)
	now := time.Now()
	require.NoError(t, db.Create(&domain.Promotion{Name: "Keep me", DiscountType: "PERCENTAGE", DiscountValue: 5,
		StartDate: now, EndDate: now.Add(time.Hour), IsActive: true}).Error)

	for name, fn := range map[string]func(*gin.Context){
		"archive": h.ArchivePromotion, "restore": h.RestorePromotion, "update": h.UpdatePromotion, "delete": h.DeletePromotion,
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Params = gin.Params{{Key: "id", Value: "1 OR 1=1"}}
		c.Request = httptest.NewRequest("POST", "/promotions", strings.NewReader(`{"priority":0}`))
		c.Request.Header.Set("Content-Type", "application/json")
		fn(c)
		assert.NotEmpty(t, c.Errors, "%s must reject a non-numeric id", name)
	}
	var count int64
	require.NoError(t, db.Model(&domain.Promotion{}).Count(&count).Error)
	assert.Equal(t, int64(1), count, "nothing was deleted")
}
