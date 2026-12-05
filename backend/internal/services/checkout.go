package services

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/repository"
	"inventory/backend/internal/requests"
	"inventory/backend/internal/units"
)

const discountAuditThresholdPct = 10.0

var hundredDec = decimal.NewFromInt(100)

type SalesService struct {
	DB               *gorm.DB
	Settings         SettingsService
	ReportingService *ReportingService
	Pricing          *PricingService
}

type priceOverrideAuditEvent struct {
	ProductID         uint
	UnitID            *uint
	Quantity          decimal.Decimal
	CatalogUnitPrice  decimal.Decimal
	ResolvedUnitPrice decimal.Decimal
	OverrideUnitPrice decimal.Decimal
	UnitCostSelling   decimal.Decimal
	Reason            string
	ApprovedBy        *uint
	SavedCustomerRate bool
}

type customerPriceUpsert struct {
	CustomerID uint
	ProductID  uint
	UnitID     *uint
	Price      decimal.Decimal
}

type pendingApprovalUse struct {
	ApprovalID uint
}

// checkoutPolicy snapshots settings outside the database transaction so
// SettingsService (which queries s.DB) never contends for a second pool
// connection while tx holds an open connection.
type checkoutPolicy struct {
	currency                string
	taxRatePct              decimal.Decimal
	loyaltyRedemptionRate   decimal.Decimal
	loyaltyEarningRate      decimal.Decimal
	manualDiscountEnabled   bool
	manualDiscountReqReason bool
	manualDiscountMaxPct    decimal.Decimal
	manualDiscountMaxAmt    decimal.Decimal
	priceOverrideEnabled    bool
	priceOverrideReqReason  bool
	priceOverrideMaxDiscPct decimal.Decimal
	priceOverrideMinMargin  decimal.Decimal
	priceOverrideAllowBelow bool
	batchPricingMode        string
	enforceMRP              bool
	costingMethod           string
	warrantyEnabled         bool
}

func (s *SalesService) loadCheckoutPolicy() checkoutPolicy {
	return checkoutPolicy{
		currency:                s.currencyCode(),
		taxRatePct:              s.settingDecimal("tax_rate_percentage", decimal.Zero),
		loyaltyRedemptionRate:   s.settingDecimal("loyalty_points_redemption_rate", decimal.New(1, -2)),
		loyaltyEarningRate:      s.settingDecimal("loyalty_points_earning_rate", decimal.Zero),
		manualDiscountEnabled:   s.settingBool("manual_discount_enabled", false),
		manualDiscountReqReason: s.settingBool("manual_discount_require_reason", true),
		manualDiscountMaxPct:    s.settingDecimal("manual_discount_max_percent", decimal.NewFromInt(10)),
		manualDiscountMaxAmt:    s.settingDecimal("manual_discount_max_amount", decimal.Zero),
		priceOverrideEnabled:    s.settingBool("price_override_enabled", true),
		priceOverrideReqReason:  s.settingBool("price_override_require_reason", true),
		priceOverrideMaxDiscPct: s.settingDecimal("price_override_max_discount_percent", decimal.NewFromInt(25)),
		priceOverrideMinMargin:  s.settingDecimal("price_override_min_margin_percent", decimal.Zero),
		priceOverrideAllowBelow: s.settingBool("price_override_allow_below_cost", false),
		batchPricingMode:        NormalizeBatchPricingMode(SettingString(s.Settings, "batch_pricing_mode", BatchPricingCatalog)),
		enforceMRP:              s.settingBool("batch_price_enforce_mrp", true),
		costingMethod:           NormalizeCostingMethod(SettingString(s.Settings, "inventory_costing_method", CostingFEFO)),
		warrantyEnabled:         s.settingBool("warranty_enabled", true),
	}
}

// currencyCode returns the configured ISO currency, defaulting to USD.
func (s *SalesService) currencyCode() string {
	if s.Settings != nil {
		if v, err := s.Settings.GetSetting("currency_code"); err == nil {
			if code := strings.ToUpper(strings.TrimSpace(v)); len(code) == 3 {
				return code
			}
		}
	}
	return "USD"
}

func NewSalesService(db *gorm.DB, settings SettingsService, reportingService *ReportingService) *SalesService {
	return &SalesService{
		DB:               db,
		Settings:         settings,
		ReportingService: reportingService,
	}
}

// ErrIdempotencyConflict means a client reused an idempotency key for a
// materially different checkout payload.
var ErrIdempotencyConflict = errors.New("idempotency key was reused for a different checkout")

