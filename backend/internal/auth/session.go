package auth

import (
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	CSRFTokenCookie = "csrf_token"
	SessionTTL      = 8 * time.Hour
)

func SetCSRFCookie(c *gin.Context, csrf string, secure bool) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(CSRFTokenCookie, csrf, int(SessionTTL.Seconds()), "/", "", secure, false)
}

func ClearSessionCookies(c *gin.Context, secure bool) {
	c.SetSameSite(http.SameSiteLaxMode)
	c.SetCookie(OpaqueSessionCookie, "", -1, "/", "", secure, true)
	c.SetCookie(SecureOpaqueSessionCookie, "", -1, "/", "", true, true)
	c.SetCookie(CSRFTokenCookie, "", -1, "/", "", secure, false)
}

func CSRFTokenFromRequest(c *gin.Context) string {
	if header := c.GetHeader("X-CSRF-Token"); header != "" {
		return header
	}
	if cookie, err := c.Cookie(CSRFTokenCookie); err == nil {
		return cookie
	}
	return ""
}

func SecureCookies(appEnv string) bool {
	env := strings.ToLower(strings.TrimSpace(appEnv))
	return env != "" && env != "dev" && env != "development" && env != "test"
}
