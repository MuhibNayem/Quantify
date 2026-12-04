package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/pii"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	// BarcodeSecretKeyPrefix marks encrypted commercial barcode API keys in system_settings.
	BarcodeSecretKeyPrefix = "barcode_secret_"
	// BarcodeProviderOrderKey stores the comma-separated priority waterfall order.
	BarcodeProviderOrderKey = "barcode_commercial_provider_order"
)

// CommercialProviderID identifies one pluggable commercial barcode lookup adapter.
type CommercialProviderID string

const (
	ProviderBarcodeLookup CommercialProviderID = "barcodelookup"
	ProviderGoUPC         CommercialProviderID = "goupc"
	ProviderEANSearch     CommercialProviderID = "eansearch"
)

type commercialProviderSpec struct {
	ID          CommercialProviderID
	Name        string
	Description string
	DocsURL     string
	EnvVar      string
	DefaultBase string
	Lookup      func(ctx context.Context, c *http.Client, baseURL, apiKey, code string) (*lookupHit, error)
}

var commercialRegistry = []commercialProviderSpec{
	{
		ID:          ProviderBarcodeLookup,
		Name:        "Barcode Lookup",
		Description: "Global retail EAN/UPC/GTIN database with brand, size, images & taxonomy (v3 API).",
		DocsURL:     "https://www.barcodelookup.com/api",
		EnvVar:      "BARCODE_LOOKUP_API_KEY",
		DefaultBase: "https://api.barcodelookup.com/v3/products",
		Lookup:      barcodeLookupOrgQuery,
	},
	{
		ID:          ProviderGoUPC,
		Name:        "Go-UPC",
		Description: "High-coverage UPC/EAN/ISBN commercial lookup with structured category paths & specs.",
		DocsURL:     "https://go-upc.com/api",
		EnvVar:      "GO_UPC_API_KEY",
		DefaultBase: "https://go-upc.com/api/v1/code",
		Lookup:      goUPCLookupQuery,
	},
	{
		ID:          ProviderEANSearch,
		Name:        "EAN-Search",
		Description: "Strong European & global EAN-13 / GTIN coverage including German & regional retail brands.",
		DocsURL:     "https://www.ean-search.org/ean-database-api.html",
		EnvVar:      "EAN_SEARCH_API_KEY",
		DefaultBase: "https://api.ean-search.org/api",
		Lookup:      eanSearchLookupQuery,
	},
}

func findCommercialSpec(id CommercialProviderID) (commercialProviderSpec, bool) {
	for _, spec := range commercialRegistry {
		if spec.ID == id {
			return spec, true
		}
	}
	return commercialProviderSpec{}, false
}

// CommercialProviderInfo describes one commercial provider's configuration state (never exposes raw keys).
type CommercialProviderInfo struct {
	ID          CommercialProviderID `json:"id"`
	Name        string               `json:"name"`
	Description string               `json:"description"`
	DocsURL     string               `json:"docsUrl"`
	EnvVar      string               `json:"envVar"`
	Configured  bool                 `json:"configured"`
	Source      string               `json:"source"` // "settings" | "env" | "none"
	KeyHint     string               `json:"keyHint,omitempty"`
}

// BarcodeCacheStats summarizes permanent PostgreSQL barcode hit caching.
type BarcodeCacheStats struct {
	CachedProducts     int64 `json:"cachedProducts"`
	TotalCacheHits     int64 `json:"totalCacheHits"`
	SavedExternalCalls int64 `json:"savedExternalCalls"`
}

// BarcodeLookupProvidersResponse is returned by GET /barcode/lookup-providers.
type BarcodeLookupProvidersResponse struct {
	Providers       []CommercialProviderInfo `json:"providers"`
	PriorityOrder   []CommercialProviderID   `json:"priorityOrder"`
	CacheStats      BarcodeCacheStats        `json:"cacheStats"`
	EncryptionReady bool                     `json:"encryptionReady"`
}

// BarcodeLookupProvidersUpdate is accepted by PUT /barcode/lookup-providers.
type BarcodeLookupProvidersUpdate struct {
	APIKeys       map[string]string `json:"apiKeys"`
	ClearKeys     []string          `json:"clearKeys"`
	PriorityOrder []string          `json:"priorityOrder"`
}

func maskSecretHint(secret string) string {
	s := strings.TrimSpace(secret)
	if len(s) == 0 {
		return ""
	}
	if len(s) <= 4 {
		return "••••"
	}
	return "••••" + s[len(s)-4:]
}

