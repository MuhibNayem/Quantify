package services

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/units"
)

type InventoryDepthService struct {
	DB *gorm.DB
}

func NewInventoryDepthService(db *gorm.DB) *InventoryDepthService {
	return &InventoryDepthService{DB: db}
}

type CreateStocktakeInput struct {
	LocationID uint
	ProductIDs []uint
	Notes      string
	CreatedBy  uint
}

type StocktakeCount struct {
	LineID          uint
	CountedQuantity float64
	Notes           string
}

func (s *InventoryDepthService) CreateStocktake(ctx context.Context, input CreateStocktakeInput) (*domain.Stocktake, error) {
	if input.LocationID == 0 {
		return nil, appErrors.NewAppError("Location is required", 400, nil)
	}
	var stocktake domain.Stocktake
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var location domain.Location
		if err := tx.First(&location, input.LocationID).Error; err != nil {
			return appErrors.NewAppError("Location not found", 404, err)
		}

		query := tx.Where("location_id = ? AND quantity > 0", input.LocationID)
		if len(input.ProductIDs) > 0 {
			query = query.Where("product_id IN ?", input.ProductIDs)
		}
		var batches []domain.Batch
		if err := query.Order("product_id, id").Find(&batches).Error; err != nil {
			return appErrors.NewAppError("Failed to snapshot stock", 500, err)
		}
		if len(batches) == 0 {
			return appErrors.NewAppError("There is no stock to count at this location", 409, nil)
		}

		stocktake = domain.Stocktake{
			Reference:  fmt.Sprintf("STK-%d-%d", time.Now().UnixNano(), input.CreatedBy),
			LocationID: input.LocationID,
			Status:     domain.StocktakeOpen,
			Notes:      input.Notes,
			CreatedBy:  input.CreatedBy,
		}
		if err := tx.Create(&stocktake).Error; err != nil {
			return appErrors.NewAppError("Failed to create stocktake", 500, err)
		}

		lines := make([]domain.StocktakeLine, 0, len(batches))
		for i := range batches {
			batch := &batches[i]
			batchID := batch.ID
			lines = append(lines, domain.StocktakeLine{
				StocktakeID:    stocktake.ID,
				ProductID:      batch.ProductID,
				BatchID:        &batchID,
				BatchNumber:    batch.BatchNumber,
				SystemQuantity: batch.Quantity,
				UnitCost:       batch.UnitCost,
			})
		}
		if err := tx.Create(&lines).Error; err != nil {
			return appErrors.NewAppError("Failed to snapshot stocktake lines", 500, err)
		}
		stocktake.Lines = lines
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &stocktake, nil
}

func (s *InventoryDepthService) ListStocktakes(ctx context.Context, locationID uint) ([]domain.Stocktake, error) {
	var stocktakes []domain.Stocktake
	query := s.DB.WithContext(ctx).Preload("Location").Preload("Lines").Order("created_at DESC").Limit(200)
	if locationID != 0 {
		query = query.Where("location_id = ?", locationID)
	}
	if err := query.Find(&stocktakes).Error; err != nil {
		return nil, appErrors.NewAppError("Failed to list stocktakes", 500, err)
	}
	return stocktakes, nil
}

func (s *InventoryDepthService) GetStocktake(ctx context.Context, id uint) (*domain.Stocktake, error) {
	var stocktake domain.Stocktake
	if err := s.DB.WithContext(ctx).Preload("Location").Preload("Lines").First(&stocktake, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, appErrors.NewAppError("Stocktake not found", 404, err)
		}
		return nil, appErrors.NewAppError("Failed to fetch stocktake", 500, err)
	}
	return &stocktake, nil
}

func (s *InventoryDepthService) SubmitCounts(ctx context.Context, id uint, counts []StocktakeCount) (*domain.Stocktake, error) {
	if len(counts) == 0 {
		return nil, appErrors.NewAppError("At least one count is required", 400, nil)
	}
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var stocktake domain.Stocktake
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&stocktake, id).Error; err != nil {
			return appErrors.NewAppError("Stocktake not found", 404, err)
		}
		if stocktake.Status != domain.StocktakeOpen && stocktake.Status != domain.StocktakeCounting {
			return appErrors.NewAppError("Stocktake is not open for counting", 409, nil)
		}
		var lines []domain.StocktakeLine
		if err := tx.Where("stocktake_id = ?", id).Find(&lines).Error; err != nil {
			return err
		}
		byID := make(map[uint]*domain.StocktakeLine, len(lines))
		for i := range lines {
			byID[lines[i].ID] = &lines[i]
		}
		for _, count := range counts {
			line, ok := byID[count.LineID]
			if !ok {
				return appErrors.NewAppError(fmt.Sprintf("Stocktake line %d does not belong to this stocktake", count.LineID), 400, nil)
			}
			if count.CountedQuantity < 0 || math.IsNaN(count.CountedQuantity) || math.IsInf(count.CountedQuantity, 0) {
				return appErrors.NewAppError("Counted quantity must be non-negative", 400, nil)
			}
			countedDec := units.RoundQtyDec(units.Dec(count.CountedQuantity))
			line.CountedQuantity = countedDec.InexactFloat64()
			line.Counted = true
			line.Variance = units.SubQtyDec(countedDec, units.Dec(line.SystemQuantity)).InexactFloat64()
			if count.Notes != "" {
				line.Notes = count.Notes
			}
			if err := tx.Save(line).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&stocktake).Update("Status", domain.StocktakeCounting).Error; err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.GetStocktake(ctx, id)
}

