package services

import (
	"context"
	"fmt"
	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/units"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ReceivePOOptions struct {
	InputVATAmount   decimal.Decimal
	LandedCostAmount decimal.Decimal
	LandedCostMethod string // "ap" (default), "cash", "bank"
	// ItemPricing holds optional batch selling price / MRP / serials keyed by
	// PurchaseOrderItemID.
	ItemPricing map[uint]ReceiveItemPricing
}

type PurchaseOrderService interface {
	CreatePOFromSuggestion(suggestionID string, userID uint) (*domain.PurchaseOrder, error)
	SendPurchaseOrder(poID string) (*domain.PurchaseOrder, error)
	ApprovePurchaseOrder(poID string, userID uint) (*domain.PurchaseOrder, error)
	GetPurchaseOrder(poID string) (*domain.PurchaseOrder, error)
	UpdatePurchaseOrder(poID string, updates map[string]interface{}, items []domain.PurchaseOrderItem) (*domain.PurchaseOrder, error)
	ReceivePurchaseOrder(ctx context.Context, poID string, userID uint, receivedItems []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}) (*domain.PurchaseOrder, error)
	ReceivePurchaseOrderWithOptions(ctx context.Context, poID string, userID uint, receivedItems []struct {
		PurchaseOrderItemID uint
		ReceivedQuantity    float64
		BatchNumber         string
		ExpiryDate          *time.Time
	}, opts ReceivePOOptions) (*domain.PurchaseOrder, error)
	CancelPurchaseOrder(poID string) (*domain.PurchaseOrder, error)
	CreatePurchaseOrder(req domain.PurchaseOrder) (*domain.PurchaseOrder, error)
	ListPurchaseOrders() ([]domain.PurchaseOrder, error)
}

type purchaseOrderService struct {
	db           *gorm.DB
	emailService EmailService
	uomEnabled   bool
}

func NewPurchaseOrderService(db *gorm.DB, emailService EmailService) PurchaseOrderService {
	return &purchaseOrderService{
		db:           db,
		emailService: emailService,
	}
}

func NewPurchaseOrderServiceWithUOM(db *gorm.DB, emailService EmailService, enabled bool) PurchaseOrderService {
	return &purchaseOrderService{
		db:           db,
		emailService: emailService,
		uomEnabled:   enabled,
	}
}

func (s *purchaseOrderService) CreatePOFromSuggestion(suggestionID string, userID uint) (*domain.PurchaseOrder, error) {
	var po domain.PurchaseOrder
	err := s.db.Transaction(func(tx *gorm.DB) error {
		var suggestion domain.ReorderSuggestion
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&suggestion, suggestionID).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return appErrors.NewAppError("Reorder suggestion not found", http.StatusNotFound, err)
			}
			return appErrors.NewAppError("Failed to fetch suggestion", http.StatusInternalServerError, err)
		}

		if suggestion.Status != "PENDING" {
			return appErrors.NewAppError("Suggestion is not in PENDING state", http.StatusBadRequest, nil)
		}

		var product domain.Product
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&product, suggestion.ProductID).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return appErrors.NewAppError("Product for suggestion not found", http.StatusNotFound, err)
			}
			return appErrors.NewAppError("Failed to fetch product for suggestion", http.StatusInternalServerError, err)
		}

		if suggestion.SnapshotPrice != product.PurchasePrice {
			logrus.WithFields(logrus.Fields{
				"suggestion_id":  suggestion.ID,
				"product_id":     product.ID,
				"snapshot_price": suggestion.SnapshotPrice,
				"current_price":  product.PurchasePrice,
				"price_drift":    product.PurchasePrice - suggestion.SnapshotPrice,
			}).Warn("product purchase_price changed since reorder suggestion was generated; PO uses current price")
		}

		po = domain.PurchaseOrder{
			SupplierID: suggestion.SupplierID,
			Status:     "DRAFT",
			OrderDate:  time.Now(),
			CreatedBy:  userID,
			PurchaseOrderItems: []domain.PurchaseOrderItem{
				{
					ProductID:           product.ID,
					OrderedQuantity:     suggestion.SuggestedOrderQuantity,
					BaseOrderedQuantity: suggestion.SuggestedOrderQuantity,
					UnitFactor:          1,
					UnitPrice:           product.PurchasePrice,
				},
			},
		}

		if err := tx.Create(&po).Error; err != nil {
			return appErrors.NewAppError("Failed to create purchase order", http.StatusInternalServerError, err)
		}

		if err := tx.Model(&suggestion).Update("Status", "PO_CREATED").Error; err != nil {
			return appErrors.NewAppError("Failed to update suggestion status", http.StatusInternalServerError, err)
		}
		return nil
	})

	if err != nil {
		return nil, err
	}
	return &po, nil
}

