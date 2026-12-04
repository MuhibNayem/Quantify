package services

import (
	"context"
	"fmt"
	"math"
	"strings"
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
	return s.GetStocktake(ctx, stocktake.ID)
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
	for i := range stocktakes {
		s.enrichStocktakeLines(ctx, stocktakes[i].Lines)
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
	s.enrichStocktakeLines(ctx, stocktake.Lines)
	return &stocktake, nil
}

func (s *InventoryDepthService) enrichStocktakeLines(ctx context.Context, lines []domain.StocktakeLine) {
	if len(lines) == 0 {
		return
	}
	seen := make(map[uint]struct{}, len(lines))
	ids := make([]uint, 0, len(lines))
	for _, l := range lines {
		if _, ok := seen[l.ProductID]; !ok {
			seen[l.ProductID] = struct{}{}
			ids = append(ids, l.ProductID)
		}
	}
	var products []domain.Product
	if err := s.DB.WithContext(ctx).Unscoped().Select("id, name, sku").Where("id IN ?", ids).Find(&products).Error; err != nil {
		return
	}
	byID := make(map[uint]domain.Product, len(products))
	for _, p := range products {
		byID[p.ID] = p
	}
	for i := range lines {
		if p, ok := byID[lines[i].ProductID]; ok {
			lines[i].ProductName = p.Name
			lines[i].ProductSKU = p.SKU
		}
	}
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
			// A split is the same goods: keep price, MRP and purchase lineage.
			ReceivedUnitCost:    source.ReceivedUnitCost,
			SellingPrice:        source.SellingPrice,
			MRP:                 source.MRP,
			SupplierID:          source.SupplierID,
			PurchaseOrderID:     source.PurchaseOrderID,
			PurchaseOrderItemID: source.PurchaseOrderItemID,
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

// BatchFilter constrains the global batch explorer query.
type BatchFilter struct {
	LocationID   uint
	ProductID    uint
	Expiry       string // "", "expired", "expiring", "healthy"
	Search       string
	BatchNumber  string
	Product      string
	Location     string
	SortBy       string
	SortDir      string
	IncludeEmpty bool
	Page         int
	Limit        int
}

// BatchRow is a richly linked batch item for Operations visibility.
type BatchRow struct {
	ID             uint       `json:"ID"`
	ProductID      uint       `json:"ProductID"`
	ProductName    string     `json:"ProductName"`
	ProductSKU     string     `json:"ProductSKU"`
	BaseUnitSymbol string     `json:"BaseUnitSymbol"`
	LocationID     uint       `json:"LocationID"`
	LocationName   string     `json:"LocationName"`
	BatchNumber    string     `json:"BatchNumber"`
	Quantity       float64    `json:"Quantity"`
	UnitCost       float64    `json:"UnitCost"`
	Value          float64    `json:"Value"`
	ExpiryDate     *time.Time `json:"ExpiryDate"`
	CreatedAt      time.Time  `json:"CreatedAt"`
	// Purchase lineage and shelf pricing.
	SupplierID       *uint    `json:"SupplierID,omitempty"`
	SupplierName     string   `json:"SupplierName,omitempty"`
	PurchaseOrderID  *uint    `json:"PurchaseOrderID,omitempty"`
	ReceivedUnitCost float64  `json:"ReceivedUnitCost"`
	SellingPrice     float64  `json:"SellingPrice"` // effective per base unit (batch or catalog)
	HasOwnPrice      bool     `json:"HasOwnPrice"`
	MRP              *float64 `json:"MRP,omitempty"`
}

// BatchSummary aggregates live inventory health across batches.
type BatchSummary struct {
	ActiveBatches     int     `json:"activeBatches"`
	TotalUnits        float64 `json:"totalUnits"`
	TotalValue        float64 `json:"totalValue"`
	ExpiredCount      int     `json:"expiredCount"`
	ExpiringSoonCount int     `json:"expiringSoonCount"`
}

// BatchListResult is returned by ListBatches.
type BatchListResult struct {
	Batches []BatchRow   `json:"batches"`
	Summary BatchSummary `json:"summary"`
	Total   int64        `json:"total"`
	Page    int          `json:"page"`
	Limit   int          `json:"limit"`
}

// ListBatches lists batches across products and locations with FEFO ordering
// and live summary counts for the Operations Control Center.
func (s *InventoryDepthService) ListBatches(ctx context.Context, filter BatchFilter) (*BatchListResult, error) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	limit := filter.Limit
	if limit <= 0 || limit > 300 {
		limit = 50
	}

	q := s.DB.WithContext(ctx).Model(&domain.Batch{})

	if !filter.IncludeEmpty {
		q = q.Where("batches.quantity > 0")
	}
	if filter.LocationID != 0 {
		q = q.Where("batches.location_id = ?", filter.LocationID)
	}
	if filter.ProductID != 0 {
		q = q.Where("batches.product_id = ?", filter.ProductID)
	}
	now := time.Now()
	soon := now.AddDate(0, 0, 30)
	switch strings.ToLower(strings.TrimSpace(filter.Expiry)) {
	case "expired":
		q = q.Where("batches.expiry_date IS NOT NULL AND batches.expiry_date < ?", now)
	case "expiring":
		q = q.Where("batches.expiry_date IS NOT NULL AND batches.expiry_date >= ? AND batches.expiry_date <= ?", now, soon)
	case "attention":
		q = q.Where("batches.expiry_date IS NOT NULL AND batches.expiry_date <= ?", soon)
	case "healthy":
		q = q.Where("batches.expiry_date IS NULL OR batches.expiry_date > ?", soon)
	}
	if bn := strings.TrimSpace(filter.BatchNumber); bn != "" {
		q = q.Where("LOWER(batches.batch_number) LIKE ?", "%"+strings.ToLower(bn)+"%")
	}
	if prod := strings.TrimSpace(filter.Product); prod != "" {
		like := "%" + strings.ToLower(prod) + "%"
		q = q.Where("EXISTS (SELECT 1 FROM products p WHERE p.id = batches.product_id AND (LOWER(p.name) LIKE ? OR LOWER(p.sku) LIKE ?))", like, like)
	}
	if loc := strings.TrimSpace(filter.Location); loc != "" {
		like := "%" + strings.ToLower(loc) + "%"
		q = q.Where("EXISTS (SELECT 1 FROM locations l WHERE l.id = batches.location_id AND LOWER(l.name) LIKE ?)", like)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		like := "%" + strings.ToLower(search) + "%"
		q = q.Where(
			"(LOWER(batches.batch_number) LIKE ? OR EXISTS (SELECT 1 FROM products p WHERE p.id = batches.product_id AND (LOWER(p.name) LIKE ? OR LOWER(p.sku) LIKE ?)) OR EXISTS (SELECT 1 FROM locations l WHERE l.id = batches.location_id AND LOWER(l.name) LIKE ?))",
			like, like, like, like,
		)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, appErrors.NewAppError("Failed to count inventory batches", 500, err)
	}

	orderClause := "CASE WHEN batches.expiry_date IS NULL THEN 1 ELSE 0 END, batches.expiry_date ASC, batches.id DESC"
	if sb := strings.ToLower(strings.TrimSpace(filter.SortBy)); sb != "" {
		dir := "DESC"
		if strings.EqualFold(filter.SortDir, "asc") || strings.EqualFold(filter.SortDir, "ascending") {
			dir = "ASC"
		}
		switch sb {
		case "batchnumber", "batch_number", "batch":
			orderClause = "batches.batch_number " + dir
		case "quantity", "qty":
			orderClause = "batches.quantity " + dir
		case "unitcost", "unit_cost":
			orderClause = "batches.unit_cost " + dir
		case "value":
			orderClause = "(batches.quantity * batches.unit_cost) " + dir
		case "expiry", "expirydate", "expiry_date":
			orderClause = "CASE WHEN batches.expiry_date IS NULL THEN 1 ELSE 0 END, batches.expiry_date " + dir
		}
	}

	var batches []domain.Batch
	if err := q.Preload("Product.BaseUnit").
		Preload("Location").
		Order(orderClause).
		Limit(limit).
		Offset((page - 1) * limit).
		Find(&batches).Error; err != nil {
		return nil, appErrors.NewAppError("Failed to list inventory batches", 500, err)
	}

	supplierNames := map[uint]string{}
	{
		ids := []uint{}
		for _, b := range batches {
			if b.SupplierID != nil {
				ids = append(ids, *b.SupplierID)
			}
		}
		if len(ids) > 0 {
			var sups []domain.Supplier
			s.DB.WithContext(ctx).Select("id, name").Where("id IN ?", ids).Find(&sups)
			for _, sp := range sups {
				supplierNames[sp.ID] = sp.Name
			}
		}
	}
	rows := make([]BatchRow, 0, len(batches))
	var summary BatchSummary
	for _, b := range batches {
		val := b.Quantity * b.UnitCost
		if b.RemainingValue != nil {
			val = b.RemainingValue.InexactFloat64()
		}
		unitSym := "units"
		if b.Product.BaseUnit.Symbol != "" {
			unitSym = b.Product.BaseUnit.Symbol
		}
		row := BatchRow{
			ID:             b.ID,
			ProductID:      b.ProductID,
			ProductName:    b.Product.Name,
			ProductSKU:     b.Product.SKU,
			BaseUnitSymbol: unitSym,
			LocationID:     b.LocationID,
			LocationName:   b.Location.Name,
			BatchNumber:    b.BatchNumber,
			Quantity:       b.Quantity,
			UnitCost:       b.UnitCost,
			Value:          math.Round(val*100) / 100,
			ExpiryDate:     b.ExpiryDate,
			CreatedAt:      b.CreatedAt,
		}
		row.SupplierID, row.PurchaseOrderID, row.MRP = b.SupplierID, b.PurchaseOrderID, b.MRP
		if b.SupplierID != nil {
			row.SupplierName = supplierNames[*b.SupplierID]
		}
		row.ReceivedUnitCost = b.ReceivedUnitCost
		if row.ReceivedUnitCost == 0 {
			row.ReceivedUnitCost = b.UnitCost
		}
		bb := b
		row.SellingPrice = BatchBasePrice(&bb, b.Product).InexactFloat64()
		row.HasOwnPrice = b.SellingPrice != nil && *b.SellingPrice > 0
		rows = append(rows, row)
	}

	// Compute summary across all active non-empty batches (location-scoped if requested)
	var allActive []domain.Batch
	sumQ := s.DB.WithContext(ctx).Model(&domain.Batch{}).Where("quantity > 0")
	if filter.LocationID != 0 {
		sumQ = sumQ.Where("location_id = ?", filter.LocationID)
	}
	if err := sumQ.Find(&allActive).Error; err == nil {
		for _, b := range allActive {
			val := b.Quantity * b.UnitCost
			if b.RemainingValue != nil {
				val = b.RemainingValue.InexactFloat64()
			}
			summary.ActiveBatches++
			summary.TotalUnits += b.Quantity
			summary.TotalValue += val
			if b.ExpiryDate != nil {
				if b.ExpiryDate.Before(now) {
					summary.ExpiredCount++
				} else if !b.ExpiryDate.After(soon) {
					summary.ExpiringSoonCount++
				}
			}
		}
	}
	summary.TotalValue = math.Round(summary.TotalValue*100) / 100

	return &BatchListResult{Batches: rows, Summary: summary, Total: total, Page: page, Limit: limit}, nil
}

// MovementFilter constrains the global stock movements ledger query.
type MovementFilter struct {
	LocationID uint
	ProductID  uint
	Type       string // STOCK_IN, STOCK_OUT, TRANSFER_IN, TRANSFER_OUT, TRANSFER
	ReasonCode string
	Search     string
	Product    string
	Location   string
	SortBy     string
	SortDir    string
	Page       int
	Limit      int
}

// MovementRow is a richly linked stock movement record for Operations auditability.
type MovementRow struct {
	ID               uint      `json:"ID"`
	ProductID        uint      `json:"ProductID"`
	ProductName      string    `json:"ProductName"`
	ProductSKU       string    `json:"ProductSKU"`
	BaseUnitSymbol   string    `json:"BaseUnitSymbol"`
	LocationID       uint      `json:"LocationID"`
	LocationName     string    `json:"LocationName"`
	Type             string    `json:"Type"`
	Quantity         float64   `json:"Quantity"`
	UnitCost         float64   `json:"UnitCost"`
	ReasonCode       string    `json:"ReasonCode"`
	Notes            string    `json:"Notes"`
	AdjustedBy       uint      `json:"AdjustedBy"`
	AdjustedByName   string    `json:"AdjustedByName"`
	AdjustedAt       time.Time `json:"AdjustedAt"`
	PreviousQuantity float64   `json:"PreviousQuantity"`
	NewQuantity      float64   `json:"NewQuantity"`
}

// MovementListResult is returned by ListMovements.
type MovementListResult struct {
	Movements []MovementRow `json:"movements"`
	Total     int64         `json:"total"`
	Page      int           `json:"page"`
	Limit     int           `json:"limit"`
}

// ListMovements returns recent stock adjustments, receipts, transfers, and
// cycle-count variances across all products and locations.
func (s *InventoryDepthService) ListMovements(ctx context.Context, filter MovementFilter) (*MovementListResult, error) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 20
	}

	q := s.DB.WithContext(ctx).Model(&domain.StockAdjustment{})
	if filter.LocationID != 0 {
		q = q.Where("stock_adjustments.location_id = ?", filter.LocationID)
	}
	if filter.ProductID != 0 {
		q = q.Where("stock_adjustments.product_id = ?", filter.ProductID)
	}
	if t := strings.ToUpper(strings.TrimSpace(filter.Type)); t != "" {
		if t == "TRANSFER" {
			q = q.Where("stock_adjustments.reason_code IN ? OR stock_adjustments.type IN ?",
				[]string{"TRANSFER_IN", "TRANSFER_OUT", "TRANSFER"},
				[]string{"TRANSFER_IN", "TRANSFER_OUT"},
			)
		} else {
			q = q.Where("stock_adjustments.type = ?", t)
		}
	}
	if rc := strings.ToUpper(strings.TrimSpace(filter.ReasonCode)); rc != "" {
		q = q.Where("LOWER(stock_adjustments.reason_code) LIKE ?", "%"+strings.ToLower(rc)+"%")
	}
	if prod := strings.TrimSpace(filter.Product); prod != "" {
		like := "%" + strings.ToLower(prod) + "%"
		q = q.Where("EXISTS (SELECT 1 FROM products p WHERE p.id = stock_adjustments.product_id AND (LOWER(p.name) LIKE ? OR LOWER(p.sku) LIKE ?))", like, like)
	}
	if loc := strings.TrimSpace(filter.Location); loc != "" {
		like := "%" + strings.ToLower(loc) + "%"
		q = q.Where("EXISTS (SELECT 1 FROM locations l WHERE l.id = stock_adjustments.location_id AND LOWER(l.name) LIKE ?)", like)
	}
	if search := strings.TrimSpace(filter.Search); search != "" {
		like := "%" + strings.ToLower(search) + "%"
		q = q.Where(
			"(EXISTS (SELECT 1 FROM products p WHERE p.id = stock_adjustments.product_id AND (LOWER(p.name) LIKE ? OR LOWER(p.sku) LIKE ?)) OR LOWER(stock_adjustments.reason_code) LIKE ? OR LOWER(stock_adjustments.notes) LIKE ?)",
			like, like, like, like,
		)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, appErrors.NewAppError("Failed to count stock movements", 500, err)
	}

	orderClause := "stock_adjustments.adjusted_at DESC, stock_adjustments.id DESC"
	if sb := strings.ToLower(strings.TrimSpace(filter.SortBy)); sb != "" {
		dir := "DESC"
		if strings.EqualFold(filter.SortDir, "asc") || strings.EqualFold(filter.SortDir, "ascending") {
			dir = "ASC"
		}
		switch sb {
		case "type":
			orderClause = "stock_adjustments.type " + dir
		case "quantity", "qty":
			orderClause = "stock_adjustments.quantity " + dir
		case "reason", "reasoncode":
			orderClause = "stock_adjustments.reason_code " + dir
		case "date", "adjustedat", "when":
			orderClause = "stock_adjustments.adjusted_at " + dir
		}
	}

	var adjustments []domain.StockAdjustment
	if err := q.Preload("Product.BaseUnit").Preload("Location").
		Order(orderClause).
		Limit(limit).
		Offset((page - 1) * limit).
		Find(&adjustments).Error; err != nil {
		return nil, appErrors.NewAppError("Failed to list stock movements", 500, err)
	}

	userIDs := make([]uint, 0, len(adjustments))
	seenUsers := make(map[uint]struct{})
	for _, a := range adjustments {
		if a.AdjustedBy > 0 {
			if _, ok := seenUsers[a.AdjustedBy]; !ok {
				seenUsers[a.AdjustedBy] = struct{}{}
				userIDs = append(userIDs, a.AdjustedBy)
			}
		}
	}
	userNames := make(map[uint]string, len(userIDs))
	if len(userIDs) > 0 {
		var users []domain.User
		if err := s.DB.WithContext(ctx).Unscoped().Select("id, username").Where("id IN ?", userIDs).Find(&users).Error; err == nil {
			for _, u := range users {
				userNames[u.ID] = u.Username
			}
		}
	}

	rows := make([]MovementRow, 0, len(adjustments))
	for _, a := range adjustments {
		unitSym := "units"
		if a.Product.BaseUnit.Symbol != "" {
			unitSym = a.Product.BaseUnit.Symbol
		}
		adjAt := a.AdjustedAt
		if adjAt.IsZero() {
			adjAt = a.CreatedAt
		}
		rows = append(rows, MovementRow{
			ID:               a.ID,
			ProductID:        a.ProductID,
			ProductName:      a.Product.Name,
			ProductSKU:       a.Product.SKU,
			BaseUnitSymbol:   unitSym,
			LocationID:       a.LocationID,
			LocationName:     a.Location.Name,
			Type:             a.Type,
			Quantity:         a.Quantity,
			UnitCost:         a.UnitCost,
			ReasonCode:       a.ReasonCode,
			Notes:            a.Notes,
			AdjustedBy:       a.AdjustedBy,
			AdjustedByName:   userNames[a.AdjustedBy],
			AdjustedAt:       adjAt,
			PreviousQuantity: a.PreviousQuantity,
			NewQuantity:      a.NewQuantity,
		})
	}

	return &MovementListResult{Movements: rows, Total: total, Page: page, Limit: limit}, nil
}
