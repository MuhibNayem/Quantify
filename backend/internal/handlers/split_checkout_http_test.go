package handlers_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/handlers"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/services"
)

func TestCheckoutHandler_SplitPaymentHTTP(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupP1HandlerDB(t)

	admin := domain.User{Username: "posadmin", Email: "posadmin@test.com", PhoneNumber: "+8801700000001", IsActive: true}
	require.NoError(t, db.Create(&admin).Error)
	cust := domain.User{Username: "poscust", Email: "poscust@test.com", PhoneNumber: "+8801700000002", IsActive: true}
	require.NoError(t, db.Create(&cust).Error)

	loc := domain.Location{Name: "Front Shop"}
	require.NoError(t, db.Create(&loc).Error)

	prod := domain.Product{
		SKU:           "SPLIT-SKU-1",
		Name:          "Split Test Cable",
		SellingPrice:  100,
		PurchasePrice: 60,
		LocationID:    loc.ID,
		Status:        "Active",
	}
	require.NoError(t, db.Create(&prod).Error)

	rem := decimal.NewFromInt(600)
	require.NoError(t, db.Create(&domain.Batch{
		ProductID:      prod.ID,
		LocationID:     loc.ID,
		BatchNumber:    "SPLIT-B1",
		Quantity:       10,
		UnitCost:       60,
		RemainingValue: &rem,
	}).Error)

	salesSvc := services.NewSalesService(db, p1HandlerSettings{}, nil)
	salesH := handlers.NewSalesHandler(db, p1HandlerSettings{}, nil, salesSvc)

	r := gin.New()
	r.Use(middleware.ErrorHandler())
	r.Use(func(c *gin.Context) { c.Set("user_id", admin.ID); c.Next() })
	r.POST("/sales/checkout", salesH.Checkout)

	t.Run("accepts Cash + bKash split payload via HTTP JSON", func(t *testing.T) {
		body := map[string]interface{}{
			"items":         []map[string]interface{}{{"productId": prod.ID, "quantity": 1}},
			"paymentMethod": "split",
			"payments": []map[string]interface{}{
				{"method": "cash", "amount": "40.00", "reference": ""},
				{"method": "bkash", "amount": "60.00", "reference": "TRX998877"},
			},
		}
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/sales/checkout", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())

		var resp struct {
			Order domain.Order `json:"order"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		assert.Equal(t, "split", resp.Order.PaymentMethod)
		assert.Equal(t, "COMPLETED", resp.Order.Status)
		require.Len(t, resp.Order.Payments, 2)
		assert.Equal(t, "cash", resp.Order.Payments[0].Method)
		assert.Equal(t, "bkash", resp.Order.Payments[1].Method)
		assert.Equal(t, "TRX998877", resp.Order.Payments[1].Reference)
	})

	t.Run("rejects zero-amount leg with clean 400 error", func(t *testing.T) {
		body := map[string]interface{}{
			"items":         []map[string]interface{}{{"productId": prod.ID, "quantity": 1}},
			"paymentMethod": "split",
			"payments": []map[string]interface{}{
				{"method": "cash", "amount": "100.00", "reference": ""},
				{"method": "bkash", "amount": "0.00", "reference": ""},
			},
		}
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/sales/checkout", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code, "body: %s", w.Body.String())
		assert.Contains(t, w.Body.String(), "positive amount")
	})

	t.Run("accepts Cash + Credit split with customer via HTTP JSON", func(t *testing.T) {
		body := map[string]interface{}{
			"items":         []map[string]interface{}{{"productId": prod.ID, "quantity": 1}},
			"customerId":    cust.ID,
			"paymentMethod": "split",
			"payments": []map[string]interface{}{
				{"method": "cash", "amount": "30.00", "reference": ""},
				{"method": "credit", "amount": "70.00", "reference": ""},
			},
		}
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "/sales/checkout", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		require.Equal(t, http.StatusCreated, w.Code, "body: %s", w.Body.String())
	})
}
