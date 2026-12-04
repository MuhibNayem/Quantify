package groups

import (
	"inventory/backend/internal/app"
	"inventory/backend/internal/repository"

	"github.com/gin-gonic/gin"
)

func RegisterAuth(rg *gin.RouterGroup, c *app.Container, roleRepo repository.RoleRepository) {
	auth := rg.Group("/auth")
	{
		auth.GET("/mfa/status", c.Auth.MFAStatus)
		auth.POST("/mfa/setup", c.Auth.MFASetup)
		auth.POST("/mfa/enable", c.Auth.MFAEnable)
		auth.POST("/mfa/disable", c.Auth.MFADisable)
	}
}
