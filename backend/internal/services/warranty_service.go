package services

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
	appErrors "inventory/backend/internal/errors"
	"inventory/backend/internal/pii"
	"inventory/backend/internal/requests"
	"inventory/backend/internal/units"
)

// cleanSerials trims, drops blanks and removes case-insensitive duplicates.
func cleanSerials(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		k := strings.ToUpper(s)
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, s)
	}
	return out
}

// splitSerials reverses the comma-joined OrderItem.SerialNumbers column.
func splitSerials(joined string) []string {
	if strings.TrimSpace(joined) == "" {
		return nil
	}
	return cleanSerials(strings.Split(joined, ","))
}

// validateLineSerials enforces the product's serial policy for one line.
func validateLineSerials(product domain.Product, raw []string, baseQty decimal.Decimal) error {
	serials := cleanSerials(raw)
	if len(serials) != len(raw) && len(raw) > 0 {
		return fmt.Errorf("duplicate or blank serial numbers for %q", product.Name)
	}
	n := decimal.NewFromInt(int64(len(serials)))
	switch product.SerialTracking {
	case "required":
		if !baseQty.Equal(baseQty.Truncate(0)) {
			return fmt.Errorf("%q is serial-tracked and must be sold in whole units", product.Name)
		}
		if !n.Equal(baseQty) {
			return fmt.Errorf("%q needs %s serial/IMEI number(s), got %d", product.Name, baseQty.String(), len(serials))
		}
	default:
		if n.GreaterThan(baseQty) {
			return fmt.Errorf("%d serial numbers given for %s unit(s) of %q", len(serials), baseQty.String(), product.Name)
		}
	}
	return nil
}

// issueWarrantiesAndSerials marks sold serials and issues warranty
// certificates for every line of a committed order (same transaction).
func (s *SalesService) issueWarrantiesAndSerials(tx *gorm.DB, order *domain.Order, items []domain.OrderItem, req requests.CheckoutRequest, policy checkoutPolicy) error {
	if !tx.Migrator().HasTable(&domain.Warranty{}) || !tx.Migrator().HasTable(&domain.ProductSerial{}) {
		return nil
	}
	ids := make([]uint, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.ProductID)
	}
	var prods []domain.Product
	if err := tx.Where("id IN ?", ids).Find(&prods).Error; err != nil {
		return fmt.Errorf("load products for warranty: %w", err)
	}
	productMap := make(map[uint]domain.Product, len(prods))
	for _, p := range prods {
		productMap[p.ID] = p
	}
	now := order.OrderDate
	if now.IsZero() {
		now = time.Now()
	}
	custName := strings.TrimSpace(req.WarrantyCustomerName)
	custPhone := strings.TrimSpace(req.WarrantyCustomerPhone)
	if order.CustomerID != nil && (custName == "" || custPhone == "") {
		var cust domain.User
		if err := tx.First(&cust, *order.CustomerID).Error; err == nil {
			if custName == "" {
				custName = strings.TrimSpace(cust.FirstName + " " + cust.LastName)
			}
			if custPhone == "" {
				custPhone = cust.PhoneNumber
			}
		}
	}

	seq := 0
	for i := range items {
		it := &items[i]
		product := productMap[it.ProductID]
		serials := splitSerials(it.SerialNumbers)
		for _, sn := range serials {
			var ps domain.ProductSerial
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("product_id = ? AND UPPER(serial_number) = UPPER(?)", it.ProductID, sn).First(&ps).Error
			soldAt := now
			orderID, itemID := order.ID, it.ID
			switch {
			case errors.Is(err, gorm.ErrRecordNotFound):
				ps = domain.ProductSerial{ProductID: it.ProductID, SerialNumber: sn, Status: domain.SerialSold,
					OrderID: &orderID, OrderItemID: &itemID, SoldAt: &soldAt}
				if len(it.Batches) > 0 {
					bid := it.Batches[0].BatchID
					ps.BatchID = &bid
				}
				if err := tx.Create(&ps).Error; err != nil {
					return fmt.Errorf("record serial %s: %w", sn, err)
				}
			case err != nil:
				return fmt.Errorf("look up serial %s: %w", sn, err)
			default:
				if ps.Status != domain.SerialInStock && ps.Status != domain.SerialReturned {
					return fmt.Errorf("serial %s of %q is already %s", sn, product.Name, strings.ReplaceAll(ps.Status, "_", " "))
				}
				if err := tx.Model(&ps).Updates(map[string]interface{}{
					"status": domain.SerialSold, "order_id": orderID, "order_item_id": itemID, "sold_at": soldAt,
				}).Error; err != nil {
					return fmt.Errorf("mark serial %s sold: %w", sn, err)
				}
			}
		}

		if !policy.warrantyEnabled || product.WarrantyDays <= 0 {
			continue
		}
		mk := func(serial string, qty float64) domain.Warranty {
			seq++
			return domain.Warranty{
				WarrantyNumber: fmt.Sprintf("WR-%06d-%02d", order.ID, seq),
				OrderID:        order.ID,
				OrderNumber:    order.OrderNumber,
				OrderItemID:    it.ID,
				ProductID:      it.ProductID,
				SerialNumber:   serial,
				Quantity:       qty,
				CustomerID:     order.CustomerID,
				CustomerName:   custName,
				CustomerPhone:  custPhone,
				StartDate:      now,
				EndDate:        now.AddDate(0, 0, product.WarrantyDays),
				DurationDays:   product.WarrantyDays,
				Type:           product.WarrantyType,
				Provider:       product.WarrantyProvider,
				Terms:          product.WarrantyTerms,
				Status:         domain.WarrantyActive,
			}
		}
		var ws []domain.Warranty
		if len(serials) > 0 {
			for _, sn := range serials {
				ws = append(ws, mk(sn, 1))
			}
			if rest := it.BaseQuantity - float64(len(serials)); rest > 0 {
				ws = append(ws, mk("", rest))
			}
		} else {
			ws = append(ws, mk("", it.BaseQuantity))
		}
		if err := tx.Create(&ws).Error; err != nil {
			return fmt.Errorf("issue warranty: %w", err)
		}
		for j := range ws {
			ws[j].CustomerPhone = custPhone
			ws[j].CustomerName = custName
			ws[j].Compute(time.Now())
		}
		it.Warranties = ws
	}
	return nil
}

