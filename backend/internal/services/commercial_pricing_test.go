package services

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/requests"
)

func TestPricingServiceDisabledReturnsCatalog(t *testing.T) {
	db := setupSalesTestDB(t)
	product := seedProductWithLocation(t, db, "PRICE-OFF", 1)
	customerID := seedPricingCustomer(t, db, "price-off-customer")

	svc := NewPricingService(db, false)
	resolved, err := svc.Resolve(context.Background(), PriceQuery{
		CustomerID:       &customerID,
		Product:          product,
		Quantity:         5,
		CatalogUnitPrice: 10,
		Currency:         "USD",
	})
	require.NoError(t, err)
	assert.Equal(t, 10.0, resolved.UnitPrice)
	assert.Equal(t, domain.PriceSourceCatalog, resolved.Source)
}

func TestPricingServiceResolvesTiersAndCustomerOverrides(t *testing.T) {
	db := setupSalesTestDB(t)
	category := domain.Category{Name: "Wholesale"}
	require.NoError(t, db.Create(&category).Error)
	subCategory := domain.SubCategory{Name: "Bulk", CategoryID: category.ID}
	require.NoError(t, db.Create(&subCategory).Error)
	product := domain.Product{
		SKU:           "PRICE-TIER",
		Name:          "Tiered product",
		CategoryID:    category.ID,
		SubCategoryID: &subCategory.ID,
		SellingPrice:  10,
		Status:        "Active",
	}
	require.NoError(t, db.Create(&product).Error)
	customerID := seedPricingCustomer(t, db, "price-tier-customer")

	book := domain.PriceBook{Code: "WHOLESALE", Name: "Wholesale", Currency: "USD", Priority: 1, IsActive: true}
	require.NoError(t, db.Create(&book).Error)
	require.NoError(t, db.Create(&domain.CustomerPriceBook{CustomerID: customerID, PriceBookID: book.ID, IsActive: true}).Error)
	require.NoError(t, db.Create(&domain.PriceRule{
		PriceBookID: book.ID, ProductID: &product.ID, MinQuantity: 1, Price: 7, IsActive: true,
	}).Error)
	require.NoError(t, db.Create(&domain.PriceRule{
		PriceBookID: book.ID, ProductID: &product.ID, MinQuantity: 10, Price: 6, IsActive: true,
	}).Error)
	require.NoError(t, db.Create(&domain.PriceRule{
		PriceBookID: book.ID, CategoryID: &category.ID, MinQuantity: 1, Price: 8, IsActive: true,
	}).Error)
	svc := NewPricingService(db, true)
	resolve := func(quantity float64) *PriceResolution {
		resolved, err := svc.Resolve(context.Background(), PriceQuery{
			CustomerID: &customerID, Product: product, Quantity: quantity,
			CatalogUnitPrice: 10, Currency: "USD",
		})
		require.NoError(t, err)
		return resolved
	}
	assert.Equal(t, 7.0, resolve(1).UnitPrice)
	assert.Equal(t, 6.0, resolve(10).UnitPrice)
	assert.Equal(t, domain.PriceSourcePriceBook, resolve(10).Source)

	customerPrice := domain.CustomerPrice{
		CustomerID: customerID, ProductID: product.ID, MinQuantity: 5, Price: 4, IsActive: true,
	}
	require.NoError(t, db.Create(&customerPrice).Error)
	assert.Equal(t, 4.0, resolve(5).UnitPrice)
	assert.Equal(t, domain.PriceSourceCustomerRate, resolve(5).Source)
	assert.Equal(t, 7.0, resolve(1).UnitPrice)
}

func TestPricingServiceResolvesUnitSpecificPrice(t *testing.T) {
	db := setupSalesTestDB(t)
	unit := domain.Unit{Name: "Coil", Symbol: "coil", DimensionID: 1, Factor: 100}
	require.NoError(t, db.Create(&unit).Error)
	product := domain.Product{SKU: "PRICE-UNIT", Name: "Wire", SellingPrice: 0.5, Status: "Active"}
	require.NoError(t, db.Create(&product).Error)
	customerID := seedPricingCustomer(t, db, "price-unit-customer")
	book := domain.PriceBook{Code: "UNIT", Name: "Unit", Currency: "USD", IsActive: true}
	require.NoError(t, db.Create(&book).Error)
	require.NoError(t, db.Create(&domain.CustomerPriceBook{CustomerID: customerID, PriceBookID: book.ID, IsActive: true}).Error)
	require.NoError(t, db.Create(&domain.PriceRule{
		PriceBookID: book.ID, ProductID: &product.ID, UnitID: &unit.ID, MinQuantity: 1, Price: 450, IsActive: true,
	}).Error)

	svc := NewPricingService(db, true)
	resolved, err := svc.Resolve(context.Background(), PriceQuery{
		CustomerID: &customerID, Product: product, Quantity: 1, UnitID: &unit.ID, Factor: 100,
		CatalogUnitPrice: 50, Currency: "USD",
	})
	require.NoError(t, err)
	assert.Equal(t, 450.0, resolved.UnitPrice)

	base, err := svc.Resolve(context.Background(), PriceQuery{
		CustomerID: &customerID, Product: product, Quantity: 1, Factor: 1,
		CatalogUnitPrice: 0.5, Currency: "USD",
	})
	require.NoError(t, err)
	assert.Equal(t, 0.5, base.UnitPrice)
}