func (s *purchaseOrderService) SendPurchaseOrder(poID string) (*domain.PurchaseOrder, error) {
	var po domain.PurchaseOrder
	if err := s.db.First(&po, poID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, appErrors.NewAppError("Purchase Order not found", http.StatusNotFound, err)
		}
		return nil, appErrors.NewAppError("Failed to fetch purchase order", http.StatusInternalServerError, err)
	}

	if po.Status != "APPROVED" {
		return nil, appErrors.NewAppError("Purchase Order is not in APPROVED state", http.StatusBadRequest, nil)
	}

	if err := s.db.Model(&po).Update("Status", "SENT").Error; err != nil {
		return nil, appErrors.NewAppError("Failed to mark purchase order as sent", http.StatusInternalServerError, err)
	}

	// Reload PO with Supplier and Items for email
	s.db.Preload("Supplier").Preload("PurchaseOrderItems.Product.BaseUnit").Preload("PurchaseOrderItems.Unit").First(&po, poID)

	go func() {
		if err := s.emailService.SendPurchaseOrderEmail(po); err != nil {
			logrus.WithError(err).WithField("po_id", po.ID).Error("Failed to send PO email")
		}
	}()

	return &po, nil
}

func (s *purchaseOrderService) ApprovePurchaseOrder(poID string, userID uint) (*domain.PurchaseOrder, error) {
	var po domain.PurchaseOrder
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&po, poID).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return appErrors.NewAppError("Purchase Order not found", http.StatusNotFound, err)
			}
			return appErrors.NewAppError("Failed to fetch purchase order", http.StatusInternalServerError, err)
		}

		if po.Status != "DRAFT" {
			return appErrors.NewAppError("Purchase Order is not in DRAFT state", http.StatusBadRequest, nil)
		}

		return tx.Model(&po).Updates(map[string]interface{}{
			"Status":     "APPROVED",
			"ApprovedBy": userID,
			"ApprovedAt": time.Now(),
		}).Error
	})

	if err != nil {
		return nil, err
	}
	return &po, nil
}

func (s *purchaseOrderService) GetPurchaseOrder(poID string) (*domain.PurchaseOrder, error) {
	var po domain.PurchaseOrder
	if err := s.db.Preload("Supplier").Preload("PurchaseOrderItems.Product.BaseUnit").Preload("PurchaseOrderItems.Unit").First(&po, poID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, appErrors.NewAppError("Purchase Order not found", http.StatusNotFound, err)
		}
		return nil, appErrors.NewAppError("Failed to fetch purchase order", http.StatusInternalServerError, err)
	}
	return &po, nil
}

