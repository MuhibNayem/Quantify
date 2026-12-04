package groups

import (
	"inventory/backend/internal/app"
	"inventory/backend/internal/handlers"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/repository"

	"github.com/gin-gonic/gin"
)

func RegisterInventory(rg *gin.RouterGroup, c *app.Container, roleRepo repository.RoleRepository) {
	inventory := rg.Group("/inventory")
	{
		inventory.POST("/transfers", middleware.RequirePermission(roleRepo, "products.write"), handlers.CreateStockTransfer)

		depth := c.InventoryDepthHandler
		inventory.GET("/batches", middleware.RequirePermission(roleRepo, "inventory.view"), depth.ListBatches)
		inventory.GET("/movements", middleware.RequirePermission(roleRepo, "inventory.view"), depth.ListMovements)
		inventory.POST("/stocktakes", middleware.RequirePermission(roleRepo, "inventory.write"), depth.CreateStocktake)
		inventory.GET("/stocktakes", middleware.RequirePermission(roleRepo, "inventory.read"), depth.ListStocktakes)
		inventory.GET("/stocktakes/:id", middleware.RequirePermission(roleRepo, "inventory.read"), depth.GetStocktake)
		inventory.PUT("/stocktakes/:id/counts", middleware.RequirePermission(roleRepo, "inventory.write"), depth.SubmitCounts)
		inventory.POST("/stocktakes/:id/finalize", middleware.RequirePermission(roleRepo, "inventory.write"), depth.FinalizeStocktake)
		inventory.POST("/stocktakes/:id/cancel", middleware.RequirePermission(roleRepo, "inventory.write"), depth.CancelStocktake)
		inventory.POST("/batches/:batchId/split", middleware.RequirePermission(roleRepo, "inventory.write"), depth.SplitBatch)
	}
}
