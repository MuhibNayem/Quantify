package services

import (
	"context"
	"errors"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/units"
)

type StockTransferRequest struct {
	ProductID        uint
	SourceLocationID uint
	DestLocationID   uint
	Quantity         float64
	UnitID           *uint
	Reason           string
	UserID           uint
}

type StockTransferService struct {
	db *gorm.DB
}

func NewStockTransferService(db *gorm.DB) *StockTransferService {
	return &StockTransferService{db: db}
}

func (s *StockTransferService) Transfer(ctx context.Context, req StockTransferRequest) error {
	if req.Quantity <= 0 {
		return errors.New("quantity must be positive")
	}
	if req.SourceLocationID == req.DestLocationID {
		return errors.New("source and destination must differ")
	}

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var product domain.Product
		// A missing/soft-deleted product should not block moving existing
		// batches; cost falls back to zero and batch data remains intact.
		_ = tx.Unscoped().First(&product, req.ProductID).Error

		var srcBatches []domain.Batch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("product_id = ? AND location_id = ? AND quantity > 0", req.ProductID, req.SourceLocationID).
			Order("expiry_date ASC NULLS LAST, created_at ASC").
			Find(&srcBatches).Error; err != nil {
			return err
		}

		reqQtyDec := units.RoundQtyDec(units.Dec(req.Quantity))
		if req.UnitID != nil && *req.UnitID > 0 {
			pu, uerr := ResolveProductUnit(tx, product, *req.UnitID)
			if uerr != nil {
				return uerr
			}
			reqQtyDec = units.StockDeductionDec(units.Dec(req.Quantity), units.Dec(pu.Factor))
			if !reqQtyDec.IsPositive() {
				return errors.New("converted transfer quantity must be positive")
			}
		}
		remainingDec := reqQtyDec
		transferCostDec := decimal.Zero
		fallbackCost := units.RoundPrice(units.Dec(product.PurchasePrice))
		for i := range srcBatches {
			if !remainingDec.IsPositive() {
				break
			}
			srcQtyDec := units.Dec(srcBatches[i].Quantity)
			takeDec := srcQtyDec
			if takeDec.GreaterThan(remainingDec) {
				takeDec = remainingDec
			}
			movedCostDec := ConsumeBatchCost(&srcBatches[i], srcQtyDec, takeDec, fallbackCost)
			transferCostDec = transferCostDec.Add(movedCostDec)

			srcBatches[i].Quantity = units.SubQtyDec(srcQtyDec, takeDec).InexactFloat64()
			if err := tx.Save(&srcBatches[i]).Error; err != nil {
				return err
			}
			remainingDec = units.SubQtyDec(remainingDec, takeDec)
		}
		if remainingDec.IsPositive() {
			return errors.New("insufficient stock at source")
		}
		transferCostDec = transferCostDec.Round(4)
		transferUnitCostDec := decimal.Zero
		if reqQtyDec.IsPositive() {
			transferUnitCostDec = units.RoundPrice(transferCostDec.Div(reqQtyDec))
		}

		var dstBatch domain.Batch
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("product_id = ? AND location_id = ?", req.ProductID, req.DestLocationID).
			Order("created_at DESC").
			First(&dstBatch).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if dstBatch.ID == 0 {
			dstRemVal := transferCostDec
			dstBatch = domain.Batch{
				ProductID:        req.ProductID,
				LocationID:       req.DestLocationID,
				Quantity:         reqQtyDec.InexactFloat64(),
				UnitCost:         transferUnitCostDec.InexactFloat64(),
				ReceivedUnitCost: transferUnitCostDec.InexactFloat64(),
				RemainingValue:   &dstRemVal,
			}
			if err := tx.Create(&dstBatch).Error; err != nil {
				return err
			}
		} else {
			// Weighted-average the destination batch's cost so mixed receipts
			// retain a defensible valuation, and always track exact carrying
			// value so repeating weighted-average divisions reconcile to $0.0000.
			existingQtyDec := units.Dec(dstBatch.Quantity)
			existingUnitCostDec := units.Dec(dstBatch.UnitCost)
			if !existingUnitCostDec.IsPositive() {
				existingUnitCostDec = fallbackCost
			}
			var existingValDec decimal.Decimal
			if dstBatch.RemainingValue != nil {
				existingValDec = dstBatch.RemainingValue.Round(4)
			} else {
				existingValDec = existingQtyDec.Mul(existingUnitCostDec).Round(4)
			}
			newQtyDec := units.AddQtyDec(existingQtyDec, reqQtyDec)
			newValDec := existingValDec.Add(transferCostDec).Round(4)
			if newQtyDec.IsPositive() {
				dstBatch.UnitCost = units.RoundPrice(newValDec.Div(newQtyDec)).InexactFloat64()
			}
			dstBatch.Quantity = newQtyDec.InexactFloat64()
			dstBatch.RemainingValue = &newValDec
			if err := tx.Save(&dstBatch).Error; err != nil {
				return err
			}
		}

		xfer := domain.StockTransfer{
			ProductID:        req.ProductID,
			SourceLocationID: req.SourceLocationID,
			DestLocationID:   req.DestLocationID,
			Quantity:         reqQtyDec.InexactFloat64(),
			TransferredBy:    req.UserID,
			TransferredAt:    time.Now(),
		}
		if err := tx.Create(&xfer).Error; err != nil {
			return err
		}

		now := time.Now()
		adjOut := domain.StockAdjustment{
			ProductID:  req.ProductID,
			LocationID: req.SourceLocationID,
			Type:       "STOCK_OUT",
			ReasonCode: "TRANSFER",
			Quantity:   reqQtyDec.InexactFloat64(),
			UnitCost:   transferUnitCostDec.InexactFloat64(),
			AdjustedBy: req.UserID,
			AdjustedAt: now,
		}
		adjIn := adjOut
		adjIn.LocationID = req.DestLocationID
		adjIn.Type = "STOCK_IN"
		return tx.Create(&[]domain.StockAdjustment{adjOut, adjIn}).Error
	})
}
