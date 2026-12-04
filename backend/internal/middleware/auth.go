package middleware

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"inventory/backend/internal/auth"
	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/oidc"
	"inventory/backend/internal/services"
)

type IdentityResolver interface {
	Resolve(context.Context, services.IdentityClaims) (*domain.User, error)
}

type OIDCVerifier interface {
	VerifyAccessToken(context.Context, string) (*oidc.Claims, error)
}

func AuthMiddleware(sessionSecret string, identity IdentityResolver, verifier OIDCVerifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		if sessionID := auth.OpaqueSessionIDFromRequest(c); sessionID != "" {
			session, err := auth.GetOpaqueSession(sessionID, sessionSecret)
			if err != nil {
				c.Error(appErrors.NewAppError("Session store unavailable", http.StatusServiceUnavailable, err))
				c.Abort()
				return
			}
			if session == nil {
				c.Error(appErrors.NewAppError("Session expired", http.StatusUnauthorized, nil))
				c.Abort()
				return
			}
			if session.MFASetupRequired && !mfaSetupPath(c.Request.URL.Path) {
				c.Error(appErrors.NewAppError("Two-factor setup is required", http.StatusForbidden, nil))
				c.Abort()
				return
			}
			c.Set("user_id", session.UserID)
			c.Set("role", session.Role)
			c.Set("keycloak_sub", session.KeycloakSub)
			c.Set("session_id", sessionID)
			c.Set("auth_method", "session")
			c.Next()
			return
		}

		header := c.GetHeader("Authorization")
		if header == "" || !strings.HasPrefix(header, "Bearer ") {
			c.Error(appErrors.NewAppError("Authentication required", http.StatusUnauthorized, nil))
			c.Abort()
			return
		}
		tokenString := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
		if tokenString == "" || verifier == nil {
			c.Error(appErrors.NewAppError("Invalid token", http.StatusUnauthorized, nil))
			c.Abort()
			return
		}

		claims, err := verifier.VerifyAccessToken(c.Request.Context(), tokenString)
		if err != nil {
			c.Error(appErrors.NewAppError("Invalid token", http.StatusUnauthorized, err))
			c.Abort()
			return
		}
		if identity == nil {
			c.Error(appErrors.NewAppError("Identity resolver unavailable", http.StatusServiceUnavailable, nil))
			c.Abort()
			return
		}
		user, err := identity.Resolve(c.Request.Context(), services.IdentityClaims{
			Subject:           claims.Subject,
			PreferredUsername: claims.PreferredUsername,
			Email:             claims.Email,
			GivenName:         claims.GivenName,
			FamilyName:        claims.FamilyName,
			RealmRoles:        claims.RealmRoles,
		})
		if err != nil {
			c.Error(appErrors.NewAppError("Invalid identity", http.StatusUnauthorized, err))
			c.Abort()
			return
		}
		if !user.IsActive {
			c.Error(appErrors.NewAppError("Account is not active", http.StatusForbidden, nil))
			c.Abort()
			return
		}
		c.Set("user_id", user.ID)
		c.Set("role", user.Role.Name)
		c.Set("keycloak_sub", claims.Subject)
		c.Set("auth_method", "keycloak_bearer")
		c.Next()
	}
}

func mfaSetupPath(path string) bool {
	switch path {
	case "/api/v1/auth/mfa/status",
		"/api/v1/auth/mfa/setup",
		"/api/v1/auth/mfa/enable",
		"/api/v1/auth/refresh",
		"/api/v1/auth/logout",
		"/api/v1/users/me",
		"/api/v1/settings/configurations":
		return true
	default:
		return false
	}
}

func AuthorizeMiddleware(requiredRoles ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		userRole, exists := c.Get("role")
		if !exists {
			c.Error(appErrors.NewAppError("Role information not found", http.StatusForbidden, nil))
			c.Abort()
			return
		}

		roleStr, ok := userRole.(string)
		if !ok {
			c.Error(appErrors.NewAppError("Invalid role format", http.StatusInternalServerError, nil))
			c.Abort()
			return
		}

		for _, requiredRole := range requiredRoles {
			if roleStr == requiredRole {
				c.Next()
				return
			}
		}

		c.Error(appErrors.NewAppError("Insufficient permissions", http.StatusForbidden, nil))
		c.Abort()
	}
}

func AdminOnly() gin.HandlerFunc {
	return AuthorizeMiddleware("Admin")
}

func ManagerOnly() gin.HandlerFunc {
	return AuthorizeMiddleware("Manager")
}

func StaffOnly() gin.HandlerFunc {
	return AuthorizeMiddleware("Staff")
}
