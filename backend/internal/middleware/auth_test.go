package middleware

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/oidc"
	"inventory/backend/internal/services"
)

type fakeVerifier struct {
	claims *oidc.Claims
	err    error
}

func (f fakeVerifier) VerifyAccessToken(context.Context, string) (*oidc.Claims, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.claims == nil {
		return nil, assert.AnError
	}
	return f.claims, nil
}

type fakeResolver struct {
	user *domain.User
	err  error
}

func (f fakeResolver) Resolve(context.Context, services.IdentityClaims) (*domain.User, error) {
	return f.user, f.err
}

func authTestRouter(verifier OIDCVerifier, resolver IdentityResolver) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(ErrorHandler())
	router.Use(AuthMiddleware("test-session-secret", resolver, verifier))
	router.GET("/protected", func(c *gin.Context) {
		c.JSON(200, gin.H{
			"user_id":     c.GetUint("user_id"),
			"role":        c.GetString("role"),
			"auth_method": c.GetString("auth_method"),
		})
	})
	return router
}

func TestAuthMiddlewareAcceptsVerifiedKeycloakBearer(t *testing.T) {
	user := &domain.User{Role: domain.Role{Name: "Staff"}, IsActive: true}
	user.ID = 7
	router := authTestRouter(
		fakeVerifier{claims: &oidc.Claims{Subject: "kc-1", RealmRoles: []string{"Staff"}}},
		fakeResolver{user: user},
	)
	req := httptest.NewRequest("GET", "/protected", nil)
	req.Header.Set("Authorization", "Bearer keycloak-token")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, 200, w.Code)
	assert.Contains(t, w.Body.String(), `"user_id":7`)
	assert.Contains(t, w.Body.String(), `"role":"Staff"`)
	assert.Contains(t, w.Body.String(), `"auth_method":"keycloak_bearer"`)
}

func TestAuthMiddlewareRejectsInvalidBearer(t *testing.T) {
	router := authTestRouter(fakeVerifier{err: assert.AnError}, nil)
	req := httptest.NewRequest("GET", "/protected", nil)
	req.Header.Set("Authorization", "Bearer invalid")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, 401, w.Code)
}

func TestAuthMiddlewareRejectsInactiveKeycloakUser(t *testing.T) {
	user := &domain.User{IsActive: false}
	user.ID = 7
	router := authTestRouter(
		fakeVerifier{claims: &oidc.Claims{Subject: "kc-1"}},
		fakeResolver{user: user},
	)
	req := httptest.NewRequest("GET", "/protected", nil)
	req.Header.Set("Authorization", "Bearer keycloak-token")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, 403, w.Code)
}

func TestAuthMiddlewareRequiresCredentials(t *testing.T) {
	router := authTestRouter(fakeVerifier{}, fakeResolver{})
	req := httptest.NewRequest("GET", "/protected", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)

	assert.Equal(t, 401, w.Code)
}
