package services

import (
	"testing"
	"time"

	"inventory/backend/internal/domain"

	"gorm.io/gorm"
)

func setupSearchTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db := setupUnitsTestDB(t)
	if err := db.AutoMigrate(
		&domain.Role{},
		&domain.User{},
		&domain.LoyaltyAccount{},
		&domain.Category{},
		&domain.SubCategory{},
		&domain.Supplier{},
		&domain.Order{},
		&domain.PurchaseOrder{},
		&domain.PurchaseOrderItem{},
		&domain.PriceBook{},
		&domain.Promotion{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func TestSearchService_GlobalLiveSearch(t *testing.T) {
	db := setupSearchTestDB(t)

	custRole := domain.Role{Name: "Customer"}
	adminRole := domain.Role{Name: "Admin"}
	db.Create(&custRole)
	db.Create(&adminRole)

	customer := domain.User{
		Username:    "rafiq.traders",
		RoleID:      custRole.ID,
		IsActive:    true,
		FirstName:   "Rafiqul",
		LastName:    "Islam",
		Email:       "rafiq@dhakaelectric.com",
		PhoneNumber: "+8801711223344",
	}
	db.Create(&customer)
	db.Create(&domain.LoyaltyAccount{UserID: customer.ID, Points: 1250, Tier: "Gold"})

	staff := domain.User{
		Username:  "awal.gazi",
		RoleID:    adminRole.ID,
		IsActive:  true,
		FirstName: "Awal",
		LastName:  "Gazi",
		Email:     "awal@matin.com",
	}
	db.Create(&staff)

	dimLen := domain.UnitDimension{Code: "length", Name: "Length"}
	db.Create(&dimLen)
	meter := domain.Unit{Code: "m", Name: "Meter", Symbol: "m", DimensionID: dimLen.ID, Factor: 1}
	coil := domain.Unit{Code: "coil", Name: "Coil", Symbol: "coil", DimensionID: dimLen.ID, Factor: 100}
	db.Create(&meter)
	db.Create(&coil)

	cat := domain.Category{Name: "Electrical Wires"}
	db.Create(&cat)
	subCat := domain.SubCategory{Name: "Copper Cables", CategoryID: cat.ID}
	db.Create(&subCat)

	sup := domain.Supplier{Name: "BRB Cable Industries", ContactPerson: "Kamal Uddin", Phone: "+8801819001122"}
	db.Create(&sup)

	loc := domain.Location{Name: "Main Dhaka Warehouse", Address: "Nawabpur Road"}
	db.Create(&loc)

	prod := domain.Product{
		SKU:             "BRB-WIRE-15RM",
		Name:            "BRB Copper Wire 1.5 RM",
		Brand:           "BRB",
		CategoryID:      cat.ID,
		SubCategoryID:   &subCat.ID,
		SupplierID:      sup.ID,
		LocationID:      loc.ID,
		BaseUnitID:      &meter.ID,
		AllowFractional: true,
		SellingPrice:    62,
		BarcodeUPC:      "8901234500015",
		Status:          "Active",
	}
	db.Create(&prod)
	db.Create(&domain.ProductUnit{
		ProductID: prod.ID,
		UnitID:    coil.ID,
		Factor:    100,
		Price:     5800,
		Barcode:   "COIL-15RM-999",
		IsActive:  true,
	})
	db.Create(&domain.Batch{
		ProductID:   prod.ID,
		LocationID:  loc.ID,
		BatchNumber: "BATCH-COIL-01",
		Quantity:    500,
		UnitCost:    48,
	})

	order := domain.Order{
		OrderNumber:   "ORD-2026-0099",
		UserID:        staff.ID,
		CustomerID:    &customer.ID,
		TotalAmount:   6200,
		Status:        "COMPLETED",
		PaymentMethod: "cash",
		OrderDate:     time.Now(),
	}
	db.Create(&order)

	po := domain.PurchaseOrder{
		SupplierID: sup.ID,
		Status:     "SENT",
		OrderDate:  time.Now(),
		CreatedBy:  staff.ID,
		PurchaseOrderItems: []domain.PurchaseOrderItem{
			{ProductID: prod.ID, OrderedQuantity: 5, UnitPrice: 4800, UnitFactor: 100},
		},
	}
	db.Create(&po)

	pb := domain.PriceBook{Code: "WHOLESALE-B2B", Name: "Wholesale Contractors", Currency: "BDT", IsActive: true}
	db.Create(&pb)

	promo := domain.Promotion{
		Name:          "Monsoon Cable Offer",
		Description:   "Seasonal electrical discount",
		DiscountType:  "PERCENTAGE",
		DiscountValue: 10,
		StartDate:     time.Now().Add(-time.Hour),
		EndDate:       time.Now().Add(24 * time.Hour),
		IsActive:      true,
	}
	db.Create(&promo)

	svc := NewSearchService(db, nil, nil, nil, nil, nil)

	t.Run("finds product by substring and enriches stock and route", func(t *testing.T) {
		res, err := svc.Search("wire")
		if err != nil {
			t.Fatalf("search failed: %v", err)
		}
		foundProd := false
		for _, r := range res {
			if r.EntityType == "product" && r.EntityID == prod.ID {
				foundProd = true
				if r.Badge != "500 m" {
					t.Errorf("expected stock badge '500 m', got %q", r.Badge)
				}
				if r.Route != "/products/BRB-WIRE-15RM" {
					t.Errorf("unexpected route: %q", r.Route)
				}
			}
		}
		if !foundProd {
			t.Fatalf("expected product hit for 'wire', got %+v", res)
		}
	})

	t.Run("finds product by alternate selling-unit barcode", func(t *testing.T) {
		res, err := svc.Search("COIL-15RM-999")
		if err != nil {
			t.Fatalf("search failed: %v", err)
		}
		if len(res) == 0 || res[0].EntityType != "product" || res[0].EntityID != prod.ID {
			t.Fatalf("expected product match on unit barcode, got %+v", res)
		}
	})

	t.Run("finds customer by name and phone", func(t *testing.T) {
		for _, q := range []string{"Rafiqul", "0171122", "dhakaelectric"} {
			res, err := svc.Search(q)
			if err != nil {
				t.Fatalf("search %q failed: %v", q, err)
			}
			found := false
			for _, r := range res {
				if r.EntityType == "customer" && r.EntityID == customer.ID && r.Badge == "Gold" {
					found = true
				}
			}
			if !found {
				t.Errorf("expected customer hit with Gold badge for %q, got %+v", q, res)
			}
		}
	})

	t.Run("finds orders, purchase orders, suppliers, batches, price books, promotions, categories, locations", func(t *testing.T) {
		cases := []struct {
			query string
			want  string
		}{
			{"ORD-2026-0099", "order"},
			{"PO-1", "purchase_order"},
			{"BRB Cable", "supplier"},
			{"BATCH-COIL", "batch"},
			{"WHOLESALE", "price_book"},
			{"Monsoon", "promotion"},
			{"Copper Cables", "category"},
			{"Nawabpur", "location"},
		}
		for _, tc := range cases {
			res, err := svc.Search(tc.query)
			if err != nil {
				t.Fatalf("search %q failed: %v", tc.query, err)
			}
			found := false
			for _, r := range res {
				if r.EntityType == tc.want {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("query %q expected entity_type %q, got %+v", tc.query, tc.want, res)
			}
		}
	})

	t.Run("respects type filter", func(t *testing.T) {
		res, err := svc.SearchWithOptions("BRB", SearchOptions{Types: []string{"supplier"}})
		if err != nil {
			t.Fatalf("filtered search failed: %v", err)
		}
		if len(res) == 0 {
			t.Fatalf("expected supplier match for BRB")
		}
		for _, r := range res {
			if r.EntityType != "supplier" {
				t.Errorf("expected only supplier results, got %q", r.EntityType)
			}
		}
	})
}