func (s *purchaseOrderService) UpdatePurchaseOrder(poID string, updates map[string]interface{}, items []domain.PurchaseOrderItem) (*domain.PurchaseOrder, error) {
	var po domain.PurchaseOrder
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&po, poID).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return appErrors.NewAppError("Purchase Order not found", http.StatusNotFound, err)
			}
			return appErrors.NewAppError("Failed to fetch purchase order", http.StatusInternalServerError, err)
		}

		if po.Status != "DRAFT" {
			return appErrors.NewAppError(fmt.Sprintf("Cannot update Purchase Order in %s status", po.Status), http.StatusConflict, nil)
		}

		if len(updates) > 0 {
			if err := tx.Model(&po).Updates(updates).Error; err != nil {
				return appErrors.NewAppError("Failed to update purchase order", http.StatusInternalServerError, err)
			}
		}

		if len(items) > 0 {
			var existingItems []domain.PurchaseOrderItem
			if err := tx.Where("purchase_order_id = ?", po.ID).Find(&existingItems).Error; err != nil {
				return appErrors.NewAppError("Failed to load existing PO items", http.StatusInternalServerError, err)
			}

			existingByProduct := make(map[uint]domain.PurchaseOrderItem, len(existingItems))
			for _, ex := range existingItems {
				existingByProduct[ex.ProductID] = ex
			}

			wantedByProduct := make(map[uint]domain.PurchaseOrderItem, len(items))
			for _, it := range items {
				if _, dup := wantedByProduct[it.ProductID]; dup {
					return appErrors.NewAppError(fmt.Sprintf("Duplicate product %d in PO items", it.ProductID), http.StatusBadRequest, nil)
				}
				wantedByProduct[it.ProductID] = it
			}

			for prodID, ex := range existingByProduct {
				if _, kept := wantedByProduct[prodID]; kept {
					continue
				}
				if ex.ReceivedQuantity > 0 {
					return appErrors.NewAppError(fmt.Sprintf("Cannot remove product %d from PO: %v already received", prodID, ex.ReceivedQuantity), http.StatusConflict, nil)
				}
				if err := tx.Delete(&ex).Error; err != nil {
					return appErrors.NewAppError("Failed to remove old PO item", http.StatusInternalServerError, err)
				}
			}

			for prodID, it := range wantedByProduct {
				if ex, ok := existingByProduct[prodID]; ok {
					if ex.ReceivedQuantity > 0 && !sameUnit(ex.UnitID, it.UnitID) {
						return appErrors.NewAppError("Cannot change purchase unit after receiving goods", http.StatusConflict, nil)
					}
					if err := s.preparePurchaseOrderItem(tx, &it); err != nil {
						return err
					}
					ex.OrderedQuantity = it.OrderedQuantity
					ex.UnitPrice = it.UnitPrice
					ex.UnitID = it.UnitID
					ex.UnitFactor = it.UnitFactor
					ex.BaseOrderedQuantity = it.BaseOrderedQuantity
					if err := tx.Save(&ex).Error; err != nil {
						return appErrors.NewAppError("Failed to update PO item", http.StatusInternalServerError, err)
					}
					continue
				}
				newItem := domain.PurchaseOrderItem{
					PurchaseOrderID: po.ID,
					ProductID:       prodID,
					OrderedQuantity: it.OrderedQuantity,
					UnitPrice:       it.UnitPrice,
					UnitID:          it.UnitID,
				}
				if err := s.preparePurchaseOrderItem(tx, &newItem); err != nil {
					return err
				}
				if err := tx.Create(&newItem).Error; err != nil {
					return appErrors.NewAppError("Failed to create PO item", http.StatusInternalServerError, err)
				}
			}
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	s.db.Preload("Supplier").Preload("PurchaseOrderItems.Product.BaseUnit").Preload("PurchaseOrderItems.Unit").First(&po, poID)
	return &po, nil
}

func (s *purchaseOrderService) ReceivePurchaseOrder(ctx context.Context, poID string, userID uint, receivedItems []struct {
	PurchaseOrderItemID uint
	ReceivedQuantity    float64
	BatchNumber         string
	ExpiryDate          *time.Time
}) (*domain.PurchaseOrder, error) {
	return s.ReceivePurchaseOrderWithOptions(ctx, poID, userID, receivedItems, ReceivePOOptions{})
}