// AttachWarranties loads warranty certificates onto order items for display.
func AttachWarranties(db *gorm.DB, order *domain.Order) {
	if order == nil || len(order.OrderItems) == 0 || !db.Migrator().HasTable(&domain.Warranty{}) {
		return
	}
	var ws []domain.Warranty
	if err := db.Where("order_id = ?", order.ID).Order("id ASC").Find(&ws).Error; err != nil {
		return
	}
	byItem := map[uint][]domain.Warranty{}
	for _, w := range ws {
		byItem[w.OrderItemID] = append(byItem[w.OrderItemID], w)
	}
	for i := range order.OrderItems {
		order.OrderItems[i].Warranties = byItem[order.OrderItems[i].ID]
	}
}

// WarrantyService powers warranty lookup and the claims desk.
type WarrantyService struct {
	DB *gorm.DB
}

func NewWarrantyService(db *gorm.DB) *WarrantyService { return &WarrantyService{DB: db} }

// Lookup finds warranties by certificate number, invoice/order number,
// serial/IMEI or customer phone.
func (s *WarrantyService) Lookup(q string, limit int) ([]domain.Warranty, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return []domain.Warranty{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	conds := s.DB.Where("UPPER(warranty_number) = UPPER(?)", q).
		Or("UPPER(order_number) = UPPER(?)", q).
		Or("UPPER(serial_number) = UPPER(?)", q)
	if phoneEnc, err := pii.EncryptDeterministic(q); err == nil && phoneEnc != "" {
		conds = conds.Or("customer_phone = ?", phoneEnc)
		var custIDs []uint
		s.DB.Model(&domain.User{}).Where("phone_number = ?", phoneEnc).Pluck("id", &custIDs)
		if len(custIDs) > 0 {
			conds = conds.Or("customer_id IN ?", custIDs)
		}
	}
	var out []domain.Warranty
	err := s.DB.Preload("Product").Where(conds).Order("start_date DESC, id DESC").Limit(limit).Find(&out).Error
	return out, err
}

// Get returns one warranty with its claims.
func (s *WarrantyService) Get(id uint) (*domain.Warranty, []domain.WarrantyClaim, error) {
	var w domain.Warranty
	if err := s.DB.Preload("Product").First(&w, id).Error; err != nil {
		return nil, nil, appErrors.NewAppError("Warranty not found", http.StatusNotFound, err)
	}
	var claims []domain.WarrantyClaim
	s.DB.Preload("Events", func(db *gorm.DB) *gorm.DB { return db.Order("id ASC") }).
		Where("warranty_id = ?", id).Order("id DESC").Find(&claims)
	return &w, claims, nil
}

// ListWarranties pages through certificates, newest first.
func (s *WarrantyService) ListWarranties(status string, page, limit int) ([]domain.Warranty, int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 25
	}
	q := s.DB.Model(&domain.Warranty{})
	now := time.Now()
	switch status {
	case "active":
		q = q.Where("end_date >= ? AND status <> ?", now, domain.WarrantyVoid)
	case "expiring":
		q = q.Where("end_date >= ? AND end_date <= ? AND status <> ?", now, now.AddDate(0, 0, 30), domain.WarrantyVoid)
	case "expired":
		q = q.Where("end_date < ?", now)
	case "claimed":
		q = q.Where("status = ?", domain.WarrantyClaimed)
	}
	var total int64
	q.Count(&total)
	var out []domain.Warranty
	err := q.Preload("Product").Order("start_date DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Find(&out).Error
	return out, total, err
}

// CreateClaimInput opens a claim against a warranty.
type CreateClaimInput struct {
	WarrantyID       uint   `json:"warrantyId" binding:"required"`
	SerialNumber     string `json:"serialNumber"`
	IssueDescription string `json:"issueDescription" binding:"required,max=4000"`
	// AllowExpired lets a manager accept a goodwill claim past the end date.
	AllowExpired bool `json:"allowExpired"`
}

var openClaimStatuses = []string{domain.ClaimReceived, domain.ClaimDiagnosing, domain.ClaimSentToVendor, domain.ClaimInRepair, domain.ClaimRepaired, domain.ClaimReplaced, domain.ClaimRejected}

func (s *WarrantyService) CreateClaim(in CreateClaimInput, userID uint) (*domain.WarrantyClaim, error) {
	var claim domain.WarrantyClaim
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var w domain.Warranty
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&w, in.WarrantyID).Error; err != nil {
			return appErrors.NewAppError("Warranty not found", http.StatusNotFound, err)
		}
		if w.Status == domain.WarrantyVoid {
			return appErrors.NewAppError("This warranty has been voided", http.StatusConflict, nil)
		}
		if time.Now().After(w.EndDate) && !in.AllowExpired {
			return appErrors.NewAppError(fmt.Sprintf("Warranty expired on %s", w.EndDate.Format("2 Jan 2006")), http.StatusConflict, nil)
		}
		var open int64
		tx.Model(&domain.WarrantyClaim{}).Where("warranty_id = ? AND status IN ?", w.ID, openClaimStatuses).Count(&open)
		if open > 0 {
			return appErrors.NewAppError("This warranty already has an open claim", http.StatusConflict, nil)
		}
		serial := strings.TrimSpace(in.SerialNumber)
		if serial == "" {
			serial = w.SerialNumber
		}
		claim = domain.WarrantyClaim{
			WarrantyID:       w.ID,
			ProductID:        w.ProductID,
			SerialNumber:     serial,
			Status:           domain.ClaimReceived,
			IssueDescription: strings.TrimSpace(in.IssueDescription),
			ReceivedBy:       userID,
		}
		if err := tx.Create(&claim).Error; err != nil {
			return err
		}
		claim.ClaimNumber = fmt.Sprintf("WC-%06d", claim.ID)
		if err := tx.Model(&claim).Update("claim_number", claim.ClaimNumber).Error; err != nil {
			return err
		}
		if err := tx.Model(&w).Update("status", domain.WarrantyClaimed).Error; err != nil {
			return err
		}
		if serial != "" {
			tx.Model(&domain.ProductSerial{}).Where("product_id = ? AND UPPER(serial_number) = UPPER(?)", w.ProductID, serial).
				Update("status", domain.SerialUnderClaim)
		}
		return tx.Create(&domain.WarrantyClaimEvent{ClaimID: claim.ID, ToStatus: domain.ClaimReceived, Note: claim.IssueDescription, UserID: userID}).Error
	})
	if err != nil {
		return nil, err
	}
	return s.GetClaim(claim.ID)
}

