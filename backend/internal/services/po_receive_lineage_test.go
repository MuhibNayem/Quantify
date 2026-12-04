package services

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/domain"
)

// A PO receipt links the batch to its supplier and PO line, stores the
// batch's own selling price/MRP per base unit, registers serials, refreshes
// the supplier price list and the product's last purchase price.
func TestPOReceive_BatchLineagePricingAndPriceList(t *testing.T) {
	db := setupPOTestDB(t)
	require.NoError(t, db.AutoMigrate(&domain.ProductSupplier{}, &domain.ProductSerial{}))
	p := domain.Product{SKU: "TV", Name: "TV", PurchasePrice: 90, SellingPrice: 130}
	require.NoError(t, db.Create(&p).Error)
	po := seedPurchaseOrderForReceive(t, db, "APPROVED", []domain.PurchaseOrderItem{
		{ProductID: p.ID, OrderedQuantity: 2, UnitPrice: 200, UnitFactor: 2}, // pack of 2 at 200
	})
	price, mrp := 260.0, 280.0 // per pack
	svc := NewPurchaseOrderService(db, nil)
	_, err := svc.ReceivePurchaseOrderWithOptions(context.Background(), formatID(po.ID), 1, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{PurchaseOrderItemID: po.PurchaseOrderItems[0].ID, ReceivedQuantity: 2, BatchNumber: "TV-1"}}, ReceivePOOptions{
		ItemPricing: map[uint]ReceiveItemPricing{po.PurchaseOrderItems[0].ID: {SellingPrice: &price, MRP: &mrp, Serials: []string{"SN1", "SN2", "SN1"}}},
	})
	require.NoError(t, err)

	var b domain.Batch
	require.NoError(t, db.Where("batch_number = ?", "TV-1").First(&b).Error)
	require.NotNil(t, b.SupplierID)
	assert.Equal(t, po.SupplierID, *b.SupplierID)
	require.NotNil(t, b.PurchaseOrderID)
	assert.Equal(t, po.ID, *b.PurchaseOrderID)
	assert.InDelta(t, 100, b.ReceivedUnitCost, 0.0001) // 200 per pack of 2
	require.NotNil(t, b.SellingPrice)
	assert.InDelta(t, 130, *b.SellingPrice, 0.0001) // 260 per pack → 130 per unit
	assert.InDelta(t, 140, *b.MRP, 0.0001)

	var serials int64
	db.Model(&domain.ProductSerial{}).Where("product_id = ? AND batch_id = ?", p.ID, b.ID).Count(&serials)
	assert.Equal(t, int64(2), serials)

	var ps domain.ProductSupplier
	require.NoError(t, db.Where("product_id = ? AND supplier_id = ?", p.ID, po.SupplierID).First(&ps).Error)
	require.NotNil(t, ps.LastPurchasePrice)
	assert.InDelta(t, 200, *ps.LastPurchasePrice, 0.0001)
	assert.True(t, ps.IsPreferred)

	var fresh domain.Product
	require.NoError(t, db.First(&fresh, p.ID).Error)
	assert.InDelta(t, 100, fresh.PurchasePrice, 0.0001)
}
