package services

import (
	"context"
	"strings"
	"time"

	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/units"
)

// PricingService resolves the commercial unit price for a product, customer,
// quantity, and selling unit. It never replaces catalog pricing: when disabled,
// when there is no customer, or when no rule matches, the catalog price is
// returned unchanged.
type PricingService struct {
	DB      *gorm.DB
	Enabled bool
}

type PriceQuery struct {
	CustomerID       *uint
	Product          domain.Product
	Quantity         float64
	UnitID           *uint
	Factor           float64
	CatalogUnitPrice float64
	Currency         string
	At               time.Time
}

type PriceResolution struct {
	UnitPrice        float64
	CatalogUnitPrice float64
	Source           string
	PriceBookID      *uint
	PriceRuleID      *uint
	CustomerPriceID  *uint
	Label            string
}

type priceCandidate struct {
	unitPrice       float64
	source          string
	priceBookID     *uint
	priceRuleID     *uint
	customerPriceID *uint
	label           string
	specificity     int
	unitSpecific    int
	minQuantity     float64
	priority        int
	bookPriority    int
	id              uint
}

func NewPricingService(db *gorm.DB, enabled bool) *PricingService {
	return &PricingService{DB: db, Enabled: enabled}
}

// Resolve returns the effective selling-unit price. Rules are scoped by
// customer, target specificity (product > subcategory > category), exact unit,
// quantity tier, rule priority, and price-book priority.
//
// Multi-UOM guarantees:
//   - Unit-agnostic rules (UnitID == nil) evaluate quantity tiers against the
//     base-stock quantity (Quantity * Factor) and scale unit price by Factor,
//     so buying 1 Coil (100 m) properly triggers a 50+ m bulk tier.
//   - Rules targeting Product.BaseUnitID match both explicit BaseUnitID and
//     nil/omitted requested UnitID identically.
//   - Direct customer prices beat price-book rules at the same or lower tier,
//     while a deeper volume tier in an assigned price book that yields a lower
//     unit price is still honored so a 1-unit negotiated rate never traps a
//     buyer out of bulk wholesale breaks.
func (s *PricingService) Resolve(ctx context.Context, q PriceQuery) (*PriceResolution, error) {
	factor := q.Factor
	if factor <= 0 {
		factor = 1
	}
	catalog := &PriceResolution{
		UnitPrice:        roundPrice(q.CatalogUnitPrice),
		CatalogUnitPrice: roundPrice(q.CatalogUnitPrice),
		Source:           domain.PriceSourceCatalog,
		Label:            "Catalog",
	}
	if s == nil || !s.Enabled || s.DB == nil || q.CustomerID == nil {
		return catalog, nil
	}
	if q.At.IsZero() {
		q.At = time.Now()
	}
	if q.Quantity <= 0 {
		return catalog, nil
	}
	currency := strings.ToUpper(strings.TrimSpace(q.Currency))
	if currency == "" {
		currency = "USD"
	}

	var direct []domain.CustomerPrice
	if err := s.DB.WithContext(ctx).
		Where("customer_id = ? AND product_id = ? AND is_active = ?", *q.CustomerID, q.Product.ID, true).
		Find(&direct).Error; err != nil {
		return nil, err
	}
	var bestDirect *priceCandidate
	for i := range direct {
		c := s.directCandidate(&direct[i], q, factor)
		if c == nil {
			continue
		}
		if betterPriceCandidate(c, bestDirect) {
			bestDirect = c
		}
	}

	var assignments []domain.CustomerPriceBook
	if err := s.DB.WithContext(ctx).
		Preload("PriceBook").
		Where("customer_id = ? AND is_active = ?", *q.CustomerID, true).
		Find(&assignments).Error; err != nil {
		return nil, err
	}
	var bestBook *priceCandidate
	for i := range assignments {
		assignment := &assignments[i]
		book := assignment.PriceBook
		if book.ID == 0 || !book.IsActive || !timeInWindow(q.At, book.ValidFrom, book.ValidTo) || !timeInWindow(q.At, assignment.ValidFrom, assignment.ValidTo) {
			continue
		}
		bookCurrency := strings.ToUpper(strings.TrimSpace(book.Currency))
		if bookCurrency != "" && bookCurrency != currency {
			continue
		}

		var rules []domain.PriceRule
		if err := s.DB.WithContext(ctx).
			Where("price_book_id = ? AND is_active = ?", book.ID, true).
			Find(&rules).Error; err != nil {
			return nil, err
		}
		for j := range rules {
			c := s.ruleCandidate(&rules[j], book, assignment.Priority, q, factor)
			if c == nil {
				continue
			}
			if betterPriceCandidate(c, bestBook) {
				bestBook = c
			}
		}
	}

	if bestDirect != nil {
		// Allow a deeper volume tier in an assigned price book to win when it
		// offers a strictly better unit price than a lower-tier direct rate.
		if bestBook != nil && bestBook.minQuantity > bestDirect.minQuantity && bestBook.unitPrice < bestDirect.unitPrice {
			return resolutionFromCandidate(bestBook, q.CatalogUnitPrice), nil
		}
		return resolutionFromCandidate(bestDirect, q.CatalogUnitPrice), nil
	}
	if bestBook != nil {
		return resolutionFromCandidate(bestBook, q.CatalogUnitPrice), nil
	}
	return catalog, nil
}

