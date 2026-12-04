package services

import (
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/repository"

	"gorm.io/gorm"
)

// SearchOptions configures optional filtering and limits for global search.
type SearchOptions struct {
	Types []string
	Limit int
}

// SearchService orchestrates live global search across commerce entities.
type SearchService struct {
	db           *gorm.DB
	searchRepo   repository.SearchRepository
	productRepo  repository.ProductRepository
	userRepo     repository.UserRepository
	supplierRepo repository.SupplierRepository
	categoryRepo repository.CategoryRepository
}

// NewSearchService creates a new SearchService.
func NewSearchService(
	db *gorm.DB,
	searchRepo repository.SearchRepository,
	productRepo repository.ProductRepository,
	userRepo repository.UserRepository,
	supplierRepo repository.SupplierRepository,
	categoryRepo repository.CategoryRepository,
) *SearchService {
	return &SearchService{
		db:           db,
		searchRepo:   searchRepo,
		productRepo:  productRepo,
		userRepo:     userRepo,
		supplierRepo: supplierRepo,
		categoryRepo: categoryRepo,
	}
}

// Search performs a ranked, cross-entity global search with default limits.
func (s *SearchService) Search(query string) ([]repository.SearchResult, error) {
	return s.SearchWithOptions(query, SearchOptions{})
}

// SearchWithOptions performs a live, substring/prefix-aware, PII-safe global
// search across products, customers, orders, purchase orders, suppliers,
// categories, subcategories, batches, price books, promotions, locations, and staff.
func (s *SearchService) SearchWithOptions(query string, opts SearchOptions) ([]repository.SearchResult, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return []repository.SearchResult{}, nil
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = 45
	}
	if limit > 80 {
		limit = 80
	}

	allowed := make(map[string]bool, len(opts.Types))
	for _, rawType := range opts.Types {
		t := strings.ToLower(strings.TrimSpace(rawType))
		if t != "" && t != "all" {
			allowed[t] = true
		}
	}
	want := func(entityType string) bool {
		if len(allowed) == 0 {
			return true
		}
		return allowed[entityType]
	}

	perTypeCap := 8
	if len(allowed) == 1 {
		perTypeCap = limit
	}

	qLower := strings.ToLower(q)
	likePattern := "%" + qLower + "%"
	results := make([]repository.SearchResult, 0, limit)

	if want("product") {
		results = append(results, s.searchProducts(qLower, likePattern, perTypeCap)...)
	}
	if want("customer") || want("user") {
		results = append(results, s.searchUsers(qLower, want("customer"), want("user"), perTypeCap)...)
	}
	if want("order") {
		results = append(results, s.searchOrders(qLower, likePattern, perTypeCap)...)
	}
	if want("purchase_order") {
		results = append(results, s.searchPurchaseOrders(qLower, perTypeCap)...)
	}
	if want("supplier") {
		results = append(results, s.searchSuppliers(qLower, perTypeCap)...)
	}
	if want("category") {
		results = append(results, s.searchCategories(qLower, likePattern, perTypeCap)...)
	}
	if want("batch") {
		results = append(results, s.searchBatches(qLower, likePattern, perTypeCap)...)
	}
	if want("price_book") {
		results = append(results, s.searchPriceBooks(qLower, likePattern, perTypeCap)...)
	}
	if want("promotion") {
		results = append(results, s.searchPromotions(qLower, likePattern, perTypeCap)...)
	}
	if want("location") {
		results = append(results, s.searchLocations(qLower, likePattern, perTypeCap)...)
	}

	sort.SliceStable(results, func(i, j int) bool {
		if results[i].Rank != results[j].Rank {
			return results[i].Rank > results[j].Rank
		}
		if results[i].EntityType != results[j].EntityType {
			return entityPriority(results[i].EntityType) < entityPriority(results[j].EntityType)
		}
		return results[i].EntityID > results[j].EntityID
	})

	if len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

func entityPriority(entityType string) int {
	switch entityType {
	case "product":
		return 1
	case "customer":
		return 2
	case "order":
		return 3
	case "purchase_order":
		return 4
	case "supplier":
		return 5
	case "price_book":
		return 6
	case "promotion":
		return 7
	case "batch":
		return 8
	case "category":
		return 9
	case "location":
		return 10
	case "user":
		return 11
	default:
		return 99
	}
}