func (s *InventoryDepthService) FinalizeStocktake(ctx context.Context, id, userID uint) (*domain.Stocktake, error) {
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var stocktake domain.Stocktake
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&stocktake, id).Error; err != nil {
			return appErrors.NewAppError("Stocktake not found", 404, err)
		}
		if stocktake.Status != domain.StocktakeOpen && stocktake.Status != domain.StocktakeCounting {
			return appErrors.NewAppError("Stocktake cannot be finalized in its current status", 409, nil)
		}
		var lines []domain.StocktakeLine
		if err := tx.Where("stocktake_id = ?", id).Find(&lines).Error; err != nil {
			return err
		}
		for i := range lines {
			if !lines[i].Counted {
				return appErrors.NewAppError("Every stocktake line must be counted before finalization", 409, nil)
			}
		}

		ledger := NewLedgerService(s.DB)
		now := time.Now()
		for i := range lines {
			line := &lines[i]
			if line.BatchID == nil {
				return appErrors.NewAppError("Stocktake line has no batch", 409, nil)
			}
			var batch domain.Batch
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&batch, *line.BatchID).Error; err != nil {
				return appErrors.NewAppError("Stocktake batch no longer exists", 409, err)
			}
			if batch.ProductID != line.ProductID || batch.LocationID != stocktake.LocationID {
				return appErrors.NewAppError("Stocktake batch location or product changed", 409, nil)
			}
			batchQtyDec := units.Dec(batch.Quantity)
			sysQtyDec := units.Dec(line.SystemQuantity)
			if !batchQtyDec.Equal(sysQtyDec) {
				return appErrors.NewAppError("Stock changed after the stocktake snapshot; create a new count", 409, nil)
			}
			countedDec := units.Dec(line.CountedQuantity)
			varianceDec := units.SubQtyDec(countedDec, sysQtyDec)
			if varianceDec.IsZero() {
				continue
			}

			var productBatches []domain.Batch
			if err := tx.Where("product_id = ?", line.ProductID).Find(&productBatches).Error; err != nil {
				return err
			}
			previousTotalDec := decimal.Zero
			for _, pb := range productBatches {
				previousTotalDec = units.AddQtyDec(previousTotalDec, units.Dec(pb.Quantity))
			}

			adjustmentType := "STOCK_IN"
			if varianceDec.IsNegative() {
				adjustmentType = "STOCK_OUT"
			}
			unitCostDec := units.Dec(line.UnitCost)
			if !unitCostDec.IsPositive() {
				unitCostDec = units.Dec(batch.UnitCost)
			}
			unitCostDec = units.RoundPrice(unitCostDec)
			absVarDec := varianceDec.Abs()
			var varianceCostDec decimal.Decimal
			if varianceDec.IsNegative() {
				varianceCostDec = ConsumeBatchCost(&batch, batchQtyDec, absVarDec, unitCostDec)
				if absVarDec.IsPositive() {
					unitCostDec = units.RoundPrice(varianceCostDec.Div(absVarDec))
				}
			} else {
				varianceCostDec = absVarDec.Mul(unitCostDec).Round(4)
				var existingValDec decimal.Decimal
				if batch.RemainingValue != nil {
					existingValDec = batch.RemainingValue.Round(4)
				} else {
					existingValDec = batchQtyDec.Mul(units.RoundPrice(units.Dec(batch.UnitCost))).Round(4)
				}
				nextRem := existingValDec.Add(varianceCostDec).Round(4)
				batch.RemainingValue = &nextRem
			}

			batch.Quantity = countedDec.InexactFloat64()
			if err := tx.Save(&batch).Error; err != nil {
				return err
			}

			adjustment := domain.StockAdjustment{
				ProductID:        line.ProductID,
				LocationID:       stocktake.LocationID,
				Type:             adjustmentType,
				Quantity:         absVarDec.InexactFloat64(),
				UnitCost:         unitCostDec.InexactFloat64(),
				ReasonCode:       "STOCK_TAKE_CORRECTION",
				Notes:            fmt.Sprintf("Stocktake %s batch %s", stocktake.Reference, line.BatchNumber),
				AdjustedBy:       userID,
				AdjustedAt:       now,
				PreviousQuantity: previousTotalDec.InexactFloat64(),
				NewQuantity:      units.AddQtyDec(previousTotalDec, varianceDec).InexactFloat64(),
			}
			if err := tx.Create(&adjustment).Error; err != nil {
				return err
			}
			if _, err := ledger.PostStockAdjustmentDecimal(tx, &adjustment, varianceCostDec, userID); err != nil {
				return err
			}
		}

		if err := tx.Model(&stocktake).Updates(map[string]interface{}{
			"status":       domain.StocktakeFinalized,
			"finalized_by": userID,
			"finalized_at": now,
		}).Error; err != nil {
			return err
		}
		entry := &domain.AuditLog{
			Action:    "STOCKTAKE_FINALIZED",
			Entity:    "Stocktake",
			EntityID:  fmt.Sprintf("%d", stocktake.ID),
			UserID:    userID,
			Changes:   fmt.Sprintf(`{"reference":%q,"lines":%d}`, stocktake.Reference, len(lines)),
			Timestamp: now,
		}
		return repository.WriteAudit(ctx, tx, entry)
	})
	if err != nil {
		return nil, err
	}
	return s.GetStocktake(ctx, id)
}

