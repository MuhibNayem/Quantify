package services

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"inventory/backend/internal/repository"

	"gorm.io/gorm"
)

// ProductLookup identifies a retail barcode the catalog doesn't know yet by
// checking permanent Postgres cache -> free public databases -> optional
// commercial API tier (Barcode Lookup / Go-UPC / EAN-Search), then merges and
// cleans what they return so the product form can be prefilled. Only the barcode is sent out.
type ProductLookup struct {
	client              *http.Client
	sources             []lookupSource
	db                  *gorm.DB
	settings            SettingsService
	commercialEndpoints map[string]string // optional overrides for tests
}

// LookupResult is the merged, cleaned answer for one barcode.
type LookupResult struct {
	Found       bool     `json:"found"`
	Code        string   `json:"code"`
	Name        string   `json:"name"`
	Brand       string   `json:"brand,omitempty"`
	Size        string   `json:"size,omitempty"`
	Description string   `json:"description,omitempty"`
	ImageURL    string   `json:"imageUrl,omitempty"`
	Categories  []string `json:"categories,omitempty"`
	// Global taxonomy the product sits in, broad -> specific.
	GlobalPath        []string       `json:"globalPath,omitempty"`
	GlobalCategory    string         `json:"globalCategory,omitempty"`
	GlobalSubCategory string         `json:"globalSubCategory,omitempty"`
	SuggestedSKU      string         `json:"suggestedSku,omitempty"`
	Sources           []LookupSource `json:"sources"`
	Cached            bool           `json:"cached"`
	CacheLayer        string         `json:"cacheLayer,omitempty"`
}

type LookupSource struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// lookupHit is one provider's raw answer.
type lookupHit struct {
	source      LookupSource
	name        string
	brand       string
	size        string
	description string
	image       string
	categories  []string
	// path is an ordered broad -> specific taxonomy when the source has one.
	path []string
	// rank: lower is more trustworthy for naming (curated > marketplace).
	rank int
}

type lookupSource struct {
	name string
	fn   func(ctx context.Context, c *http.Client, code string) (*lookupHit, error)
}

const lookupUserAgent = "QuantifyPOS/1.0 (product barcode lookup)"

func NewProductLookup() *ProductLookup {
	return NewProductLookupWithDeps(nil, nil)
}

// NewProductLookupWithDeps creates a ProductLookup backed by permanent
// PostgreSQL hit caching and optional Settings/Env commercial API adapters.
func NewProductLookupWithDeps(db *gorm.DB, settings SettingsService) *ProductLookup {
	off := func(label, host string) lookupSource {
		return lookupSource{name: label, fn: func(ctx context.Context, c *http.Client, code string) (*lookupHit, error) {
			return openFactsLookup(ctx, c, label, host, code)
		}}
	}
	return &ProductLookup{
		client:   &http.Client{Timeout: 8 * time.Second},
		db:       db,
		settings: settings,
		sources: []lookupSource{
			off("Open Food Facts", "world.openfoodfacts.org"),
			off("Open Beauty Facts", "world.openbeautyfacts.org"),
			off("Open Products Facts", "world.openproductsfacts.org"),
			off("Open Pet Food Facts", "world.openpetfoodfacts.org"),
			{name: "UPCitemdb", fn: upcItemDBLookup},
		},
	}
}