func (p *ProductLookup) resolveCommercialKey(spec commercialProviderSpec) (key string, source string) {
	if p.settings != nil {
		if raw, err := p.settings.GetSetting(BarcodeSecretKeyPrefix + string(spec.ID)); err == nil && strings.TrimSpace(raw) != "" {
			if dec, decErr := pii.Decrypt(raw); decErr == nil && strings.TrimSpace(dec) != "" {
				return strings.TrimSpace(dec), "settings"
			}
		}
	}
	if envVal := strings.TrimSpace(os.Getenv(spec.EnvVar)); envVal != "" {
		return envVal, "env"
	}
	return "", "none"
}

func (p *ProductLookup) commercialOrder() []CommercialProviderID {
	defaultOrder := []CommercialProviderID{ProviderBarcodeLookup, ProviderGoUPC, ProviderEANSearch}
	if p.settings == nil {
		return defaultOrder
	}
	raw, err := p.settings.GetSetting(BarcodeProviderOrderKey)
	if err != nil || strings.TrimSpace(raw) == "" {
		return defaultOrder
	}
	seen := make(map[CommercialProviderID]bool, len(defaultOrder))
	out := make([]CommercialProviderID, 0, len(defaultOrder))
	for _, part := range strings.Split(raw, ",") {
		id := CommercialProviderID(strings.ToLower(strings.TrimSpace(part)))
		if _, ok := findCommercialSpec(id); ok && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range defaultOrder {
		if !seen[id] {
			out = append(out, id)
		}
	}
	return out
}

// ProviderStatus reports commercial adapter configuration and permanent Postgres cache stats.
func (p *ProductLookup) ProviderStatus() BarcodeLookupProvidersResponse {
	order := p.commercialOrder()
	providers := make([]CommercialProviderInfo, 0, len(order))
	for _, id := range order {
		spec, ok := findCommercialSpec(id)
		if !ok {
			continue
		}
		key, src := p.resolveCommercialKey(spec)
		providers = append(providers, CommercialProviderInfo{
			ID:          spec.ID,
			Name:        spec.Name,
			Description: spec.Description,
			DocsURL:     spec.DocsURL,
			EnvVar:      spec.EnvVar,
			Configured:  key != "",
			Source:      src,
			KeyHint:     maskSecretHint(key),
		})
	}

	stats := BarcodeCacheStats{}
	if p.db != nil && p.db.Migrator().HasTable(&domain.BarcodeLookupCache{}) {
		_ = p.db.Model(&domain.BarcodeLookupCache{}).Where("found = ?", true).Count(&stats.CachedProducts).Error
		var agg struct{ Total int64 }
		_ = p.db.Model(&domain.BarcodeLookupCache{}).
			Select("COALESCE(SUM(hit_count), 0) AS total").
			Where("found = ?", true).
			Scan(&agg).Error
		stats.TotalCacheHits = agg.Total
		if agg.Total > stats.CachedProducts {
			stats.SavedExternalCalls = agg.Total - stats.CachedProducts
		}
	}

	return BarcodeLookupProvidersResponse{
		Providers:       providers,
		PriorityOrder:   order,
		CacheStats:      stats,
		EncryptionReady: pii.Enabled(),
	}
}

// SaveCommercialProviders stores encrypted commercial barcode API keys and priority order.
func (p *ProductLookup) SaveCommercialProviders(update BarcodeLookupProvidersUpdate, userID uint) (BarcodeLookupProvidersResponse, error) {
	if p.settings == nil {
		return BarcodeLookupProvidersResponse{}, errors.New("settings service is not configured")
	}

	for rawID, key := range update.APIKeys {
		id := CommercialProviderID(strings.ToLower(strings.TrimSpace(rawID)))
		if _, ok := findCommercialSpec(id); !ok {
			return BarcodeLookupProvidersResponse{}, fmt.Errorf("unknown barcode lookup provider %q", rawID)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if len(key) > 1024 {
			return BarcodeLookupProvidersResponse{}, fmt.Errorf("%s: API key is too long", id)
		}
		if !pii.Enabled() {
			return BarcodeLookupProvidersResponse{}, errors.New("cannot store API keys: PII_ENCRYPTION_KEY is not configured")
		}
		sealed, err := pii.Encrypt(key)
		if err != nil {
			return BarcodeLookupProvidersResponse{}, err
		}
		if err := p.settings.UpdateSetting(BarcodeSecretKeyPrefix+string(id), sealed, userID); err != nil {
			return BarcodeLookupProvidersResponse{}, err
		}
	}

	for _, rawID := range update.ClearKeys {
		id := CommercialProviderID(strings.ToLower(strings.TrimSpace(rawID)))
		if _, ok := findCommercialSpec(id); !ok {
			continue
		}
		if err := p.settings.UpdateSetting(BarcodeSecretKeyPrefix+string(id), "", userID); err != nil {
			return BarcodeLookupProvidersResponse{}, err
		}
	}

	if len(update.PriorityOrder) > 0 {
		seen := map[CommercialProviderID]bool{}
		clean := make([]string, 0, len(commercialRegistry))
		for _, rawID := range update.PriorityOrder {
			id := CommercialProviderID(strings.ToLower(strings.TrimSpace(rawID)))
			if _, ok := findCommercialSpec(id); ok && !seen[id] {
				seen[id] = true
				clean = append(clean, string(id))
			}
		}
		if len(clean) > 0 {
			if err := p.settings.UpdateSetting(BarcodeProviderOrderKey, strings.Join(clean, ","), userID); err != nil {
				return BarcodeLookupProvidersResponse{}, err
			}
		}
	}

	return p.ProviderStatus(), nil
}

// --- Permanent PostgreSQL Hit Cache ----------------------------------------

func (p *ProductLookup) loadPermanentCache(code string) (*LookupResult, bool) {
	if p.db == nil || !p.db.Migrator().HasTable(&domain.BarcodeLookupCache{}) {
		return nil, false
	}
	var row domain.BarcodeLookupCache
	if err := p.db.Where("code = ? AND found = ?", code, true).First(&row).Error; err != nil {
		return nil, false
	}
	var res LookupResult
	if err := json.Unmarshal([]byte(row.ResultJSON), &res); err != nil || !res.Found {
		return nil, false
	}
	now := time.Now().UTC()
	_ = p.db.Model(&domain.BarcodeLookupCache{}).
		Where("id = ?", row.ID).
		Updates(map[string]interface{}{
			"hit_count":   gorm.Expr("hit_count + 1"),
			"last_hit_at": now,
		}).Error
	res.Cached = true
	res.CacheLayer = "postgres"
	return &res, true
}

func (p *ProductLookup) savePermanentCache(res *LookupResult) {
	if p.db == nil || res == nil || !res.Found {
		return
	}
	if !p.db.Migrator().HasTable(&domain.BarcodeLookupCache{}) {
		return
	}
	encoded, err := json.Marshal(res)
	if err != nil {
		return
	}
	provider := ""
	if len(res.Sources) > 0 {
		provider = res.Sources[0].Name
	}
	now := time.Now().UTC()
	row := domain.BarcodeLookupCache{
		Code:       res.Code,
		Found:      true,
		Provider:   provider,
		ResultJSON: string(encoded),
		HitCount:   1,
		LastHitAt:  now,
	}
	_ = p.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "code"}},
		DoUpdates: clause.Assignments(map[string]interface{}{
			"found":       true,
			"provider":    provider,
			"result_json": string(encoded),
			"last_hit_at": now,
			"updated_at":  now,
		}),
	}).Create(&row).Error
}

