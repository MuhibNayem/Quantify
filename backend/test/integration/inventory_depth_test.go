//go:build integration

package integration

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/services"
)

func TestInventoryDepthSplitAndStocktake(t *testing.T) {
	db := SetupPostgres(t)
	Migrate(t, db)

	role := domain.Role{Name: "Depth Admin"}
	require.NoError(t, db.Create(&role).Error)
	user := domain.User{Username: "depth-integration-admin", RoleID: role.ID, IsActive: true}
	require.NoError(t, db.Create(&user).Error)
	location := domain.Location{Name: "Depth Integration Warehouse"}
	require.NoError(t, db.Create(&location).Error)
	category := domain.Category{Name: "Depth Integration"}
	require.NoError(t, db.Create(&category).Error)
	subCategory := domain.SubCategory{Name: "Wire", CategoryID: category.ID}
	require.NoError(t, db.Create(&subCategory).Error)
	supplier := domain.Supplier{Name: "Depth Supplier"}
	require.NoError(t, db.Create(&supplier).Error)
	product := domain.Product{
		SKU: "DEPTH-INT-1", Name: "Wire", PurchasePrice: 0.5, LocationID: location.ID,
		CategoryID: category.ID, SubCategoryID: &subCategory.ID, SupplierID: supplier.ID,
	}
	require.NoError(t, db.Create(&product).Error)
	batch := domain.Batch{
		ProductID: product.ID, LocationID: location.ID, BatchNumber: "COIL", Quantity: 100, UnitCost: 0.5,
	}
	require.NoError(t, db.Create(&batch).Error)

	svc := services.NewInventoryDepthService(db)
	remnant, err := svc.SplitBatch(context.Background(), batch.ID, 30, "REMNANT", "wire cut", user.ID)
	require.NoError(t, err)
	require.Equal(t, 30.0, remnant.Quantity)

	stocktake, err := svc.CreateStocktake(context.Background(), services.CreateStocktakeInput{
		LocationID: location.ID, CreatedBy: user.ID, Notes: "integration count",
	})
	require.NoError(t, err)
	require.Len(t, stocktake.Lines, 2)
	counts := make([]services.StocktakeCount, 0, len(stocktake.Lines))
	for i, line := range stocktake.Lines {
		counted := line.SystemQuantity
		if i == 0 {
			counted -= 5
		}
		counts = append(counts, services.StocktakeCount{LineID: line.ID, CountedQuantity: counted})
	}
	_, err = svc.SubmitCounts(context.Background(), stocktake.ID, counts)
	require.NoError(t, err)
	finalized, err := svc.FinalizeStocktake(context.Background(), stocktake.ID, user.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StocktakeFinalized, finalized.Status)

	var total float64
	require.NoError(t, db.Model(&domain.Batch{}).Where("product_id = ?", product.ID).
		Select("COALESCE(SUM(quantity), 0)").Row().Scan(&total))
	assert.Equal(t, 95.0, total)

	var correction domain.StockAdjustment
	require.NoError(t, db.Where("product_id = ? AND reason_code = ?", product.ID, "STOCK_TAKE_CORRECTION").First(&correction).Error)
	assert.Equal(t, "STOCK_OUT", correction.Type)
	assert.Equal(t, 5.0, correction.Quantity)
}