func (s *PricingService) directCandidate(price *domain.CustomerPrice, q PriceQuery, factor float64) *priceCandidate {
	if price == nil || price.Price < 0 || !timeInWindow(q.At, price.ValidFrom, price.ValidTo) {
		return nil
	}
	tierQty := effectiveTierQuantity(q.Quantity, price.UnitID, factor)
	if !quantityInTier(tierQty, price.MinQuantity, price.MaxQuantity) {
		return nil
	}
	unitPrice, ok := unitPriceFor(price.Price, price.UnitID, q.UnitID, q.Product.BaseUnitID, factor)
	if !ok {
		return nil
	}
	return &priceCandidate{
		unitPrice:       unitPrice,
		source:          domain.PriceSourceCustomerRate,
		customerPriceID: uintPtrCopy(&price.ID),
		label:           "Customer price",
		specificity:     4,
		unitSpecific:    unitSpecificity(price.UnitID, q.Product.BaseUnitID),
		minQuantity:     price.MinQuantity,
		priority:        price.Priority,
		id:              price.ID,
	}
}

func (s *PricingService) ruleCandidate(rule *domain.PriceRule, book domain.PriceBook, assignmentPriority int, q PriceQuery, factor float64) *priceCandidate {
	if rule == nil || rule.Price < 0 || !timeInWindow(q.At, rule.ValidFrom, rule.ValidTo) {
		return nil
	}
	tierQty := effectiveTierQuantity(q.Quantity, rule.UnitID, factor)
	if !quantityInTier(tierQty, rule.MinQuantity, rule.MaxQuantity) {
		return nil
	}
	specificity := 0
	switch {
	case rule.ProductID != nil && *rule.ProductID == q.Product.ID:
		specificity = 3
	case rule.SubCategoryID != nil && q.Product.SubCategoryID != nil && *q.Product.SubCategoryID != 0 && *rule.SubCategoryID == *q.Product.SubCategoryID:
		specificity = 2
	case rule.CategoryID != nil && q.Product.CategoryID != 0 && *rule.CategoryID == q.Product.CategoryID:
		specificity = 1
	default:
		return nil
	}
	unitPrice, ok := unitPriceFor(rule.Price, rule.UnitID, q.UnitID, q.Product.BaseUnitID, factor)
	if !ok {
		return nil
	}
	bookID := book.ID
	return &priceCandidate{
		unitPrice:    unitPrice,
		source:       domain.PriceSourcePriceBook,
		priceBookID:  &bookID,
		priceRuleID:  uintPtrCopy(&rule.ID),
		label:        book.Code,
		specificity:  specificity,
		unitSpecific: unitSpecificity(rule.UnitID, q.Product.BaseUnitID),
		minQuantity:  rule.MinQuantity,
		priority:     rule.Priority,
		bookPriority: assignmentPriority + book.Priority,
		id:           rule.ID,
	}
}

