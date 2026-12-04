package services

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/units"
)

// Vendor return status values. Approve does NOT change state — it only
// records intent (ApprovedBy/ApprovedAt). Complete flips PENDING → COMPLETED
// and is the only transition that mutates stock. Cancel flips PENDING → CANCELLED.
const (
	vrStatusPending   = "PENDING"
	vrStatusCompleted = "COMPLETED"
	vrStatusCancelled = "CANCELLED"
)

type VendorReturnService interface {
	CreatePurchaseReturn(req CreatePurchaseReturnRequest, userID uint) (*domain.PurchaseReturn, error)
	ListPurchaseReturns() ([]domain.PurchaseReturn, error)
	GetPurchaseReturn(ctx context.Context, id uint) (*domain.PurchaseReturn, error)
	ApprovePurchaseReturn(ctx context.Context, id uint, adminID uint) error
	CompletePurchaseReturn(ctx context.Context, id uint) error
	CancelPurchaseReturn(ctx context.Context, id uint) error
}

type vendorReturnService struct {
	db *gorm.DB
}

func NewVendorReturnService(db *gorm.DB) VendorReturnService {
	return &vendorReturnService{db: db}
}

type CreatePurchaseReturnRequest struct {
	PurchaseOrderID uint   `json:"purchase_order_id"`
	SupplierID      uint   `json:"supplier_id"`
	Reason          string `json:"reason"`
	Items           []struct {
		ProductID uint    `json:"product_id"`
		Quantity  float64 `json:"quantity"`
		BatchID   uint    `json:"batch_id"`
		Reason    string  `json:"reason"`
	} `json:"items"`
}

// CreatePurchaseReturn creates a PENDING vendor return record. No stock
// movement happens until the record is Completed by an admin.
func (s *vendorReturnService) CreatePurchaseReturn(req CreatePurchaseReturnRequest, userID uint) (*domain.PurchaseReturn, error) {
	var returnRecord domain.PurchaseReturn

	err := s.db.Transaction(func(tx *gorm.DB) error {
		for _, item := range req.Items {
			var batch domain.Batch
			if err := tx.First(&batch, item.BatchID).Error; err != nil {
				return fmt.Errorf("batch %d lookup: %w", item.BatchID, err)
			}
			if batch.ProductID != item.ProductID {
				return fmt.Errorf("batch does not belong to product %d (batch %d)", item.ProductID, item.BatchID)
			}
		}

		returnRecord = domain.PurchaseReturn{
			PurchaseOrderID: req.PurchaseOrderID,
			SupplierID:      req.SupplierID,
			Status:          vrStatusPending,
			Reason:          req.Reason,
			ReturnedBy:      userID,
			ReturnedAt:      time.Now(),
		}

		if err := tx.Create(&returnRecord).Error; err != nil {
			return appErrors.NewAppError("Failed to create return record", http.StatusInternalServerError, err)
		}

		for _, item := range req.Items {
			batchID := item.BatchID
			returnItem := domain.PurchaseReturnItem{
				PurchaseReturnID: returnRecord.ID,
				ProductID:        item.ProductID,
				Quantity:         item.Quantity,
				BatchID:          &batchID,
				Reason:           item.Reason,
			}
			if err := tx.Create(&returnItem).Error; err != nil {
				return appErrors.NewAppError("Failed to create return item", http.StatusInternalServerError, err)
			}
		}

		return nil
	})

	if err != nil {
		return nil, err
	}

	return &returnRecord, nil
}

// ApprovePurchaseReturn records approval intent. It does NOT change the
// return's status — the record remains PENDING. Complete is the only
// transition that mutates state and stock.
func (s *vendorReturnService) ApprovePurchaseReturn(ctx context.Context, id uint, adminID uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ret domain.PurchaseReturn
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ret, id).Error; err != nil {
			return appErrors.NewAppError(fmt.Sprintf("Vendor return %d not found", id), http.StatusNotFound, err)
		}
		if ret.Status != vrStatusPending {
			return appErrors.NewAppError(
				fmt.Sprintf("cannot approve vendor return in status %s", ret.Status),
				http.StatusConflict, nil)
		}
		now := time.Now()
		ret.ApprovedBy = &adminID
		ret.ApprovedAt = &now
		return tx.Save(&ret).Error
	})
}