func (s *InventoryDepthService) CancelStocktake(ctx context.Context, id, userID uint) (*domain.Stocktake, error) {
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var stocktake domain.Stocktake
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&stocktake, id).Error; err != nil {
			return appErrors.NewAppError("Stocktake not found", 404, err)
		}
		if stocktake.Status == domain.StocktakeFinalized {
			return appErrors.NewAppError("A finalized stocktake cannot be cancelled", 409, nil)
		}
		if stocktake.Status == domain.StocktakeCancelled {
			return nil
		}
		if err := tx.Model(&stocktake).Update("Status", domain.StocktakeCancelled).Error; err != nil {
			return err
		}
		entry := &domain.AuditLog{
			Action:   "STOCKTAKE_CANCELLED",
			Entity:   "Stocktake",
			EntityID: fmt.Sprintf("%d", stocktake.ID),
			UserID:   userID,
			Changes:  fmt.Sprintf(`{"reference":%q}`, stocktake.Reference),
		}
		return repository.WriteAudit(ctx, tx, entry)
	})
	if err != nil {
		return nil, err
	}
	return s.GetStocktake(ctx, id)
}

// SplitBatch splits a source batch into a new batch without changing total
// stock. It is the wire-shop primitive for cutting a coil into a remnant.
func (s *InventoryDepthService) SplitBatch(ctx context.Context, sourceBatchID uint, quantity float64, batchNumber, reason string, userID uint) (*domain.Batch, error) {
	if quantity <= 0 || math.IsNaN(quantity) || math.IsInf(quantity, 0) {
		return nil, appErrors.NewAppError("Split quantity must be positive", 400, nil)
	}
	if batchNumber == "" {
		return nil, appErrors.NewAppError("New batch number is required", 400, nil)
	}
	var created domain.Batch
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var source domain.Batch
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&source, sourceBatchID).Error; err != nil {
			return appErrors.NewAppError("Batch not found", 404, err)
		}
		splitQtyDec := units.RoundQtyDec(units.Dec(quantity))
		sourceQtyDec := units.Dec(source.Quantity)
		if !splitQtyDec.IsPositive() || splitQtyDec.GreaterThanOrEqual(sourceQtyDec) {
			return appErrors.NewAppError("Split quantity must be less than the source batch quantity", 409, nil)
		}
		var splitValPtr *decimal.Decimal
		if source.RemainingValue != nil {
			sourceVal := source.RemainingValue.Round(4)
			if sourceVal.IsNegative() {
				sourceVal = decimal.Zero
			}
			splitVal := sourceVal.Mul(splitQtyDec).Div(sourceQtyDec).Round(4)
			if splitVal.GreaterThan(sourceVal) {
				splitVal = sourceVal
			}
			remVal := sourceVal.Sub(splitVal).Round(4)
			if remVal.IsNegative() {
				remVal = decimal.Zero
			}
			splitValPtr = &splitVal
			source.RemainingValue = &remVal
		}
		created = domain.Batch{
			ProductID:      source.ProductID,
			LocationID:     source.LocationID,
			BatchNumber:    batchNumber,
			Quantity:       splitQtyDec.InexactFloat64(),
			UnitCost:       source.UnitCost,
			RemainingValue: splitValPtr,
			ExpiryDate:     source.ExpiryDate,
		}
		if err := tx.Create(&created).Error; err != nil {
			return err
		}
		source.Quantity = units.SubQtyDec(sourceQtyDec, splitQtyDec).InexactFloat64()
		if err := tx.Save(&source).Error; err != nil {
			return err
		}
		split := domain.BatchSplit{
			SourceBatchID: source.ID,
			NewBatchID:    created.ID,
			Quantity:      created.Quantity,
			Reason:        reason,
			CreatedBy:     userID,
		}
		if err := tx.Create(&split).Error; err != nil {
			return err
		}
		entry := &domain.AuditLog{
			Action:   "BATCH_SPLIT",
			Entity:   "Batch",
			EntityID: fmt.Sprintf("%d", source.ID),
			UserID:   userID,
			Changes:  fmt.Sprintf(`{"new_batch_id":%d,"quantity":%v,"reason":%q}`, created.ID, created.Quantity, reason),
		}
		return repository.WriteAudit(ctx, tx, entry)
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}