func (s *purchaseOrderService) ReceivePurchaseOrderWithOptions(ctx context.Context, poID string, userID uint, receivedItems []struct {
	PurchaseOrderItemID uint
	ReceivedQuantity    float64
	BatchNumber         string
	ExpiryDate          *time.Time
}, opts ReceivePOOptions) (*domain.PurchaseOrder, error) {
	inputVATDec := opts.InputVATAmount.Round(4)
	landedDec := opts.LandedCostAmount.Round(4)
	if inputVATDec.IsNegative() {
		return nil, appErrors.NewAppError("Input VAT amount cannot be negative", http.StatusBadRequest, nil)
	}
	if landedDec.IsNegative() {
		return nil, appErrors.NewAppError("Landed cost amount cannot be negative", http.StatusBadRequest, nil)
	}
	landedMethod := strings.ToLower(strings.TrimSpace(opts.LandedCostMethod))
	if landedMethod == "" {
		landedMethod = "ap"
	}

	type batchAlloc struct {
		BatchID uint
		AdjID   uint
		BaseQty decimal.Decimal
		LineVal decimal.Decimal
	}

	var po domain.PurchaseOrder
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("PurchaseOrderItems.Unit").First(&po, poID).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return appErrors.NewAppError("Purchase Order not found", http.StatusNotFound, err)
			}
			return appErrors.NewAppError("Failed to fetch purchase order", http.StatusInternalServerError, err)
		}

		if po.Status != "APPROVED" && po.Status != "SENT" && po.Status != "PARTIALLY_RECEIVED" {
			return appErrors.NewAppError(fmt.Sprintf("Cannot receive goods for Purchase Order in %s status", po.Status), http.StatusConflict, nil)
		}

		receivedValueDec := decimal.Zero
		totalBaseQtyDec := decimal.Zero
		allocations := make([]batchAlloc, 0, len(receivedItems))
		receivedProducts := map[uint]struct{}{}
		for _, receivedItem := range receivedItems {
			var poItem domain.PurchaseOrderItem
			if err := tx.First(&poItem, receivedItem.PurchaseOrderItemID).Error; err != nil {
				return appErrors.NewAppError(fmt.Sprintf("Purchase Order Item %d not found", receivedItem.PurchaseOrderItemID), http.StatusNotFound, err)
			}

			if poItem.PurchaseOrderID != po.ID {
				return appErrors.NewAppError("Purchase Order Item does not belong to this Purchase Order", http.StatusBadRequest, nil)
			}

			orderedDec := units.Dec(poItem.OrderedQuantity)
			prevReceivedDec := units.Dec(poItem.ReceivedQuantity)
			recvQtyDec := units.RoundQtyDec(units.Dec(receivedItem.ReceivedQuantity))
			if !recvQtyDec.IsPositive() {
				return appErrors.NewAppError(fmt.Sprintf("Received quantity for item %d must be positive", poItem.ID), http.StatusBadRequest, nil)
			}
			remainingDec := units.SubQtyDec(orderedDec, prevReceivedDec)
			if recvQtyDec.GreaterThan(remainingDec) {
				return appErrors.NewAppError(fmt.Sprintf("Received quantity %s for item %d exceeds remaining ordered quantity %s", recvQtyDec.String(), poItem.ID, remainingDec.String()), http.StatusBadRequest, nil)
			}

			factorDec := units.Dec(poItem.UnitFactor)
			if !factorDec.IsPositive() && poItem.UnitID != nil {
				var productUnit domain.ProductUnit
				if err := tx.Where("product_id = ? AND unit_id = ?", poItem.ProductID, *poItem.UnitID).First(&productUnit).Error; err == nil {
					factorDec = units.Dec(productUnit.Factor)
				}
			}
			if !factorDec.IsPositive() {
				factorDec = decimal.NewFromInt(1)
			}
			baseQuantityDec := units.StockDeductionDec(recvQtyDec, factorDec)

			poItem.ReceivedQuantity = units.AddQtyDec(prevReceivedDec, recvQtyDec).InexactFloat64()
			poItem.BaseReceivedQuantity = units.AddQtyDec(units.Dec(poItem.BaseReceivedQuantity), baseQuantityDec).InexactFloat64()
			if err := tx.Save(&poItem).Error; err != nil {
				return appErrors.NewAppError(fmt.Sprintf("Failed to update received quantity for PO item %d", poItem.ID), http.StatusInternalServerError, err)
			}

			// Accumulate the exact decimal value of goods received for ledger/AP posting.
			unitPriceDec := units.Dec(poItem.UnitPrice)
			lineValueDec := recvQtyDec.Mul(unitPriceDec).Round(4)
			receivedValueDec = receivedValueDec.Add(lineValueDec)
			totalBaseQtyDec = totalBaseQtyDec.Add(baseQuantityDec)

			var product domain.Product
			// A soft-deleted/missing product must not block receiving an
			// already-approved PO; fall back to location 0.
			_ = tx.Unscoped().First(&product, poItem.ProductID).Error
			unitCostDec := decimal.Zero
			if unitPriceDec.IsPositive() {
				unitCostDec = units.RoundPrice(unitPriceDec.Div(factorDec))
			}
			if product.LocationID == 0 {
				var fallback domain.Location
				if err := tx.First(&fallback).Error; err == nil {
					product.LocationID = fallback.ID
				}
			}

			// Always bind RemainingValue to the exact lineValueDec posted to
			// GL 1200 Inventory (including $0.0000 for free/promotional PO lines)
			// so subsequent depletion never invents phantom COGS or negative GL 1200.
			remVal := lineValueDec

			receivedProducts[poItem.ProductID] = struct{}{}
			supplierID := po.SupplierID
			poID := po.ID
			poItemID := poItem.ID
			pricing := opts.ItemPricing[poItem.ID]
			batch := domain.Batch{
				ProductID:           poItem.ProductID,
				LocationID:          product.LocationID,
				BatchNumber:         receivedItem.BatchNumber,
				Quantity:            baseQuantityDec.InexactFloat64(),
				UnitCost:            unitCostDec.InexactFloat64(),
				ReceivedUnitCost:    unitCostDec.InexactFloat64(),
				RemainingValue:      &remVal,
				ExpiryDate:          receivedItem.ExpiryDate,
				SupplierID:          &supplierID,
				PurchaseOrderID:     &poID,
				PurchaseOrderItemID: &poItemID,
				SellingPrice:        BasePricePerUnit(pricing.SellingPrice, factorDec),
				MRP:                 BasePricePerUnit(pricing.MRP, factorDec),
			}
			if err := tx.Create(&batch).Error; err != nil {
				return appErrors.NewAppError(fmt.Sprintf("Failed to create batch for product %d", poItem.ProductID), http.StatusInternalServerError, err)
			}
			// The product's purchase price tracks the latest landed buy price, so
			// the next receipt can flag cost changes and suggest a new price.
			if unitCostDec.IsPositive() {
				if err := tx.Model(&domain.Product{}).Where("id = ?", poItem.ProductID).
					UpdateColumn("purchase_price", unitCostDec.InexactFloat64()).Error; err != nil {
					return appErrors.NewAppError("Failed to update last purchase price", http.StatusInternalServerError, err)
				}
			}
			if err := upsertSupplierPrice(tx, poItem.ProductID, po.SupplierID, poItem.UnitID, factorDec, unitPriceDec, time.Now()); err != nil {
				return appErrors.NewAppError("Failed to update supplier price list", http.StatusInternalServerError, err)
			}
			if len(pricing.Serials) > 0 && tx.Migrator().HasTable(&domain.ProductSerial{}) {
				for _, sn := range cleanSerials(pricing.Serials) {
					bid := batch.ID
					ps := domain.ProductSerial{ProductID: poItem.ProductID, SerialNumber: sn, BatchID: &bid,
						SupplierID: &supplierID, PurchaseOrderID: &poID, Status: domain.SerialInStock}
					if err := tx.Where("product_id = ? AND UPPER(serial_number) = UPPER(?)", poItem.ProductID, sn).
						FirstOrCreate(&ps).Error; err != nil {
						return appErrors.NewAppError(fmt.Sprintf("Failed to register serial %s", sn), http.StatusInternalServerError, err)
					}
				}
			}

			adj := domain.StockAdjustment{
				ProductID:  poItem.ProductID,
				LocationID: product.LocationID,
				Type:       "STOCK_IN",
				ReasonCode: "PURCHASE",
				Quantity:   baseQuantityDec.InexactFloat64(),
				UnitCost:   unitCostDec.InexactFloat64(),
				AdjustedBy: userID,
				AdjustedAt: time.Now(),
			}
			if err := tx.Create(&adj).Error; err != nil {
				return appErrors.NewAppError(fmt.Sprintf("Failed to create stock adjustment for product %d", poItem.ProductID), http.StatusInternalServerError, err)
			}
			allocations = append(allocations, batchAlloc{
				BatchID: batch.ID,
				AdjID:   adj.ID,
				BaseQty: baseQuantityDec,
				LineVal: lineValueDec,
			})
		}

		// Capitalize landed costs proportionally across received batches (with
		// last-batch remainder so Σ RemainingValue equals goodsValue + landedCost).
		receivedValueDec = receivedValueDec.Round(4)
		if landedDec.IsPositive() && len(allocations) > 0 {
			allocated := decimal.Zero
			for i, a := range allocations {
				var share decimal.Decimal
				if i == len(allocations)-1 {
					share = landedDec.Sub(allocated).Round(4)
				} else if receivedValueDec.IsPositive() {
					share = landedDec.Mul(a.LineVal).Div(receivedValueDec).Round(4)
				} else if totalBaseQtyDec.IsPositive() {
					share = landedDec.Mul(a.BaseQty).Div(totalBaseQtyDec).Round(4)
				}
				allocated = allocated.Add(share)
				newVal := a.LineVal.Add(share).Round(4)
				newUnitCost := decimal.Zero
				if a.BaseQty.IsPositive() {
					newUnitCost = units.RoundPrice(newVal.Div(a.BaseQty))
				}
				if err := tx.Model(&domain.Batch{}).Where("id = ?", a.BatchID).Updates(map[string]interface{}{
					"remaining_value":    newVal,
					"unit_cost":          newUnitCost.InexactFloat64(),
					"received_unit_cost": newUnitCost.InexactFloat64(),
				}).Error; err != nil {
					return appErrors.NewAppError("Failed to capitalize landed cost onto batch", http.StatusInternalServerError, err)
				}
				if err := tx.Model(&domain.StockAdjustment{}).Where("id = ?", a.AdjID).Updates(map[string]interface{}{
					"unit_cost": newUnitCost.InexactFloat64(),
				}).Error; err != nil {
					return appErrors.NewAppError("Failed to update capitalized unit cost on adjustment", http.StatusInternalServerError, err)
				}
			}
		}

		// Weighted-average costing: re-pool each received product's cost now
		// that the new batch (and its landed cost) is on the books.
		for pid := range receivedProducts {
			if err := PoolIfWAC(tx, pid); err != nil {
				return appErrors.NewAppError("Failed to apply weighted-average cost", http.StatusInternalServerError, err)
			}
		}

		var refreshedItems []domain.PurchaseOrderItem
		if err := tx.Where("purchase_order_id = ?", po.ID).Find(&refreshedItems).Error; err != nil {
			return appErrors.NewAppError("Failed to reload purchase order items", http.StatusInternalServerError, err)
		}

		// Post the ledger entry for goods received (+ optional Input VAT and
		// capitalized Landed Costs) and record any Accounts Payable owed.
		if receivedValueDec.IsPositive() || inputVATDec.IsPositive() || landedDec.IsPositive() {
			ledger := NewLedgerService(s.db)
			entry, err := ledger.PostPurchaseReceiptWithExtras(tx, &po, receivedValueDec, inputVATDec, landedDec, landedMethod, userID)
			if err != nil {
				return appErrors.NewAppError(fmt.Sprintf("Failed to post purchase receipt to ledger: %v", err), http.StatusInternalServerError, err)
			}
			apAmount := receivedValueDec.Add(inputVATDec)
			if landedMethod == "ap" {
				apAmount = apAmount.Add(landedDec)
			}
			apAmount = apAmount.Round(4)
			if apAmount.IsPositive() {
				var jeID uint
				if entry != nil {
					jeID = entry.ID
				}
				ap := domain.AccountsPayable{
					SupplierID:      po.SupplierID,
					PurchaseOrderID: po.ID,
					Amount:          apAmount,
					PaidAmount:      decimal.Zero,
					Status:          "UNPAID",
					JournalEntryID:  jeID,
				}
				if err := tx.Create(&ap).Error; err != nil {
					return appErrors.NewAppError(fmt.Sprintf("Failed to create accounts payable: %v", err), http.StatusInternalServerError, err)
				}
			}
		}

		allReceived := true
		for _, item := range refreshedItems {
			if !units.Dec(item.OrderedQuantity).Equal(units.Dec(item.ReceivedQuantity)) {
				allReceived = false
				break
			}
		}

		updates := map[string]interface{}{
			"Status":             "PARTIALLY_RECEIVED",
			"input_vat_amount":   po.InputVATAmount.Add(inputVATDec).Round(4),
			"landed_cost_amount": po.LandedCostAmount.Add(landedDec).Round(4),
		}
		if allReceived {
			updates["Status"] = "RECEIVED"
			updates["ActualDeliveryDate"] = time.Now()
		}
		return tx.Model(&po).Updates(updates).Error
	})

	if err != nil {
		return nil, err
	}

	s.db.Preload("Supplier").Preload("PurchaseOrderItems.Product.BaseUnit").Preload("PurchaseOrderItems.Unit").First(&po, poID)
	return &po, nil
}

