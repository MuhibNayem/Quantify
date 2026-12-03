package units

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
)

func TestToCents_NoPennyTruncation(t *testing.T) {
	// Classic IEEE-754 float64 truncation traps where int64(v*100) loses 1 cent:
	// e.g. 19.99 * 100 = 1998.9999999999998 -> int64 = 1998.
	cases := []struct {
		in   string
		want int64
	}{
		{"19.99", 1999},
		{"0.29", 29},
		{"1.15", 115},
		{"99.99", 9999},
		{"100.005", 10001},
		{"0.00", 0},
		{"123456.78", 12345678},
	}
	for _, tc := range cases {
		d, err := decimal.NewFromString(tc.in)
		assert.NoError(t, err)
		assert.Equal(t, tc.want, ToCents(d), "ToCents(%s)", tc.in)
	}
}

func TestMicroUnitStockPrecision(t *testing.T) {
	// 1 milligram in kilogram base unit = 0.000001 kg (must NOT round to 0).
	mgFactor := decimal.RequireFromString("0.000001")
	deduct := StockDeductionDec(decimal.NewFromInt(5), mgFactor)
	assert.Equal(t, "0.000005", deduct.String())

	// Subtracting 5 mg from 10 kg preserves full 6dp precision.
	rem := SubQtyDec(decimal.NewFromInt(10), deduct)
	assert.Equal(t, "9.999995", rem.String())

	// Adding back 5 mg restores exactly 10 kg.
	restored := AddQtyDec(rem, deduct)
	assert.True(t, restored.Equal(decimal.NewFromInt(10)), "got %s", restored)

	// No rounding discontinuity at 0.001: 1001 mg == 0.001001 kg == 500 mg + 501 mg.
	d1001 := StockDeductionDec(decimal.NewFromInt(1001), mgFactor)
	assert.Equal(t, "0.001001", d1001.String())
	d500 := StockDeductionDec(decimal.NewFromInt(500), mgFactor)
	d501 := StockDeductionDec(decimal.NewFromInt(501), mgFactor)
	assert.True(t, AddQtyDec(d500, d501).Equal(d1001), "500mg+501mg must equal 1001mg")

	// Standard centimeter (0.01 m) and millimeter (0.001 m) are exact.
	assert.Equal(t, "0.25", StockDeductionDec(decimal.NewFromInt(25), decimal.RequireFromString("0.01")).String())
	assert.Equal(t, "0.007", StockDeductionDec(decimal.NewFromInt(7), decimal.RequireFromString("0.001")).String())
}

func TestEffectivePriceDec(t *testing.T) {
	// Explicit unit price wins over base*factor.
	got := EffectivePriceDec(decimal.RequireFromString("45.00"), decimal.RequireFromString("0.50"), decimal.NewFromInt(100))
	assert.True(t, got.Equal(decimal.RequireFromString("45")))

	// Derived price scales accurately.
	derived := EffectivePriceDec(decimal.Zero, decimal.RequireFromString("12.35"), decimal.RequireFromString("0.01"))
	assert.Equal(t, "0.1235", derived.String())
}
