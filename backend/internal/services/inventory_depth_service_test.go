package services

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
)

func setupInventoryDepthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&domain.Location{},
		&domain.Product{},
		&domain.Batch{},
		&domain.StockAdjustment{},
		&domain.Stocktake{},
		&domain.StocktakeLine{},
		&domain.BatchSplit{},
		&domain.AuditLog{},
	))
	addLedgerToTestDB(t, db)
	require.NoError(t, db.Create(&domain.Location{Name: "Depth Test Warehouse"}).Error)
	return db
}

func seedDepthBatch(t *testing.T, db *gorm.DB, sku string, quantity, cost float64) (domain.Product, domain.Batch) {
	t.Helper()
	product := domain.Product{SKU: sku, Name: sku, PurchasePrice: cost}
	require.NoError(t, db.Create(&product).Error)
	batch := domain.Batch{ProductID: product.ID, LocationID: 1, BatchNumber: "B-" + sku, Quantity: quantity, UnitCost: cost}
	require.NoError(t, db.Create(&batch).Error)
	return product, batch
}

func TestStocktakeFinalizeAdjustsBatchAndLedger(t *testing.T) {
	db := setupInventoryDepthTestDB(t)
	_, batch := seedDepthBatch(t, db, "DEPTH-1", 10, 5)
	svc := NewInventoryDepthService(db)

	stocktake, err := svc.CreateStocktake(context.Background(), CreateStocktakeInput{
		LocationID: 1, CreatedBy: 7, Notes: "cycle count",
	})
	require.NoError(t, err)
	require.Len(t, stocktake.Lines, 1)
	line := stocktake.Lines[0]
	require.Equal(t, 10.0, line.SystemQuantity)

	stocktake, err = svc.SubmitCounts(context.Background(), stocktake.ID, []StocktakeCount{{
		LineID: line.ID, CountedQuantity: 12,
	}})
	require.NoError(t, err)
	require.Equal(t, domain.StocktakeCounting, stocktake.Status)
	require.Equal(t, 2.0, stocktake.Lines[0].Variance)

	stocktake, err = svc.FinalizeStocktake(context.Background(), stocktake.ID, 7)
	require.NoError(t, err)
	assert.Equal(t, domain.StocktakeFinalized, stocktake.Status)
	require.NotNil(t, stocktake.FinalizedAt)

	var adjusted domain.Batch
	require.NoError(t, db.First(&adjusted, batch.ID).Error)
	assert.Equal(t, 12.0, adjusted.Quantity)

	var adjustment domain.StockAdjustment
	require.NoError(t, db.Where("product_id = ? AND reason_code = ?", batch.ProductID, "STOCK_TAKE_CORRECTION").First(&adjustment).Error)
	assert.Equal(t, "STOCK_IN", adjustment.Type)
	assert.Equal(t, 2.0, adjustment.Quantity)
	assert.Equal(t, 5.0, adjustment.UnitCost)
}

func TestStocktakeRejectsStaleSnapshot(t *testing.T) {
	db := setupInventoryDepthTestDB(t)
	_, batch := seedDepthBatch(t, db, "DEPTH-STALE", 10, 5)
	svc := NewInventoryDepthService(db)
	stocktake, err := svc.CreateStocktake(context.Background(), CreateStocktakeInput{LocationID: 1, CreatedBy: 1})
	require.NoError(t, err)
	_, err = svc.SubmitCounts(context.Background(), stocktake.ID, []StocktakeCount{{LineID: stocktake.Lines[0].ID, CountedQuantity: 9}})
	require.NoError(t, err)
	require.NoError(t, db.Model(&batch).Update("quantity", 8).Error)
	_, err = svc.FinalizeStocktake(context.Background(), stocktake.ID, 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "changed after")
}

func TestStocktakeRequiresEveryLineCounted(t *testing.T) {
	db := setupInventoryDepthTestDB(t)
	seedDepthBatch(t, db, "DEPTH-A", 5, 2)
	seedDepthBatch(t, db, "DEPTH-B", 6, 3)
	svc := NewInventoryDepthService(db)
	stocktake, err := svc.CreateStocktake(context.Background(), CreateStocktakeInput{LocationID: 1, CreatedBy: 1})
	require.NoError(t, err)
	require.Len(t, stocktake.Lines, 2)
	_, err = svc.SubmitCounts(context.Background(), stocktake.ID, []StocktakeCount{{LineID: stocktake.Lines[0].ID, CountedQuantity: 5}})
	require.NoError(t, err)
	_, err = svc.FinalizeStocktake(context.Background(), stocktake.ID, 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Every stocktake line")
}

func TestSplitBatchPreservesTotalAndCost(t *testing.T) {
	db := setupInventoryDepthTestDB(t)
	product, batch := seedDepthBatch(t, db, "WIRE-SPLIT", 100, 0.5)
	svc := NewInventoryDepthService(db)

	created, err := svc.SplitBatch(context.Background(), batch.ID, 30, "REMNANT-30", "cut remnant", 3)
	require.NoError(t, err)
	assert.Equal(t, 30.0, created.Quantity)
	assert.Equal(t, 0.5, created.UnitCost)
	assert.Equal(t, product.ID, created.ProductID)

	var source, remnant domain.Batch
	require.NoError(t, db.First(&source, batch.ID).Error)
	require.NoError(t, db.First(&remnant, created.ID).Error)
	assert.Equal(t, 70.0, source.Quantity)
	assert.Equal(t, 100.0, source.Quantity+remnant.Quantity)
}

func TestSplitBatchRejectsWholeBatch(t *testing.T) {
	db := setupInventoryDepthTestDB(t)
	_, batch := seedDepthBatch(t, db, "WIRE-WHOLE", 10, 1)
	svc := NewInventoryDepthService(db)
	_, err := svc.SplitBatch(context.Background(), batch.ID, 10, "WHOLE", "", 1)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "less than")
}