func (s *purchaseOrderService) CancelPurchaseOrder(poID string) (*domain.PurchaseOrder, error) {
	var po domain.PurchaseOrder
	if err := s.db.First(&po, poID).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, appErrors.NewAppError("Purchase Order not found", http.StatusNotFound, err)
		}
		return nil, appErrors.NewAppError("Failed to fetch purchase order", http.StatusInternalServerError, err)
	}

	if po.Status != "DRAFT" && po.Status != "APPROVED" {
		return nil, appErrors.NewAppError(fmt.Sprintf("Cannot cancel Purchase Order in %s status", po.Status), http.StatusConflict, nil)
	}

	if err := s.db.Model(&po).Update("Status", "CANCELLED").Error; err != nil {
		return nil, appErrors.NewAppError("Failed to cancel purchase order", http.StatusInternalServerError, err)
	}

	return &po, nil
}

func (s *purchaseOrderService) CreatePurchaseOrder(po domain.PurchaseOrder) (*domain.PurchaseOrder, error) {
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit(clause.Associations).Create(&po).Error; err != nil {
			return appErrors.NewAppError("Failed to create purchase order", http.StatusInternalServerError, err)
		}

		for i := range po.PurchaseOrderItems {
			po.PurchaseOrderItems[i].PurchaseOrderID = po.ID
			if err := s.preparePurchaseOrderItem(tx, &po.PurchaseOrderItems[i]); err != nil {
				return err
			}
			if err := tx.Create(&po.PurchaseOrderItems[i]).Error; err != nil {
				return appErrors.NewAppError("Failed to create PO item", http.StatusInternalServerError, err)
			}
		}
		return nil
	})

	if err != nil {
		return nil, err
	}

	s.db.Preload("Supplier").Preload("PurchaseOrderItems.Product.BaseUnit").Preload("PurchaseOrderItems.Unit").First(&po, po.ID)
	return &po, nil
}