// --- Commercial Tier Sequential Waterfall ----------------------------------

func (p *ProductLookup) lookupCommercialWaterfall(ctx context.Context, code string) (hit *lookupHit, anyResponded bool) {
	for _, id := range p.commercialOrder() {
		spec, ok := findCommercialSpec(id)
		if !ok {
			continue
		}
		apiKey, _ := p.resolveCommercialKey(spec)
		if apiKey == "" {
			continue
		}
		baseURL := spec.DefaultBase
		if p.commercialEndpoints != nil && p.commercialEndpoints[string(id)] != "" {
			baseURL = p.commercialEndpoints[string(id)]
		}
		h, err := spec.Lookup(ctx, p.client, baseURL, apiKey, code)
		if err == nil {
			anyResponded = true
			if h != nil {
				// Stop waterfall immediately on first paid hit to never spend extra credits.
				return h, true
			}
		}
	}
	return nil, anyResponded
}

// --- Commercial API Adapters -----------------------------------------------

// barcodeLookupOrgQuery queries Barcode Lookup v3 API.
func barcodeLookupOrgQuery(ctx context.Context, c *http.Client, baseURL, apiKey, code string) (*lookupHit, error) {
	var out struct {
		Products []struct {
			Title        string   `json:"title"`
			ProductName  string   `json:"product_name"`
			Brand        string   `json:"brand"`
			Manufacturer string   `json:"manufacturer"`
			Size         string   `json:"size"`
			Weight       string   `json:"weight"`
			Category     string   `json:"category"`
			Description  string   `json:"description"`
			Images       []string `json:"images"`
		} `json:"products"`
	}
	sep := "?"
	if strings.Contains(baseURL, "?") {
		sep = "&"
	}
	u := fmt.Sprintf("%s%sbarcode=%s&formatted=y&key=%s", baseURL, sep, url.QueryEscape(code), url.QueryEscape(apiKey))
	status, err := getJSON(ctx, c, u, &out)
	if status == http.StatusNotFound {
		return nil, nil // clean miss
	}
	if err != nil {
		return nil, err
	}
	if len(out.Products) == 0 {
		return nil, nil
	}
	pr := out.Products[0]
	name := firstNonEmpty(pr.Title, pr.ProductName)
	if name == "" {
		return nil, nil
	}
	img := ""
	for _, im := range pr.Images {
		if strings.HasPrefix(im, "https://") {
			img = im
			break
		}
	}
	path := splitPath(pr.Category)
	return &lookupHit{
		source: LookupSource{
			Name: "Barcode Lookup",
			URL:  "https://www.barcodelookup.com/" + url.PathEscape(code),
		},
		name:        name,
		brand:       firstNonEmpty(pr.Brand, pr.Manufacturer),
		size:        normalizeSize(firstNonEmpty(pr.Size, pr.Weight)),
		description: pr.Description,
		image:       img,
		categories:  path,
		path:        path,
		rank:        1,
	}, nil
}

