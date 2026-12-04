package groups

import (
	"inventory/backend/internal/app"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/repository"

	"github.com/gin-gonic/gin"
)

func RegisterPricing(rg *gin.RouterGroup, c *app.Container, roleRepo repository.RoleRepository) {
	handler := c.PricingHandler

	pricing := rg.Group("/pricing")
	{
		pricing.GET("/books", middleware.RequirePermission(roleRepo, "pricing.read"), handler.ListPriceBooks)
		pricing.POST("/books", middleware.RequirePermission(roleRepo, "pricing.write"), handler.CreatePriceBook)
		pricing.PUT("/books/:id", middleware.RequirePermission(roleRepo, "pricing.write"), handler.UpdatePriceBook)
		pricing.DELETE("/books/:id", middleware.RequirePermission(roleRepo, "pricing.write"), handler.DeletePriceBook)

		pricing.GET("/books/:id/rules", middleware.RequirePermission(roleRepo, "pricing.read"), handler.ListPriceRules)
		pricing.POST("/books/:id/rules", middleware.RequirePermission(roleRepo, "pricing.write"), handler.CreatePriceRule)
		pricing.GET("/books/:id/customers", middleware.RequirePermission(roleRepo, "pricing.read"), handler.ListBookCustomers)
		pricing.PUT("/rules/:id", middleware.RequirePermission(roleRepo, "pricing.write"), handler.UpdatePriceRule)
		pricing.DELETE("/rules/:id", middleware.RequirePermission(roleRepo, "pricing.write"), handler.DeletePriceRule)

		pricing.GET("/customers/:customerId/books", middleware.RequirePermission(roleRepo, "pricing.read"), handler.ListCustomerBooks)
		pricing.POST("/customers/:customerId/books", middleware.RequirePermission(roleRepo, "pricing.write"), handler.AssignCustomerBook)
		pricing.DELETE("/customer-books/:id", middleware.RequirePermission(roleRepo, "pricing.write"), handler.DeleteCustomerBook)

		pricing.GET("/customer-prices", middleware.RequirePermission(roleRepo, "pricing.read"), handler.ListAllCustomerPrices)
		pricing.GET("/customers/:customerId/prices", middleware.RequirePermission(roleRepo, "pricing.read"), handler.ListCustomerPrices)
		pricing.POST("/customers/:customerId/prices", middleware.RequirePermission(roleRepo, "pricing.write"), handler.CreateCustomerPrice)
		pricing.PUT("/customer-prices/:id", middleware.RequirePermission(roleRepo, "pricing.write"), handler.UpdateCustomerPrice)
		pricing.DELETE("/customer-prices/:id", middleware.RequirePermission(roleRepo, "pricing.write"), handler.DeleteCustomerPrice)

		pricing.POST("/quote", middleware.RequirePermission(roleRepo, "pos.access"), handler.Quote)
	}
}