// GetClaim loads a claim with warranty, product, vendor and history.
func (s *WarrantyService) GetClaim(id uint) (*domain.WarrantyClaim, error) {
	var c domain.WarrantyClaim
	if err := s.DB.Preload("Warranty").Preload("Product").Preload("VendorSupplier").
		Preload("Events", func(db *gorm.DB) *gorm.DB { return db.Order("id ASC") }).
		First(&c, id).Error; err != nil {
		return nil, appErrors.NewAppError("Claim not found", http.StatusNotFound, err)
	}
	return &c, nil
}

// ListClaims pages claims filtered by status and free text.
func (s *WarrantyService) ListClaims(status, q string, page, limit int) ([]domain.WarrantyClaim, int64, map[string]int64, error) {
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 200 {
		limit = 25
	}
	base := s.DB.Model(&domain.WarrantyClaim{})
	if q = strings.TrimSpace(q); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		base = base.Where("LOWER(claim_number) LIKE ? OR LOWER(serial_number) LIKE ? OR LOWER(vendor_reference) LIKE ? OR LOWER(issue_description) LIKE ?", like, like, like, like)
	}
	counts := map[string]int64{}
	type row struct {
		Status string
		N      int64
	}
	var rows []row
	base.Session(&gorm.Session{}).Select("status, COUNT(*) as n").Group("status").Scan(&rows)
	for _, r := range rows {
		counts[r.Status] = r.N
	}
	list := base.Session(&gorm.Session{})
	switch status {
	case "", "all":
	case "open":
		list = list.Where("status IN ?", openClaimStatuses)
	case "ready":
		list = list.Where("status IN ?", []string{domain.ClaimRepaired, domain.ClaimReplaced, domain.ClaimRejected})
	default:
		list = list.Where("status = ?", status)
	}
	var total int64
	list.Count(&total)
	var out []domain.WarrantyClaim
	err := list.Preload("Warranty").Preload("Product").Preload("VendorSupplier").
		Order("updated_at DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Find(&out).Error
	return out, total, counts, err
}