// CompletePurchaseReturn transitions PENDING → COMPLETED. It requires that
// Approve has been recorded first. On success it deducts stock from the
// referenced batches, writes a STOCK_OUT audit row per item, and stamps the
// estimated refund amount.
func (s *vendorReturnService) CompletePurchaseReturn(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ret domain.PurchaseReturn
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Preload("PurchaseReturnItems").First(&ret, id).Error; err != nil {
			return appErrors.NewAppError(fmt.Sprintf("Vendor return %d not found", id), http.StatusNotFound, err)
		}
		if ret.Status != vrStatusPending {
			return appErrors.NewAppError(
				fmt.Sprintf("cannot complete vendor return in status %s", ret.Status),
				http.StatusConflict, nil)
		}
		if ret.ApprovedAt == nil {
			return appErrors.NewAppError(
				"vendor return must be approved before completion",
				http.StatusConflict, nil)
		}

		totalRefundDec := decimal.Zero

		for _, item := range ret.PurchaseReturnItems {
			if item.BatchID == nil {
				return appErrors.NewAppError(
					fmt.Sprintf("return item %d missing batch reference", item.ID),
					http.StatusBadRequest, nil)
			}

			var batch domain.Batch
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&batch, *item.BatchID).Error; err != nil {
				return appErrors.NewAppError(
					fmt.Sprintf("batch %d not found", *item.BatchID),
					http.StatusNotFound, err)
			}
			if batch.ProductID != item.ProductID {
				return appErrors.NewAppError(
					"batch does not match product",
					http.StatusBadRequest, nil)
			}
			batchQtyDec := units.Dec(batch.Quantity)
			itemQtyDec := units.Dec(item.Quantity)
			if batchQtyDec.LessThan(itemQtyDec) {
				return appErrors.NewAppError(
					fmt.Sprintf("insufficient quantity in batch %s", batch.BatchNumber),
					http.StatusBadRequest, nil)
			}

			var product domain.Product
			if err := tx.First(&product, item.ProductID).Error; err != nil {
				return appErrors.NewAppError("failed to load product for refund", http.StatusInternalServerError, err)
			}
			lineCostDec := ConsumeBatchCost(&batch, batchQtyDec, itemQtyDec, units.Dec(product.PurchasePrice))
			unitCostDec := decimal.Zero
			if itemQtyDec.IsPositive() {
				unitCostDec = units.RoundPrice(lineCostDec.Div(itemQtyDec))
			}

			newBatchQtyDec := units.SubQtyDec(batchQtyDec, itemQtyDec)
			batch.Quantity = newBatchQtyDec.InexactFloat64()
			if err := tx.Save(&batch).Error; err != nil {
				return appErrors.NewAppError("failed to update batch quantity", http.StatusInternalServerError, err)
			}
			totalRefundDec = totalRefundDec.Add(lineCostDec)

			adj := domain.StockAdjustment{
				ProductID:        item.ProductID,
				LocationID:       batch.LocationID,
				Type:             "STOCK_OUT",
				Quantity:         itemQtyDec.InexactFloat64(),
				UnitCost:         unitCostDec.InexactFloat64(),
				ReasonCode:       "VENDOR_RETURN",
				Notes:            fmt.Sprintf("Vendor Return ID: %d", ret.ID),
				AdjustedBy:       derefUint(ret.ApprovedBy),
				AdjustedAt:       time.Now(),
				PreviousQuantity: batchQtyDec.InexactFloat64(),
				NewQuantity:      newBatchQtyDec.InexactFloat64(),
			}
			if err := tx.Create(&adj).Error; err != nil {
				return appErrors.NewAppError("failed to create stock adjustment log", http.StatusInternalServerError, err)
			}
		}

		totalRefundDec = totalRefundDec.Round(4)
		now := time.Now()
		ret.Status = vrStatusCompleted
		ret.CompletedAt = &now
		ret.RefundAmount = totalRefundDec.InexactFloat64()

		// Reconcile AP subledger with GL: credit open AccountsPayable rows
		// (matching PurchaseOrderID first, then FIFO for SupplierID) up to
		// totalRefundDec. Any excess becomes a Vendor Prepayment asset (1300)
		// so GL 2000 AP always equals SUM(AP.Outstanding()).
		apDebit := decimal.Zero
		prepaymentDebit := decimal.Zero
		if totalRefundDec.IsPositive() {
			if tx.Migrator().HasTable(&domain.AccountsPayable{}) {
				remaining := totalRefundDec
				applyCredit := func(aps []domain.AccountsPayable) error {
					for i := range aps {
						if !remaining.IsPositive() {
							break
						}
						outstanding := aps[i].Outstanding()
						if !outstanding.IsPositive() {
							continue
						}
						credit := outstanding
						if credit.GreaterThan(remaining) {
							credit = remaining
						}
						aps[i].CreditedAmount = aps[i].CreditedAmount.Add(credit).Round(4)
						if !aps[i].Outstanding().IsPositive() {
							aps[i].Status = "PAID"
						} else {
							aps[i].Status = "PARTIAL"
						}
						if err := tx.Save(&aps[i]).Error; err != nil {
							return err
						}
						apDebit = apDebit.Add(credit)
						remaining = remaining.Sub(credit)
					}
					return nil
				}

				if ret.PurchaseOrderID != 0 {
					var poAPs []domain.AccountsPayable
					if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
						Where("purchase_order_id = ? AND status != ?", ret.PurchaseOrderID, "PAID").
						Order("created_at ASC, id ASC").Find(&poAPs).Error; err != nil {
						return appErrors.NewAppError("failed to load accounts payable for PO", http.StatusInternalServerError, err)
					}
					if err := applyCredit(poAPs); err != nil {
						return appErrors.NewAppError("failed to credit accounts payable", http.StatusInternalServerError, err)
					}
				}
				if remaining.IsPositive() && ret.SupplierID != 0 {
					var supplierAPs []domain.AccountsPayable
					q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
						Where("supplier_id = ? AND status != ?", ret.SupplierID, "PAID")
					if ret.PurchaseOrderID != 0 {
						q = q.Where("purchase_order_id != ?", ret.PurchaseOrderID)
					}
					if err := q.Order("created_at ASC, id ASC").Find(&supplierAPs).Error; err != nil {
						return appErrors.NewAppError("failed to load supplier accounts payable", http.StatusInternalServerError, err)
					}
					if err := applyCredit(supplierAPs); err != nil {
						return appErrors.NewAppError("failed to credit supplier accounts payable", http.StatusInternalServerError, err)
					}
				}
				prepaymentDebit = remaining.Round(4)
			} else {
				// Minimal test fixtures that omit the accounts_payables table
				// retain legacy AP debit behavior.
				apDebit = totalRefundDec
			}
		}

		ledger := NewLedgerService(s.db)
		entry, err := ledger.PostVendorReturnWithCredit(tx, &ret, apDebit, prepaymentDebit, derefUint(ret.ApprovedBy))
		if err != nil {
			return appErrors.NewAppError(fmt.Sprintf("failed to post vendor return to ledger: %v", err), http.StatusInternalServerError, err)
		}
		if entry != nil {
			ret.JournalEntryID = &entry.ID
		}
		return tx.Save(&ret).Error
	})
}

