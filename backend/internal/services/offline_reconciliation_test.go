package services

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/requests"
)

func TestOfflineReplayAllowAndFlagReconciliation(t *testing.T) {
	db := setupSalesTestDB(t)
	require.NoError(t, db.AutoMigrate(&domain.Alert{}))

	loc := domain.Location{Name: "Main Store"}
	require.NoError(t, db.Create(&loc).Error)

	prod := domain.Product{
		Name:          "Basmati Rice 5kg",
		SKU:           "RICE-5KG-OFFLINE",
		PurchasePrice: 400,
		SellingPrice:  550,
		LocationID:    loc.ID,
	}
	require.NoError(t, db.Create(&prod).Error)

	batch := domain.Batch{
		ProductID:   prod.ID,
		BatchNumber: "B-OFF-1",
		Quantity:    2,
		UnitCost:    400,
		LocationID:  loc.ID,
	}
	require.NoError(t, db.Create(&batch).Error)

	svc := NewSalesService(db, nil, nil)

	// 1. Strict online checkout MUST still reject insufficient stock.
	onlineReq := requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 5}},
		PaymentMethod: "cash",
	}
	_, _, err := svc.ProcessCheckoutOrder(onlineReq, 1, "online-key-0001")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "insufficient stock")

	// 2. Offline replay with Idempotency-Key MUST succeed under Allow & Flag,
	//    drain the batch to 0, flag order.StockOversold, record a negative
	//    OFFLINE_OVERSELL_SALE stock adjustment, and create an ACTIVE OFFLINE_OVERSELL alert.
	occurredAt := time.Now().Add(-10 * time.Minute).UTC().Truncate(time.Second)
	offlineReq := requests.CheckoutRequest{
		Items:             []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 5}},
		PaymentMethod:     "cash",
		OfflineReplay:     true,
		OfflineTerminalID: "POS-C2",
		OfflineOrderRef:   "OFF-POSC2-20261204-0001",
		OfflineOccurredAt: &occurredAt,
	}
	order, replayed, err := svc.ProcessCheckoutOrder(offlineReq, 1, "offline-key-0001")
	require.NoError(t, err)
	assert.False(t, replayed)
	require.NotNil(t, order)
	assert.True(t, order.StockOversold)
	assert.Equal(t, "POS-C2", order.OfflineTerminalID)
	assert.Equal(t, "OFF-POSC2-20261204-0001", order.OfflineOrderRef)
	assert.Contains(t, order.ReconciliationNotes, "shortfall 3")

	var updatedBatch domain.Batch
	require.NoError(t, db.First(&updatedBatch, batch.ID).Error)
	assert.InDelta(t, 0, updatedBatch.Quantity, 1e-6)

	var adj domain.StockAdjustment
	require.NoError(t, db.Where("product_id = ? AND reason_code = ?", prod.ID, "OFFLINE_OVERSELL_SALE").First(&adj).Error)
	assert.InDelta(t, 2, adj.PreviousQuantity, 1e-6)
	assert.InDelta(t, -3, adj.NewQuantity, 1e-6)
	assert.Contains(t, adj.Notes, "POS-C2")
	assert.Contains(t, adj.Notes, "OFF-POSC2-20261204-0001")

	var alerts []domain.Alert
	require.NoError(t, db.Where("product_id = ? AND type = ?", prod.ID, "OFFLINE_OVERSELL").Find(&alerts).Error)
	require.Len(t, alerts, 1)
	assert.Equal(t, "ACTIVE", alerts[0].Status)
	assert.Contains(t, alerts[0].Message, "shortfall 3")

	// 3. Replaying the exact same Idempotency-Key returns replayed=true with zero duplicates.
	replayedOrder, wasReplayed, err := svc.ProcessCheckoutOrder(offlineReq, 1, "offline-key-0001")
	require.NoError(t, err)
	assert.True(t, wasReplayed)
	assert.Equal(t, order.ID, replayedOrder.ID)

	var alertCount int64
	require.NoError(t, db.Model(&domain.Alert{}).Where("product_id = ? AND type = ?", prod.ID, "OFFLINE_OVERSELL").Count(&alertCount).Error)
	assert.Equal(t, int64(1), alertCount)
}

func TestOfflineReplayHashIgnoresTransportFlag(t *testing.T) {
	db := setupSalesTestDB(t)

	loc := domain.Location{Name: "Main Store"}
	require.NoError(t, db.Create(&loc).Error)
	prod := domain.Product{Name: "Sugar 1kg", SKU: "SUG-1KG", PurchasePrice: 80, SellingPrice: 110, LocationID: loc.ID}
	require.NoError(t, db.Create(&prod).Error)
	require.NoError(t, db.Create(&domain.Batch{ProductID: prod.ID, BatchNumber: "B1", Quantity: 10, UnitCost: 80, LocationID: loc.ID}).Error)

	svc := NewSalesService(db, nil, nil)
	baseReq := requests.CheckoutRequest{
		Items:         []requests.CheckoutItem{{ProductID: prod.ID, Quantity: 1}},
		PaymentMethod: "cash",
		OfflineReplay: false,
	}
	order1, replayed1, err := svc.ProcessCheckoutOrder(baseReq, 1, "transport-retry-key-1")
	require.NoError(t, err)
	assert.False(t, replayed1)

	// Simulate client transport failure retry with X-Offline-Replay: true
	retryReq := baseReq
	retryReq.OfflineReplay = true
	order2, replayed2, err := svc.ProcessCheckoutOrder(retryReq, 1, "transport-retry-key-1")
	require.NoError(t, err)
	assert.True(t, replayed2)
	assert.Equal(t, order1.ID, order2.ID)
}