// goUPCLookupQuery queries Go-UPC v1 API using Bearer authentication.
func goUPCLookupQuery(ctx context.Context, c *http.Client, baseURL, apiKey, code string) (*lookupHit, error) {
	var out struct {
		Code    string `json:"code"`
		Product struct {
			Name         string     `json:"name"`
			Brand        string     `json:"brand"`
			Category     string     `json:"category"`
			CategoryPath []string   `json:"categoryPath"`
			Description  string     `json:"description"`
			ImageURL     string     `json:"imageUrl"`
			Specs        [][]string `json:"specs"`
		} `json:"product"`
	}
	u := strings.TrimRight(baseURL, "/") + "/" + url.PathEscape(code)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", lookupUserAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiKey)

	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil // clean miss
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	pr := out.Product
	if strings.TrimSpace(pr.Name) == "" {
		return nil, nil
	}
	size := ""
	for _, pair := range pr.Specs {
		if len(pair) >= 2 {
			k := strings.ToLower(strings.TrimSpace(pair[0]))
			if k == "size" || k == "weight" || k == "volume" || k == "net weight" {
				size = normalizeSize(pair[1])
				break
			}
		}
	}
	path := pr.CategoryPath
	if len(path) == 0 && pr.Category != "" {
		path = splitPath(pr.Category)
	}
	return &lookupHit{
		source: LookupSource{
			Name: "Go-UPC",
			URL:  "https://go-upc.com/search?q=" + url.QueryEscape(code),
		},
		name:        pr.Name,
		brand:       pr.Brand,
		size:        size,
		description: pr.Description,
		image:       pr.ImageURL,
		categories:  path,
		path:        path,
		rank:        1,
	}, nil
}

// eanSearchLookupQuery queries EAN-Search.org JSON API.
func eanSearchLookupQuery(ctx context.Context, c *http.Client, baseURL, apiKey, code string) (*lookupHit, error) {
	var out []struct {
		EAN            string `json:"ean"`
		Name           string `json:"name"`
		CategoryName   string `json:"categoryName"`
		IssuingCountry string `json:"issuingCountry"`
		Error          string `json:"error"`
	}
	sep := "?"
	if strings.Contains(baseURL, "?") {
		sep = "&"
	}
	u := fmt.Sprintf("%s%stoken=%s&op=barcode-lookup&ean=%s&format=json", baseURL, sep, url.QueryEscape(apiKey), url.QueryEscape(code))
	status, err := getJSON(ctx, c, u, &out)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, nil
	}
	item := out[0]
	if item.Error != "" {
		if strings.Contains(strings.ToLower(item.Error), "not found") ||
			strings.Contains(strings.ToLower(item.Error), "non-existent") {
			return nil, nil // clean miss
		}
		return nil, errors.New(item.Error)
	}
	if strings.TrimSpace(item.Name) == "" {
		return nil, nil
	}
	path := splitPath(item.CategoryName)
	return &lookupHit{
		source: LookupSource{
			Name: "EAN-Search",
			URL:  "https://www.ean-search.org/?q=" + url.QueryEscape(code),
		},
		name:       item.Name,
		categories: path,
		path:       path,
		rank:       2,
	}, nil
}