// CancelPurchaseReturn transitions PENDING → CANCELLED. No stock changes
// because PENDING returns never deducted stock in the first place.
func (s *vendorReturnService) CancelPurchaseReturn(ctx context.Context, id uint) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ret domain.PurchaseReturn
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&ret, id).Error; err != nil {
			return appErrors.NewAppError(fmt.Sprintf("Vendor return %d not found", id), http.StatusNotFound, err)
		}
		if ret.Status != vrStatusPending {
			return appErrors.NewAppError(
				fmt.Sprintf("cannot cancel vendor return in status %s", ret.Status),
				http.StatusConflict, nil)
		}
		now := time.Now()
		ret.Status = vrStatusCancelled
		ret.CancelledAt = &now
		return tx.Save(&ret).Error
	})
}

func (s *vendorReturnService) GetPurchaseReturn(ctx context.Context, id uint) (*domain.PurchaseReturn, error) {
	var ret domain.PurchaseReturn
	if err := s.db.WithContext(ctx).
		Preload("Supplier").
		Preload("PurchaseReturnItems.Product").
		First(&ret, id).Error; err != nil {
		return nil, appErrors.NewAppError(fmt.Sprintf("Vendor return %d not found", id), http.StatusNotFound, err)
	}
	return &ret, nil
}

