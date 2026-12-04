package repository

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBarcodeCandidates(t *testing.T) {
	// UPC-A scanned, stored as EAN-13 (or the other way round) still matches.
	assert.ElementsMatch(t, []string{"036000291452", "0036000291452", "00036000291452"}, BarcodeCandidates("036000291452"))
	assert.Contains(t, BarcodeCandidates("0036000291452"), "036000291452")
	assert.Contains(t, BarcodeCandidates("00036000291452"), "036000291452")
	// EAN-13 with a non-zero lead has only its GTIN-14 alias.
	assert.ElementsMatch(t, []string{"8901234567890", "08901234567890"}, BarcodeCandidates("8901234567890"))
	// SKUs and alphanumeric codes are looked up as typed.
	assert.Equal(t, []string{"SKU-ABC-1"}, BarcodeCandidates(" SKU-ABC-1 "))
	// EAN-8 stays EAN-8.
	assert.Contains(t, BarcodeCandidates("96385074"), "96385074")
	// UPC-E finds the product stored under its UPC-A / EAN-13 form.
	assert.Contains(t, BarcodeCandidates("01234565"), "012345000065")
	assert.Contains(t, BarcodeCandidates("01234565"), "0012345000065")
	assert.Equal(t, "042100005264", upcEToUpcA("04252614"))
}
