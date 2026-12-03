//go:build integration

package integration

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/services"
)

func TestPurchaseOrderReceiptConvertsPurchaseUnitToBaseStock(t *testing.T) {
	db := SetupPostgres(t)
	Migrate(t, db)

	category := domain.Category{Name: "P7 Category"}
	require.NoError(t, db.Create(&category).Error)
	subCategory := domain.SubCategory{Name: "P7 Sub", CategoryID: category.ID}
	require.NoError(t, db.Create(&subCategory).Error)
	supplier := domain.Supplier{Name: "P7 Supplier"}
	require.NoError(t, db.Create(&supplier).Error)
	location := domain.Location{Name: "P7 Warehouse"}
	require.NoError(t, db.Create(&location).Error)
	dimension := domain.UnitDimension{Code: "p7-count", Name: "Count"}
	require.NoError(t, db.Create(&dimension).Error)
	unit := domain.Unit{Code: "p7-dozen", Name: "Dozen", Symbol: "dz", DimensionID: dimension.ID, Factor: 12}
	require.NoError(t, db.Create(&unit).Error)
	product := domain.Product{
		SKU: "P7-INTEGRATION", Name: "P7 Product", CategoryID: category.ID,
		SubCategoryID: &subCategory.ID,
		SupplierID:    supplier.ID, LocationID: location.ID, PurchasePrice: 10,
	}
	require.NoError(t, db.Create(&product).Error)
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID: product.ID, UnitID: unit.ID, Factor: 12, PurchasePrice: 10, IsActive: true,
	}).Error)

	svc := services.NewPurchaseOrderServiceWithUOM(db, nil, true)
	po, err := svc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: supplier.ID,
		Status:     "DRAFT",
		OrderDate:  time.Now(),
		PurchaseOrderItems: []domain.PurchaseOrderItem{{
			ProductID: product.ID, OrderedQuantity: 3, UnitPrice: 10, UnitID: &unit.ID,
		}},
	})
	require.NoError(t, err)
	require.Len(t, po.PurchaseOrderItems, 1)
	assert.Equal(t, 12.0, po.PurchaseOrderItems[0].UnitFactor)
	assert.Equal(t, 36.0, po.PurchaseOrderItems[0].BaseOrderedQuantity)

	poID := strconv.FormatUint(uint64(po.ID), 10)
	_, err = svc.ApprovePurchaseOrder(poID, 1)
	require.NoError(t, err)
	_, err = svc.ReceivePurchaseOrder(context.Background(), poID, 1, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{
		PurchaseOrderItemID: po.PurchaseOrderItems[0].ID,
		ReceivedQuantity:    3,
		BatchNumber:         "P7-BATCH",
	}})
	require.NoError(t, err)

	var batch domain.Batch
	require.NoError(t, db.Where("product_id = ?", product.ID).First(&batch).Error)
	assert.Equal(t, 36.0, batch.Quantity)
	assert.InDelta(t, 10.0/12.0, batch.UnitCost, 0.0001)
}