// claimTransitions is the allowed workflow graph.
var claimTransitions = map[string][]string{
	domain.ClaimReceived:     {domain.ClaimDiagnosing, domain.ClaimSentToVendor, domain.ClaimRejected, domain.ClaimCancelled},
	domain.ClaimDiagnosing:   {domain.ClaimSentToVendor, domain.ClaimInRepair, domain.ClaimRepaired, domain.ClaimReplaced, domain.ClaimRejected, domain.ClaimCancelled},
	domain.ClaimSentToVendor: {domain.ClaimInRepair, domain.ClaimRepaired, domain.ClaimReplaced, domain.ClaimRejected},
	domain.ClaimInRepair:     {domain.ClaimRepaired, domain.ClaimReplaced, domain.ClaimRejected},
	domain.ClaimRepaired:     {domain.ClaimHandedOver},
	domain.ClaimReplaced:     {domain.ClaimHandedOver},
	domain.ClaimRejected:     {domain.ClaimHandedOver},
}

// AllowedClaimTransitions exposes the workflow to the UI.
func AllowedClaimTransitions(from string) []string { return claimTransitions[from] }

// TransitionClaimInput moves a claim to its next status.
type TransitionClaimInput struct {
	Status             string           `json:"status" binding:"required"`
	Note               string           `json:"note" binding:"max=4000"`
	Diagnosis          string           `json:"diagnosis" binding:"max=4000"`
	Resolution         string           `json:"resolution" binding:"max=4000"`
	VendorSupplierID   *uint            `json:"vendorSupplierId"`
	VendorReference    string           `json:"vendorReference" binding:"max=120"`
	ReplacementBatchID *uint            `json:"replacementBatchId"`
	ReplacementSerial  string           `json:"replacementSerial" binding:"max=80"`
	RepairCost         *decimal.Decimal `json:"repairCost"`
	ChargeToVendor     bool             `json:"chargeToVendor"`
}

