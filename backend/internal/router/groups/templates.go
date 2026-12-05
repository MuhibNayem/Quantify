package groups

import (
	"inventory/backend/internal/app"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/repository"

	"github.com/gin-gonic/gin"
)

func RegisterTemplates(rg *gin.RouterGroup, c *app.Container, roleRepo repository.RoleRepository) {
	h := c.TemplateHandler
	if h == nil {
		return
	}
	tpl := rg.Group("/templates")
	{
		tpl.GET("", middleware.RequirePermission(roleRepo, "settings.read"), h.ListTemplates)
		tpl.GET("/smtp-status", middleware.RequirePermission(roleRepo, "settings.read"), h.SMTPStatus)
		tpl.PUT("/sender", middleware.RequirePermission(roleRepo, "settings.manage"), h.UpdateSender)
		tpl.GET("/:code", middleware.RequirePermission(roleRepo, "settings.read"), h.GetTemplate)
		tpl.PUT("/:code", middleware.RequirePermission(roleRepo, "settings.manage"), h.UpdateTemplate)
		tpl.POST("/:code/reset", middleware.RequirePermission(roleRepo, "settings.manage"), h.ResetTemplate)
		tpl.POST("/preview", middleware.RequirePermission(roleRepo, "settings.read"), h.PreviewTemplate)
		tpl.POST("/send", middleware.RequirePermission(roleRepo, "settings.manage"), h.SendTemplatedEmail)
	}
}
