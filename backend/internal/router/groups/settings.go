package groups

import (
	"inventory/backend/internal/app"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/repository"

	"github.com/gin-gonic/gin"
)

func RegisterSettings(rg *gin.RouterGroup, c *app.Container, roleRepo repository.RoleRepository) {
	settingsHandler := c.SettingsHandler

	settings := rg.Group("/settings")
	{
		settings.GET("", middleware.RequirePermission(roleRepo, "settings.view"), settingsHandler.GetSettings)
		settings.GET("/configurations", settingsHandler.GetPublicConfigurations)
		settings.PUT("", middleware.RequirePermission(roleRepo, "settings.manage"), settingsHandler.UpdateSetting)

		ai := c.AIConfigHandler
		settings.GET("/ai", middleware.RequirePermission(roleRepo, "settings.view"), ai.GetAIConfig)
		settings.PUT("/ai", middleware.RequirePermission(roleRepo, "settings.manage"), ai.UpdateAIConfig)
		settings.POST("/ai/test", middleware.RequirePermission(roleRepo, "settings.manage"), ai.TestAIProvider)
		settings.POST("/ai/models", middleware.RequirePermission(roleRepo, "settings.manage"), ai.ListAIModels)
		settings.POST("/ai/check", middleware.RequirePermission(roleRepo, "settings.manage"), ai.CheckAIService)
		// Role-checked inside the handler: only the AIService identity.
		settings.GET("/ai/runtime", ai.GetAIRuntimeConfig)
	}
}