func (s *WarrantyService) TransitionClaim(id uint, in TransitionClaimInput, userID uint) (*domain.WarrantyClaim, error) {
	to := strings.TrimSpace(in.Status)
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var c domain.WarrantyClaim
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&c, id).Error; err != nil {
			return appErrors.NewAppError("Claim not found", http.StatusNotFound, err)
		}
		allowed := false
		for _, t := range claimTransitions[c.Status] {
			if t == to {
				allowed = true
				break
			}
		}
		if !allowed {
			return appErrors.NewAppError(fmt.Sprintf("Cannot move a claim from %s to %s", c.Status, to), http.StatusConflict, nil)
		}
		var w domain.Warranty
		if err := tx.First(&w, c.WarrantyID).Error; err != nil {
			return appErrors.NewAppError("Warranty not found", http.StatusNotFound, err)
		}
		updates := map[string]interface{}{"status": to}
		if v := strings.TrimSpace(in.Diagnosis); v != "" {
			updates["diagnosis"] = v
		}
		if v := strings.TrimSpace(in.Resolution); v != "" {
			updates["resolution"] = v
		}
		now := time.Now()
		switch to {
		case domain.ClaimSentToVendor:
			if in.VendorSupplierID == nil || *in.VendorSupplierID == 0 {
				return appErrors.NewAppError("Choose the supplier or service centre the unit is sent to", http.StatusBadRequest, nil)
			}
			updates["vendor_supplier_id"] = *in.VendorSupplierID
			updates["vendor_reference"] = strings.TrimSpace(in.VendorReference)
			updates["vendor_sent_at"] = now
		case domain.ClaimReplaced:
			cost, batchID, err := s.issueReplacement(tx, &c, &w, in, userID)
			if err != nil {
				return err
			}
			updates["replacement_cost"] = cost
			updates["replacement_batch_id"] = batchID
			updates["replacement_serial"] = strings.TrimSpace(in.ReplacementSerial)
			updates["charge_to_vendor"] = in.ChargeToVendor
		case domain.ClaimRepaired:
			if in.RepairCost != nil && in.RepairCost.IsPositive() {
				cost := in.RepairCost.Round(4)
				entryID, err := postWarrantyCost(tx, &c, cost, in.ChargeToVendor, domain.AccountCodeCash, "repair", userID)
				if err != nil {
					return err
				}
				updates["repair_cost"] = cost
				updates["charge_to_vendor"] = in.ChargeToVendor
				if entryID != 0 {
					updates["journal_entry_id"] = entryID
				}
			}
		case domain.ClaimHandedOver:
			updates["handed_over_at"] = now
			tx.Model(&w).Update("status", domain.WarrantyActive)
			if c.SerialNumber != "" && c.Status != domain.ClaimReplaced {
				tx.Model(&domain.ProductSerial{}).Where("product_id = ? AND UPPER(serial_number) = UPPER(?) AND status = ?", c.ProductID, c.SerialNumber, domain.SerialUnderClaim).
					Update("status", domain.SerialSold)
			}
		case domain.ClaimCancelled:
			tx.Model(&w).Update("status", domain.WarrantyActive)
			if c.SerialNumber != "" {
				tx.Model(&domain.ProductSerial{}).Where("product_id = ? AND UPPER(serial_number) = UPPER(?) AND status = ?", c.ProductID, c.SerialNumber, domain.SerialUnderClaim).
					Update("status", domain.SerialSold)
			}
		}
		if err := tx.Model(&domain.WarrantyClaim{}).Where("id = ?", c.ID).Updates(updates).Error; err != nil {
			return err
		}
		note := strings.TrimSpace(in.Note)
		if note == "" {
			note = strings.TrimSpace(in.Diagnosis + " " + in.Resolution)
		}
		return tx.Create(&domain.WarrantyClaimEvent{ClaimID: c.ID, FromStatus: c.Status, ToStatus: to, Note: note, UserID: userID}).Error
	})
	if err != nil {
		return nil, err
	}
	return s.GetClaim(id)
}