func scoreField(qLower, value string, exactBoost, prefixBoost, containsBoost float32) float32 {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" || qLower == "" {
		return 0
	}
	if v == qLower {
		return exactBoost
	}
	if strings.HasPrefix(v, qLower) {
		return prefixBoost
	}
	if strings.Contains(v, qLower) {
		return containsBoost
	}
	return 0
}

func maxFloat32(vals ...float32) float32 {
	var best float32
	for _, v := range vals {
		if v > best {
			best = v
		}
	}
	return best
}

func formatCompactNumber(v float64) string {
	if math.Abs(v-math.Round(v)) < 1e-6 {
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.4f", v), "0"), ".")
}

func (s *SearchService) searchProducts(qLower, likePattern string, capLimit int) []repository.SearchResult {
	var products []domain.Product
	// Also capture products whose alternate selling-unit barcode matches.
	var unitProductIDs []uint
	_ = s.db.Model(&domain.ProductUnit{}).
		Where("LOWER(barcode) LIKE ?", likePattern).
		Pluck("product_id", &unitProductIDs).Error

	query := s.db.Model(&domain.Product{}).
		Preload("Category").
		Preload("BaseUnit").
		Where(
			"LOWER(name) LIKE ? OR LOWER(sku) LIKE ? OR LOWER(barcode_upc) LIKE ? OR LOWER(brand) LIKE ? OR LOWER(description) LIKE ?",
			likePattern, likePattern, likePattern, likePattern, likePattern,
		)
	if len(unitProductIDs) > 0 {
		query = query.Or("id IN ?", unitProductIDs)
	}

	if err := query.Limit(capLimit * 3).Find(&products).Error; err != nil || len(products) == 0 {
		return nil
	}

	ids := make([]uint, 0, len(products))
	for _, p := range products {
		ids = append(ids, p.ID)
	}

	type stockAgg struct {
		ProductID uint
		TotalQty  float64
	}
	var aggs []stockAgg
	_ = s.db.Model(&domain.Batch{}).
		Select("product_id, COALESCE(SUM(quantity), 0) AS total_qty").
		Where("product_id IN ?", ids).
		Group("product_id").
		Scan(&aggs).Error
	stockByProduct := make(map[uint]float64, len(aggs))
	for _, a := range aggs {
		stockByProduct[a.ProductID] = a.TotalQty
	}

	hits := make([]repository.SearchResult, 0, len(products))
	for _, p := range products {
		rank := maxFloat32(
			scoreField(qLower, p.SKU, 100, 92, 78),
			scoreField(qLower, p.BarcodeUPC, 100, 90, 76),
			scoreField(qLower, p.Name, 96, 88, 72),
			scoreField(qLower, p.Brand, 75, 68, 56),
			scoreField(qLower, p.Description, 60, 54, 45),
		)
		if rank == 0 {
			rank = 85 // matched via alternate unit barcode
		}

		unitSym := strings.TrimSpace(p.BaseUnit.Symbol)
		if unitSym == "" {
			unitSym = "ea"
		}
		stock := stockByProduct[p.ID]
		stockBadge := fmt.Sprintf("%s %s", formatCompactNumber(stock), unitSym)
		if stock <= 0 {
			stockBadge = "Out of stock"
		}

		subParts := []string{p.SKU}
		if p.Category.Name != "" {
			subParts = append(subParts, p.Category.Name)
		} else if p.Brand != "" {
			subParts = append(subParts, p.Brand)
		}

		routeKey := p.SKU
		if routeKey == "" {
			routeKey = strconv.FormatUint(uint64(p.ID), 10)
		}

		hits = append(hits, repository.SearchResult{
			EntityType: "product",
			EntityID:   p.ID,
			Title:      p.Name,
			Subtitle:   strings.Join(subParts, " · "),
			Badge:      stockBadge,
			Meta:       fmt.Sprintf("%.2f / %s", p.SellingPrice, unitSym),
			Route:      "/products/" + url.PathEscape(routeKey),
			Content:    p.GetSearchableContent(),
			Rank:       rank,
			Entity:     p,
		})
	}

	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Rank > hits[j].Rank })
	if len(hits) > capLimit {
		hits = hits[:capLimit]
	}
	return hits
}