// Lookup resolves a barcode across:
//  1. Permanent PostgreSQL hit cache (never pays twice for a found barcode)
//  2. Fast Redis cache
//  3. Free Open Facts + UPCitemdb providers (concurrent)
//  4. Pluggable commercial API tier waterfall (Barcode Lookup / Go-UPC / EAN-Search)
//     — only called when all free providers miss!
func (p *ProductLookup) Lookup(ctx context.Context, code string) (*LookupResult, error) {
	code = strings.TrimSpace(code)
	if !reCode.MatchString(code) {
		return &LookupResult{Code: code, Sources: []LookupSource{}}, nil
	}

	// Tier 0: Permanent PostgreSQL hit cache (survives Redis flushes/restarts).
	if cached, ok := p.loadPermanentCache(code); ok {
		return cached, nil
	}

	// Tier 0b: Redis cache (fast hit or short negative cache).
	cacheKey := "barcode:lookup:" + code
	if raw, err := repository.GetCache(cacheKey); err == nil && raw != "" {
		var cached LookupResult
		if json.Unmarshal([]byte(raw), &cached) == nil {
			// If Redis cached a miss earlier, skip negative cache whenever commercial
			// providers are now configured so newly added API keys work immediately.
			if cached.Found || !p.hasAnyCommercialProvider() {
				cached.Cached = true
				cached.CacheLayer = "redis"
				return &cached, nil
			}
		}
	}

	// Tier 1: Free public providers (concurrent).
	var (
		mu        sync.Mutex
		hits      []*lookupHit
		responded bool
		wg        sync.WaitGroup
	)
	for _, src := range p.sources {
		wg.Add(1)
		go func(s lookupSource) {
			defer wg.Done()
			h, err := s.fn(ctx, p.client, code)
			mu.Lock()
			if err == nil {
				responded = true
				if h != nil {
					hits = append(hits, h)
				}
			}
			mu.Unlock()
		}(src)
	}
	wg.Wait()

	res := mergeHits(code, hits)

	// Tier 2: Pluggable Commercial API Tier (sequential waterfall — only runs when Tier 1 missed!).
	if !res.Found {
		if commHit, commResponded := p.lookupCommercialWaterfall(ctx, code); commHit != nil {
			hits = append(hits, commHit)
			res = mergeHits(code, hits)
			responded = true
		} else if commResponded {
			responded = true
		}
	}

	if res.Found {
		// Persist permanently in PostgreSQL so we never pay twice for this barcode.
		p.savePermanentCache(res)
	}

	if encoded, err := json.Marshal(res); err == nil && (res.Found || responded) {
		ttl := 15 * time.Minute
		if res.Found {
			ttl = 30 * 24 * time.Hour
		}
		_ = repository.SetCache(cacheKey, string(encoded), ttl)
	}
	return res, nil
}

func (p *ProductLookup) hasAnyCommercialProvider() bool {
	for _, spec := range commercialRegistry {
		if key, _ := p.resolveCommercialKey(spec); key != "" {
			return true
		}
	}
	return false
}

func getJSON(ctx context.Context, c *http.Client, u string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", lookupUserAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("status %d", resp.StatusCode)
	}
	return resp.StatusCode, json.Unmarshal(body, out)
}

func openFactsLookup(ctx context.Context, c *http.Client, label, host, code string) (*lookupHit, error) {
	var out struct {
		Status  int `json:"status"`
		Product struct {
			ProductName   string   `json:"product_name"`
			ProductNameEN string   `json:"product_name_en"`
			GenericName   string   `json:"generic_name"`
			Brands        string   `json:"brands"`
			Quantity      string   `json:"quantity"`
			Categories    string   `json:"categories"`
			CategoriesTag []string `json:"categories_tags"`
			Image         string   `json:"image_front_url"`
		} `json:"product"`
	}
	u := fmt.Sprintf("https://%s/api/v2/product/%s.json?fields=product_name,product_name_en,generic_name,brands,quantity,categories,categories_tags,image_front_url", host, url.PathEscape(code))
	if _, err := getJSON(ctx, c, u, &out); err != nil || out.Status != 1 {
		return nil, err
	}
	pr := out.Product
	name := firstNonEmpty(pr.ProductNameEN, pr.ProductName)
	cats := splitList(pr.Categories)
	var path []string
	for _, t := range pr.CategoriesTag {
		if i := strings.Index(t, ":"); i >= 0 {
			t = t[i+1:]
		}
		label := humanize(strings.ReplaceAll(t, "-", " "))
		cats = append(cats, label)
		path = append(path, label)
	}
	return &lookupHit{
		source:      LookupSource{Name: label, URL: fmt.Sprintf("https://%s/product/%s", host, url.PathEscape(code))},
		name:        name,
		brand:       firstOf(splitList(pr.Brands)),
		size:        normalizeSize(pr.Quantity),
		description: pr.GenericName,
		image:       pr.Image,
		categories:  cats,
		path:        path,
		rank:        1,
	}, nil
}