// issueReplacement takes one unit out of stock for the customer, values it at
// batch cost, and posts Dr Warranty Expense (or Vendor Claims Receivable when
// the supplier/brand will reimburse) / Cr Inventory.
func (s *WarrantyService) issueReplacement(tx *gorm.DB, c *domain.WarrantyClaim, w *domain.Warranty, in TransitionClaimInput, userID uint) (decimal.Decimal, *uint, error) {
	q := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("product_id = ? AND quantity >= 1", c.ProductID)
	if in.ReplacementBatchID != nil && *in.ReplacementBatchID != 0 {
		q = q.Where("id = ?", *in.ReplacementBatchID)
	}
	var b domain.Batch
	if err := q.Order("expiry_date ASC NULLS LAST, created_at ASC, id ASC").First(&b).Error; err != nil {
		return decimal.Zero, nil, appErrors.NewAppError("No stock available to issue a replacement unit", http.StatusConflict, err)
	}
	one := decimal.NewFromInt(1)
	batchQty := units.Dec(b.Quantity)
	cost := ConsumeBatchCost(&b, batchQty, one, units.Dec(b.UnitCost))
	b.Quantity = units.SubQtyDec(batchQty, one).InexactFloat64()
	if err := tx.Save(&b).Error; err != nil {
		return decimal.Zero, nil, err
	}
	var prev float64
	tx.Model(&domain.Batch{}).Where("product_id = ?", c.ProductID).Select("COALESCE(SUM(quantity),0)").Row().Scan(&prev)
	adj := domain.StockAdjustment{
		ProductID: c.ProductID, LocationID: b.LocationID, Type: "STOCK_OUT", Quantity: 1,
		UnitCost: units.RoundPrice(cost).InexactFloat64(), ReasonCode: "WARRANTY_REPLACEMENT",
		Notes:      fmt.Sprintf("Warranty replacement for claim %s (warranty %s)", c.ClaimNumber, w.WarrantyNumber),
		AdjustedBy: userID, AdjustedAt: time.Now(), PreviousQuantity: prev + 1, NewQuantity: prev,
	}
	if err := tx.Create(&adj).Error; err != nil {
		return decimal.Zero, nil, err
	}
	entryID, err := postWarrantyCost(tx, c, cost, in.ChargeToVendor, domain.AccountCodeInventory, "replacement", userID)
	if err != nil {
		return decimal.Zero, nil, err
	}
	if entryID != 0 {
		tx.Model(&domain.WarrantyClaim{}).Where("id = ?", c.ID).Update("journal_entry_id", entryID)
	}
	// The faulty unit's serial is retired; the new serial inherits the
	// remaining warranty period.
	if c.SerialNumber != "" {
		tx.Model(&domain.ProductSerial{}).Where("product_id = ? AND UPPER(serial_number) = UPPER(?)", c.ProductID, c.SerialNumber).
			Update("status", domain.SerialReplaced)
	}
	if ns := strings.TrimSpace(in.ReplacementSerial); ns != "" {
		var ps domain.ProductSerial
		err := tx.Where("product_id = ? AND UPPER(serial_number) = UPPER(?)", c.ProductID, ns).First(&ps).Error
		now := time.Now()
		oid, iid := w.OrderID, w.OrderItemID
		if errors.Is(err, gorm.ErrRecordNotFound) {
			bid := b.ID
			ps = domain.ProductSerial{ProductID: c.ProductID, SerialNumber: ns, BatchID: &bid, Status: domain.SerialSold, OrderID: &oid, OrderItemID: &iid, SoldAt: &now}
			if err := tx.Create(&ps).Error; err != nil {
				return decimal.Zero, nil, err
			}
		} else if err == nil {
			if ps.Status != domain.SerialInStock && ps.Status != domain.SerialReturned {
				return decimal.Zero, nil, appErrors.NewAppError(fmt.Sprintf("Replacement serial %s is already %s", ns, ps.Status), http.StatusConflict, nil)
			}
			tx.Model(&ps).Updates(map[string]interface{}{"status": domain.SerialSold, "order_id": oid, "order_item_id": iid, "sold_at": now})
		}
		tx.Model(w).Update("serial_number", ns)
	}
	bid := b.ID
	return cost, &bid, nil
}