func (s *SearchService) searchUsers(qLower string, wantCustomers, wantStaff bool, capLimit int) []repository.SearchResult {
	// Load active users with Role + LoyaltyAccount; AfterFind transparently
	// decrypts FirstName, LastName, Email, and PhoneNumber so PII search works.
	var users []domain.User
	if err := s.db.Preload("Role").Preload("LoyaltyAccount").Order("id DESC").Limit(500).Find(&users).Error; err != nil {
		return nil
	}

	var customerHits []repository.SearchResult
	var staffHits []repository.SearchResult

	for _, u := range users {
		roleName := strings.TrimSpace(u.Role.Name)
		if roleName == "" {
			roleName = strings.TrimSpace(u.LegacyRole)
		}
		isCustomer := strings.EqualFold(roleName, "customer")
		if isCustomer && !wantCustomers {
			continue
		}
		if !isCustomer && !wantStaff {
			continue
		}

		fullName := strings.TrimSpace(strings.TrimSpace(u.FirstName) + " " + strings.TrimSpace(u.LastName))
		rank := maxFloat32(
			scoreField(qLower, fullName, 96, 86, 72),
			scoreField(qLower, u.FirstName, 92, 84, 70),
			scoreField(qLower, u.LastName, 90, 82, 68),
			scoreField(qLower, u.PhoneNumber, 98, 88, 76),
			scoreField(qLower, u.Email, 94, 84, 70),
			scoreField(qLower, u.Username, 92, 82, 68),
		)
		if rank == 0 {
			continue
		}

		title := fullName
		if title == "" {
			title = u.Username
		}
		subParts := []string{}
		if u.PhoneNumber != "" {
			subParts = append(subParts, u.PhoneNumber)
		}
		if u.Email != "" {
			subParts = append(subParts, u.Email)
		}
		if len(subParts) == 0 && u.Username != "" && u.Username != title {
			subParts = append(subParts, "@"+u.Username)
		}

		if isCustomer {
			badge := "Customer"
			meta := ""
			if u.LoyaltyAccount != nil {
				if u.LoyaltyAccount.Tier != "" {
					badge = u.LoyaltyAccount.Tier
				}
				meta = fmt.Sprintf("%d pts", u.LoyaltyAccount.Points)
			}
			customerHits = append(customerHits, repository.SearchResult{
				EntityType: "customer",
				EntityID:   u.ID,
				Title:      title,
				Subtitle:   strings.Join(subParts, " · "),
				Badge:      badge,
				Meta:       meta,
				Route:      "/crm?view=customers",
				Content:    strings.TrimSpace(title + " " + u.PhoneNumber + " " + u.Email),
				Rank:       rank,
				Entity: map[string]interface{}{
					"ID":          u.ID,
					"Username":    u.Username,
					"FirstName":   u.FirstName,
					"LastName":    u.LastName,
					"Email":       u.Email,
					"PhoneNumber": u.PhoneNumber,
					"Role":        roleName,
				},
			})
		} else {
			if roleName == "" {
				roleName = "Staff"
			}
			staffHits = append(staffHits, repository.SearchResult{
				EntityType: "user",
				EntityID:   u.ID,
				Title:      title,
				Subtitle:   strings.Join(subParts, " · "),
				Badge:      roleName,
				Route:      "/users",
				Content:    strings.TrimSpace(title + " " + u.Username + " " + roleName),
				Rank:       rank,
				Entity: map[string]interface{}{
					"ID":       u.ID,
					"Username": u.Username,
					"Role":     roleName,
				},
			})
		}
	}

	sort.SliceStable(customerHits, func(i, j int) bool { return customerHits[i].Rank > customerHits[j].Rank })
	if len(customerHits) > capLimit {
		customerHits = customerHits[:capLimit]
	}
	sort.SliceStable(staffHits, func(i, j int) bool { return staffHits[i].Rank > staffHits[j].Rank })
	if len(staffHits) > capLimit {
		staffHits = staffHits[:capLimit]
	}
	return append(customerHits, staffHits...)
}