func checkoutRequestHash(req requests.CheckoutRequest) string {
	// Normalize transport-replay flag so an online checkout that committed
	// before a dropped connection replays cleanly under the same Idempotency-Key.
	req.OfflineReplay = false
	encoded, _ := json.Marshal(req)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

func (s *SalesService) ProcessCheckout(req requests.CheckoutRequest, userID uint) error {
	_, _, err := s.processCheckout(req, userID, "")
	return err
}

// ProcessCheckoutIdempotent returns replayed=true when the idempotency key
// already belongs to a completed checkout for this user. The unique
// (user_id, idempotency_key) index closes the concurrent-replay race.
func (s *SalesService) ProcessCheckoutIdempotent(req requests.CheckoutRequest, userID uint, idempotencyKey string) (bool, error) {
	_, replayed, err := s.processCheckout(req, userID, idempotencyKey)
	return replayed, err
}

// ProcessCheckoutOrder executes checkout and returns the created or replayed order
// with items and payment legs loaded for thermal receipt rendering.
func (s *SalesService) ProcessCheckoutOrder(req requests.CheckoutRequest, userID uint, idempotencyKey string) (*domain.Order, bool, error) {
	return s.processCheckout(req, userID, idempotencyKey)
}

// CreatePriceOverrideApproval issues a single-use, time-limited manager
// approval code authorizing a line-item override at or above unitPrice.
func (s *SalesService) CreatePriceOverrideApproval(
	ctx context.Context,
	approverID uint,
	productID uint,
	unitID *uint,
	customerID *uint,
	approvedUnitPrice decimal.Decimal,
	reason string,
	ttl time.Duration,
) (*domain.PriceOverrideApproval, error) {
	if productID == 0 {
		return nil, fmt.Errorf("productId is required")
	}
	if approvedUnitPrice.IsNegative() {
		return nil, fmt.Errorf("approvedUnitPrice must be non-negative")
	}
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	var prod domain.Product
	if err := s.DB.WithContext(ctx).First(&prod, productID).Error; err != nil {
		return nil, fmt.Errorf("product %d not found", productID)
	}
	if unitID != nil && *unitID > 0 {
		var u domain.Unit
		if err := s.DB.WithContext(ctx).First(&u, *unitID).Error; err != nil {
			return nil, fmt.Errorf("unit %d not found", *unitID)
		}
	}

	raw := make([]byte, 4)
	if _, err := rand.Read(raw); err != nil {
		return nil, fmt.Errorf("failed to generate approval code: %w", err)
	}
	code := "OVR-" + strings.ToUpper(hex.EncodeToString(raw))

	approval := &domain.PriceOverrideApproval{
		Code:              code,
		ProductID:         productID,
		UnitID:            unitID,
		CustomerID:        customerID,
		ApprovedUnitPrice: units.RoundPrice(approvedUnitPrice).InexactFloat64(),
		Reason:            strings.TrimSpace(reason),
		ApproverID:        approverID,
		ExpiresAt:         time.Now().Add(ttl),
	}
	if err := s.DB.WithContext(ctx).Create(approval).Error; err != nil {
		return nil, fmt.Errorf("failed to create price override approval: %w", err)
	}
	return approval, nil
}

func preloadReplayedOrder(db *gorm.DB, order *domain.Order) {
	q := db.Preload("OrderItems.Product").Preload("OrderItems.Unit").Preload("Customer")
	if db.Migrator().HasTable(&domain.OrderPayment{}) {
		q = q.Preload("Payments")
	}
	if err := q.First(order, order.ID).Error; err == nil {
		AttachWarranties(db, order)
	}
}

func (s *SalesService) processCheckout(req requests.CheckoutRequest, userID uint, idempotencyKey string) (*domain.Order, bool, error) {
	requestHash := ""
	if idempotencyKey != "" {
		requestHash = checkoutRequestHash(req)
		var existing domain.Order
		err := s.DB.Where("user_id = ? AND idempotency_key = ?", userID, idempotencyKey).First(&existing).Error
		if err == nil {
			if existing.IdempotencyHash != "" && existing.IdempotencyHash != requestHash {
				return nil, false, ErrIdempotencyConflict
			}
			preloadReplayedOrder(s.DB, &existing)
			return &existing, true, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, err
		}
	}

	policy := s.loadCheckoutPolicy()
	var createdOrder *domain.Order

	err := s.DB.Transaction(func(tx *gorm.DB) error {
		products, err := s.fetchProducts(tx, req.Items)
		if err != nil {
			return err
		}

		activePromotions, err := s.fetchActivePromotions(tx)
		if err != nil {
			return err
		}

		allowOfflineOversell := req.OfflineReplay && idempotencyKey != ""
		subtotalDec, promoDiscountDec, cogsDec, orderItems, overrideAudits, customerPriceUpserts, approvalsUsed, oversellNotes, err :=
			s.processItems(tx, req, policy, products, activePromotions, userID, allowOfflineOversell)
		if err != nil {
			return err
		}

		subtotalDec = units.RoundMoney(subtotalDec)

		// Manual discount (admin opt-in) reduces the subtotal/lines before tax.
		manualDiscountDec, err := s.computeManualDiscount(subtotalDec, req, policy)
		if err != nil {
			return err
		}

		// Prevent stacking a cart-level manual discount onto already-bargained
		// lines to push them below landed cost when below-cost sales are disabled.
		if manualDiscountDec.IsPositive() && subtotalDec.IsPositive() && !policy.priceOverrideAllowBelow {
			for _, oi := range orderItems {
				if oi.PriceSource != domain.PriceSourceManualOverride || oi.LineCost == nil || !oi.LineCost.IsPositive() {
					continue
				}
				lineAmt := units.RoundMoney(units.Dec(oi.TotalPrice))
				lineShareDisc := units.RoundMoney(manualDiscountDec.Mul(lineAmt).Div(subtotalDec))
				netLine := lineAmt.Sub(lineShareDisc)
				if netLine.LessThan(oi.LineCost.Round(2)) {
					return fmt.Errorf("cart discount combined with line price override pushes an item below landed cost (below-cost sales are disabled by policy)")
				}
			}
		}

		discountedSubtotalDec, taxAmountDec, postTaxTotalDec := s.computeOrderTaxes(
			products, orderItems, subtotalDec, manualDiscountDec, policy.taxRatePct,
		)

		loyaltyDiscountDec, pointsRedeemed, err := s.handleLoyalty(
			tx, req.CustomerID, req.PointsToRedeem, postTaxTotalDec,
			policy.loyaltyRedemptionRate, policy.loyaltyEarningRate,
		)
		if err != nil {
			return err
		}

		order, err := s.createOrderAndTransaction(
			tx, req, policy, userID,
			subtotalDec, discountedSubtotalDec, taxAmountDec,
			loyaltyDiscountDec, promoDiscountDec, manualDiscountDec,
			pointsRedeemed, cogsDec, orderItems,
			overrideAudits, customerPriceUpserts, approvalsUsed,
			idempotencyKey, requestHash, oversellNotes,
		)
		if err != nil {
			return err
		}
		createdOrder = order
		return nil
	})
	if err != nil && idempotencyKey != "" {
		var existing domain.Order
		if findErr := s.DB.Where("user_id = ? AND idempotency_key = ?", userID, idempotencyKey).First(&existing).Error; findErr == nil {
			if existing.IdempotencyHash != "" && existing.IdempotencyHash != requestHash {
				return nil, false, ErrIdempotencyConflict
			}
			preloadReplayedOrder(s.DB, &existing)
			return &existing, true, nil
		}
	}
	if err != nil {
		return nil, false, err
	}
	preloadReplayedOrder(s.DB, createdOrder)
	return createdOrder, false, nil
}

// computeManualDiscount validates an employee's manual discount against the
// admin-configured policy and returns the exact currency amount to deduct.
func (s *SalesService) computeManualDiscount(subtotal decimal.Decimal, req requests.CheckoutRequest, policy checkoutPolicy) (decimal.Decimal, error) {
	if req.ManualDiscountType == "" || req.ManualDiscountValue <= 0 {
		return decimal.Zero, nil
	}
	// Master switch.
	if !policy.manualDiscountEnabled {
		return decimal.Zero, fmt.Errorf("manual discounts are disabled by policy")
	}
	// Reason required?
	if policy.manualDiscountReqReason && strings.TrimSpace(req.ManualDiscountReason) == "" {
		return decimal.Zero, fmt.Errorf("a reason is required for manual discounts")
	}

	valDec := units.Dec(req.ManualDiscountValue)
	maxPctDec := policy.manualDiscountMaxPct
	var amount decimal.Decimal

	switch req.ManualDiscountType {
	case "percent":
		if valDec.GreaterThan(maxPctDec) {
			return decimal.Zero, fmt.Errorf("discount %s%% exceeds the maximum allowed %s%%", valDec.StringFixed(2), maxPctDec.StringFixed(2))
		}
		amount = subtotal.Mul(valDec).Div(hundredDec)
	case "fixed":
		maxAmtDec := policy.manualDiscountMaxAmt
		if maxAmtDec.IsPositive() {
			if valDec.GreaterThan(maxAmtDec) {
				return decimal.Zero, fmt.Errorf("discount %s exceeds the maximum allowed %s", valDec.StringFixed(2), maxAmtDec.StringFixed(2))
			}
		} else {
			// Policy hole fix: when manual_discount_max_amount is 0, fixed
			// discounts are still bounded by manual_discount_max_percent of
			// the subtotal instead of being uncapped.
			effectiveMax := units.RoundMoney(subtotal.Mul(maxPctDec).Div(hundredDec))
			if valDec.GreaterThan(effectiveMax) {
				return decimal.Zero, fmt.Errorf(
					"fixed discount %s exceeds the maximum allowed %s (%s%% of subtotal)",
					valDec.StringFixed(2), effectiveMax.StringFixed(2), maxPctDec.StringFixed(2),
				)
			}
		}
		amount = valDec
	default:
		return decimal.Zero, fmt.Errorf("invalid manual discount type")
	}
	if amount.GreaterThan(subtotal) {
		amount = subtotal // never discount more than the subtotal
	}
	return units.RoundMoney(amount), nil
}

// settingBool reads a boolean setting, falling back to def on error/parse failure.
func (s *SalesService) settingBool(key string, def bool) bool {
	if s.Settings == nil {
		return def
	}
	v, err := s.Settings.GetSetting(key)
	if err != nil || strings.TrimSpace(v) == "" {
		return def
	}
	return v == "true" || v == "1"
}

// settingDecimal reads a decimal setting, falling back to def on error/parse failure.
func (s *SalesService) settingDecimal(key string, def decimal.Decimal) decimal.Decimal {
	if s.Settings == nil {
		return def
	}
	v, err := s.Settings.GetSetting(key)
	if err != nil || strings.TrimSpace(v) == "" {
		return def
	}
	d, err := decimal.NewFromString(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return d
}

// userHasPermission checks whether userID's role grants the named permission.
// Consistent with middleware.RequirePermission, Admins always bypass permission checks.
func (s *SalesService) userHasPermission(tx *gorm.DB, userID uint, permission string) bool {
	if userID == 0 || !tx.Migrator().HasTable(&domain.User{}) || !tx.Migrator().HasTable(&domain.Role{}) {
		return false
	}
	var user domain.User
	if err := tx.Preload("Role.Permissions").First(&user, userID).Error; err != nil {
		return false
	}
	if user.Role.Name == "Admin" {
		return true
	}
	for _, p := range user.Role.Permissions {
		if p.Name == permission {
			return true
		}
	}
	return false
}

func (s *SalesService) fetchActivePromotions(tx *gorm.DB) ([]domain.Promotion, error) {
	var activePromotions []domain.Promotion
	now := time.Now()
	if err := tx.Preload("Product").Preload("Category").Preload("SubCategory").
		Where("is_active = ? AND archived_at IS NULL AND start_date <= ? AND end_date >= ?", true, now, now).
		Find(&activePromotions).Error; err != nil {
		return nil, fmt.Errorf("failed to fetch promotions: %w", err)
	}
	return activePromotions, nil
}

func (s *SalesService) processItems(
	tx *gorm.DB,
	req requests.CheckoutRequest,
	policy checkoutPolicy,
	productMap map[uint]domain.Product,
	activePromotions []domain.Promotion,
	userID uint,
	allowOfflineOversell bool,
) (
	decimal.Decimal,
	decimal.Decimal,
	decimal.Decimal,
	[]domain.OrderItem,
	[]priceOverrideAuditEvent,
	[]customerPriceUpsert,
	[]pendingApprovalUse,
	[]string,
	error,
) {
	totalAmount := decimal.Zero
	totalDiscountFromPromotions := decimal.Zero
	totalCOGS := decimal.Zero
	var orderItems []domain.OrderItem
	var overrideAudits []priceOverrideAuditEvent
	var customerUpserts []customerPriceUpsert
	var approvalsUsed []pendingApprovalUse
	var oversellNotes []string
	claimedApprovals := make(map[uint]struct{})

	for _, item := range req.Items {
		product, ok := productMap[item.ProductID]
		if !ok {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, fmt.Errorf("product %d not found", item.ProductID)
		}

		qtyDec := units.Dec(item.Quantity)
		if !qtyDec.IsPositive() {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, fmt.Errorf("quantity for product %q must be positive", product.Name)
		}
		if !product.AllowFractional && !qtyDec.Equal(qtyDec.Truncate(0)) {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, fmt.Errorf("product %q cannot be sold in fractional quantities", product.Name)
		}

		// Resolve selling unit + conversion factor (default: base unit, factor 1).
		sellingFactorDec := decimal.NewFromInt(1)
		var unitID *uint
		unitPriceOverrideDec := decimal.Zero
		if item.UnitID != nil {
			pu, err := s.resolveProductUnit(tx, product, *item.UnitID)
			if err != nil {
				return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, err
			}
			sellingFactorDec = units.Dec(pu.Factor)
			unitID = item.UnitID
			unitPriceOverrideDec = units.Dec(pu.Price)
		}

		// Convert selling quantity → base stock quantity, deduct stock in BASE units.
		baseQtyDec := units.StockDeductionDec(qtyDec, sellingFactorDec)
		if !baseQtyDec.IsPositive() {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, fmt.Errorf("calculated base stock quantity for product %q is zero", product.Name)
		}

		if err := validateLineSerials(product, item.SerialNumbers, baseQtyDec); err != nil {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, err
		}

		deductionLocationID := resolveDeductionLocation(product, req.RegisterLocationID)

		// Fetch live locked batches inside the transaction so multiple lines of
		// the same product on one receipt see exact remaining stock.
		var batches []*domain.Batch
		if deductionLocationID != 0 {
			local, err := s.fetchBatchesForLocation(tx, product.ID, deductionLocationID)
			if err != nil {
				return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, err
			}
			batches = local
		}
		if len(batches) == 0 {
			allForProd, err := s.fetchBatchesForProduct(tx, product.ID)
			if err != nil {
				return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, err
			}
			batches = allForProd
		}

		// Issue order follows the configured costing method.
		OrderBatchesForIssue(batches, policy.costingMethod)
		batchByID := make(map[uint]*domain.Batch, len(batches))
		for _, b := range batches {
			batchByID[b.ID] = b
		}
		// Cashier batch picker: draw only from the chosen batch.
		if item.BatchID != nil && *item.BatchID != 0 {
			picked, ok := batchByID[*item.BatchID]
			if !ok {
				var pb domain.Batch
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
					Where("id = ? AND product_id = ?", *item.BatchID, product.ID).First(&pb).Error; err != nil {
					return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, fmt.Errorf("batch %d does not belong to %q", *item.BatchID, product.Name)
				}
				picked = &pb
				batchByID[pb.ID] = picked
			}
			if units.Dec(picked.Quantity).LessThan(baseQtyDec) && !allowOfflineOversell {
				return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, fmt.Errorf(
					"batch %s of %q has only %s left (requested %s)", picked.BatchNumber, product.Name,
					units.Dec(picked.Quantity).String(), baseQtyDec.String())
			}
			batches = []*domain.Batch{picked}
		}

		var takenBatches []domain.OrderItemBatch
		availDec, lineCostDec, shortfallDec, err := s.allocateStockWithPolicy(
			tx, product, batches, deductionLocationID, baseQtyDec, req.CustomerID, userID,
			allowOfflineOversell, req.OfflineTerminalID, req.OfflineOrderRef, &takenBatches,
		)
		if err != nil {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, err
		}
		if shortfallDec.IsPositive() {
			oversellNotes = append(oversellNotes, fmt.Sprintf(
				"%s (%s): requested %s, available %s, shortfall %s",
				product.Name, product.SKU, baseQtyDec.String(), availDec.String(), shortfallDec.String(),
			))
		}

		// COGS comes from the batches actually consumed (their landed cost).
		totalCOGS = totalCOGS.Add(lineCostDec)
		unitCostBaseDec := units.RoundPrice(lineCostDec.Div(baseQtyDec))
		unitCostSellingDec := units.RoundPrice(unitCostBaseDec.Mul(sellingFactorDec))

		// Stamp each drawn batch with its shelf price / MRP.
		batchPricing := priceTakenBatches(takenBatches, batchByID, product, baseQtyDec)

		// Price per SELLING unit: explicit ProductUnit.Price wins, else base price × factor.
		catalogUnitPriceDec := units.EffectivePriceDec(unitPriceOverrideDec, units.Dec(product.SellingPrice), sellingFactorDec)
		priceSource := domain.PriceSourceCatalog
		// Batch pricing: the batches actually handed over set the shelf price.
		// A pack/unit price is scaled by the same batch-to-catalog ratio.
		if policy.batchPricingMode == BatchPricingBatch && batchPricing.UsesBatchPrice {
			if unitPriceOverrideDec.IsPositive() && product.SellingPrice > 0 {
				catalogUnitPriceDec = units.RoundPrice(unitPriceOverrideDec.Mul(batchPricing.WeightedBasePrice).Div(units.Dec(product.SellingPrice)))
			} else {
				catalogUnitPriceDec = units.RoundPrice(batchPricing.WeightedBasePrice.Mul(sellingFactorDec))
			}
			priceSource = domain.PriceSourceBatch
		} else {
			// Catalog mode: record the catalog price on every batch row.
			for i := range takenBatches {
				takenBatches[i].UnitPrice = units.RoundPrice(units.Dec(product.SellingPrice)).InexactFloat64()
			}
		}
		mrpCapDec := decimal.Zero
		if batchPricing.WeightedMRP.IsPositive() {
			mrpCapDec = units.RoundPrice(batchPricing.WeightedMRP.Mul(sellingFactorDec))
		}
		baseUnitPriceDec := catalogUnitPriceDec
		var priceBookID, priceRuleID, customerPriceID *uint
		if s.Pricing != nil && s.Pricing.Enabled {
			pricingCtx := tx.Statement.Context
			if pricingCtx == nil {
				pricingCtx = context.Background()
			}
			txPricing := &PricingService{DB: tx, Enabled: true}
			resolved, err := txPricing.Resolve(pricingCtx, PriceQuery{
				CustomerID:       req.CustomerID,
				Product:          product,
				Quantity:         item.Quantity,
				UnitID:           item.UnitID,
				Factor:           sellingFactorDec.InexactFloat64(),
				CatalogUnitPrice: catalogUnitPriceDec.InexactFloat64(),
				Currency:         policy.currency,
			})
			if err != nil {
				return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, fmt.Errorf("failed to resolve commercial price: %w", err)
			}
			baseUnitPriceDec = units.RoundPrice(units.Dec(resolved.UnitPrice))
			if !(resolved.Source == domain.PriceSourceCatalog && priceSource == domain.PriceSourceBatch) {
				priceSource = resolved.Source
			}
			priceBookID = resolved.PriceBookID
			priceRuleID = resolved.PriceRuleID
			customerPriceID = resolved.CustomerPriceID
		}

		unitPriceDec := baseUnitPriceDec
		discountDec := decimal.Zero
		// A negotiated customer price is the agreed commercial price; catalog
		// promotions must not silently stack on top of a contract.
		if priceSource == domain.PriceSourceCatalog || priceSource == domain.PriceSourceBatch {
			unitPriceDec, discountDec = s.applyPromotion(baseUnitPriceDec, product, qtyDec, sellingFactorDec, activePromotions)
			if discountDec.IsPositive() {
				priceSource = domain.PriceSourcePromotion
			}
		}

		// MRP is a legal ceiling: never charge more than the printed MRP of
		// the batches handed over.
		if policy.enforceMRP && mrpCapDec.IsPositive() && unitPriceDec.GreaterThan(mrpCapDec) {
			discountDec = discountDec.Add(units.RoundMoney(unitPriceDec.Sub(mrpCapDec).Mul(qtyDec)))
			unitPriceDec = mrpCapDec
		}
		if policy.enforceMRP && mrpCapDec.IsPositive() && item.OverrideUnitPrice != nil &&
			units.RoundPrice(*item.OverrideUnitPrice).GreaterThan(mrpCapDec) {
			return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, fmt.Errorf(
				"price %s for %q is above its MRP %s", units.RoundPrice(*item.OverrideUnitPrice).StringFixed(2), product.Name, mrpCapDec.StringFixed(2))
		}

		var overrideReason string
		var overrideBy, approvedBy *uint

		// Per-line negotiated / bargained price override.
		if item.OverrideUnitPrice != nil {
			resolvedBeforeOverride := unitPriceDec
			overrideDec := units.RoundPrice(*item.OverrideUnitPrice)
			approvedUserID, approvalID, err := s.validatePriceOverride(
				tx, userID, req.CustomerID, product, item, overrideDec, resolvedBeforeOverride, unitCostSellingDec, policy, claimedApprovals,
			)
			if err != nil {
				return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, err
			}

			unitPriceDec = overrideDec
			discountDec = decimal.Zero
			priceSource = domain.PriceSourceManualOverride
			priceBookID = nil
			priceRuleID = nil
			customerPriceID = nil
			overrideReason = strings.TrimSpace(item.OverrideReason)
			uid := userID
			overrideBy = &uid
			approvedBy = approvedUserID

			if approvalID != 0 {
				claimedApprovals[approvalID] = struct{}{}
				approvalsUsed = append(approvalsUsed, pendingApprovalUse{ApprovalID: approvalID})
			}

			if item.SaveAsCustomerPrice {
				if req.CustomerID == nil || *req.CustomerID == 0 {
					return decimal.Zero, decimal.Zero, decimal.Zero, nil, nil, nil, nil, nil, fmt.Errorf("a customer must be selected to save a negotiated customer price")
				}
				customerUpserts = append(customerUpserts, customerPriceUpsert{
					CustomerID: *req.CustomerID,
					ProductID:  product.ID,
					UnitID:     unitID,
					Price:      overrideDec,
				})
			}

			overrideAudits = append(overrideAudits, priceOverrideAuditEvent{
				ProductID:         product.ID,
				UnitID:            unitID,
				Quantity:          qtyDec,
				CatalogUnitPrice:  catalogUnitPriceDec,
				ResolvedUnitPrice: resolvedBeforeOverride,
				OverrideUnitPrice: overrideDec,
				UnitCostSelling:   unitCostSellingDec,
				Reason:            overrideReason,
				ApprovedBy:        approvedBy,
				SavedCustomerRate: item.SaveAsCustomerPrice,
			})
		}

		totalDiscountFromPromotions = totalDiscountFromPromotions.Add(discountDec)
		lineTotalDec := units.RoundPrice(unitPriceDec.Mul(qtyDec))
		totalAmount = totalAmount.Add(lineTotalDec)

		lineCostCopy := lineCostDec.Round(4)
		orderItems = append(orderItems, domain.OrderItem{
			ProductID:        item.ProductID,
			Quantity:         qtyDec.InexactFloat64(),
			UnitID:           unitID,
			BaseQuantity:     baseQtyDec.InexactFloat64(),
			LocationID:       deductionLocationID,
			UnitCost:         unitCostBaseDec.InexactFloat64(),
			LineCost:         &lineCostCopy,
			UnitPrice:        unitPriceDec.InexactFloat64(),
			TotalPrice:       lineTotalDec.InexactFloat64(),
			CatalogUnitPrice: catalogUnitPriceDec.InexactFloat64(),
			PriceSource:      priceSource,
			PriceBookID:      priceBookID,
			PriceRuleID:      priceRuleID,
			CustomerPriceID:  customerPriceID,
			OverrideReason:   overrideReason,
			OverrideBy:       overrideBy,
			ApprovedBy:       approvedBy,
			Batches:          takenBatches,
			SerialNumbers:    strings.Join(cleanSerials(item.SerialNumbers), ","),
		})
	}

	return totalAmount, totalDiscountFromPromotions, totalCOGS.Round(4), orderItems, overrideAudits, customerUpserts, approvalsUsed, oversellNotes, nil
}

func approvalUnitMatches(approvalUnitID, itemUnitID, productBaseUnitID *uint) bool {
	if sameUnit(approvalUnitID, itemUnitID) {
		return true
	}
	if productBaseUnitID == nil {
		return false
	}
	// Treat nil unit and explicit base unit as equivalent.
	if approvalUnitID == nil && itemUnitID != nil && *itemUnitID == *productBaseUnitID {
		return true
	}
	if itemUnitID == nil && approvalUnitID != nil && *approvalUnitID == *productBaseUnitID {
		return true
	}
	return false
}

// validatePriceOverride enforces per-line bargaining policies: enabled flag,
// non-negative price, reason requirement, cashier discount cap, cost/margin
// floor, and manager approval / below-cost permission.
func (s *SalesService) validatePriceOverride(
	tx *gorm.DB,
	userID uint,
	customerID *uint,
	product domain.Product,
	item requests.CheckoutItem,
	overrideDec decimal.Decimal,
	resolvedPriceDec decimal.Decimal,
	unitCostSellingDec decimal.Decimal,
	policy checkoutPolicy,
	claimedApprovals map[uint]struct{},
) (*uint, uint, error) {
	if !policy.priceOverrideEnabled {
		return nil, 0, fmt.Errorf("per-line price overrides are disabled by policy")
	}
	if overrideDec.IsNegative() {
		return nil, 0, fmt.Errorf("override unit price for %q must be non-negative", product.Name)
	}
	if policy.priceOverrideReqReason && strings.TrimSpace(item.OverrideReason) == "" {
		return nil, 0, fmt.Errorf("a reason is required for overriding the price of %q", product.Name)
	}

	maxDiscountPct := policy.priceOverrideMaxDiscPct
	minMarginPct := policy.priceOverrideMinMargin
	allowBelowCost := policy.priceOverrideAllowBelow

	belowCost := unitCostSellingDec.IsPositive() && overrideDec.LessThan(unitCostSellingDec)
	if belowCost && !allowBelowCost {
		return nil, 0, fmt.Errorf(
			"override price %s for %q is below landed unit cost %s (below-cost sales are disabled by policy)",
			overrideDec.StringFixed(2), product.Name, unitCostSellingDec.StringFixed(2),
		)
	}

	minMarginFloor := unitCostSellingDec
	if unitCostSellingDec.IsPositive() && minMarginPct.IsPositive() {
		if minMarginPct.LessThan(hundredDec) {
			denom := decimal.NewFromInt(1).Sub(minMarginPct.Div(hundredDec))
			minMarginFloor = units.RoundPrice(unitCostSellingDec.Div(denom))
		} else {
			minMarginFloor = resolvedPriceDec
		}
	}
	belowMarginFloor := unitCostSellingDec.IsPositive() && overrideDec.LessThan(minMarginFloor)

	exceedsDiscountCap := false
	actualDiscountPct := decimal.Zero
	if resolvedPriceDec.IsPositive() && overrideDec.LessThan(resolvedPriceDec) {
		actualDiscountPct = resolvedPriceDec.Sub(overrideDec).Div(resolvedPriceDec).Mul(hundredDec)
		if actualDiscountPct.GreaterThan(maxDiscountPct) {
			exceedsDiscountCap = true
		}
	}

	if !belowCost && !belowMarginFloor && !exceedsDiscountCap {
		return nil, 0, nil
	}

	// Floor/cap breached: authorize via manager permission or single-use approval code.
	if s.userHasPermission(tx, userID, "pos.price_override_below_cost") {
		approver := userID
		return &approver, 0, nil
	}

	code := strings.ToUpper(strings.TrimSpace(item.OverrideApprovalCode))
	if code != "" {
		var approval domain.PriceOverrideApproval
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("code = ?", code).First(&approval).Error; err != nil {
			return nil, 0, fmt.Errorf("invalid manager override approval code for %q", product.Name)
		}
		if approval.UsedAt != nil {
			return nil, 0, fmt.Errorf("manager override approval code %s has already been used", code)
		}
		if _, alreadyClaimed := claimedApprovals[approval.ID]; alreadyClaimed {
			return nil, 0, fmt.Errorf("manager override approval code %s has already been used", code)
		}
		if time.Now().After(approval.ExpiresAt) {
			return nil, 0, fmt.Errorf("manager override approval code %s has expired", code)
		}
		if approval.ProductID != product.ID || !approvalUnitMatches(approval.UnitID, item.UnitID, product.BaseUnitID) {
			return nil, 0, fmt.Errorf("manager override approval code %s does not match product/unit", code)
		}
		if approval.CustomerID != nil && *approval.CustomerID != 0 {
			if customerID == nil || *customerID != *approval.CustomerID {
				return nil, 0, fmt.Errorf("manager override approval code %s is restricted to a different customer", code)
			}
		}
		if overrideDec.LessThan(units.Dec(approval.ApprovedUnitPrice)) {
			return nil, 0, fmt.Errorf(
				"override price %s is lower than manager-approved floor %s",
				overrideDec.StringFixed(2), units.Dec(approval.ApprovedUnitPrice).StringFixed(2),
			)
		}
		if !s.userHasPermission(tx, approval.ApproverID, "pos.price_override_below_cost") {
			return nil, 0, fmt.Errorf("approval issuer no longer holds manager override permission")
		}
		approver := approval.ApproverID
		return &approver, approval.ID, nil
	}

	if belowCost {
		return nil, 0, fmt.Errorf(
			"override price %s for %q is below unit cost %s; manager approval required",
			overrideDec.StringFixed(2), product.Name, unitCostSellingDec.StringFixed(2),
		)
	}
	if belowMarginFloor {
		return nil, 0, fmt.Errorf(
			"override price %s for %q breaches minimum margin floor %s (%s%%); manager approval required",
			overrideDec.StringFixed(2), product.Name, minMarginFloor.StringFixed(2), minMarginPct.StringFixed(2),
		)
	}
	return nil, 0, fmt.Errorf(
		"override discount %s%% for %q exceeds cashier maximum %s%%; manager approval required",
		actualDiscountPct.StringFixed(2), product.Name, maxDiscountPct.StringFixed(2),
	)
}

// computeOrderTaxes calculates per-line exclusive/inclusive taxes using each
// product's active TaxClass when assigned, or falls back uniformly to globalTaxRatePct.
func (s *SalesService) computeOrderTaxes(
	products map[uint]domain.Product,
	orderItems []domain.OrderItem,
	subtotalDec decimal.Decimal,
	manualDiscountDec decimal.Decimal,
	globalTaxRatePct decimal.Decimal,
) (discountedSubtotalDec, taxAmountDec, postTaxTotalDec decimal.Decimal) {
	if len(orderItems) == 0 {
		discountedSubtotalDec = units.RoundMoney(subtotalDec.Sub(manualDiscountDec))
		postTaxTotalDec, taxAmountDec = applyTaxRate(discountedSubtotalDec, globalTaxRatePct)
		return discountedSubtotalDec, taxAmountDec, postTaxTotalDec
	}

	hasProductTaxClass := false
	for _, it := range orderItems {
		if p, ok := products[it.ProductID]; ok && p.TaxClass != nil && p.TaxClass.IsActive {
			hasProductTaxClass = true
			break
		}
	}

	if !hasProductTaxClass {
		discountedSubtotalDec = units.RoundMoney(subtotalDec.Sub(manualDiscountDec))
		postTaxTotalDec, taxAmountDec = applyTaxRate(discountedSubtotalDec, globalTaxRatePct)
		remainingTax := taxAmountDec
		baseSum := discountedSubtotalDec
		for i := range orderItems {
			lineAmt := units.Dec(orderItems[i].TotalPrice)
			lineShare := lineAmt
			if subtotalDec.IsPositive() && manualDiscountDec.IsPositive() {
				lineDisc := units.RoundMoney(manualDiscountDec.Mul(lineAmt).Div(subtotalDec))
				lineShare = lineAmt.Sub(lineDisc)
			}
			var lineTax decimal.Decimal
			if i == len(orderItems)-1 {
				lineTax = remainingTax
			} else if baseSum.IsPositive() {
				lineTax = units.RoundMoney(taxAmountDec.Mul(lineShare).Div(baseSum))
				if lineTax.GreaterThan(remainingTax) {
					lineTax = remainingTax
				}
			}
			remainingTax = remainingTax.Sub(lineTax)
			orderItems[i].TaxRate = globalTaxRatePct.Round(4).InexactFloat64()
			orderItems[i].TaxAmount = lineTax.Round(4).InexactFloat64()
			orderItems[i].TaxInclusive = false
		}
		return discountedSubtotalDec, taxAmountDec, postTaxTotalDec
	}

	// Prorate manual discount proportionally across lines so last line carries
	// any rounding remainder and sum(lineDisc) == manualDiscountDec.
	remainingDisc := manualDiscountDec
	for i := range orderItems {
		lineAmt := units.RoundMoney(units.Dec(orderItems[i].TotalPrice))
		lineDisc := decimal.Zero
		if manualDiscountDec.IsPositive() && subtotalDec.IsPositive() {
			if i == len(orderItems)-1 {
				lineDisc = remainingDisc
			} else {
				lineDisc = units.RoundMoney(manualDiscountDec.Mul(lineAmt).Div(subtotalDec))
				if lineDisc.GreaterThan(remainingDisc) {
					lineDisc = remainingDisc
				}
			}
			remainingDisc = remainingDisc.Sub(lineDisc)
		}
		netAfterDisc := lineAmt.Sub(lineDisc)
		if netAfterDisc.IsNegative() {
			netAfterDisc = decimal.Zero
		}

		rate := globalTaxRatePct
		inclusive := false
		var tcID *uint
		if p, ok := products[orderItems[i].ProductID]; ok && p.TaxClass != nil && p.TaxClass.IsActive {
			rate = units.Dec(p.TaxClass.Rate)
			inclusive = p.TaxClass.IsInclusive
			idCopy := p.TaxClass.ID
			tcID = &idCopy
		}

		var lineNetSub, lineTax decimal.Decimal
		if !rate.IsPositive() {
			lineNetSub = netAfterDisc
			lineTax = decimal.Zero
		} else if inclusive {
			divisor := decimal.NewFromInt(1).Add(rate.Div(hundredDec))
			lineNetSub = units.RoundMoney(netAfterDisc.Div(divisor))
			lineTax = units.RoundMoney(netAfterDisc.Sub(lineNetSub))
		} else {
			lineNetSub = netAfterDisc
			lineTax = units.RoundMoney(netAfterDisc.Mul(rate).Div(hundredDec))
		}

		orderItems[i].TaxClassID = tcID
		orderItems[i].TaxRate = rate.Round(4).InexactFloat64()
		orderItems[i].TaxAmount = lineTax.Round(4).InexactFloat64()
		orderItems[i].TaxInclusive = inclusive

		discountedSubtotalDec = discountedSubtotalDec.Add(lineNetSub)
		taxAmountDec = taxAmountDec.Add(lineTax)
	}

	discountedSubtotalDec = units.RoundMoney(discountedSubtotalDec)
	taxAmountDec = units.RoundMoney(taxAmountDec)
	postTaxTotalDec = units.RoundMoney(discountedSubtotalDec.Add(taxAmountDec))
	return discountedSubtotalDec, taxAmountDec, postTaxTotalDec
}

// normalizedCheckoutTenders holds validated tender legs for single or split checkout.
type normalizedCheckoutTenders struct {
	OrderPaymentMethod string
	Legs               []TenderLeg
	References         []string
	CashTotal          decimal.Decimal
	CreditTotal        decimal.Decimal
	AdvanceTotal       decimal.Decimal
}

func normalizeCheckoutPayments(req requests.CheckoutRequest, finalTotalDec decimal.Decimal) (normalizedCheckoutTenders, error) {
	var out normalizedCheckoutTenders
	if len(req.Payments) > 0 {
		paidSum := decimal.Zero
		for _, p := range req.Payments {
			amt := units.RoundMoney(p.Amount)
			if !amt.IsPositive() {
				return out, fmt.Errorf("each payment leg must have a positive amount")
			}
			method := strings.ToLower(strings.TrimSpace(p.Method))
			switch method {
			case "cash", "card", "bkash", "bank", "credit", "advance":
			default:
				return out, fmt.Errorf("unsupported payment method %q", p.Method)
			}
			out.Legs = append(out.Legs, TenderLeg{Method: method, Amount: amt})
			out.References = append(out.References, strings.TrimSpace(p.Reference))
			paidSum = paidSum.Add(amt)
			switch method {
			case "cash":
				out.CashTotal = out.CashTotal.Add(amt)
			case "credit":
				out.CreditTotal = out.CreditTotal.Add(amt)
			case "advance":
				out.AdvanceTotal = out.AdvanceTotal.Add(amt)
			}
		}
		paidSum = units.RoundMoney(paidSum)
		if !paidSum.Equal(finalTotalDec) {
			return out, fmt.Errorf("split payment total %s does not match order total %s", paidSum.StringFixed(2), finalTotalDec.StringFixed(2))
		}
		if len(out.Legs) == 1 && req.PaymentMethod != "split" {
			out.OrderPaymentMethod = out.Legs[0].Method
		} else {
			out.OrderPaymentMethod = "split"
		}
	} else {
		method := strings.ToLower(strings.TrimSpace(req.PaymentMethod))
		if method == "" || method == "split" {
			return out, fmt.Errorf("paymentMethod is required when payments array is omitted")
		}
		out.OrderPaymentMethod = method
		if finalTotalDec.IsPositive() {
			out.Legs = []TenderLeg{{Method: method, Amount: finalTotalDec}}
			out.References = []string{""}
			switch method {
			case "cash":
				out.CashTotal = finalTotalDec
			case "credit":
				out.CreditTotal = finalTotalDec
			case "advance":
				out.AdvanceTotal = finalTotalDec
			}
		}
	}

	if (out.CreditTotal.IsPositive() || out.AdvanceTotal.IsPositive()) && (req.CustomerID == nil || *req.CustomerID == 0) {
		return out, fmt.Errorf("credit and customer advance sales require a customer")
	}
	return out, nil
}

func (s *SalesService) createOrderAndTransaction(
	tx *gorm.DB,
	req requests.CheckoutRequest,
	policy checkoutPolicy,
	userID uint,
	subtotalDec decimal.Decimal,
	discountedSubtotalDec decimal.Decimal,
	taxAmountDec decimal.Decimal,
	loyaltyDiscountDec decimal.Decimal,
	promoDiscountDec decimal.Decimal,
	manualDiscountDec decimal.Decimal,
	pointsRedeemed int,
	cogsDec decimal.Decimal,
	orderItems []domain.OrderItem,
	overrideAudits []priceOverrideAuditEvent,
	customerUpserts []customerPriceUpsert,
	approvalsUsed []pendingApprovalUse,
	idempotencyKey string,
	idempotencyHash string,
	oversellNotes []string,
) (*domain.Order, error) {
	orderNumber := fmt.Sprintf("ORD-%d-%d", time.Now().UnixNano(), userID)
	finalTotalDec := units.RoundMoney(discountedSubtotalDec.Add(taxAmountDec).Sub(loyaltyDiscountDec))
	if finalTotalDec.IsNegative() {
		finalTotalDec = decimal.Zero
	}
	totalDiscountAllDec := units.RoundMoney(loyaltyDiscountDec.Add(promoDiscountDec).Add(manualDiscountDec))

	tenders, err := normalizeCheckoutPayments(req, finalTotalDec)
	if err != nil {
		return nil, err
	}

	// Lock customer and verify advance balance before creating records when
	// redeeming 2200 Customer Advances at POS.
	if tenders.AdvanceTotal.IsPositive() {
		var cust domain.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&cust, *req.CustomerID).Error; err != nil {
			return nil, fmt.Errorf("customer not found for advance redemption: %w", err)
		}
		availAdv, err := AvailableCustomerAdvanceTx(tx, *req.CustomerID)
		if err != nil {
			return nil, err
		}
		if tenders.AdvanceTotal.GreaterThan(availAdv) {
			return nil, fmt.Errorf("insufficient customer advance credit (available: %s, requested: %s)", availAdv.StringFixed(2), tenders.AdvanceTotal.StringFixed(2))
		}
	}

	fullCredit := tenders.CreditTotal.IsPositive() && tenders.CreditTotal.Equal(finalTotalDec)
	// A pure credit (unpaid) sale stays PENDING until paid; cash/split/advance complete now.
	status := "COMPLETED"
	if fullCredit {
		status = "PENDING"
	}
	var idempotency *string
	if idempotencyKey != "" {
		idempotency = &idempotencyKey
	}
	orderDate := time.Now()
	if req.OfflineOccurredAt != nil && !req.OfflineOccurredAt.IsZero() && req.OfflineOccurredAt.Before(orderDate.Add(5*time.Minute)) {
		orderDate = *req.OfflineOccurredAt
	}
	order := domain.Order{
		OrderNumber:          orderNumber,
		UserID:               userID,
		IdempotencyKey:       idempotency,
		IdempotencyHash:      idempotencyHash,
		OfflineTerminalID:    strings.TrimSpace(req.OfflineTerminalID),
		OfflineOrderRef:      strings.TrimSpace(req.OfflineOrderRef),
		StockOversold:        len(oversellNotes) > 0,
		ReconciliationNotes:  strings.Join(oversellNotes, "; "),
		CustomerID:           req.CustomerID,
		Subtotal:             discountedSubtotalDec.InexactFloat64(),
		TaxAmount:            taxAmountDec.InexactFloat64(),
		TotalAmount:          finalTotalDec.InexactFloat64(),
		Status:               status,
		PaymentMethod:        tenders.OrderPaymentMethod,
		OrderDate:            orderDate,
		PointsRedeemed:       pointsRedeemed,
		DiscountAmount:       totalDiscountAllDec.InexactFloat64(),
		ManualDiscountType:   req.ManualDiscountType,
		ManualDiscountValue:  req.ManualDiscountValue,
		ManualDiscountAmount: manualDiscountDec.InexactFloat64(),
		ManualDiscountReason: req.ManualDiscountReason,
		ManualDiscountBy:     userID,
	}

	if err := tx.Create(&order).Error; err != nil {
		return nil, fmt.Errorf("failed to create order record: %w", err)
	}

	for i := range orderItems {
		orderItems[i].OrderID = order.ID
	}
	if err := tx.Create(&orderItems).Error; err != nil {
		return nil, fmt.Errorf("failed to create order items: %w", err)
	}
	if err := saveOrderItemBatches(tx, orderItems); err != nil {
		return nil, err
	}
	if err := s.issueWarrantiesAndSerials(tx, &order, orderItems, req, policy); err != nil {
		return nil, err
	}
	order.OrderItems = orderItems

	if len(tenders.Legs) > 0 && tx.Migrator().HasTable(&domain.OrderPayment{}) {
		paymentRows := make([]domain.OrderPayment, 0, len(tenders.Legs))
		for i, leg := range tenders.Legs {
			var ref string
			if i < len(tenders.References) {
				ref = tenders.References[i]
			}
			paymentRows = append(paymentRows, domain.OrderPayment{
				OrderID:   order.ID,
				Method:    leg.Method,
				Amount:    leg.Amount.Round(4),
				Reference: ref,
			})
		}
		if err := tx.Create(&paymentRows).Error; err != nil {
			return nil, fmt.Errorf("failed to create order payment legs: %w", err)
		}
		order.Payments = paymentRows
	}

	// Mark any single-use manager override approvals as consumed by this order.
	if len(approvalsUsed) > 0 {
		now := time.Now()
		for _, used := range approvalsUsed {
			res := tx.Model(&domain.PriceOverrideApproval{}).
				Where("id = ? AND used_at IS NULL", used.ApprovalID).
				Updates(map[string]interface{}{"used_at": now, "used_by_order_id": order.ID})
			if res.Error != nil {
				return nil, fmt.Errorf("failed to consume manager override approval: %w", res.Error)
			}
			if res.RowsAffected != 1 {
				return nil, fmt.Errorf("manager override approval has already been used")
			}
		}
	}

	// Persist negotiated prices as customer-specific default rates when requested.
	for _, up := range customerUpserts {
		if err := s.saveNegotiatedCustomerPrice(tx, up, userID, orderNumber); err != nil {
			return nil, err
		}
	}

	saletransaction := domain.Transaction{
		OrderID:              orderNumber,
		Amount:               units.ToCents(finalTotalDec),
		Currency:             policy.currency,
		PaymentMethod:        tenders.OrderPaymentMethod,
		Status:               status,
		GatewayTransactionID: fmt.Sprintf("GW-%d", time.Now().UnixNano()),
	}

	if err := tx.Create(&saletransaction).Error; err != nil {
		return nil, fmt.Errorf("failed to record transaction: %w", err)
	}

	// Only cash tender legs feed the cashier's open drawer so closing
	// reconciles against actual physical cash collected.
	if tenders.CashTotal.IsPositive() {
		var drawer domain.CashDrawerSession
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ? AND status = ?", userID, "OPEN").
			Order("start_time DESC").First(&drawer).Error; err == nil {
			newSales := units.RoundMoney(units.Dec(drawer.TotalSales).Add(tenders.CashTotal))
			newSystem := units.RoundMoney(
				units.Dec(drawer.StartingCash).
					Add(newSales).
					Sub(units.Dec(drawer.TotalRefunds)).
					Sub(units.Dec(drawer.TotalDrops)),
			)
			drawer.TotalSales = newSales.InexactFloat64()
			drawer.SystemCash = newSystem.InexactFloat64()
			if err := tx.Save(&drawer).Error; err != nil {
				return nil, fmt.Errorf("failed to update cash drawer: %w", err)
			}
		}
	}

	// Post the double-entry ledger entry using exact decimal tender legs.
	ledger := NewLedgerService(s.DB)
	entry, err := ledger.PostSaleWithTenders(
		tx, &order,
		discountedSubtotalDec, taxAmountDec, finalTotalDec,
		cogsDec, manualDiscountDec, loyaltyDiscountDec,
		tenders.Legs, userID,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to post sale to ledger: %w", err)
	}

	// Record advance redemption allocation when 2200 Customer Advances was redeemed.
	if tenders.AdvanceTotal.IsPositive() && tx.Migrator().HasTable(&domain.CustomerAdvanceApplication{}) {
		var jeID *uint
		if entry != nil {
			jeID = &entry.ID
		}
		orderIDCopy := order.ID
		appRec := domain.CustomerAdvanceApplication{
			CustomerID:     *req.CustomerID,
			OrderID:        &orderIDCopy,
			Amount:         tenders.AdvanceTotal.Round(4),
			AppliedBy:      userID,
			JournalEntryID: jeID,
			Notes:          fmt.Sprintf("Redeemed on order %s", order.OrderNumber),
		}
		if err := tx.Create(&appRec).Error; err != nil {
			return nil, fmt.Errorf("failed to record customer advance redemption: %w", err)
		}
	}

	// For any unpaid (credit) tender portion, record the exact amount the customer owes.
	if tenders.CreditTotal.IsPositive() {
		var journalID uint
		if entry != nil {
			journalID = entry.ID
		}
		ar := domain.AccountsReceivable{
			CustomerID:     *req.CustomerID,
			OrderID:        order.ID,
			Amount:         tenders.CreditTotal.Round(4),
			PaidAmount:     decimal.Zero,
			CreditedAmount: decimal.Zero,
			Status:         "UNPAID",
			DueDate:        req.DueDate,
			JournalEntryID: journalID,
		}
		if err := tx.Create(&ar).Error; err != nil {
			return nil, fmt.Errorf("failed to create accounts receivable: %w", err)
		}
	}

	// Audit EVERY per-line price override, EVERY manual discount, and significant promo/loyalty discounts.
	for _, ev := range overrideAudits {
		s.emitPriceOverrideAudit(tx, orderNumber, userID, ev)
	}
	if manualDiscountDec.IsPositive() {
		s.emitManualDiscountAudit(tx, orderNumber, userID, req, manualDiscountDec, subtotalDec)
	}
	s.emitDiscountAuditIfSignificant(tx, orderNumber, userID, subtotalDec, loyaltyDiscountDec, promoDiscountDec)

	return &order, nil
}

func (s *SalesService) saveNegotiatedCustomerPrice(tx *gorm.DB, up customerPriceUpsert, userID uint, orderNumber string) error {
	// Use MinQuantity=0 so negotiated customer rates apply to fractional
	// quantities (< 1, e.g. 0.5 m of wire) as well as whole quantities.
	q := tx.Where("customer_id = ? AND product_id = ? AND min_quantity IN ? AND max_quantity IS NULL AND is_active = ?", up.CustomerID, up.ProductID, []float64{0, 1}, true)
	if up.UnitID == nil {
		q = q.Where("unit_id IS NULL")
	} else {
		q = q.Where("unit_id = ?", *up.UnitID)
	}
	var existing domain.CustomerPrice
	err := q.Order("min_quantity ASC, id ASC").First(&existing).Error
	if err == nil {
		if err := tx.Model(&existing).Updates(map[string]interface{}{
			"min_quantity": 0,
			"max_quantity": nil,
			"price":        up.Price.InexactFloat64(),
			"created_by":   userID,
		}).Error; err != nil {
			return fmt.Errorf("failed to update customer price: %w", err)
		}
	} else if errors.Is(err, gorm.ErrRecordNotFound) {
		cp := domain.CustomerPrice{
			CustomerID:  up.CustomerID,
			ProductID:   up.ProductID,
			UnitID:      up.UnitID,
			MinQuantity: 0,
			Price:       up.Price.InexactFloat64(),
			Priority:    10,
			IsActive:    true,
			CreatedBy:   userID,
		}
		if err := tx.Create(&cp).Error; err != nil {
			return fmt.Errorf("failed to save customer price: %w", err)
		}
		if err := tx.Model(&cp).Update("min_quantity", 0).Error; err != nil {
			return fmt.Errorf("failed to set fractional customer price tier: %w", err)
		}
	} else {
		return fmt.Errorf("failed to query existing customer price: %w", err)
	}

	changes, _ := json.Marshal(map[string]interface{}{
		"order_number": orderNumber,
		"customer_id":  up.CustomerID,
		"product_id":   up.ProductID,
		"unit_id":      up.UnitID,
		"price":        up.Price.InexactFloat64(),
	})
	_ = repository.WriteAudit(tx.Statement.Context, tx, &domain.AuditLog{
		Action:    "CUSTOMER_PRICE_SAVED_FROM_POS",
		Entity:    "CustomerPrice",
		EntityID:  fmt.Sprintf("%d:%d", up.CustomerID, up.ProductID),
		UserID:    userID,
		Changes:   string(changes),
		Timestamp: time.Now(),
	})
	return nil
}

func (s *SalesService) emitPriceOverrideAudit(
	tx *gorm.DB,
	orderNumber string,
	userID uint,
	ev priceOverrideAuditEvent,
) {
	marginPct := decimal.Zero
	if ev.OverrideUnitPrice.IsPositive() && ev.UnitCostSelling.IsPositive() {
		marginPct = ev.OverrideUnitPrice.Sub(ev.UnitCostSelling).Div(ev.OverrideUnitPrice).Mul(hundredDec).Round(2)
	}
	changes, err := json.Marshal(map[string]interface{}{
		"product_id":                ev.ProductID,
		"unit_id":                   ev.UnitID,
		"quantity":                  ev.Quantity.InexactFloat64(),
		"catalog_unit_price":        ev.CatalogUnitPrice.InexactFloat64(),
		"resolved_unit_price":       ev.ResolvedUnitPrice.InexactFloat64(),
		"override_unit_price":       ev.OverrideUnitPrice.InexactFloat64(),
		"unit_cost_per_selling_uom": ev.UnitCostSelling.InexactFloat64(),
		"margin_pct":                marginPct.InexactFloat64(),
		"reason":                    ev.Reason,
		"approved_by":               ev.ApprovedBy,
		"saved_as_customer_price":   ev.SavedCustomerRate,
	})
	if err != nil {
		changes = []byte(`{}`)
	}
	entry := &domain.AuditLog{
		Action:    "PRICE_OVERRIDE",
		Entity:    "OrderItem",
		EntityID:  orderNumber,
		UserID:    userID,
		Changes:   string(changes),
		Timestamp: time.Now(),
	}
	_ = repository.WriteAudit(tx.Statement.Context, tx, entry)
}

// emitManualDiscountAudit records every employee-applied manual discount for
// accountability and review.
func (s *SalesService) emitManualDiscountAudit(
	tx *gorm.DB,
	orderNumber string,
	userID uint,
	req requests.CheckoutRequest,
	amount decimal.Decimal,
	subtotal decimal.Decimal,
) {
	pct := decimal.Zero
	if subtotal.IsPositive() {
		pct = amount.Div(subtotal).Mul(hundredDec)
	}
	changes, err := json.Marshal(map[string]interface{}{
		"type":           req.ManualDiscountType,
		"value":          req.ManualDiscountValue,
		"amount":         units.RoundMoney(amount).InexactFloat64(),
		"discount_pct":   units.RoundMoney(pct).InexactFloat64(),
		"reason":         req.ManualDiscountReason,
		"applied_by":     userID,
		"order_subtotal": units.RoundMoney(subtotal).InexactFloat64(),
	})
	if err != nil {
		changes = []byte(`{}`)
	}
	entry := &domain.AuditLog{
		Action:    "MANUAL_DISCOUNT",
		Entity:    "Order",
		EntityID:  orderNumber,
		UserID:    userID,
		Changes:   string(changes),
		Timestamp: time.Now(),
	}
	_ = repository.WriteAudit(tx.Statement.Context, tx, entry)
}

func (s *SalesService) emitDiscountAuditIfSignificant(
	tx *gorm.DB,
	orderNumber string,
	userID uint,
	subtotalAfterPromo decimal.Decimal,
	loyaltyDiscount decimal.Decimal,
	promotionDiscount decimal.Decimal,
) {
	preDiscountSubtotal := subtotalAfterPromo.Add(promotionDiscount)
	if !preDiscountSubtotal.IsPositive() {
		return
	}
	totalDiscount := loyaltyDiscount.Add(promotionDiscount)
	discountPct := totalDiscount.Div(preDiscountSubtotal).Mul(hundredDec)
	if discountPct.LessThan(decimal.NewFromFloat(discountAuditThresholdPct)) {
		return
	}

	changes, err := json.Marshal(map[string]float64{
		"subtotal":           units.RoundMoney(preDiscountSubtotal).InexactFloat64(),
		"total_discount":     units.RoundMoney(totalDiscount).InexactFloat64(),
		"discount_pct":       units.RoundMoney(discountPct).InexactFloat64(),
		"promotion_discount": units.RoundMoney(promotionDiscount).InexactFloat64(),
		"loyalty_discount":   units.RoundMoney(loyaltyDiscount).InexactFloat64(),
	})
	if err != nil {
		changes = []byte(`{}`)
	}

	entry := &domain.AuditLog{
		Action:    "DISCOUNT",
		Entity:    "Order",
		EntityID:  orderNumber,
		UserID:    userID,
		Changes:   string(changes),
		Timestamp: time.Now(),
	}
	_ = repository.WriteAudit(tx.Statement.Context, tx, entry)
}

// saveOrderItemBatches records which batches each sold line came from.
func saveOrderItemBatches(tx *gorm.DB, items []domain.OrderItem) error {
	var rows []domain.OrderItemBatch
	for _, it := range items {
		for _, b := range it.Batches {
			b.OrderItemID = it.ID
			rows = append(rows, b)
		}
	}
	if len(rows) == 0 || !tx.Migrator().HasTable(&domain.OrderItemBatch{}) {
		return nil
	}
	if err := tx.Create(&rows).Error; err != nil {
		return fmt.Errorf("failed to record sold batches: %w", err)
	}
	return nil
}