// postWarrantyCost posts the cost of a claim. The debit goes to Warranty
// Expense, or to Vendor Claims Receivable when the supplier will pay.
func postWarrantyCost(tx *gorm.DB, c *domain.WarrantyClaim, cost decimal.Decimal, chargeToVendor bool, creditCode, kind string, userID uint) (uint, error) {
	if !cost.IsPositive() || !tx.Migrator().HasTable(&domain.JournalEntry{}) {
		return 0, nil
	}
	ledger := NewLedgerService(tx)
	debitCode := domain.AccountCodeWarrantyExpense
	if chargeToVendor {
		debitCode = domain.AccountCodeVendorClaimsReceivable
	}
	debitID, err := ledger.accountID(tx, debitCode)
	if err != nil {
		return 0, err
	}
	creditID, err := ledger.accountID(tx, creditCode)
	if err != nil {
		return 0, err
	}
	amount := cost.Round(4)
	entry := &domain.JournalEntry{
		Date:        time.Now(),
		Reference:   c.ClaimNumber,
		Description: fmt.Sprintf("Warranty %s cost for claim %s", kind, c.ClaimNumber),
		SourceType:  "WARRANTY_CLAIM",
		SourceID:    c.ID,
		PostedBy:    userID,
		Lines: []domain.JournalLine{
			{AccountID: debitID, Debit: amount, Description: debitCode},
			{AccountID: creditID, Credit: amount, Description: creditCode},
		},
	}
	if err := ledger.Post(tx, entry); err != nil {
		return 0, err
	}
	return entry.ID, nil
}

// RegisterSerials adds serial numbers to the in-stock pool (at receiving).
func (s *WarrantyService) RegisterSerials(productID uint, batchID *uint, serials []string) (int, []string, error) {
	clean := cleanSerials(serials)
	var skipped []string
	added := 0
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var p domain.Product
		if err := tx.First(&p, productID).Error; err != nil {
			return appErrors.NewAppError("Product not found", http.StatusNotFound, err)
		}
		var b domain.Batch
		if batchID != nil && *batchID != 0 {
			if err := tx.Where("id = ? AND product_id = ?", *batchID, productID).First(&b).Error; err != nil {
				return appErrors.NewAppError("Batch not found for this product", http.StatusBadRequest, err)
			}
		}
		for _, sn := range clean {
			var n int64
			tx.Model(&domain.ProductSerial{}).Where("product_id = ? AND UPPER(serial_number) = UPPER(?)", productID, sn).Count(&n)
			if n > 0 {
				skipped = append(skipped, sn)
				continue
			}
			ps := domain.ProductSerial{ProductID: productID, SerialNumber: sn, Status: domain.SerialInStock}
			if b.ID != 0 {
				id := b.ID
				ps.BatchID = &id
				ps.SupplierID = b.SupplierID
				ps.PurchaseOrderID = b.PurchaseOrderID
			}
			if err := tx.Create(&ps).Error; err != nil {
				return err
			}
			added++
		}
		return nil
	})
	return added, skipped, err
}

// ListSerials returns a product's serials, optionally by status.
func (s *WarrantyService) ListSerials(productID uint, status, q string, limit int) ([]domain.ProductSerial, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	db := s.DB.Where("product_id = ?", productID)
	if status != "" {
		db = db.Where("status = ?", status)
	}
	if q = strings.TrimSpace(q); q != "" {
		db = db.Where("serial_number ILIKE ?", "%"+q+"%")
	}
	var out []domain.ProductSerial
	err := db.Order("status ASC, id DESC").Limit(limit).Find(&out).Error
	return out, err
}