func (s *purchaseOrderService) preparePurchaseOrderItem(tx *gorm.DB, item *domain.PurchaseOrderItem) error {
	factor := 1.0
	if item.UnitID != nil {
		if !s.uomEnabled {
			return appErrors.NewAppError("Unit-aware purchasing is disabled", http.StatusBadRequest, nil)
		}
		var product domain.Product
		if err := tx.First(&product, item.ProductID).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return appErrors.NewAppError("Product not found", http.StatusNotFound, err)
			}
			return appErrors.NewAppError("Failed to fetch product", http.StatusInternalServerError, err)
		}
		resolved, err := ResolveProductUnit(tx, product, *item.UnitID)
		if err != nil {
			return appErrors.NewAppError(err.Error(), http.StatusBadRequest, err)
		}
		if resolved.Factor <= 0 {
			return appErrors.NewAppError("Purchase unit has an invalid conversion factor", http.StatusBadRequest, nil)
		}
		factor = resolved.Factor
	}
	factorDec := units.Dec(factor)
	item.UnitFactor = factorDec.InexactFloat64()
	item.BaseOrderedQuantity = units.StockDeductionDec(units.Dec(item.OrderedQuantity), factorDec).InexactFloat64()
	if item.ReceivedQuantity > 0 {
		item.BaseReceivedQuantity = units.StockDeductionDec(units.Dec(item.ReceivedQuantity), factorDec).InexactFloat64()
	}
	return nil
}

