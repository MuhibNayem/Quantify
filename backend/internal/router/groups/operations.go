package groups

import (
	"inventory/backend/internal/app"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/repository"

	"github.com/gin-gonic/gin"
)

func RegisterOperations(rg *gin.RouterGroup, c *app.Container, roleRepo repository.RoleRepository) {
	operations := rg.Group("/operations")
	{
		operations.GET("/retention/status", middleware.RequirePermission(roleRepo, "settings.view"), c.Retention.RetentionStatus)
		operations.POST("/retention/run", middleware.RequirePermission(roleRepo, "settings.manage"), c.Retention.RunRetention)
	}
}