func (s *SearchService) searchOrders(qLower, likePattern string, capLimit int) []repository.SearchResult {
	var orders []domain.Order
	query := s.db.Model(&domain.Order{}).
		Preload("Customer").
		Where(
			"LOWER(order_number) LIKE ? OR LOWER(offline_order_ref) LIKE ? OR LOWER(status) LIKE ? OR LOWER(payment_method) LIKE ?",
			likePattern, likePattern, likePattern, likePattern,
		)

	cleanedID := strings.TrimPrefix(strings.TrimPrefix(qLower, "ord-"), "#")
	if idNum, err := strconv.ParseUint(cleanedID, 10, 64); err == nil && idNum > 0 {
		query = query.Or("id = ?", idNum)
	}

	if err := query.Order("order_date DESC").Limit(capLimit * 2).Find(&orders).Error; err != nil || len(orders) == 0 {
		return nil
	}

	hits := make([]repository.SearchResult, 0, len(orders))
	for _, o := range orders {
		rank := maxFloat32(
			scoreField(qLower, o.OrderNumber, 100, 92, 78),
			scoreField(qLower, o.OfflineOrderRef, 95, 86, 72),
			scoreField(qLower, o.Status, 65, 60, 50),
			scoreField(qLower, o.PaymentMethod, 62, 58, 48),
		)
		if rank == 0 {
			rank = 80 // matched by numeric ID
		}

		custName := "Walk-in"
		if o.Customer != nil {
			full := strings.TrimSpace(o.Customer.FirstName + " " + o.Customer.LastName)
			if full != "" {
				custName = full
			} else if o.Customer.Username != "" {
				custName = o.Customer.Username
			}
		}

		dateLabel := ""
		if !o.OrderDate.IsZero() {
			dateLabel = o.OrderDate.Format("02 Jan 2006")
		}
		subParts := []string{custName}
		if o.PaymentMethod != "" {
			subParts = append(subParts, strings.ToUpper(o.PaymentMethod))
		}
		if dateLabel != "" {
			subParts = append(subParts, dateLabel)
		}

		hits = append(hits, repository.SearchResult{
			EntityType: "order",
			EntityID:   o.ID,
			Title:      o.OrderNumber,
			Subtitle:   strings.Join(subParts, " · "),
			Badge:      o.Status,
			Meta:       fmt.Sprintf("%.2f", o.TotalAmount),
			Route:      "/orders/" + url.PathEscape(o.OrderNumber),
			Content:    fmt.Sprintf("%s %s %s", o.OrderNumber, custName, o.Status),
			Rank:       rank,
			Entity:     o,
		})
	}

	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Rank > hits[j].Rank })
	if len(hits) > capLimit {
		hits = hits[:capLimit]
	}
	return hits
}

func (s *SearchService) searchPurchaseOrders(qLower string, capLimit int) []repository.SearchResult {
	var pos []domain.PurchaseOrder
	if err := s.db.Preload("Supplier").Preload("PurchaseOrderItems").Order("id DESC").Limit(120).Find(&pos).Error; err != nil {
		return nil
	}

	isPOQuery := strings.HasPrefix(qLower, "po")
	cleanedID := strings.TrimLeft(strings.TrimPrefix(strings.TrimPrefix(qLower, "po-"), "po"), "# -")
	parsedID, hasParsedID := uint64(0), false
	if v, err := strconv.ParseUint(cleanedID, 10, 64); err == nil && v > 0 {
		parsedID = v
		hasParsedID = true
	}

	hits := make([]repository.SearchResult, 0, capLimit)
	for _, po := range pos {
		poCode := fmt.Sprintf("PO-%d", po.ID)
		poCodeHash := fmt.Sprintf("PO-#%d", po.ID)
		rank := maxFloat32(
			scoreField(qLower, poCode, 100, 92, 80),
			scoreField(qLower, poCodeHash, 100, 90, 78),
			scoreField(qLower, po.Supplier.Name, 84, 76, 64),
			scoreField(qLower, po.Status, 64, 58, 48),
		)
		if hasParsedID && uint64(po.ID) == parsedID {
			if isPOQuery {
				rank = maxFloat32(rank, 98)
			} else {
				rank = maxFloat32(rank, 72)
			}
		} else if isPOQuery && (qLower == "po" || qLower == "po-" || qLower == "po#") {
			rank = maxFloat32(rank, 75)
		}
		if rank == 0 {
			continue
		}

		total := 0.0
		for _, item := range po.PurchaseOrderItems {
			total += item.OrderedQuantity * item.UnitPrice
		}
		supplierName := po.Supplier.Name
		if supplierName == "" {
			supplierName = fmt.Sprintf("Supplier #%d", po.SupplierID)
		}
		hits = append(hits, repository.SearchResult{
			EntityType: "purchase_order",
			EntityID:   po.ID,
			Title:      poCode,
			Subtitle:   fmt.Sprintf("%s · %d items", supplierName, len(po.PurchaseOrderItems)),
			Badge:      po.Status,
			Meta:       fmt.Sprintf("%.2f", total),
			Route:      fmt.Sprintf("/purchase-orders/%d", po.ID),
			Content:    fmt.Sprintf("%s %s %s", poCode, supplierName, po.Status),
			Rank:       rank,
			Entity:     po,
		})
	}

	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Rank > hits[j].Rank })
	if len(hits) > capLimit {
		hits = hits[:capLimit]
	}
	return hits
}