func sameUnit(a, b *uint) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// PurchaseOrderFilter constrains server-side paginated/filtered/sorted PO queries.
type PurchaseOrderFilter struct {
	Page     int
	Limit    int
	Search   string
	PONumber string
	Supplier string
	Status   string
	Total    string
	SortBy   string
	SortDir  string
}

// QueryPurchaseOrders returns a filtered, sorted, paginated slice of purchase orders plus total count.
func (s *purchaseOrderService) QueryPurchaseOrders(filter PurchaseOrderFilter) ([]domain.PurchaseOrder, int64, error) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	limit := filter.Limit
	if limit < 1 || limit > 200 {
		limit = 20
	}

	totalExpr := "COALESCE((SELECT SUM(poi.unit_price * poi.ordered_quantity) FROM purchase_order_items poi WHERE poi.purchase_order_id = purchase_orders.id AND poi.deleted_at IS NULL), 0)"

	q := s.db.Model(&domain.PurchaseOrder{})
	if search := strings.TrimSpace(filter.Search); search != "" {
		like := "%" + strings.ToLower(search) + "%"
		conds := []string{
			"LOWER(purchase_orders.status) LIKE ?",
			"EXISTS (SELECT 1 FROM suppliers sup WHERE sup.id = purchase_orders.supplier_id AND LOWER(sup.name) LIKE ?)",
		}
		args := []interface{}{like, like}
		digits := strings.TrimLeft(strings.TrimPrefix(strings.ToUpper(search), "PO-"), "0")
		if idNum, err := strconv.ParseUint(digits, 10, 64); err == nil && idNum > 0 {
			conds = append(conds, "purchase_orders.id = ?")
			args = append(args, idNum)
		}
		q = q.Where("("+strings.Join(conds, " OR ")+")", args...)
	}
	if poNum := strings.TrimSpace(filter.PONumber); poNum != "" {
		digits := strings.TrimLeft(strings.TrimPrefix(strings.ToUpper(poNum), "PO-"), "0")
		if idNum, err := strconv.ParseUint(digits, 10, 64); err == nil && idNum > 0 {
			q = q.Where("purchase_orders.id = ?", idNum)
		} else {
			q = q.Where("1 = 0")
		}
	}
	if sup := strings.TrimSpace(filter.Supplier); sup != "" {
		q = q.Where("EXISTS (SELECT 1 FROM suppliers s2 WHERE s2.id = purchase_orders.supplier_id AND LOWER(s2.name) LIKE ?)", "%"+strings.ToLower(sup)+"%")
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		q = q.Where("UPPER(purchase_orders.status) = ?", strings.ToUpper(status))
	}
	if totalStr := strings.TrimSpace(filter.Total); totalStr != "" {
		op := "="
		numStr := totalStr
		switch {
		case strings.HasPrefix(totalStr, ">="):
			op, numStr = ">=", strings.TrimSpace(totalStr[2:])
		case strings.HasPrefix(totalStr, "<="):
			op, numStr = "<=", strings.TrimSpace(totalStr[2:])
		case strings.HasPrefix(totalStr, ">"):
			op, numStr = ">", strings.TrimSpace(totalStr[1:])
		case strings.HasPrefix(totalStr, "<"):
			op, numStr = "<", strings.TrimSpace(totalStr[1:])
		case strings.HasPrefix(totalStr, "="):
			op, numStr = "=", strings.TrimSpace(totalStr[1:])
		}
		if v, err := strconv.ParseFloat(numStr, 64); err == nil {
			q = q.Where(totalExpr+" "+op+" ?", v)
		} else {
			q = q.Where("1 = 0")
		}
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, appErrors.NewAppError("Failed to count purchase orders", http.StatusInternalServerError, err)
	}

	orderCol := "purchase_orders.created_at"
	switch strings.ToLower(strings.TrimSpace(filter.SortBy)) {
	case "ponumber", "po_number", "id":
		orderCol = "purchase_orders.id"
	case "status":
		orderCol = "purchase_orders.status"
	case "total", "totalamount", "total_amount":
		orderCol = totalExpr
	case "orderdate", "order_date", "date":
		orderCol = "purchase_orders.order_date"
	case "expecteddeliverydate", "expected_delivery_date":
		orderCol = "purchase_orders.expected_delivery_date"
	}
	orderDir := "DESC"
	if strings.EqualFold(filter.SortDir, "asc") || strings.EqualFold(filter.SortDir, "ascending") {
		orderDir = "ASC"
	}

	var pos []domain.PurchaseOrder
	if err := q.Preload("Supplier").
		Preload("PurchaseOrderItems.Product.BaseUnit").
		Preload("PurchaseOrderItems.Unit").
		Order(orderCol + " " + orderDir + ", purchase_orders.id " + orderDir).
		Limit(limit).
		Offset((page - 1) * limit).
		Find(&pos).Error; err != nil {
		return nil, 0, appErrors.NewAppError("Failed to fetch purchase orders", http.StatusInternalServerError, err)
	}
	return pos, total, nil
}

func (s *purchaseOrderService) ListPurchaseOrders() ([]domain.PurchaseOrder, error) {
	var pos []domain.PurchaseOrder
	if err := s.db.Preload("Supplier").Preload("PurchaseOrderItems.Product.BaseUnit").Preload("PurchaseOrderItems.Unit").Order("created_at desc").Limit(200).Find(&pos).Error; err != nil {
		return nil, appErrors.NewAppError("Failed to fetch purchase orders", http.StatusInternalServerError, err)
	}
	return pos, nil
}