func TestCheckoutAppliesContractPriceWithoutPromotionStacking(t *testing.T) {
	db := setupSalesTestDBWithFile(t)
	product := seedProductWithLocation(t, db, "PRICE-CHECKOUT", 1)
	expiry := time.Now().Add(24 * time.Hour)
	seedBatch(t, db, product.ID, 1, 100, expiry)
	customerID := seedPricingCustomer(t, db, "price-checkout-customer")

	require.NoError(t, db.Create(&domain.CustomerPrice{
		CustomerID: customerID, ProductID: product.ID, MinQuantity: 1, Price: 6, IsActive: true,
	}).Error)
	require.NoError(t, db.Create(&domain.Promotion{
		Name: "Half off", DiscountType: "PERCENTAGE", DiscountValue: 50,
		StartDate: time.Now().Add(-time.Hour), EndDate: time.Now().Add(time.Hour),
		IsActive: true, ProductID: &product.ID,
	}).Error)

	svc := NewSalesService(db, stubSettingsService{}, nil)
	svc.Pricing = NewPricingService(db, true)
	require.NoError(t, svc.ProcessCheckout(requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: product.ID, Quantity: 2}},
		CustomerID:    &customerID,
		PaymentMethod: "cash",
	}, 1))

	var order domain.Order
	require.NoError(t, db.Preload("OrderItems").Last(&order).Error)
	require.Len(t, order.OrderItems, 1)
	assert.Equal(t, 6.0, order.OrderItems[0].UnitPrice)
	assert.Equal(t, 10.0, order.OrderItems[0].CatalogUnitPrice)
	assert.Equal(t, domain.PriceSourceCustomerRate, order.OrderItems[0].PriceSource)
	assert.Equal(t, 12.0, order.Subtotal)
	assert.Equal(t, 0.0, order.DiscountAmount)
}

func TestCheckoutIdempotencyKeyReplaysOnce(t *testing.T) {
	db := setupSalesTestDBWithFile(t)
	product := seedProductWithLocation(t, db, "OFFLINE-1", 1)
	seedBatch(t, db, product.ID, 1, 10, time.Now().Add(time.Hour))
	svc := NewSalesService(db, stubSettingsService{}, nil)

	req := requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: product.ID, Quantity: 2}},
		PaymentMethod: "cash",
	}
	replayed, err := svc.ProcessCheckoutIdempotent(req, 1, "offline-key-0001")
	require.NoError(t, err)
	assert.False(t, replayed)

	replayed, err = svc.ProcessCheckoutIdempotent(req, 1, "offline-key-0001")
	require.NoError(t, err)
	assert.True(t, replayed)

	var orders int64
	require.NoError(t, db.Model(&domain.Order{}).Count(&orders).Error)
	assert.Equal(t, int64(1), orders)
	assertBatchQty(t, db, 1, 8)

	replayed, err = svc.ProcessCheckoutIdempotent(req, 1, "offline-key-0002")
	require.NoError(t, err)
	assert.False(t, replayed)
	require.NoError(t, db.Model(&domain.Order{}).Count(&orders).Error)
	assert.Equal(t, int64(2), orders)

	conflicting := requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: product.ID, Quantity: 3}},
		PaymentMethod: "cash",
	}
	_, err = svc.ProcessCheckoutIdempotent(conflicting, 1, "offline-key-0002")
	require.ErrorIs(t, err, ErrIdempotencyConflict)
}

func seedPricingCustomer(t *testing.T, db *gorm.DB, username string) uint {
	t.Helper()
	role := domain.Role{Name: "Customer"}
	require.NoError(t, db.Create(&role).Error)
	customer := domain.User{Username: username, RoleID: role.ID, IsActive: true}
	require.NoError(t, db.Create(&customer).Error)
	return customer.ID
}
