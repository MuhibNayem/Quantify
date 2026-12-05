package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/services"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func lookupTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:catlookup-%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&domain.Category{}, &domain.SubCategory{}, &domain.CategoryMapping{}))
	require.NoError(t, db.Create(&[]domain.Category{{Name: "Groceries"}, {Name: "Personal Care"}, {Name: "Beverages"}}).Error)
	return db
}

func vaselineResult() *services.LookupResult {
	return &services.LookupResult{
		Found: true, Code: "6001087357043", Name: "Vaseline Lotion 400 ml Dry Skin Repair", Brand: "Vaseline",
		GlobalPath:     []string{"Health & Beauty", "Personal Care", "Cosmetics", "Skin Care", "Lotion & Moisturizer"},
		GlobalCategory: "Personal Care", GlobalSubCategory: "Lotion & Moisturizer",
		Categories: []string{"Personal Care", "Skin Care", "Lotion & Moisturizer"},
	}
}

func TestCatalogLookupSuggestsThenLearnsMapping(t *testing.T) {
	db := lookupTestDB(t)
	h := &CatalogLookupHandler{db: db}

	// First scan: category matched by name, sub-category offered for creation, seen recorded.
	m := h.matchLocal(vaselineResult())
	assert.Equal(t, "suggested", m.Source)
	assert.Equal(t, "Personal Care", m.CategoryName)
	assert.Equal(t, "Lotion & Moisturizer", m.CreateSubCategoryName)
	require.NotZero(t, m.MappingID)

	// Seller accepts: create the sub-category and remember the mapping in one call.
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.PUT("/m/:id", h.UpdateCategoryMapping)
	body := fmt.Sprintf(`{"categoryId":%d,"subCategoryName":"Lotion & Moisturizer"}`, m.CategoryID)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/m/%d", m.MappingID), strings.NewReader(body)))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var saved domain.CategoryMapping
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &saved))
	require.NotNil(t, saved.SubCategoryID)

	// Next scan of anything in that global category fills both from the mapping.
	m2 := h.matchLocal(vaselineResult())
	assert.Equal(t, "mapping", m2.Source)
	assert.Equal(t, m.CategoryID, m2.CategoryID)
	assert.Equal(t, *saved.SubCategoryID, m2.SubCategoryID)
	assert.Equal(t, "Lotion & Moisturizer", m2.SubName)

	var row domain.CategoryMapping
	require.NoError(t, db.First(&row, m.MappingID).Error)
	assert.Equal(t, 2, row.SeenCount)
}

func TestCatalogLookupOffersFullCreationWhenNothingMatches(t *testing.T) {
	db := lookupTestDB(t)
	h := &CatalogLookupHandler{db: db}
	res := &services.LookupResult{Found: true, Name: "Garden Hose 20 m", GlobalCategory: "Garden", GlobalSubCategory: "Hoses"}
	m := h.matchLocal(res)
	assert.Equal(t, "none", m.Source)
	assert.Equal(t, "Garden", m.CreateCategoryName)
	assert.Equal(t, "Hoses", m.CreateSubCategoryName)

	// Creating by name makes both, and reuses them on a second request.
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.PUT("/m/:id", h.UpdateCategoryMapping)
	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/m/%d", m.MappingID), strings.NewReader(`{"categoryName":"Garden","subCategoryName":"Hoses"}`)))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}
	var cats, subs int64
	db.Model(&domain.Category{}).Where("name = ?", "Garden").Count(&cats)
	db.Model(&domain.SubCategory{}).Where("name = ?", "Hoses").Count(&subs)
	assert.EqualValues(t, 1, cats)
	assert.EqualValues(t, 1, subs)
}

func TestCategoryMappingRejectsSubFromOtherCategory(t *testing.T) {
	db := lookupTestDB(t)
	h := &CatalogLookupHandler{db: db}
	other := domain.SubCategory{Name: "Soft drinks", CategoryID: 3}
	require.NoError(t, db.Create(&other).Error)
	m := h.matchLocal(vaselineResult())
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.PUT("/m/:id", h.UpdateCategoryMapping)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, fmt.Sprintf("/m/%d", m.MappingID), strings.NewReader(fmt.Sprintf(`{"categoryId":2,"subCategoryId":%d}`, other.ID))))
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/m/abc", strings.NewReader(`{}`)))
	assert.Equal(t, http.StatusBadRequest, w.Code)
}
