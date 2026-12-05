package services

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Real responses for the Vaseline lotion the user scanned (6001087357043).
func vaselineHits() []*lookupHit {
	return []*lookupHit{
		{source: LookupSource{Name: "UPCitemdb"}, rank: 2, brand: "Vaseline",
			name: "New 824847  Vaseline Lotion 400Ml Dry Skin Repair (6-Pack) Facial Cheap Wholesale Discount Bulk Health And Beauty Facial Acne Wash",
			// UPCitemdb's real (seller-assigned, wrong) leaf for this lotion.
			path:       []string{"Health & Beauty", "Personal Care", "Cosmetics", "Skin Care", "Body Powder"},
			categories: []string{"Health & Beauty", "Personal Care", "Cosmetics", "Skin Care", "Lotion & Moisturizer"},
			image:      "https://example.test/u.jpg"},
		{source: LookupSource{Name: "Open Beauty Facts"}, rank: 1, name: "VASELINE",
			image: "https://images.openbeautyfacts.org/images/products/600/108/735/7043/front_ar.14.400.jpg"},
	}
}

func TestMergeVaselineProducesShelfReadyFields(t *testing.T) {
	res := mergeHits("6001087357043", vaselineHits())
	require.True(t, res.Found)
	assert.Equal(t, "Vaseline Lotion 400 ml Dry Skin Repair", res.Name)
	assert.Equal(t, "Vaseline", res.Brand)
	assert.Equal(t, "400 ml", res.Size)
	assert.Equal(t, "Personal Care", res.GlobalCategory)
	assert.Equal(t, "Skin Care", res.GlobalSubCategory, "the wrong marketplace leaf is not trusted")
	assert.Contains(t, res.ImageURL, "openbeautyfacts", "curated source image is preferred")
	assert.Equal(t, "VASELINE-LOTION-DRY-SKIN-400ML", res.SuggestedSKU)
	assert.Len(t, res.Sources, 2)
	for _, noise := range []string{"Wholesale", "Cheap", "824847", "Pack", "New "} {
		assert.NotContains(t, res.Name, noise)
	}
}

func TestCleanTitleAndSizes(t *testing.T) {
	assert.Equal(t, "Coca Cola 1.5 L", cleanTitle("Coca Cola 1,5L (12 Pack) Free Shipping"))
	assert.Equal(t, "330 ml", normalizeSize("330ML"))
	assert.Equal(t, "12 fl oz", normalizeSize("12 Fl. Oz"))
	assert.Equal(t, "Dettol Original Soap", titleCase("DETTOL ORIGINAL SOAP"))
	assert.Equal(t, "iPhone Case", titleCase("iPhone Case"), "mixed case is left alone")
}

func TestPickGlobalCategory(t *testing.T) {
	// Curated sources are trusted as given.
	_, c, s := pickGlobalCategory([]*lookupHit{{rank: 1, path: []string{"Beverages", "Soft drinks", "Colas"}}}, "Coca-Cola 330 ml")
	assert.Equal(t, "Soft drinks", c)
	assert.Equal(t, "Colas", s)
	// Marketplace leaf confirmed by the name is kept.
	_, c, s = pickGlobalCategory([]*lookupHit{{rank: 2, path: []string{"Food", "Snacks", "Biscuits", "Cream Biscuits"}}}, "Oreo Cream Biscuits")
	assert.Equal(t, []string{"Snacks", "Cream Biscuits"}, []string{c, s})
	// Unconfirmed deep leaf is dropped rather than guessed.
	_, c, s = pickGlobalCategory([]*lookupHit{{rank: 2, path: []string{"Home", "Kitchen", "Cookware", "Woks"}}}, "Steel Frying Pan 28 cm")
	assert.Equal(t, []string{"Kitchen", ""}, []string{c, s})
	// A curated two-level path beats a longer marketplace one.
	_, c, s = pickGlobalCategory([]*lookupHit{
		{rank: 2, path: []string{"Health & Beauty", "Personal Care", "Cosmetics", "Skin Care", "Body Powder"}},
		{rank: 1, path: []string{"Body care", "Body lotions"}},
	}, "Vaseline Lotion")
	assert.Equal(t, []string{"Body care", "Body lotions"}, []string{c, s})
	assert.Equal(t, "personal care > lotion & moisturizer", GlobalCategoryKey(" Personal Care", "Lotion & Moisturizer "))
}

func TestSuggestCategoryMatchesStoreCategories(t *testing.T) {
	local := map[uint]string{1: "Groceries", 2: "Beverages", 5: "Personal Care", 6: "Household & Cleaning"}
	assert.Equal(t, uint(5), SuggestCategory(mergeHits("6001087357043", vaselineHits()), local))
	assert.Equal(t, uint(0), SuggestCategory(&LookupResult{Name: "Mystery widget"}, local))
}

func TestLookupRejectsNonGTINWithoutCallingOut(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer srv.Close()
	p := &ProductLookup{client: srv.Client(), sources: []lookupSource{{name: "x", fn: func(ctx context.Context, c *http.Client, code string) (*lookupHit, error) {
		called = true
		return nil, nil
	}}}}
	res, err := p.Lookup(context.Background(), "SKU-ABC")
	require.NoError(t, err)
	assert.False(t, res.Found)
	assert.False(t, called, "SKUs and internal codes are never sent to external services")
}

func TestOpenFactsParsesTaxonomy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.True(t, strings.HasPrefix(r.Header.Get("User-Agent"), "QuantifyPOS/"))
		_, _ = w.Write([]byte(`{"status":1,"product":{"product_name":"Body Lotion","brands":"Nivea,Beiersdorf","quantity":"400ml","categories_tags":["en:body-care","en:body-lotions"],"image_front_url":"https://img.test/x.jpg"}}`))
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	// openFactsLookup builds https URLs; route them to the test server.
	c := &http.Client{Transport: rewriteToHTTP{}}
	h, err := openFactsLookup(context.Background(), c, "Open Beauty Facts", host, "4005808123456")
	require.NoError(t, err)
	require.NotNil(t, h)
	assert.Equal(t, "Nivea", h.brand)
	assert.Equal(t, "400 ml", h.size)
	assert.Equal(t, []string{"Body care", "Body lotions"}, h.path)
}

type rewriteToHTTP struct{}

func (rewriteToHTTP) RoundTrip(r *http.Request) (*http.Response, error) {
	r.URL.Scheme = "http"
	return http.DefaultTransport.RoundTrip(r)
}
