package groups

import (
	"inventory/backend/internal/app"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/repository"

	"github.com/gin-gonic/gin"
)

func RegisterBarcode(rg *gin.RouterGroup, c *app.Container, roleRepo repository.RoleRepository) {
	barcodeHandler := c.BarcodeHandler

	mappings := rg.Group("/catalog/category-mappings")
	{
		mappings.GET("", middleware.RequirePermission(roleRepo, "categories.read"), c.CatalogLookup.ListCategoryMappings)
		mappings.PUT("/:id", middleware.RequirePermission(roleRepo, "categories.write"), c.CatalogLookup.UpdateCategoryMapping)
		mappings.DELETE("/:id", middleware.RequirePermission(roleRepo, "categories.write"), c.CatalogLookup.DeleteCategoryMapping)
	}

	barcode := rg.Group("/barcode")
	{
		barcode.GET("/lookup", middleware.RequirePermission(roleRepo, "barcode.read"), barcodeHandler.LookupProductByBarcode)
		barcode.GET("/resolve", middleware.RequirePermission(roleRepo, "barcode.read"), barcodeHandler.ResolveBarcode)
		barcode.GET("/catalog-lookup", middleware.RequirePermission(roleRepo, "products.write"), c.CatalogLookup.LookupBarcode)
		barcode.GET("/lookup-providers", middleware.RequirePermission(roleRepo, "settings.view"), c.CatalogLookup.GetLookupProviders)
		barcode.PUT("/lookup-providers", middleware.RequirePermission(roleRepo, "settings.manage"), c.CatalogLookup.UpdateLookupProviders)
		barcode.GET("/generate", middleware.RequirePermission(roleRepo, "barcode.read"), barcodeHandler.GenerateBarcode)
	}
}
