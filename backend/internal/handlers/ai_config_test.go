package handlers

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"inventory/backend/internal/middleware"
	"inventory/backend/internal/services"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestAIRuntimeConfigOnlyForAIServiceRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewAIConfigHandler(services.NewAIConfigService(newStubSettingsService()), "", "")
	for role, want := range map[string]int{"Admin": http.StatusForbidden, "Manager": http.StatusForbidden, "AIService": http.StatusOK} {
		r := gin.New()
		r.Use(middleware.ErrorHandler())
		r.Use(func(c *gin.Context) { c.Set("role", role); c.Next() })
		r.GET("/rt", h.GetAIRuntimeConfig)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/rt", nil))
		assert.Equal(t, want, w.Code, role)
	}
}
