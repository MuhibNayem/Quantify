package services

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/pii"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type memSettingsStore struct {
	m map[string]string
}

func (s *memSettingsStore) GetAllSettings() (map[string][]domain.SystemSetting, error) {
	return map[string][]domain.SystemSetting{}, nil
}
func (s *memSettingsStore) GetSetting(key string) (string, error) {
	return s.m[key], nil
}
func (s *memSettingsStore) GetPublicSettings() (map[string]string, error) {
	return map[string]string{}, nil
}
func (s *memSettingsStore) UpdateSetting(key, value string, _ uint) error {
	s.m[key] = value
	return nil
}

func TestProductLookup_CommercialWaterfallAndPermanentCache(t *testing.T) {
	// Configure test encryption key for encrypted settings storage.
	testKey := make([]byte, 32)
	for i := range testKey {
		testKey[i] = byte(i + 1)
	}
	encodedKey := base64.StdEncoding.EncodeToString(testKey)
	t.Setenv("PII_ENCRYPTION_KEY", encodedKey)
	require.NoError(t, pii.Init(encodedKey))

	db := setupUnitsTestDB(t)
	require.NoError(t, db.AutoMigrate(&domain.BarcodeLookupCache{}))
	store := &memSettingsStore{m: map[string]string{}}

	var blCalls, goUPCCalls, eanCalls atomic.Int32

	blSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		blCalls.Add(1)
		code := r.URL.Query().Get("barcode")
		if code == "4335619154896" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"products": []map[string]any{{
				"title":    "Bosch Professional Drill",
				"brand":    "Bosch",
				"size":     "650 W",
				"category": "Hardware > Power Tools > Drills",
				"images":   []string{"https://example.com/drill.jpg"},
			}},
		})
	}))
	defer blSrv.Close()

	goUPCSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		goUPCCalls.Add(1)
		if r.Header.Get("Authorization") != "Bearer test-goupc-secret" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/4335619154896" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"code": "1234567890128",
			"product": map[string]any{
				"name":         "Go-UPC Test Product",
				"brand":        "Acme",
				"categoryPath": []string{"Electronics", "Cables"},
				"specs":        [][]string{{"Size", "250 ml"}},
			},
		})
	}))
	defer goUPCSrv.Close()

	eanSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		eanCalls.Add(1)
		_ = json.NewEncoder(w).Encode([]map[string]any{{
			"ean":          "4335619154896",
			"name":         "G. Bellini Homme Sport Eau de Parfum 75 ml",
			"categoryName": "Health & Beauty > Fragrance",
		}})
	}))
	defer eanSrv.Close()

	// Disable free sources in unit test to test commercial waterfall & Postgres cache deterministically.
	lookup := NewProductLookupWithDeps(db, store)
	lookup.sources = nil
	lookup.commercialEndpoints = map[string]string{
		string(ProviderBarcodeLookup): blSrv.URL,
		string(ProviderGoUPC):         goUPCSrv.URL,
		string(ProviderEANSearch):     eanSrv.URL,
	}

	// Save encrypted keys via Settings + env fallback for EAN-Search.
	t.Setenv("EAN_SEARCH_API_KEY", "env-ean-key-9999")
	status, err := lookup.SaveCommercialProviders(BarcodeLookupProvidersUpdate{
		APIKeys: map[string]string{
			"barcodelookup": "secret-bl-1111",
			"goupc":         "test-goupc-secret",
		},
		PriorityOrder: []string{"barcodelookup", "goupc", "eansearch"},
	}, 1)
	require.NoError(t, err)
	require.Len(t, status.Providers, 3)
	assert.Equal(t, "settings", status.Providers[0].Source)
	assert.Equal(t, "••••1111", status.Providers[0].KeyHint)
	assert.Equal(t, "settings", status.Providers[1].Source)
	assert.Equal(t, "env", status.Providers[2].Source)
	assert.Equal(t, "••••9999", status.Providers[2].KeyHint)
	// Stored value must be encrypted, never plaintext.
	assert.NotEqual(t, "secret-bl-1111", store.m[BarcodeSecretKeyPrefix+"barcodelookup"])

	// 1. Waterfall falls through Barcode Lookup (404) -> Go-UPC (404) -> EAN-Search (200 hit!).
	res1, err := lookup.Lookup(context.Background(), "4335619154896")
	require.NoError(t, err)
	assert.True(t, res1.Found)
	assert.Contains(t, res1.Name, "Bellini")
	assert.Equal(t, "75 ml", res1.Size)
	assert.Equal(t, int32(1), blCalls.Load())
	assert.Equal(t, int32(1), goUPCCalls.Load())
	assert.Equal(t, int32(1), eanCalls.Load())

	// 2. Second lookup of the SAME barcode MUST hit permanent Postgres cache -> ZERO outbound calls!
	res2, err := lookup.Lookup(context.Background(), "4335619154896")
	require.NoError(t, err)
	assert.True(t, res2.Found)
	assert.True(t, res2.Cached)
	assert.Equal(t, "postgres", res2.CacheLayer)
	assert.Equal(t, int32(1), blCalls.Load())
	assert.Equal(t, int32(1), goUPCCalls.Load())
	assert.Equal(t, int32(1), eanCalls.Load())

	// Verify Postgres cache metrics reflect 1 cached product & 1 saved external call.
	after := lookup.ProviderStatus()
	assert.Equal(t, int64(1), after.CacheStats.CachedProducts)
	assert.Equal(t, int64(2), after.CacheStats.TotalCacheHits)
	assert.Equal(t, int64(1), after.CacheStats.SavedExternalCalls)

	// 3. Barcode Lookup hits first -> waterfall stops immediately, Go-UPC and EAN-Search are NOT called!
	res3, err := lookup.Lookup(context.Background(), "4015400541813")
	require.NoError(t, err)
	assert.True(t, res3.Found)
	assert.Contains(t, res3.Name, "Bosch")
	assert.Equal(t, int32(2), blCalls.Load())
	assert.Equal(t, int32(1), goUPCCalls.Load(), "Go-UPC must not be called when Barcode Lookup already hit")
	assert.Equal(t, int32(1), eanCalls.Load(), "EAN-Search must not be called when Barcode Lookup already hit")
}