func upcItemDBLookup(ctx context.Context, c *http.Client, code string) (*lookupHit, error) {
	var out struct {
		Code  string `json:"code"`
		Items []struct {
			Title    string   `json:"title"`
			Brand    string   `json:"brand"`
			Size     string   `json:"size"`
			Category string   `json:"category"`
			Images   []string `json:"images"`
		} `json:"items"`
	}
	u := "https://api.upcitemdb.com/prod/trial/lookup?upc=" + url.QueryEscape(code)
	if _, err := getJSON(ctx, c, u, &out); err != nil || len(out.Items) == 0 {
		return nil, err
	}
	it := out.Items[0]
	img := ""
	for _, im := range it.Images {
		if strings.HasPrefix(im, "https://") {
			img = im
			break
		}
	}
	return &lookupHit{
		source:     LookupSource{Name: "UPCitemdb", URL: "https://www.upcitemdb.com/upc/" + url.PathEscape(code)},
		name:       it.Title,
		brand:      it.Brand,
		size:       normalizeSize(it.Size),
		image:      img,
		categories: splitPath(it.Category),
		path:       splitPath(it.Category),
		rank:       2,
	}, nil
}

// --- merging & cleaning ---------------------------------------------------

var (
	reNoiseWords = regexp.MustCompile(`(?i)\b(new|brand new|original|genuine|authentic|hot sale|free shipping|lot of \d+|pack of \d+)\b`)
	reMarketTail = regexp.MustCompile(`(?i)\b(cheap|wholesale|discount|bulk|clearance|best price|sale|buy now|dollar ?item)\b.*$`)
	// A pack-count marker ends the real title on marketplace listings; what
	// follows is keyword filler ("(6-Pack) Facial Cheap Wholesale ...").
	reParenPack   = regexp.MustCompile(`(?i)\(\s*\d+\s*-?\s*(pack|pcs|pieces|count|ct)\s*\).*$`)
	reModelNumber = regexp.MustCompile(`\b\d{5,}\b`)
	reSpaces      = regexp.MustCompile(`\s+`)
	reSizeInText  = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(ml|l|g|kg|mg|oz|fl\.? ?oz|lb|cl|pcs|pc)\b`)
)

// cleanTitle turns a marketplace listing title into a shelf name.
func cleanTitle(s string) string {
	s = reMarketTail.ReplaceAllString(s, "")
	s = reParenPack.ReplaceAllString(s, "")
	s = reNoiseWords.ReplaceAllString(s, "")
	s = reModelNumber.ReplaceAllString(s, "")
	s = reSizeInText.ReplaceAllStringFunc(s, normalizeSize)
	s = reSpaces.ReplaceAllString(s, " ")
	s = strings.Trim(s, " -,|/")
	// Keep it a sensible length for a product name.
	if words := strings.Fields(s); len(words) > 10 {
		s = strings.Join(words[:10], " ")
	}
	return s
}

func normalizeSize(s string) string {
	m := reSizeInText.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return strings.TrimSpace(s)
	}
	unit := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(m[2], ".", ""), " ", ""))
	switch unit {
	case "l":
		unit = "L"
	case "floz":
		unit = "fl oz"
	}
	return strings.ReplaceAll(m[1], ",", ".") + " " + unit
}

// titleCase fixes ALL-CAPS names ("VASELINE" -> "Vaseline") without touching
// mixed-case brand styling.
func titleCase(s string) string {
	hasLower := strings.IndexFunc(s, unicode.IsLower) >= 0
	if hasLower {
		return s
	}
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		if reSizeInText.MatchString(w) {
			continue
		}
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

func mergeHits(code string, hits []*lookupHit) *LookupResult {
	res := &LookupResult{Code: code, Sources: []LookupSource{}}
	if len(hits) == 0 {
		return res
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].rank < hits[j].rank })

	for _, h := range hits {
		res.Sources = append(res.Sources, h.source)
		if res.Brand == "" && h.brand != "" {
			res.Brand = titleCase(strings.TrimSpace(h.brand))
		}
		if res.Size == "" && h.size != "" {
			res.Size = h.size
		}
		if res.ImageURL == "" && strings.HasPrefix(h.image, "https://") {
			res.ImageURL = h.image
		}
		if res.Description == "" && h.description != "" && len(h.description) < 300 {
			res.Description = strings.TrimSpace(h.description)
		}
		res.Categories = append(res.Categories, h.categories...)
	}

	// Name: the most descriptive cleaned candidate. A curated name that is just
	// the brand ("VASELINE") loses to a fuller cleaned listing title.
	best := ""
	for _, h := range hits {
		cand := titleCase(cleanTitle(h.name))
		if cand == "" {
			continue
		}
		if best == "" || (wordCount(best) <= 1 && wordCount(cand) > 1) {
			best = cand
		}
	}
	if best != "" && res.Brand != "" && !strings.Contains(strings.ToLower(best), strings.ToLower(res.Brand)) {
		best = res.Brand + " " + best
	}
	if res.Size == "" {
		if m := reSizeInText.FindString(best); m != "" {
			res.Size = normalizeSize(m)
		}
	}
	if best != "" && res.Size != "" && !strings.Contains(strings.ToLower(strings.ReplaceAll(best, " ", "")), strings.ToLower(strings.ReplaceAll(res.Size, " ", ""))) {
		best = best + " " + res.Size
	}
	res.Name = best
	res.Found = best != ""
	res.GlobalPath, res.GlobalCategory, res.GlobalSubCategory = pickGlobalCategory(hits, best)
	res.Categories = dedupe(res.Categories, 12)
	res.SuggestedSKU = suggestSKU(res.Brand, best, res.Size)
	return res
}

func suggestSKU(brand, name, size string) string {
	words := []string{}
	add := func(s string) {
		for _, w := range strings.FieldsFunc(strings.ToUpper(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if len(words) >= 4 {
				return
			}
			dup := false
			for _, x := range words {
				if x == w {
					dup = true
				}
			}
			if !dup {
				words = append(words, w)
			}
		}
	}
	add(brand)
	add(strings.ReplaceAll(strings.ToLower(name), strings.ToLower(size), ""))
	if size != "" {
		words = append(words, strings.ToUpper(strings.ReplaceAll(size, " ", "")))
	}
	sku := strings.Join(words, "-")
	if len(sku) > 40 {
		sku = sku[:40]
	}
	return strings.Trim(sku, "-")
}

// SuggestCategory picks the local category whose theme best matches the
// lookup's categories and name. Returns 0 when nothing fits.
func SuggestCategory(res *LookupResult, local map[uint]string) uint {
	text := strings.ToLower(res.Name + " " + strings.Join(res.Categories, " "))
	themes := map[string][]string{
		"personal care": {"beauty", "skin", "lotion", "cosmetic", "shampoo", "soap", "hair", "deodorant", "toothpaste", "oral", "body", "moisturi", "cream", "perfume", "shower", "hygiene"},
		"beverage":      {"drink", "beverage", "juice", "soda", "water", "coffee", "tea", "cola", "energy drink"},
		"dairy":         {"milk", "cheese", "yogurt", "yoghurt", "butter", "bread", "bakery", "dairy", "cake"},
		"bakery":        {"bread", "bakery", "bun", "cake"},
		"snack":         {"snack", "biscuit", "cookie", "chips", "crisps", "chocolate", "candy", "confection", "noodle"},
		"confection":    {"chocolate", "candy", "confection", "sweet"},
		"household":     {"detergent", "cleaning", "cleaner", "dish", "laundry", "bleach", "household", "insecticide", "air freshener"},
		"cleaning":      {"detergent", "cleaning", "cleaner", "dish", "laundry", "bleach"},
		"baby":          {"baby", "diaper", "nappy", "infant", "toddler"},
		"grocer":        {"rice", "flour", "oil", "sugar", "salt", "spice", "pasta", "lentil", "food", "grocery", "cereal", "sauce"},
		"hardware":      {"tool", "wire", "cable", "tape", "screw", "packaging", "hardware", "battery"},
	}
	var bestID uint
	best := 0
	for id, name := range local {
		lname := strings.ToLower(name)
		score := 0
		for theme, words := range themes {
			if !strings.Contains(lname, theme) {
				continue
			}
			for _, w := range words {
				if strings.Contains(text, w) {
					score++
				}
			}
		}
		if score > best || (score == best && score > 0 && id < bestID) {
			best, bestID = score, id
		}
	}
	return bestID
}

// pickGlobalCategory reduces a source taxonomy to a store-shaped pair: a broad
// category and a specific sub-category.
//
// Curated databases (Open Food/Beauty/... Facts) are trusted as given.
// Marketplace taxonomies (UPCitemdb) are seller-assigned and often wrong at
// the leaf (a lotion filed under "Body Powder"), so their sub-category must
// share a word with the product's own name; otherwise we step up to the
// deepest level that does, or to the level just below the category.
//
// "Health & Beauty > Personal Care > Cosmetics > Skin Care > Body Powder" for
// "Vaseline Lotion 400 ml Dry Skin Repair" becomes ("Personal Care", "Skin Care").
func pickGlobalCategory(hits []*lookupHit, productName string) ([]string, string, string) {
	var path []string
	curated := false
	for _, h := range hits {
		p := dedupe(h.path, 10)
		// Prefer a curated path with at least two levels over a longer marketplace one.
		if h.rank == 1 && len(p) >= 2 && (!curated || len(p) > len(path)) {
			path, curated = p, true
			continue
		}
		if !curated && len(p) > len(path) {
			path = p
		}
	}
	if len(path) == 0 {
		return nil, "", ""
	}
	if len(path) == 1 {
		return path, path[0], ""
	}
	catIdx := 0
	if len(path) >= 3 {
		catIdx = 1 // the top level is usually a department ("Health & Beauty")
	}
	category := path[catIdx]
	if curated {
		return path, category, path[len(path)-1]
	}
	words := nameWords(productName)
	for i := len(path) - 1; i > catIdx; i-- {
		if sharesWord(path[i], words) {
			return path, category, path[i]
		}
	}
	// Nothing deeper is confirmed by the name: use the level under the category
	// only when the path is short enough for it to be reliable.
	if catIdx+1 < len(path) && len(path) <= catIdx+2 {
		return path, category, path[catIdx+1]
	}
	return path, category, ""
}

func nameWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len(w) >= 4 {
			out[stem(w)] = true
		}
	}
	return out
}

func sharesWord(level string, words map[string]bool) bool {
	for _, w := range strings.FieldsFunc(strings.ToLower(level), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len(w) >= 4 && words[stem(w)] {
			return true
		}
	}
	return false
}

// stem is a tiny plural/suffix fold so "Lotions" matches "lotion".
func stem(w string) string {
	for _, suf := range []string{"ies", "es", "s"} {
		if strings.HasSuffix(w, suf) && len(w)-len(suf) >= 4 {
			return strings.TrimSuffix(w, suf)
		}
	}
	return w
}

// GlobalCategoryKey is the stable identity of a global category pair.
func GlobalCategoryKey(category, sub string) string {
	k := strings.ToLower(strings.TrimSpace(category))
	if s := strings.ToLower(strings.TrimSpace(sub)); s != "" {
		k += " > " + s
	}
	return k
}

func humanize(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

var reCode = regexp.MustCompile(`^\d{8,14}$`)

func wordCount(s string) int { return len(strings.Fields(s)) }

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}

func firstOf(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func splitPath(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ">") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func dedupe(v []string, max int) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range v {
		k := strings.ToLower(strings.TrimSpace(s))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, strings.TrimSpace(s))
		if len(out) >= max {
			break
		}
	}
	return out
}