// effectiveTierQuantity returns base-stock quantity for unit-agnostic rules
// (ruleUnitID == nil) so selling 1 Coil (100 m) or 5000 cm (50 m) matches a
// 50+ m bulk tier, and selling-unit quantity for unit-specific rules (e.g.
// 3+ Coils).
func effectiveTierQuantity(quantity float64, ruleUnitID *uint, factor float64) float64 {
	if ruleUnitID != nil {
		return quantity
	}
	if factor <= 0 {
		factor = 1
	}
	return units.StockDeductionDec(units.Dec(quantity), units.Dec(factor)).InexactFloat64()
}

func unitPriceFor(price float64, ruleUnitID, requestedUnitID, productBaseUnitID *uint, factor float64) (float64, bool) {
	priceDec := units.Dec(price)
	if ruleUnitID != nil {
		if requestedUnitID != nil && *requestedUnitID == *ruleUnitID {
			return units.RoundPrice(priceDec).InexactFloat64(), true
		}
		// Treat omitted/nil requested unit as equivalent to product's BaseUnitID.
		if requestedUnitID == nil && productBaseUnitID != nil && *ruleUnitID == *productBaseUnitID {
			return units.RoundPrice(priceDec).InexactFloat64(), true
		}
		return 0, false
	}
	return units.RoundPrice(priceDec.Mul(units.Dec(factor))).InexactFloat64(), true
}

func unitSpecificity(unitID, productBaseUnitID *uint) int {
	if unitID == nil {
		return 0
	}
	if productBaseUnitID != nil && *unitID == *productBaseUnitID {
		return 0
	}
	return 1
}

func quantityInTier(quantity, min float64, max *float64) bool {
	if min > 0 && quantity+1e-9 < min {
		return false
	}
	if max != nil && quantity-1e-9 > *max {
		return false
	}
	return true
}

func timeInWindow(at time.Time, from, to *time.Time) bool {
	if from != nil && at.Before(*from) {
		return false
	}
	if to != nil && at.After(*to) {
		return false
	}
	return true
}

func betterPriceCandidate(candidate, current *priceCandidate) bool {
	if candidate == nil {
		return false
	}
	if current == nil {
		return true
	}
	if candidate.specificity != current.specificity {
		return candidate.specificity > current.specificity
	}
	if candidate.unitSpecific != current.unitSpecific {
		return candidate.unitSpecific > current.unitSpecific
	}
	if candidate.minQuantity != current.minQuantity {
		return candidate.minQuantity > current.minQuantity
	}
	if candidate.priority != current.priority {
		return candidate.priority > current.priority
	}
	if candidate.bookPriority != current.bookPriority {
		return candidate.bookPriority > current.bookPriority
	}
	return candidate.id > current.id
}

func resolutionFromCandidate(c *priceCandidate, catalog float64) *PriceResolution {
	return &PriceResolution{
		UnitPrice:        roundPrice(c.unitPrice),
		CatalogUnitPrice: roundPrice(catalog),
		Source:           c.source,
		PriceBookID:      c.priceBookID,
		PriceRuleID:      c.priceRuleID,
		CustomerPriceID:  c.customerPriceID,
		Label:            c.label,
	}
}

func uintPtrCopy(v *uint) *uint {
	if v == nil {
		return nil
	}
	copy := *v
	return &copy
}

func roundPrice(v float64) float64 {
	return units.RoundPrice(units.Dec(v)).InexactFloat64()
}
