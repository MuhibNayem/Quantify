package units

import "github.com/shopspring/decimal"

const (
	// MoneyPrecision is the standard currency scale (cents).
	MoneyPrecision int32 = 2
	// PricePrecision is the unit price / landed cost scale.
	PricePrecision int32 = 4
	// MicroQtyPrecision preserves small-unit stock movements (e.g. mg -> kg = 0.000001).
	MicroQtyPrecision int32 = 6
)

var (
	hundred           = decimal.NewFromInt(100)
	microQtyThreshold = decimal.New(1, -3) // 0.001
)

// Dec converts a float64 into a shopspring/decimal value.
func Dec(v float64) decimal.Decimal {
	return decimal.NewFromFloat(v)
}

// RoundMoney rounds a monetary amount to 2 decimal places using half-away-from-zero.
func RoundMoney(d decimal.Decimal) decimal.Decimal {
	return d.Round(MoneyPrecision)
}

// RoundPrice rounds a per-unit price or cost to 4 decimal places.
func RoundPrice(d decimal.Decimal) decimal.Decimal {
	return d.Round(PricePrecision)
}

// ToCents converts a currency amount to integer minor units (cents) without
// float truncation (e.g. 19.99 -> 1999, never 1998).
func ToCents(d decimal.Decimal) int64 {
	return d.Mul(hundred).Round(0).IntPart()
}

// RoundQtyDec preserves exact 5–6dp decimal quantities (e.g. 1001 mg = 0.001001 kg)
// and any sub-milli quantity (< 0.001) at MicroQtyPrecision (6dp) so micro-units
// never vanish or suffer discontinuities at 0.001, while normalizing repeating
// conversions (e.g. 14 * 1/12 = 1.166666...) to standard QtyPrecision (4dp).
func RoundQtyDec(d decimal.Decimal) decimal.Decimal {
	if d.IsZero() {
		return decimal.Zero
	}
	r6 := d.Round(MicroQtyPrecision)
	if d.Equal(r6) || d.Abs().LessThan(microQtyThreshold) {
		return r6
	}
	return d.Round(int32(QtyPrecision))
}

// AddQtyDec adds two quantities, preserving exact 6dp precision without loss.
func AddQtyDec(a, b decimal.Decimal) decimal.Decimal {
	return RoundQtyDec(a.Add(b))
}

// SubQtyDec subtracts two quantities, preserving exact 6dp precision without loss.
func SubQtyDec(a, b decimal.Decimal) decimal.Decimal {
	return RoundQtyDec(a.Sub(b))
}

// StockDeductionDec computes the base-stock quantity to remove when transacting
// qty selling units with the given conversion factor.
func StockDeductionDec(qty, productUnitFactor decimal.Decimal) decimal.Decimal {
	if !productUnitFactor.IsPositive() {
		productUnitFactor = decimal.NewFromInt(1)
	}
	return RoundQtyDec(qty.Mul(productUnitFactor))
}

// EffectivePriceDec returns the selling-unit price: explicit ProductUnit.Price
// when positive, else baseUnitPrice * productUnitFactor rounded to 4dp.
func EffectivePriceDec(unitPrice, baseUnitPrice, productUnitFactor decimal.Decimal) decimal.Decimal {
	if unitPrice.IsPositive() {
		return RoundPrice(unitPrice)
	}
	if !productUnitFactor.IsPositive() {
		productUnitFactor = decimal.NewFromInt(1)
	}
	return RoundPrice(baseUnitPrice.Mul(productUnitFactor))
}