func (s *SearchService) searchSuppliers(qLower string, capLimit int) []repository.SearchResult {
	var suppliers []domain.Supplier
	if err := s.db.Order("name ASC").Limit(250).Find(&suppliers).Error; err != nil {
		return nil
	}

	hits := make([]repository.SearchResult, 0, capLimit)
	for _, sup := range suppliers {
		rank := maxFloat32(
			scoreField(qLower, sup.Name, 96, 88, 74),
			scoreField(qLower, sup.ContactPerson, 84, 76, 64),
			scoreField(qLower, sup.Phone, 90, 82, 70),
			scoreField(qLower, sup.Email, 86, 78, 66),
		)
		if rank == 0 {
			continue
		}

		subParts := []string{}
		if sup.ContactPerson != "" {
			subParts = append(subParts, sup.ContactPerson)
		}
		if sup.Phone != "" {
			subParts = append(subParts, sup.Phone)
		} else if sup.Email != "" {
			subParts = append(subParts, sup.Email)
		}

		hits = append(hits, repository.SearchResult{
			EntityType: "supplier",
			EntityID:   sup.ID,
			Title:      sup.Name,
			Subtitle:   strings.Join(subParts, " · "),
			Badge:      "Supplier",
			Route:      fmt.Sprintf("/suppliers/%d", sup.ID),
			Content:    strings.TrimSpace(sup.Name + " " + sup.ContactPerson),
			Rank:       rank,
			Entity:     sup,
		})
	}

	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Rank > hits[j].Rank })
	if len(hits) > capLimit {
		hits = hits[:capLimit]
	}
	return hits
}

func (s *SearchService) searchCategories(qLower, likePattern string, capLimit int) []repository.SearchResult {
	hits := make([]repository.SearchResult, 0, capLimit)

	var categories []domain.Category
	if err := s.db.Where("LOWER(name) LIKE ?", likePattern).Limit(capLimit).Find(&categories).Error; err == nil {
		for _, cat := range categories {
			hits = append(hits, repository.SearchResult{
				EntityType: "category",
				EntityID:   cat.ID,
				Title:      cat.Name,
				Subtitle:   "Product Category",
				Badge:      "Category",
				Route:      "/catalog",
				Content:    cat.Name,
				Rank:       scoreField(qLower, cat.Name, 88, 80, 66),
				Entity:     cat,
			})
		}
	}

	var subCategories []domain.SubCategory
	if err := s.db.Preload("Category").Where("LOWER(name) LIKE ?", likePattern).Limit(capLimit).Find(&subCategories).Error; err == nil {
		for _, sub := range subCategories {
			parent := "Sub-category"
			if sub.Category.Name != "" {
				parent = "in " + sub.Category.Name
			}
			hits = append(hits, repository.SearchResult{
				EntityType: "category",
				EntityID:   sub.ID,
				Title:      sub.Name,
				Subtitle:   parent,
				Badge:      "Sub-Category",
				Route:      fmt.Sprintf("/sub-categories/%d", sub.ID),
				Content:    strings.TrimSpace(sub.Name + " " + sub.Category.Name),
				Rank:       scoreField(qLower, sub.Name, 84, 76, 62),
				Entity:     sub,
			})
		}
	}

	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Rank > hits[j].Rank })
	if len(hits) > capLimit {
		hits = hits[:capLimit]
	}
	return hits
}

func (s *SearchService) searchBatches(qLower, likePattern string, capLimit int) []repository.SearchResult {
	var batches []domain.Batch
	if err := s.db.Preload("Product.BaseUnit").Preload("Location").
		Where("LOWER(batch_number) LIKE ?", likePattern).
		Order("quantity DESC, id DESC").
		Limit(capLimit * 2).
		Find(&batches).Error; err != nil || len(batches) == 0 {
		return nil
	}

	hits := make([]repository.SearchResult, 0, len(batches))
	for _, b := range batches {
		unitSym := strings.TrimSpace(b.Product.BaseUnit.Symbol)
		if unitSym == "" {
			unitSym = "ea"
		}
		subParts := []string{}
		if b.Product.Name != "" {
			subParts = append(subParts, b.Product.Name)
		}
		if b.Location.Name != "" {
			subParts = append(subParts, b.Location.Name)
		}
		hits = append(hits, repository.SearchResult{
			EntityType: "batch",
			EntityID:   b.ID,
			Title:      b.BatchNumber,
			Subtitle:   strings.Join(subParts, " · "),
			Badge:      fmt.Sprintf("%s %s", formatCompactNumber(b.Quantity), unitSym),
			Meta:       fmt.Sprintf("Cost %.2f", b.UnitCost),
			Route:      "/operations?task=batches",
			Content:    fmt.Sprintf("%s %s %s", b.BatchNumber, b.Product.Name, b.Product.SKU),
			Rank:       scoreField(qLower, b.BatchNumber, 96, 86, 72),
			Entity:     b,
		})
	}

	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Rank > hits[j].Rank })
	if len(hits) > capLimit {
		hits = hits[:capLimit]
	}
	return hits
}

