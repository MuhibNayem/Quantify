package services

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/requests"
)

// TestDynamicUOM_WireCoilMeterCmMm_EndToEnd verifies that a meter-stocked wire
// can be purchased in Coils (100m), transferred in Coils, sold in Coil, Meter,
// Centimeter, and Millimeter, and accurately triggers base-unit bulk tiers.
func TestDynamicUOM_WireCoilMeterCmMm_EndToEnd(t *testing.T) {
	db := setupUnitsTestDB(t)
	require.NoError(t, db.AutoMigrate(
		&domain.PurchaseOrder{},
		&domain.PurchaseOrderItem{},
		&domain.AccountsPayable{},
		&domain.StockTransfer{},
		&domain.PriceBook{},
		&domain.PriceRule{},
		&domain.CustomerPriceBook{},
		&domain.CustomerPrice{},
		&domain.PriceOverrideApproval{},
	))

	// Ensure AP account exists for PO receiving.
	require.NoError(t, db.FirstOrCreate(&domain.Account{}, domain.Account{
		Code: domain.AccountCodeAccountsPayable, Name: "Accounts Payable", Type: domain.AccountLiability,
	}).Error)

	loc1 := domain.Location{Name: "Main Warehouse"}
	loc2 := domain.Location{Name: "Shop Floor"}
	require.NoError(t, db.Create(&loc1).Error)
	require.NoError(t, db.Create(&loc2).Error)

	dimLen := domain.UnitDimension{Code: "length", Name: "Length"}
	dimPkg := domain.UnitDimension{Code: domain.UnitDimensionPackaging, Name: "Packaging"}
	dimMass := domain.UnitDimension{Code: "mass", Name: "Mass"}
	require.NoError(t, db.Create(&dimLen).Error)
	require.NoError(t, db.Create(&dimPkg).Error)
	require.NoError(t, db.Create(&dimMass).Error)

	meter := domain.Unit{Code: "m", Name: "Meter", Symbol: "m", DimensionID: dimLen.ID, Factor: 1, IsBase: true}
	cm := domain.Unit{Code: "cm", Name: "Centimeter", Symbol: "cm", DimensionID: dimLen.ID, Factor: 0.01}
	mm := domain.Unit{Code: "mm", Name: "Millimeter", Symbol: "mm", DimensionID: dimLen.ID, Factor: 0.001}
	coil := domain.Unit{Code: "coil", Name: "Coil", Symbol: "coil", DimensionID: dimPkg.ID, Factor: 1}
	kg := domain.Unit{Code: "kg", Name: "Kilogram", Symbol: "kg", DimensionID: dimMass.ID, Factor: 1, IsBase: true}
	require.NoError(t, db.Create(&meter).Error)
	require.NoError(t, db.Create(&cm).Error)
	require.NoError(t, db.Create(&mm).Error)
	require.NoError(t, db.Create(&coil).Error)
	require.NoError(t, db.Create(&kg).Error)

	sup := domain.Supplier{Name: "BRB Cables"}
	require.NoError(t, db.Create(&sup).Error)

	wire := domain.Product{
		SKU:             "WIRE-25",
		Name:            "Copper Wire 2.5mm",
		PurchasePrice:   28, // per meter
		SellingPrice:    36, // per meter
		LocationID:      loc1.ID,
		SupplierID:      sup.ID,
		BaseUnitID:      &meter.ID,
		AllowFractional: true,
		Status:          "Active",
	}
	require.NoError(t, db.Create(&wire).Error)

	// Only configure Coil explicitly; cm and mm must resolve automatically via length dimension!
	require.NoError(t, db.Create(&domain.ProductUnit{
		ProductID:     wire.ID,
		UnitID:        coil.ID,
		Factor:        100,
		Price:         3400,
		PurchasePrice: 2700,
		IsActive:      true,
	}).Error)

	// 1. Compatible units listing must include Coil (explicit) + cm, mm (derived) without kg.
	compat, err := ListCompatibleProductUnits(db, wire)
	require.NoError(t, err)
	unitIDs := map[uint]bool{}
	for _, pu := range compat {
		unitIDs[pu.UnitID] = true
	}
	assert.True(t, unitIDs[coil.ID], "configured coil must appear")
	assert.True(t, unitIDs[cm.ID], "same-dimension cm must auto-derive")
	assert.True(t, unitIDs[mm.ID], "same-dimension mm must auto-derive")
	assert.False(t, unitIDs[kg.ID], "incompatible mass unit kg must not appear")

	// 2. Incompatible unit resolution must fail cleanly.
	_, err = ResolveProductUnit(db, wire, kg.ID)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "incompatible")

	// 3. Purchase 3 Coils (= 300 m) via PO and receive into base stock.
	poSvc := NewPurchaseOrderServiceWithUOM(db, nil, true)
	po, err := poSvc.CreatePurchaseOrder(domain.PurchaseOrder{
		SupplierID: sup.ID,
		Status:     "DRAFT",
		OrderDate:  time.Now(),
		PurchaseOrderItems: []domain.PurchaseOrderItem{{
			ProductID:       wire.ID,
			OrderedQuantity: 3,
			UnitPrice:       2700,
			UnitID:          &coil.ID,
		}},
	})
	require.NoError(t, err)
	assert.Equal(t, 100.0, po.PurchaseOrderItems[0].UnitFactor)
	assert.Equal(t, 300.0, po.PurchaseOrderItems[0].BaseOrderedQuantity)

	_, err = poSvc.ApprovePurchaseOrder(formatID(po.ID), 1)
	require.NoError(t, err)
	_, err = poSvc.ReceivePurchaseOrder(context.Background(), formatID(po.ID), 1, []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}{{
		PurchaseOrderItemID: po.PurchaseOrderItems[0].ID,
		ReceivedQuantity:    3,
		BatchNumber:         "WIRE-B1",
	}})
	require.NoError(t, err)

	var batch domain.Batch
	require.NoError(t, db.Where("product_id = ? AND location_id = ?", wire.ID, loc1.ID).First(&batch).Error)
	assert.InDelta(t, 300.0, batch.Quantity, 0.0001)
	assert.InDelta(t, 27.0, batch.UnitCost, 0.0001)

	// 4. Transfer 1 Coil (100 m) from Main Warehouse to Shop Floor.
	xferSvc := NewStockTransferService(db)
	require.NoError(t, xferSvc.Transfer(context.Background(), StockTransferRequest{
		ProductID:        wire.ID,
		SourceLocationID: loc1.ID,
		DestLocationID:   loc2.ID,
		Quantity:         1,
		UnitID:           &coil.ID,
		UserID:           1,
	}))
	var dstBatch domain.Batch
	require.NoError(t, db.Where("product_id = ? AND location_id = ?", wire.ID, loc2.ID).First(&dstBatch).Error)
	assert.InDelta(t, 100.0, dstBatch.Quantity, 0.0001)

	// 5. Dynamic Pricing:
	//    - Unit-agnostic rule: 50+ m => 32/m (must trigger for 1 Coil = 100m AND 5000 cm = 50m!)
	//    - Explicit base-unit rule: Min 1 m (UnitID = meter.ID) => 35/m (must match nil UnitID!)
	//    - Direct 1-unit CustomerPrice (34/m) must NOT block deeper 50+ m PriceBook tier (32/m)!
	customerID := seedPricingCustomer(t, db, "wire-contractor")
	book := domain.PriceBook{Code: "CONTRACTOR", Name: "Contractor", Currency: "BDT", Priority: 10, IsActive: true}
	require.NoError(t, db.Create(&book).Error)
	require.NoError(t, db.Create(&domain.CustomerPriceBook{CustomerID: customerID, PriceBookID: book.ID, IsActive: true}).Error)
	require.NoError(t, db.Create(&domain.PriceRule{
		PriceBookID: book.ID, ProductID: &wire.ID, UnitID: &meter.ID, MinQuantity: 1, Price: 35, IsActive: true,
	}).Error)
	require.NoError(t, db.Create(&domain.PriceRule{
		PriceBookID: book.ID, ProductID: &wire.ID, UnitID: nil, MinQuantity: 50, Price: 32, IsActive: true,
	}).Error)

	pricingSvc := NewPricingService(db, true)

	// 5a. Nil unitId at qty=10m matches explicit meter.ID base-unit rule (35/m).
	resBase, err := pricingSvc.Resolve(context.Background(), PriceQuery{
		CustomerID: &customerID, Product: wire, Quantity: 10, UnitID: nil, Factor: 1, CatalogUnitPrice: 36, Currency: "BDT",
	})
	require.NoError(t, err)
	assert.InDelta(t, 35.0, resBase.UnitPrice, 0.0001)

	// 5b. 1 Coil (factor=100 => 100m >= 50m) triggers unit-agnostic 50+ m bulk tier => 32 * 100 = 3200/coil!
	resCoil, err := pricingSvc.Resolve(context.Background(), PriceQuery{
		CustomerID: &customerID, Product: wire, Quantity: 1, UnitID: &coil.ID, Factor: 100, CatalogUnitPrice: 3400, Currency: "BDT",
	})
	require.NoError(t, err)
	assert.InDelta(t, 3200.0, resCoil.UnitPrice, 0.0001)

	// 5c. 5000 cm (factor=0.01 => 50m >= 50m) triggers 50+ m tier => 32 * 0.01 = 0.32/cm!
	resCm, err := pricingSvc.Resolve(context.Background(), PriceQuery{
		CustomerID: &customerID, Product: wire, Quantity: 5000, UnitID: &cm.ID, Factor: 0.01, CatalogUnitPrice: 0.36, Currency: "BDT",
	})
	require.NoError(t, err)
	assert.InDelta(t, 0.32, resCm.UnitPrice, 0.0001)

	// 5d. Saved 1-unit CustomerPrice (34/m) wins at qty 5m, but does NOT block 50+m PriceBook (32/m)!
	require.NoError(t, db.Create(&domain.CustomerPrice{
		CustomerID: customerID, ProductID: wire.ID, MinQuantity: 0, Price: 34, IsActive: true,
	}).Error)
	res5m, err := pricingSvc.Resolve(context.Background(), PriceQuery{
		CustomerID: &customerID, Product: wire, Quantity: 5, Factor: 1, CatalogUnitPrice: 36, Currency: "BDT",
	})
	require.NoError(t, err)
	assert.InDelta(t, 34.0, res5m.UnitPrice, 0.0001)
	assert.Equal(t, domain.PriceSourceCustomerRate, res5m.Source)

	res60m, err := pricingSvc.Resolve(context.Background(), PriceQuery{
		CustomerID: &customerID, Product: wire, Quantity: 60, Factor: 1, CatalogUnitPrice: 36, Currency: "BDT",
	})
	require.NoError(t, err)
	assert.InDelta(t, 32.0, res60m.UnitPrice, 0.0001)
	assert.Equal(t, domain.PriceSourcePriceBook, res60m.Source)

	// 6. Checkout mixed units in one order: 1 Coil (100m) + 250 cm (2.5m) + 500 mm (0.5m) = 103.0m total!
	salesSvc := NewSalesService(db, stubSettingsService{}, nil)
	salesSvc.Pricing = pricingSvc
	require.NoError(t, salesSvc.ProcessCheckout(requests.CheckoutRequest{
		CustomerID:    &customerID,
		PaymentMethod: "cash",
		Items: []requests.CheckoutItem{
			{ProductID: wire.ID, Quantity: 1, UnitID: &coil.ID},
			{ProductID: wire.ID, Quantity: 250, UnitID: &cm.ID},
			{ProductID: wire.ID, Quantity: 500, UnitID: &mm.ID},
		},
	}, 1))

	var totalRemaining float64
	require.NoError(t, db.Model(&domain.Batch{}).Where("product_id = ?", wire.ID).Select("COALESCE(SUM(quantity), 0)").Row().Scan(&totalRemaining))
	assert.InDelta(t, 197.0, totalRemaining, 0.0001, "300m - (100m + 2.5m + 0.5m) must leave 197.0m")
}
