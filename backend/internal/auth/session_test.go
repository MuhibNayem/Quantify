package auth

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func TestClearSessionCookiesClearsOpaqueAndCSRF(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	ClearSessionCookies(c, true)

	cookies := w.Result().Cookies()
	assert.Len(t, cookies, 3)
	for _, cookie := range cookies {
		assert.Equal(t, -1, cookie.MaxAge)
	}
}

func TestSecureCookies(t *testing.T) {
	assert.False(t, SecureCookies("development"))
	assert.False(t, SecureCookies("dev"))
	assert.True(t, SecureCookies("staging"))
	assert.True(t, SecureCookies("production"))
}
