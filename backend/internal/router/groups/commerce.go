package groups

import (
	"inventory/backend/internal/app"
	"inventory/backend/internal/handlers"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/repository"

	"github.com/gin-gonic/gin"
)

// RegisterCommerce wires warranties, serials, supplier price lists and batch pricing.
func RegisterCommerce(rg *gin.RouterGroup, c *app.Container, roleRepo repository.RoleRepository) {
	h := handlers.NewCommerceHandler(c.DB)

	rg.GET("/warranties", middleware.RequirePermission(roleRepo, "pos.access"), h.LookupWarranties)
	rg.GET("/warranties/:id", middleware.RequirePermission(roleRepo, "pos.access"), h.GetWarranty)

	claims := rg.Group("/warranty-claims")
	{
		claims.GET("", middleware.RequirePermission(roleRepo, "returns.manage"), h.ListClaims)
		claims.POST("", middleware.RequirePermission(roleRepo, "returns.manage"), h.CreateClaim)
		claims.GET("/:id", middleware.RequirePermission(roleRepo, "returns.manage"), h.GetClaim)
		claims.POST("/:id/transition", middleware.RequirePermission(roleRepo, "returns.manage"), h.TransitionClaim)
	}

	rg.GET("/products/:productId/serials", middleware.RequirePermission(roleRepo, "products.read"), h.ListSerials)
	rg.POST("/products/:productId/serials", middleware.RequirePermission(roleRepo, "inventory.write"), h.RegisterSerials)

	rg.GET("/products/:productId/suppliers", middleware.RequirePermission(roleRepo, "products.read"), h.ListProductSuppliers)
	rg.POST("/products/:productId/suppliers", middleware.RequirePermission(roleRepo, "suppliers.write"), h.CreateProductSupplier)
	rg.PUT("/product-suppliers/:id", middleware.RequirePermission(roleRepo, "suppliers.write"), h.UpdateProductSupplier)
	rg.DELETE("/product-suppliers/:id", middleware.RequirePermission(roleRepo, "suppliers.write"), h.DeleteProductSupplier)

	rg.PATCH("/batches/:batchId/pricing", middleware.RequirePermission(roleRepo, "pricing.write"), h.UpdateBatchPricing)
	rg.GET("/sales/products/:productId/batches", middleware.RequirePermission(roleRepo, "pos.access"), h.ListSellableBatches)
	rg.POST("/inventory/costing/pool", middleware.RequirePermission(roleRepo, "settings.manage"), h.PoolWeightedAverage)
}