// PurchaseReturnFilter constrains server-side paginated/filtered/sorted vendor return queries.
type PurchaseReturnFilter struct {
	Page         int
	Limit        int
	Search       string
	ReturnNumber string
	Supplier     string
	Status       string
	Total        string
	SortBy       string
	SortDir      string
}

// QueryPurchaseReturns returns a filtered, sorted, paginated slice of vendor returns plus total count.
func (s *vendorReturnService) QueryPurchaseReturns(filter PurchaseReturnFilter) ([]domain.PurchaseReturn, int64, error) {
	page := filter.Page
	if page < 1 {
		page = 1
	}
	limit := filter.Limit
	if limit < 1 || limit > 200 {
		limit = 20
	}

	q := s.db.Model(&domain.PurchaseReturn{})
	if search := strings.TrimSpace(filter.Search); search != "" {
		like := "%" + strings.ToLower(search) + "%"
		conds := []string{
			"LOWER(purchase_returns.status) LIKE ?",
			"LOWER(COALESCE(purchase_returns.reason, '')) LIKE ?",
			"EXISTS (SELECT 1 FROM suppliers sup WHERE sup.id = purchase_returns.supplier_id AND LOWER(sup.name) LIKE ?)",
		}
		args := []interface{}{like, like, like}
		digits := strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(strings.ToUpper(search), "RET-"), "PR-"), "0")
		if idNum, err := strconv.ParseUint(digits, 10, 64); err == nil && idNum > 0 {
			conds = append(conds, "purchase_returns.id = ?")
			args = append(args, idNum)
		}
		q = q.Where("("+strings.Join(conds, " OR ")+")", args...)
	}
	if retNum := strings.TrimSpace(filter.ReturnNumber); retNum != "" {
		digits := strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(strings.ToUpper(retNum), "RET-"), "PR-"), "0")
		if idNum, err := strconv.ParseUint(digits, 10, 64); err == nil && idNum > 0 {
			q = q.Where("purchase_returns.id = ?", idNum)
		} else {
			q = q.Where("1 = 0")
		}
	}
	if sup := strings.TrimSpace(filter.Supplier); sup != "" {
		q = q.Where("EXISTS (SELECT 1 FROM suppliers s2 WHERE s2.id = purchase_returns.supplier_id AND LOWER(s2.name) LIKE ?)", "%"+strings.ToLower(sup)+"%")
	}
	if status := strings.TrimSpace(filter.Status); status != "" {
		q = q.Where("UPPER(purchase_returns.status) = ?", strings.ToUpper(status))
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
			q = q.Where("purchase_returns.refund_amount "+op+" ?", v)
		} else {
			q = q.Where("1 = 0")
		}
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, appErrors.NewAppError("Failed to count vendor returns", http.StatusInternalServerError, err)
	}

	orderCol := "purchase_returns.created_at"
	switch strings.ToLower(strings.TrimSpace(filter.SortBy)) {
	case "returnnumber", "return_number", "id":
		orderCol = "purchase_returns.id"
	case "status":
		orderCol = "purchase_returns.status"
	case "total", "totalamount", "total_amount", "refundamount", "refund_amount":
		orderCol = "purchase_returns.refund_amount"
	case "returndate", "return_date", "returnedat", "returned_at", "date":
		orderCol = "purchase_returns.returned_at"
	}
	orderDir := "DESC"
	if strings.EqualFold(filter.SortDir, "asc") || strings.EqualFold(filter.SortDir, "ascending") {
		orderDir = "ASC"
	}

	var returns []domain.PurchaseReturn
	if err := q.Preload("Supplier").
		Preload("PurchaseReturnItems.Product").
		Order(orderCol + " " + orderDir).
		Limit(limit).
		Offset((page - 1) * limit).
		Find(&returns).Error; err != nil {
		return nil, 0, appErrors.NewAppError("Failed to fetch vendor returns", http.StatusInternalServerError, err)
	}
	return returns, total, nil
}

func (s *vendorReturnService) ListPurchaseReturns() ([]domain.PurchaseReturn, error) {
	var returns []domain.PurchaseReturn
	if err := s.db.Preload("Supplier").Preload("PurchaseReturnItems.Product").Order("created_at desc").Find(&returns).Error; err != nil {
		return nil, appErrors.NewAppError("Failed to fetch returns", http.StatusInternalServerError, err)
	}
	return returns, nil
}

func derefUint(p *uint) uint {
	if p == nil {
		return 0
	}
	return *p
}