func (s *SearchService) searchPriceBooks(qLower, likePattern string, capLimit int) []repository.SearchResult {
	var books []domain.PriceBook
	if err := s.db.Where("LOWER(code) LIKE ? OR LOWER(name) LIKE ? OR LOWER(description) LIKE ?", likePattern, likePattern, likePattern).
		Limit(capLimit).
		Find(&books).Error; err != nil || len(books) == 0 {
		return nil
	}

	hits := make([]repository.SearchResult, 0, len(books))
	for _, pb := range books {
		status := "Active"
		if !pb.IsActive {
			status = "Inactive"
		}
		hits = append(hits, repository.SearchResult{
			EntityType: "price_book",
			EntityID:   pb.ID,
			Title:      pb.Name,
			Subtitle:   fmt.Sprintf("%s · %s", pb.Code, pb.Currency),
			Badge:      status,
			Route:      "/pricing",
			Content:    fmt.Sprintf("%s %s %s", pb.Code, pb.Name, pb.Description),
			Rank: maxFloat32(
				scoreField(qLower, pb.Code, 96, 88, 76),
				scoreField(qLower, pb.Name, 92, 84, 72),
				scoreField(qLower, pb.Description, 65, 58, 50),
			),
			Entity: pb,
		})
	}
	return hits
}

func (s *SearchService) searchPromotions(qLower, likePattern string, capLimit int) []repository.SearchResult {
	var promos []domain.Promotion
	if err := s.db.Where("archived_at IS NULL AND (LOWER(name) LIKE ? OR LOWER(description) LIKE ?)", likePattern, likePattern).
		Limit(capLimit).
		Find(&promos).Error; err != nil || len(promos) == 0 {
		return nil
	}

	hits := make([]repository.SearchResult, 0, len(promos))
	for _, promo := range promos {
		status := "Active"
		if !promo.IsActive {
			status = "Paused"
		}
		meta := fmt.Sprintf("-%.2f", promo.DiscountValue)
		if promo.DiscountType == "PERCENTAGE" {
			meta = fmt.Sprintf("%s%% off", formatCompactNumber(promo.DiscountValue))
		}
		hits = append(hits, repository.SearchResult{
			EntityType: "promotion",
			EntityID:   promo.ID,
			Title:      promo.Name,
			Subtitle:   promo.Description,
			Badge:      status,
			Meta:       meta,
			Route:      "/promotions",
			Content:    fmt.Sprintf("%s %s", promo.Name, promo.Description),
			Rank: maxFloat32(
				scoreField(qLower, promo.Name, 90, 82, 68),
				scoreField(qLower, promo.Description, 64, 56, 48),
			),
			Entity: promo,
		})
	}
	return hits
}

func (s *SearchService) searchLocations(qLower, likePattern string, capLimit int) []repository.SearchResult {
	var locations []domain.Location
	if err := s.db.Where("LOWER(name) LIKE ? OR LOWER(address) LIKE ?", likePattern, likePattern).
		Limit(capLimit).
		Find(&locations).Error; err != nil || len(locations) == 0 {
		return nil
	}

	hits := make([]repository.SearchResult, 0, len(locations))
	for _, loc := range locations {
		hits = append(hits, repository.SearchResult{
			EntityType: "location",
			EntityID:   loc.ID,
			Title:      loc.Name,
			Subtitle:   loc.Address,
			Badge:      "Location",
			Route:      fmt.Sprintf("/locations/%d", loc.ID),
			Content:    strings.TrimSpace(loc.Name + " " + loc.Address),
			Rank: maxFloat32(
				scoreField(qLower, loc.Name, 88, 80, 68),
				scoreField(qLower, loc.Address, 62, 56, 48),
			),
			Entity: loc,
		})
	}
	return hits
}
