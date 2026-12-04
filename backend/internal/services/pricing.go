package services

import (
	"strings"

	"github.com/shopspring/decimal"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/units"
)

// applyPromotion resolves the highest-priority active promotion for a product
// and returns the discounted per-selling-unit price and total line discount.
// FIXED_AMOUNT promotions are expressed per base unit and scaled by
// sellingFactor so selling in cm (0.01) or coils (100) scales proportionally.
func (s *SalesService) applyPromotion(
	baseUnitPrice decimal.Decimal,
	product domain.Product,
	quantity decimal.Decimal,
	sellingFactor decimal.Decimal,
	activePromotions []domain.Promotion,
) (decimal.Decimal, decimal.Decimal) {
	var subCategoryID uint
	if product.SubCategoryID != nil {
		subCategoryID = *product.SubCategoryID
	}
	bestPromo := ResolvePromotion(activePromotions, product.ID, subCategoryID, product.CategoryID)

	unitPrice := baseUnitPrice
	discountTotal := decimal.Zero
	if bestPromo != nil {
		promoVal := units.Dec(bestPromo.DiscountValue)
		if bestPromo.DiscountType == "PERCENTAGE" {
			pctFactor := promoVal.Div(decimal.NewFromInt(100))
			unitPrice = baseUnitPrice.Sub(baseUnitPrice.Mul(pctFactor))
		} else if bestPromo.DiscountType == "FIXED_AMOUNT" {
			factor := sellingFactor
			if !factor.IsPositive() {
				factor = decimal.NewFromInt(1)
			}
			scaledDiscount := promoVal.Mul(factor)
			unitPrice = baseUnitPrice.Sub(scaledDiscount)
		}
		if unitPrice.IsNegative() {
			unitPrice = decimal.Zero
		}
		unitPrice = units.RoundPrice(unitPrice)
		discountTotal = units.RoundMoney(baseUnitPrice.Sub(unitPrice).Mul(quantity))
	}
	return unitPrice, discountTotal
}

func applyTaxRate(amount, taxRatePct decimal.Decimal) (postTaxTotal, taxAmount decimal.Decimal) {
	taxRate := decimal.Zero
	if taxRatePct.IsPositive() {
		taxRate = taxRatePct.Div(decimal.NewFromInt(100))
	}
	taxAmount = units.RoundMoney(amount.Mul(taxRate))
	postTaxTotal = units.RoundMoney(amount.Add(taxAmount))
	return postTaxTotal, taxAmount
}

func (s *SalesService) applyTax(amount decimal.Decimal) (postTaxTotal, taxAmount decimal.Decimal, err error) {
	taxRatePct := decimal.Zero
	if s.Settings != nil {
		if val, err := s.Settings.GetSetting("tax_rate_percentage"); err == nil {
			if v, err := decimal.NewFromString(strings.TrimSpace(val)); err == nil && v.IsPositive() {
				taxRatePct = v
			}
		}
	}
	postTaxTotal, taxAmount = applyTaxRate(amount, taxRatePct)
	return postTaxTotal, taxAmount, nil
}

func round2(v float64) float64 {
	return units.RoundMoney(units.Dec(v)).InexactFloat64()
}
