package main

import (
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/pii"
	"inventory/backend/internal/repository"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	cfg, err := config.LoadConfig(os.Getenv("CONFIG_FILE"))
	if err != nil {
		logger.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	piiKey := cfg.PIIEncryptionKey
	if piiKey == "" {
		piiKey = cfg.SessionSecret
	}
	if err := pii.Init(piiKey); err != nil {
		logger.Error("failed to initialize PII encryption", "error", err)
		os.Exit(1)
	}

	repository.InitDB(cfg)
	db := repository.DB()

	if err := runSeed(db, logger); err != nil {
		logger.Error("seed failed", "error", err)
		os.Exit(1)
	}
	logger.Info("enterprise seed completed cleanly")
}

func runSeed(db *gorm.DB, logger *slog.Logger) error {
	now := time.Now().UTC()

	// ── 0. Lookup existing Units, TaxClasses, Roles, and Admin user ───────────
	unitsByName := map[string]uint{}
	var allUnits []domain.Unit
	if err := db.Find(&allUnits).Error; err != nil {
		return fmt.Errorf("load units: %w", err)
	}
	for _, u := range allUnits {
		unitsByName[u.Name] = u.ID
	}

	taxByName := map[string]uint{}
	var allTax []domain.TaxClass
	if err := db.Find(&allTax).Error; err != nil {
		return fmt.Errorf("load tax classes: %w", err)
	}
	for _, tc := range allTax {
		taxByName[tc.Name] = tc.ID
	}

	var customerRole domain.Role
	if err := db.Where("name = ?", "Customer").First(&customerRole).Error; err != nil {
		return fmt.Errorf("load Customer role: %w", err)
	}
	var adminUser domain.User
	_ = db.Order("id ASC").First(&adminUser).Error
	createdBy := adminUser.ID
	if createdBy == 0 {
		createdBy = 1
	}

	// ── 1. Locations ──────────────────────────────────────────────────────────
	locationSpecs := []domain.Location{
		{Name: "Main Shop", Address: "House 18, Road 27, Dhanmondi, Dhaka 1209"},
		{Name: "Gulshan Flagship", Address: "Plot 14, Road 113/A, Gulshan-2, Dhaka 1212"},
		{Name: "Uttara Branch", Address: "Sector 7, Jashimuddin Avenue, Uttara, Dhaka 1230"},
		{Name: "Central Warehouse", Address: "Plot 42, Tejgaon Industrial Area, Dhaka 1208"},
		{Name: "Cold Storage Annex", Address: "Bay 3, Tejgaon Cold Chain Facility, Dhaka 1208"},
	}
	locID := map[string]uint{}
	for _, spec := range locationSpecs {
		var row domain.Location
		if err := db.Where("name = ?", spec.Name).First(&row).Error; err != nil {
			row = spec
			if err := db.Create(&row).Error; err != nil {
				return fmt.Errorf("create location %s: %w", spec.Name, err)
			}
		} else if row.Address == "" && spec.Address != "" {
			_ = db.Model(&row).Update("address", spec.Address).Error
		}
		locID[spec.Name] = row.ID
	}
	logger.Info("seeded locations", "count", len(locID))

	// ── 2. Categories & SubCategories ─────────────────────────────────────────
	catTree := []struct {
		Name string
		Subs []string
	}{
		{"Groceries", []string{"Rice & Grains", "Cooking Oils", "Spices & Masalas", "Pulses & Lentils", "Flour & Sugar"}},
		{"Beverages", []string{"Tea & Coffee", "Juices & Soft Drinks", "Mineral Water"}},
		{"Dairy & Bakery", []string{"Milk & Yogurt", "Butter & Cheese", "Bread & Biscuits"}},
		{"Snacks & Confectionery", []string{"Chips & Crackers", "Chocolates & Sweets", "Instant Noodles"}},
		{"Personal Care", []string{"Soaps & Body Wash", "Hair Care", "Oral Care"}},
		{"Household & Cleaning", []string{"Laundry Care", "Dishwashing & Surface"}},
		{"Baby Care", []string{"Diapers & Wipes", "Baby Nutrition"}},
		{"Hardware & Packaging", []string{"Electrical & Cables"}},
	}

	catID := map[string]uint{}
	subID := map[string]uint{}
	for _, c := range catTree {
		var cat domain.Category
		if err := db.Where("name = ?", c.Name).First(&cat).Error; err != nil {
			cat = domain.Category{Name: c.Name}
			if err := db.Create(&cat).Error; err != nil {
				return fmt.Errorf("create category %s: %w", c.Name, err)
			}
		}
		catID[c.Name] = cat.ID

		for _, sName := range c.Subs {
			var sub domain.SubCategory
			if err := db.Where("name = ? AND category_id = ?", sName, cat.ID).First(&sub).Error; err != nil {
				sub = domain.SubCategory{Name: sName, CategoryID: cat.ID}
				if err := db.Create(&sub).Error; err != nil {
					return fmt.Errorf("create subcategory %s: %w", sName, err)
				}
			}
			subID[sName] = sub.ID
		}
	}
	logger.Info("seeded categories & subcategories", "categories", len(catID), "subcategories", len(subID))

	// ── 3. Suppliers (PII-encrypted via GORM BeforeSave) ──────────────────────
	supplierSpecs := []domain.Supplier{
		{Name: "Dhaka Traders", ContactPerson: "Kamrul Islam", Email: "orders@dhakatraders.bd", Phone: "+8801711001100", Address: "Chawk Bazar Wholesale Hub, Dhaka"},
		{Name: "Pran-RFL Distribution Ltd.", ContactPerson: "Shafiqur Rahman", Email: "b2b@pranrfl.bd", Phone: "+8801712002200", Address: "Pran-RFL Center, Middle Badda, Dhaka"},
		{Name: "ACI Consumer Brands", ContactPerson: "Mizanur Chowdhury", Email: "supply@aci-bd.com", Phone: "+8801713003300", Address: "ACI Centre, 245 Tejgaon I/A, Dhaka"},
		{Name: "Meghna Group (Fresh)", ContactPerson: "Anisul Haque", Email: "sales@mgi-fresh.bd", Phone: "+8801714004400", Address: "Fresh Villa, Gulshan-1, Dhaka"},
		{Name: "Unilever Bangladesh Distributors", ContactPerson: "Nadia Karim", Email: "trade@unilever-dist.bd", Phone: "+8801715005500", Address: "Shanta Forum, Tejgaon, Dhaka"},
		{Name: "Aarong Dairy & Foods", ContactPerson: "Tariqul Alam", Email: "dairy@aarongfoods.bd", Phone: "+8801716006600", Address: "BRAC Centre, Mohakhali, Dhaka"},
		{Name: "Square Toiletries & Consumer", ContactPerson: "Hasibul Kabir", Email: "orders@squareconsumer.bd", Phone: "+8801717007700", Address: "Square Centre, 48 Mohakhali C/A, Dhaka"},
	}
	supID := map[string]uint{}
	for _, spec := range supplierSpecs {
		var row domain.Supplier
		if err := db.Where("name = ?", spec.Name).First(&row).Error; err != nil {
			row = spec
			if err := db.Create(&row).Error; err != nil {
				return fmt.Errorf("create supplier %s: %w", spec.Name, err)
			}
		}
		supID[spec.Name] = row.ID
	}
	logger.Info("seeded suppliers", "count", len(supID))

	// ── 4. Products, ProductUnits, AlertSettings & FEFO Batches ──────────────
	type batchSpec struct {
		Loc       string
		Lot       string
		Qty       float64
		UnitCost  float64
		ExpiryDay int // 0 = non-perishable, >0 = days from now
	}
	type unitSpec struct {
		UnitName      string
		Factor        float64
		Price         float64
		PurchasePrice float64
		Barcode       string
	}
	type productSpec struct {
		SKU             string
		Name            string
		Description     string
		Category        string
		SubCategory     string
		Supplier        string
		Brand           string
		PurchasePrice   float64
		SellingPrice    float64
		Barcode         string
		Location        string
		BaseUnit        string
		AllowFractional bool
		TaxClass        string
		LowStock        int
		OverStock       int
		ExpiryAlertDays int
		AltUnits        []unitSpec
		Batches         []batchSpec
	}

	ptrUint := func(v uint) *uint {
		if v == 0 {
			return nil
		}
		return &v
	}

	productSpecs := []productSpec{
		// Groceries
		{
			SKU: "MINIKET-5KG-01", Name: "ACI Pure Miniket Rice 5kg", Description: "Premium polished Bangladeshi Miniket rice 5kg retail bag.",
			Category: "Groceries", SubCategory: "Rice & Grains", Supplier: "ACI Consumer Brands", Brand: "ACI Pure",
			PurchasePrice: 365, SellingPrice: 430, Barcode: "8941100100011", Location: "Main Shop", BaseUnit: "Bag", TaxClass: "Tax Exempt (0%)",
			LowStock: 12, OverStock: 150, ExpiryAlertDays: 30,
			AltUnits: []unitSpec{{UnitName: "Sack", Factor: 5, Price: 2050, PurchasePrice: 1780, Barcode: "8941100100019"}},
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "MIN-2611-A", Qty: 38, UnitCost: 365, ExpiryDay: 240},
				{Loc: "Gulshan Flagship", Lot: "MIN-2611-G", Qty: 26, UnitCost: 365, ExpiryDay: 240},
				{Loc: "Central Warehouse", Lot: "MIN-2612-W", Qty: 80, UnitCost: 358, ExpiryDay: 300},
			},
		},
		{
			SKU: "CHINIGURA-1KG-01", Name: "Pran Chinigura Aromatic Rice 1kg", Description: "Aromatic polao rice packed in airtight 1kg pouch.",
			Category: "Groceries", SubCategory: "Rice & Grains", Supplier: "Pran-RFL Distribution Ltd.", Brand: "Pran",
			PurchasePrice: 132, SellingPrice: 165, Barcode: "8941100100028", Location: "Main Shop", BaseUnit: "Pack", TaxClass: "Tax Exempt (0%)",
			LowStock: 15, OverStock: 120, ExpiryAlertDays: 30,
			AltUnits: []unitSpec{{UnitName: "Carton", Factor: 12, Price: 1890, PurchasePrice: 1560, Barcode: "8941100100029"}},
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "CHI-2611-A", Qty: 52, UnitCost: 132, ExpiryDay: 210},
				{Loc: "Uttara Branch", Lot: "CHI-2611-U", Qty: 28, UnitCost: 132, ExpiryDay: 210},
			},
		},
		{
			SKU: "SOYOIL-5L-01", Name: "Fresh Fortified Soybean Oil 5L", Description: "Vitamin A fortified refined soybean cooking oil 5L jar.",
			Category: "Groceries", SubCategory: "Cooking Oils", Supplier: "Meghna Group (Fresh)", Brand: "Fresh",
			PurchasePrice: 775, SellingPrice: 865, Barcode: "8941100100035", Location: "Main Shop", BaseUnit: "Each", TaxClass: "Standard VAT (5%)",
			LowStock: 10, OverStock: 100, ExpiryAlertDays: 45,
			AltUnits: []unitSpec{{UnitName: "Carton", Factor: 4, Price: 3380, PurchasePrice: 3060, Barcode: "8941100100039"}},
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "SOY-2610-A", Qty: 24, UnitCost: 775, ExpiryDay: 180},
				{Loc: "Central Warehouse", Lot: "SOY-2612-W", Qty: 60, UnitCost: 768, ExpiryDay: 270},
			},
		},
		{
			SKU: "MUSTOIL-1L-01", Name: "Radhuni Pure Mustard Oil 1L", Description: "Cold-pressed pungent mustard oil 1L PET bottle.",
			Category: "Groceries", SubCategory: "Cooking Oils", Supplier: "Square Toiletries & Consumer", Brand: "Radhuni",
			PurchasePrice: 290, SellingPrice: 345, Barcode: "8941100100042", Location: "Main Shop", BaseUnit: "Each", TaxClass: "Standard VAT (5%)",
			LowStock: 10, OverStock: 90, ExpiryAlertDays: 30,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "MUS-2611-A", Qty: 34, UnitCost: 290, ExpiryDay: 195},
				{Loc: "Gulshan Flagship", Lot: "MUS-2611-G", Qty: 18, UnitCost: 290, ExpiryDay: 195},
			},
		},
		{
			SKU: "TURMERIC-200G-01", Name: "Radhuni Turmeric Powder 200g", Description: "Pure ground turmeric spice pack 200g.",
			Category: "Groceries", SubCategory: "Spices & Masalas", Supplier: "Square Toiletries & Consumer", Brand: "Radhuni",
			PurchasePrice: 92, SellingPrice: 120, Barcode: "8941100100059", Location: "Main Shop", BaseUnit: "Pack", TaxClass: "Standard VAT (5%)",
			LowStock: 15, OverStock: 140, ExpiryAlertDays: 30,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "TUR-2611-A", Qty: 64, UnitCost: 92, ExpiryDay: 260},
			},
		},
		{
			SKU: "BIRYANI-MASALA-01", Name: "Radhuni Kacchi Biryani Mix 40g", Description: "Ready spice blend for authentic Dhaka Kacchi Biryani.",
			Category: "Groceries", SubCategory: "Spices & Masalas", Supplier: "Square Toiletries & Consumer", Brand: "Radhuni",
			PurchasePrice: 54, SellingPrice: 70, Barcode: "8941100100066", Location: "Main Shop", BaseUnit: "Box", TaxClass: "Standard VAT (5%)",
			LowStock: 20, OverStock: 200, ExpiryAlertDays: 30,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "BIR-2611-A", Qty: 85, UnitCost: 54, ExpiryDay: 220},
			},
		},
		{
			SKU: "MOSUR-DAL-1KG", Name: "Deshi Mosur Dal (Red Lentil) 1kg", Description: "Cleaned small-grain red lentils 1kg pack.",
			Category: "Groceries", SubCategory: "Pulses & Lentils", Supplier: "Dhaka Traders", Brand: "Matin Select",
			PurchasePrice: 122, SellingPrice: 148, Barcode: "8941100100073", Location: "Main Shop", BaseUnit: "Pack", TaxClass: "Tax Exempt (0%)",
			LowStock: 15, OverStock: 160, ExpiryAlertDays: 30,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "DAL-2611-A", Qty: 48, UnitCost: 122, ExpiryDay: 210},
				{Loc: "Uttara Branch", Lot: "DAL-2611-U", Qty: 30, UnitCost: 122, ExpiryDay: 210},
			},
		},
		{
			SKU: "ATTA-2KG-01", Name: "Fresh Whole Wheat Atta 2kg", Description: "Stone-milled whole wheat flour 2kg retail pack.",
			Category: "Groceries", SubCategory: "Flour & Sugar", Supplier: "Meghna Group (Fresh)", Brand: "Fresh",
			PurchasePrice: 108, SellingPrice: 130, Barcode: "8941100100080", Location: "Main Shop", BaseUnit: "Pack", TaxClass: "Tax Exempt (0%)",
			LowStock: 18, OverStock: 180, ExpiryAlertDays: 25,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "ATT-2611-A", Qty: 58, UnitCost: 108, ExpiryDay: 95},
			},
		},

		// Beverages
		{
			SKU: "TEA-MIRZA-400G", Name: "Ispahani Mirzapore Best Leaf 400g", Description: "Rich Sylhet garden black leaf tea 400g pack.",
			Category: "Beverages", SubCategory: "Tea & Coffee", Supplier: "Dhaka Traders", Brand: "Ispahani",
			PurchasePrice: 195, SellingPrice: 240, Barcode: "8941100200018", Location: "Main Shop", BaseUnit: "Pack", TaxClass: "Standard VAT (5%)",
			LowStock: 12, OverStock: 120, ExpiryAlertDays: 30,
			AltUnits: []unitSpec{{UnitName: "Box", Factor: 12, Price: 2760, PurchasePrice: 2290, Barcode: "8941100200019"}},
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "TEA-2611-A", Qty: 44, UnitCost: 195, ExpiryDay: 320},
				{Loc: "Gulshan Flagship", Lot: "TEA-2611-G", Qty: 22, UnitCost: 195, ExpiryDay: 320},
			},
		},
		{
			SKU: "NESCAFE-200G-01", Name: "Nescafe Classic Coffee Jar 200g", Description: "100% pure instant coffee glass jar 200g.",
			Category: "Beverages", SubCategory: "Tea & Coffee", Supplier: "Dhaka Traders", Brand: "Nescafe",
			PurchasePrice: 540, SellingPrice: 650, Barcode: "8941100200025", Location: "Main Shop", BaseUnit: "Each", TaxClass: "VAT Inclusive (15%)",
			LowStock: 10, OverStock: 60, ExpiryAlertDays: 45,
			Batches: []batchSpec{
				// Intentionally low stock (6 units) to light up Low Stock filter & replenishment!
				{Loc: "Main Shop", Lot: "NES-2610-A", Qty: 6, UnitCost: 540, ExpiryDay: 240},
			},
		},
		{
			SKU: "PRAN-MANGO-1L", Name: "Pran Frooto Mango Drink 1L", Description: "Chilled ripe mango fruit beverage 1L bottle.",
			Category: "Beverages", SubCategory: "Juices & Soft Drinks", Supplier: "Pran-RFL Distribution Ltd.", Brand: "Pran",
			PurchasePrice: 78, SellingPrice: 100, Barcode: "8941100200032", Location: "Main Shop", BaseUnit: "Each", TaxClass: "Standard VAT (5%)",
			LowStock: 20, OverStock: 240, ExpiryAlertDays: 20,
			AltUnits: []unitSpec{{UnitName: "Carton", Factor: 12, Price: 1140, PurchasePrice: 910, Barcode: "8941100200039"}},
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "FRT-2611-A", Qty: 72, UnitCost: 78, ExpiryDay: 145},
				{Loc: "Uttara Branch", Lot: "FRT-2611-U", Qty: 36, UnitCost: 78, ExpiryDay: 145},
			},
		},
		{
			SKU: "WATER-MUM-500ML", Name: "Mum Drinking Water 500ml", Description: "Purified mineral drinking water 500ml bottle.",
			Category: "Beverages", SubCategory: "Mineral Water", Supplier: "Meghna Group (Fresh)", Brand: "Mum",
			PurchasePrice: 14, SellingPrice: 20, Barcode: "8941100200049", Location: "Main Shop", BaseUnit: "Each", TaxClass: "Tax Exempt (0%)",
			LowStock: 48, OverStock: 600, ExpiryAlertDays: 30,
			AltUnits: []unitSpec{{UnitName: "Carton", Factor: 24, Price: 440, PurchasePrice: 325, Barcode: "8941100200040"}},
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "MUM-2612-A", Qty: 168, UnitCost: 14, ExpiryDay: 300},
				{Loc: "Central Warehouse", Lot: "MUM-2612-W", Qty: 240, UnitCost: 13.5, ExpiryDay: 330},
			},
		},

		// Dairy & Bakery
		{
			SKU: "AARONG-MILK-1L", Name: "Aarong Dairy UHT Milk 1L", Description: "Full-cream UHT pasteurized liquid milk 1L Tetra Pak.",
			Category: "Dairy & Bakery", SubCategory: "Milk & Yogurt", Supplier: "Aarong Dairy & Foods", Brand: "Aarong Dairy",
			PurchasePrice: 86, SellingPrice: 105, Barcode: "8941100300015", Location: "Main Shop", BaseUnit: "Each", TaxClass: "Tax Exempt (0%)",
			LowStock: 18, OverStock: 180, ExpiryAlertDays: 21,
			Batches: []batchSpec{
				// Near-expiry FEFO batch (14 days) + fresh cold storage batch!
				{Loc: "Main Shop", Lot: "AAR-EXP-14D", Qty: 14, UnitCost: 86, ExpiryDay: 14},
				{Loc: "Cold Storage Annex", Lot: "AAR-2612-C", Qty: 72, UnitCost: 84, ExpiryDay: 110},
			},
		},
		{
			SKU: "AARONG-BUTTER-200G", Name: "Aarong Pasteurized Butter 200g", Description: "Salted creamery table butter 200g foil pack.",
			Category: "Dairy & Bakery", SubCategory: "Butter & Cheese", Supplier: "Aarong Dairy & Foods", Brand: "Aarong Dairy",
			PurchasePrice: 230, SellingPrice: 275, Barcode: "8941100300022", Location: "Main Shop", BaseUnit: "Pack", TaxClass: "Standard VAT (5%)",
			LowStock: 10, OverStock: 80, ExpiryAlertDays: 20,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "BUT-2611-A", Qty: 22, UnitCost: 230, ExpiryDay: 45},
				{Loc: "Cold Storage Annex", Lot: "BUT-2612-C", Qty: 40, UnitCost: 225, ExpiryDay: 90},
			},
		},
		{
			SKU: "OLYMPIC-ENERGY-01", Name: "Olympic Energy Plus Biscuit 120g", Description: "Glucose energy biscuit family pack 120g.",
			Category: "Dairy & Bakery", SubCategory: "Bread & Biscuits", Supplier: "Dhaka Traders", Brand: "Olympic",
			PurchasePrice: 28, SellingPrice: 38, Barcode: "8941100300039", Location: "Main Shop", BaseUnit: "Pack", TaxClass: "Standard VAT (5%)",
			LowStock: 24, OverStock: 250, ExpiryAlertDays: 25,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "OLY-EXP-18D", Qty: 16, UnitCost: 28, ExpiryDay: 18},
				{Loc: "Main Shop", Lot: "OLY-2612-B", Qty: 64, UnitCost: 28, ExpiryDay: 150},
			},
		},

		// Snacks & Confectionery
		{
			SKU: "BOMBAY-CHIPS-75G", Name: "Bombay Sweets Potato Crackers 75g", Description: "Crispy spiced potato snacks 75g family pouch.",
			Category: "Snacks & Confectionery", SubCategory: "Chips & Crackers", Supplier: "Dhaka Traders", Brand: "Bombay Sweets",
			PurchasePrice: 36, SellingPrice: 50, Barcode: "8941100400012", Location: "Main Shop", BaseUnit: "Pack", TaxClass: "Standard VAT (5%)",
			LowStock: 20, OverStock: 200, ExpiryAlertDays: 20,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "BOM-2611-A", Qty: 54, UnitCost: 36, ExpiryDay: 120},
			},
		},
		{
			SKU: "KITKAT-4F-01", Name: "Nestle KitKat 4-Finger 41.5g", Description: "Crispy wafer fingers covered in milk chocolate.",
			Category: "Snacks & Confectionery", SubCategory: "Chocolates & Sweets", Supplier: "Dhaka Traders", Brand: "Nestle",
			PurchasePrice: 68, SellingPrice: 90, Barcode: "8941100400029", Location: "Main Shop", BaseUnit: "Each", TaxClass: "VAT Inclusive (15%)",
			LowStock: 15, OverStock: 150, ExpiryAlertDays: 30,
			AltUnits: []unitSpec{{UnitName: "Box", Factor: 24, Price: 2040, PurchasePrice: 1580, Barcode: "8941100400020"}},
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "KIT-2611-A", Qty: 48, UnitCost: 68, ExpiryDay: 180},
				{Loc: "Gulshan Flagship", Lot: "KIT-2611-G", Qty: 36, UnitCost: 68, ExpiryDay: 180},
			},
		},
		{
			SKU: "MAGGI-8PK-01", Name: "Maggi 2-Minute Masala Noodles 8-Pack", Description: "Family value 8-pack instant masala noodles 496g.",
			Category: "Snacks & Confectionery", SubCategory: "Instant Noodles", Supplier: "Dhaka Traders", Brand: "Maggi",
			PurchasePrice: 155, SellingPrice: 190, Barcode: "8941100400036", Location: "Main Shop", BaseUnit: "Pack", TaxClass: "Standard VAT (5%)",
			LowStock: 16, OverStock: 160, ExpiryAlertDays: 30,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "MAG-2611-A", Qty: 42, UnitCost: 155, ExpiryDay: 175},
				{Loc: "Uttara Branch", Lot: "MAG-2611-U", Qty: 25, UnitCost: 155, ExpiryDay: 175},
			},
		},

		// Personal Care
		{
			SKU: "LUX-SOAP-150G", Name: "Lux Velvet Glow Beauty Soap 150g", Description: "Jasmine & vitamin E perfumed beauty soap bar 150g.",
			Category: "Personal Care", SubCategory: "Soaps & Body Wash", Supplier: "Unilever Bangladesh Distributors", Brand: "Lux",
			PurchasePrice: 62, SellingPrice: 80, Barcode: "8941100500019", Location: "Main Shop", BaseUnit: "Each", TaxClass: "VAT Inclusive (15%)",
			LowStock: 20, OverStock: 200, ExpiryAlertDays: 60,
			AltUnits: []unitSpec{{UnitName: "Dozen", Factor: 12, Price: 910, PurchasePrice: 720, Barcode: "8941100500010"}},
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "LUX-2610-A", Qty: 76, UnitCost: 62, ExpiryDay: 420},
			},
		},
		{
			SKU: "SUNSILK-SHAMP-375", Name: "Sunsilk Black Shine Shampoo 375ml", Description: "Amla pearl complex nourishing shampoo 375ml bottle.",
			Category: "Personal Care", SubCategory: "Hair Care", Supplier: "Unilever Bangladesh Distributors", Brand: "Sunsilk",
			PurchasePrice: 315, SellingPrice: 395, Barcode: "8941100500026", Location: "Main Shop", BaseUnit: "Each", TaxClass: "VAT Inclusive (15%)",
			LowStock: 10, OverStock: 80, ExpiryAlertDays: 60,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "SUN-2611-A", Qty: 28, UnitCost: 315, ExpiryDay: 390},
				{Loc: "Gulshan Flagship", Lot: "SUN-2611-G", Qty: 16, UnitCost: 315, ExpiryDay: 390},
			},
		},
		{
			SKU: "PEPSODENT-200G", Name: "Pepsodent Germicheck Toothpaste 200g", Description: "Cavity protection toothpaste family tube 200g.",
			Category: "Personal Care", SubCategory: "Oral Care", Supplier: "Unilever Bangladesh Distributors", Brand: "Pepsodent",
			PurchasePrice: 125, SellingPrice: 160, Barcode: "8941100500033", Location: "Main Shop", BaseUnit: "Box", TaxClass: "Standard VAT (5%)",
			LowStock: 14, OverStock: 120, ExpiryAlertDays: 45,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "PEP-2611-A", Qty: 45, UnitCost: 125, ExpiryDay: 340},
			},
		},

		// Household & Cleaning
		{
			SKU: "SURF-EXCEL-1KG", Name: "Surf Excel Matic Detergent 1kg", Description: "Tough stain removal washing powder 1kg pack.",
			Category: "Household & Cleaning", SubCategory: "Laundry Care", Supplier: "Unilever Bangladesh Distributors", Brand: "Surf Excel",
			PurchasePrice: 235, SellingPrice: 290, Barcode: "8941100600016", Location: "Main Shop", BaseUnit: "Pack", TaxClass: "VAT Inclusive (15%)",
			LowStock: 12, OverStock: 120, ExpiryAlertDays: 60,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "SRF-2611-A", Qty: 36, UnitCost: 235, ExpiryDay: 450},
				{Loc: "Central Warehouse", Lot: "SRF-2612-W", Qty: 70, UnitCost: 228, ExpiryDay: 480},
			},
		},
		{
			SKU: "VIM-LIQUID-500ML", Name: "Vim Dishwash Liquid Lemon 500ml", Description: "Concentrated lemon grease-cutting dishwash bottle 500ml.",
			Category: "Household & Cleaning", SubCategory: "Dishwashing & Surface", Supplier: "Unilever Bangladesh Distributors", Brand: "Vim",
			PurchasePrice: 138, SellingPrice: 175, Barcode: "8941100600023", Location: "Main Shop", BaseUnit: "Each", TaxClass: "VAT Inclusive (15%)",
			LowStock: 15, OverStock: 120, ExpiryAlertDays: 60,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "VIM-2611-A", Qty: 40, UnitCost: 138, ExpiryDay: 410},
			},
		},

		// Baby Care
		{
			SKU: "PAMPERS-M-42", Name: "Pampers Active Baby Pants (M) 42s", Description: "All-round wet protection baby pants size Medium 42 count.",
			Category: "Baby Care", SubCategory: "Diapers & Wipes", Supplier: "ACI Consumer Brands", Brand: "Pampers",
			PurchasePrice: 1180, SellingPrice: 1420, Barcode: "8941100700013", Location: "Main Shop", BaseUnit: "Pack", TaxClass: "Standard VAT (5%)",
			LowStock: 8, OverStock: 50, ExpiryAlertDays: 60,
			Batches: []batchSpec{
				// Low stock (5 units) for replenishment visibility
				{Loc: "Main Shop", Lot: "PAM-2611-A", Qty: 5, UnitCost: 1180, ExpiryDay: 520},
			},
		},
		{
			SKU: "CERELAC-WHEAT-400G", Name: "Nestle Cerelac Wheat & Milk 400g", Description: "Iron-fortified infant cereal 6+ months 400g tin.",
			Category: "Baby Care", SubCategory: "Baby Nutrition", Supplier: "Dhaka Traders", Brand: "Nestle",
			PurchasePrice: 435, SellingPrice: 520, Barcode: "8941100700020", Location: "Main Shop", BaseUnit: "Box", TaxClass: "Tax Exempt (0%)",
			LowStock: 10, OverStock: 60, ExpiryAlertDays: 45,
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "CER-2611-A", Qty: 19, UnitCost: 435, ExpiryDay: 260},
				{Loc: "Gulshan Flagship", Lot: "CER-2611-G", Qty: 12, UnitCost: 435, ExpiryDay: 260},
			},
		},

		// Hardware & Packaging (Dynamic Multi-UOM Wire Showcase: Coil, Roll, m, ft, cm, mm!)
		{
			SKU: "BRB-WIRE-15RM", Name: "BRB 1.5mm Insulated Copper Cable", Description: "Fire-retardant PVC insulated copper wire — buy/sell by coil (100m), roll (50m), meter, foot, cm, or mm.",
			Category: "Hardware & Packaging", SubCategory: "Electrical & Cables", Supplier: "Dhaka Traders", Brand: "BRB Cable",
			PurchasePrice: 32, SellingPrice: 45, Barcode: "8941100800010", Location: "Main Shop", BaseUnit: "Meter", AllowFractional: true, TaxClass: "Standard VAT (5%)",
			LowStock: 50, OverStock: 1000, ExpiryAlertDays: 0,
			AltUnits: []unitSpec{
				{UnitName: "Coil", Factor: 100, Price: 4200, PurchasePrice: 3050, Barcode: "8941100800019"},
				{UnitName: "Roll", Factor: 50, Price: 2150, PurchasePrice: 1550, Barcode: "8941100800018"},
				{UnitName: "Foot", Factor: 0.3048, Price: 14, PurchasePrice: 9.75, Barcode: ""},
				{UnitName: "Centimeter", Factor: 0.01, Price: 0.45, PurchasePrice: 0.32, Barcode: ""},
				{UnitName: "Millimeter", Factor: 0.001, Price: 0.045, PurchasePrice: 0.032, Barcode: ""},
			},
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "BRB-2612-A", Qty: 350, UnitCost: 32, ExpiryDay: 0},
				{Loc: "Central Warehouse", Lot: "BRB-2612-W", Qty: 600, UnitCost: 30.5, ExpiryDay: 0},
			},
		},
		{
			SKU: "BRB-WIRE-25RM", Name: "BRB 2.5mm Heavy-Duty Copper Wire", Description: "2.5mm² pure copper power cable — transact in 100m coils, 50m rolls, meters, cm, or mm.",
			Category: "Hardware & Packaging", SubCategory: "Electrical & Cables", Supplier: "Dhaka Traders", Brand: "BRB Cable",
			PurchasePrice: 52, SellingPrice: 68, Barcode: "8941100800027", Location: "Main Shop", BaseUnit: "Meter", AllowFractional: true, TaxClass: "Standard VAT (5%)",
			LowStock: 50, OverStock: 1000, ExpiryAlertDays: 0,
			AltUnits: []unitSpec{
				{UnitName: "Coil", Factor: 100, Price: 6400, PurchasePrice: 4950, Barcode: "8941100800029"},
				{UnitName: "Roll", Factor: 50, Price: 3250, PurchasePrice: 2520, Barcode: "8941100800028"},
				{UnitName: "Centimeter", Factor: 0.01, Price: 0.68, PurchasePrice: 0.52, Barcode: ""},
				{UnitName: "Millimeter", Factor: 0.001, Price: 0.068, PurchasePrice: 0.052, Barcode: ""},
			},
			Batches: []batchSpec{
				{Loc: "Main Shop", Lot: "BRB25-2612-A", Qty: 250, UnitCost: 52, ExpiryDay: 0},
				{Loc: "Central Warehouse", Lot: "BRB25-2612-W", Qty: 500, UnitCost: 49.5, ExpiryDay: 0},
			},
		},
	}

	prodID := map[string]uint{}
	for _, spec := range productSpecs {
		var prod domain.Product
		if err := db.Where("sku = ?", spec.SKU).First(&prod).Error; err != nil {
			prod = domain.Product{
				SKU:             spec.SKU,
				Name:            spec.Name,
				Description:     spec.Description,
				CategoryID:      catID[spec.Category],
				SubCategoryID:   ptrUint(subID[spec.SubCategory]),
				SupplierID:      supID[spec.Supplier],
				Brand:           spec.Brand,
				PurchasePrice:   spec.PurchasePrice,
				SellingPrice:    spec.SellingPrice,
				BarcodeUPC:      spec.Barcode,
				Status:          "Active",
				LocationID:      locID[spec.Location],
				BaseUnitID:      ptrUint(unitsByName[spec.BaseUnit]),
				AllowFractional: spec.AllowFractional,
				TaxClassID:      ptrUint(taxByName[spec.TaxClass]),
			}
			if err := db.Create(&prod).Error; err != nil {
				return fmt.Errorf("create product %s: %w", spec.SKU, err)
			}
		}
		prodID[spec.SKU] = prod.ID

		// Product Alert Settings
		var alertCfg domain.ProductAlertSettings
		if err := db.Where("product_id = ?", prod.ID).First(&alertCfg).Error; err != nil {
			alertCfg = domain.ProductAlertSettings{
				ProductID:       prod.ID,
				LowStockLevel:   spec.LowStock,
				OverStockLevel:  spec.OverStock,
				ExpiryAlertDays: spec.ExpiryAlertDays,
			}
			if err := db.Create(&alertCfg).Error; err != nil {
				return fmt.Errorf("create alert settings %s: %w", spec.SKU, err)
			}
		}

		// Alternate Selling Units (UOM)
		for _, u := range spec.AltUnits {
			uid := unitsByName[u.UnitName]
			if uid == 0 {
				continue
			}
			var pu domain.ProductUnit
			if err := db.Where("product_id = ? AND unit_id = ?", prod.ID, uid).First(&pu).Error; err != nil {
				pu = domain.ProductUnit{
					ProductID:     prod.ID,
					UnitID:        uid,
					Factor:        u.Factor,
					Price:         u.Price,
					PurchasePrice: u.PurchasePrice,
					Barcode:       u.Barcode,
					IsActive:      true,
				}
				if err := db.Create(&pu).Error; err != nil {
					return fmt.Errorf("create product unit %s/%s: %w", spec.SKU, u.UnitName, err)
				}
			}
		}

		// FEFO Stock Batches
		for _, b := range spec.Batches {
			var existing domain.Batch
			if err := db.Where("product_id = ? AND batch_number = ?", prod.ID, b.Lot).First(&existing).Error; err == nil {
				continue
			}
			var exp *time.Time
			if b.ExpiryDay > 0 {
				t := now.AddDate(0, 0, b.ExpiryDay)
				exp = &t
			}
			remVal := decimal.NewFromFloat(b.Qty).Mul(decimal.NewFromFloat(b.UnitCost)).Round(4)
			batch := domain.Batch{
				ProductID:      prod.ID,
				LocationID:     locID[b.Loc],
				BatchNumber:    b.Lot,
				Quantity:       b.Qty,
				UnitCost:       b.UnitCost,
				RemainingValue: &remVal,
				ExpiryDate:     exp,
			}
			if err := db.Create(&batch).Error; err != nil {
				return fmt.Errorf("create batch %s: %w", b.Lot, err)
			}
		}
	}
	logger.Info("seeded products, UOMs, alert rules, and FEFO batches", "products", len(prodID))

	// ── 5. Promotions (Active, Scheduled, Archived across Category/SubCategory/Product) ─
	archivedTime := now.AddDate(0, -1, 0)
	promoSpecs := []domain.Promotion{
		{
			Name:          "Weekend Beverage Fiesta",
			Description:   "10% instant savings across all teas, coffees, juices, and mineral waters.",
			DiscountType:  "PERCENTAGE",
			DiscountValue: 10,
			StartDate:     now.AddDate(0, 0, -5),
			EndDate:       now.AddDate(0, 0, 35),
			IsActive:      true,
			Priority:      5,
			CategoryID:    ptrUint(catID["Beverages"]),
		},
		{
			Name:          "Fresh Cooking Oil Savings",
			Description:   "BDT 35 off per bottle/jar on Cooking Oils.",
			DiscountType:  "FIXED_AMOUNT",
			DiscountValue: 35,
			StartDate:     now.AddDate(0, 0, -3),
			EndDate:       now.AddDate(0, 0, 25),
			IsActive:      true,
			Priority:      10,
			SubCategoryID: ptrUint(subID["Cooking Oils"]),
		},
		{
			Name:          "Tea Lover's Special",
			Description:   "12% off Ispahani Mirzapore Best Leaf 400g.",
			DiscountType:  "PERCENTAGE",
			DiscountValue: 12,
			StartDate:     now.AddDate(0, 0, -2),
			EndDate:       now.AddDate(0, 0, 20),
			IsActive:      true,
			Priority:      15,
			ProductID:     ptrUint(prodID["TEA-MIRZA-400G"]),
		},
		{
			Name:          "Dairy Freshness Deal",
			Description:   "8% off Dairy & Bakery essentials.",
			DiscountType:  "PERCENTAGE",
			DiscountValue: 8,
			StartDate:     now.AddDate(0, 0, -1),
			EndDate:       now.AddDate(0, 0, 14),
			IsActive:      true,
			Priority:      6,
			CategoryID:    ptrUint(catID["Dairy & Bakery"]),
		},
		{
			Name:          "Personal Care Value Week",
			Description:   "15% off soaps, shampoos, and oral care.",
			DiscountType:  "PERCENTAGE",
			DiscountValue: 15,
			StartDate:     now.AddDate(0, 0, -4),
			EndDate:       now.AddDate(0, 0, 18),
			IsActive:      true,
			Priority:      8,
			CategoryID:    ptrUint(catID["Personal Care"]),
		},
		{
			Name:          "Winter Pantry Mega Sale",
			Description:   "Upcoming BDT 50 flat discount on Rice & Grains bags.",
			DiscountType:  "FIXED_AMOUNT",
			DiscountValue: 50,
			StartDate:     now.AddDate(0, 0, 7),
			EndDate:       now.AddDate(0, 0, 30),
			IsActive:      true,
			Priority:      12,
			SubCategoryID: ptrUint(subID["Rice & Grains"]),
		},
		{
			Name:          "Monsoon Snacks Clearance",
			Description:   "Archived seasonal promotion on Snacks & Confectionery.",
			DiscountType:  "PERCENTAGE",
			DiscountValue: 20,
			StartDate:     now.AddDate(0, -3, 0),
			EndDate:       now.AddDate(0, -1, -5),
			IsActive:      false,
			Priority:      4,
			ArchivedAt:    &archivedTime,
			CategoryID:    ptrUint(catID["Snacks & Confectionery"]),
		},
	}

	seededPromos := 0
	for _, spec := range promoSpecs {
		var existing domain.Promotion
		if err := db.Where("name = ?", spec.Name).First(&existing).Error; err == nil {
			continue
		}
		p := spec
		if err := db.Create(&p).Error; err != nil {
			return fmt.Errorf("create promotion %s: %w", spec.Name, err)
		}
		seededPromos++
	}
	logger.Info("seeded promotions", "newly_created", seededPromos, "total_specs", len(promoSpecs))

	// ── 6. CRM Customers + Loyalty Accounts (PII-encrypted via GORM hooks!) ──
	type customerSpec struct {
		Username  string
		FirstName string
		LastName  string
		Email     string
		Phone     string
		Address   string
		Points    int
		Tier      string
		Wholesale bool
	}

	customerSpecs := []customerSpec{
		{"nusrat.jahan", "Nusrat", "Jahan", "nusrat.jahan@dhakamail.com", "+8801791223301", "Road 9/A, Dhanmondi, Dhaka", 2850, "Gold", false},
		{"tanvir.ahmed", "Tanvir", "Ahmed", "tanvir.ahmed@gmail.com", "+8801892334402", "Road 113, Gulshan-2, Dhaka", 6420, "Platinum", false},
		{"farhana.rahman", "Farhana", "Rahman", "farhana.rahman@outlook.com", "+8801993445503", "Block F, Banani, Dhaka", 1180, "Silver", false},
		{"mahmud.hasan", "Mahmudul", "Hasan", "mahmud.hasan@gmail.com", "+8801694556604", "Sector 7, Uttara, Dhaka", 340, "Bronze", false},
		{"sadia.afrin", "Sadia", "Afrin", "sadia.afrin@dhakamail.com", "+8801795667705", "Avenue 4, Mirpur DOHS, Dhaka", 3120, "Gold", false},
		{"rafiq.grandhotel", "Rafiqul", "Islam", "rafiq.islam@b2bhotel.bd", "+8801896778806", "Hotel Grand Dhaka, Kawran Bazar", 9540, "Platinum", true},
		{"tasnim.c", "Tasnim", "Chowdhury", "tasnim.c@gmail.com", "+8801797889907", "Block C, Bashundhara R/A, Dhaka", 890, "Silver", false},
		{"imran.cafebox", "Imran", "Hossain", "imran.hossain@cafebox.bd", "+8801998990008", "Cafe Box Espresso, Banani 11", 4150, "Gold", true},
		{"mehedi.hassan", "Mehedi", "Hassan", "mehedi.h@gmail.com", "+8801699001109", "Tajmahal Road, Mohammadpur, Dhaka", 150, "Bronze", false},
		{"rubaiya.sultana", "Rubaiya", "Sultana", "rubaiya.sultana@gmail.com", "+8801790112210", "Block B, Lalmatia, Dhaka", 1640, "Silver", false},
		{"zahir.catering", "Zahirul", "Haque", "zahir.haque@catering.bd", "+8801891223311", "Royal Catering Kitchen, Eskaton", 5200, "Gold", true},
	}

	custIDByUsername := map[string]uint{}
	for _, spec := range customerSpecs {
		var u domain.User
		if err := db.Where("username = ?", spec.Username).First(&u).Error; err != nil {
			u = domain.User{
				Username:         spec.Username,
				FirstName:        spec.FirstName,
				LastName:         spec.LastName,
				Email:            spec.Email,
				PhoneNumber:      spec.Phone,
				Address:          spec.Address,
				RoleID:           customerRole.ID,
				LegacyRole:       "Customer",
				IsActive:         true,
				EmailVerified:    true,
				IdentityProvider: "local",
			}
			if err := db.Create(&u).Error; err != nil {
				return fmt.Errorf("create customer %s: %w", spec.Username, err)
			}
		}
		custIDByUsername[spec.Username] = u.ID

		var la domain.LoyaltyAccount
		if err := db.Where("user_id = ?", u.ID).First(&la).Error; err != nil {
			la = domain.LoyaltyAccount{
				UserID: u.ID,
				Points: spec.Points,
				Tier:   spec.Tier,
			}
			if err := db.Create(&la).Error; err != nil {
				return fmt.Errorf("create loyalty for %s: %w", spec.Username, err)
			}
		}
	}
	logger.Info("seeded CRM customers & loyalty accounts", "customers", len(custIDByUsername))

	// ── 7. Commercial Price Books (B2B Wholesale + VIP Gold) ──────────────────
	var b2bBook domain.PriceBook
	if err := db.Where("code = ?", "WHOLESALE-B2B").First(&b2bBook).Error; err != nil {
		b2bBook = domain.PriceBook{
			Code:        "WHOLESALE-B2B",
			Name:        "B2B HoReCa & Wholesale",
			Description: "Contract pricing for hotels, cafes, and catering accounts.",
			Currency:    "BDT",
			Priority:    20,
			IsActive:    true,
			CreatedBy:   createdBy,
		}
		if err := db.Create(&b2bBook).Error; err != nil {
			return fmt.Errorf("create wholesale price book: %w", err)
		}
	}

	b2bRules := []struct {
		SKU      string
		UnitName string // empty = unit-agnostic (scales across m, cm, mm, roll, coil!)
		MinQty   float64
		Price    float64
	}{
		{"MINIKET-5KG-01", "", 2, 395},
		{"SOYOIL-5L-01", "", 2, 810},
		{"AARONG-MILK-1L", "", 6, 94},
		{"TEA-MIRZA-400G", "", 3, 215},
		{"PRAN-MANGO-1L", "", 6, 86},
		// Dynamic Wire Tiers: 50+ m (triggers on 50m, 5000cm, 1 Roll, OR 1 Coil -> 3900/coil)
		{"BRB-WIRE-15RM", "", 50, 39},
		// Explicit Coil bulk tier: 3+ Coils -> 3750/coil
		{"BRB-WIRE-15RM", "Coil", 3, 3750},
		{"BRB-WIRE-25RM", "", 50, 60},
		{"BRB-WIRE-25RM", "Coil", 3, 5800},
	}
	for _, r := range b2bRules {
		pid := prodID[r.SKU]
		if pid == 0 {
			continue
		}
		var unitPtr *uint
		q := db.Where("price_book_id = ? AND product_id = ? AND min_quantity = ?", b2bBook.ID, pid, r.MinQty)
		if r.UnitName != "" {
			if uid := unitsByName[r.UnitName]; uid > 0 {
				unitPtr = &uid
				q = q.Where("unit_id = ?", uid)
			}
		} else {
			q = q.Where("unit_id IS NULL")
		}
		var existing domain.PriceRule
		if err := q.First(&existing).Error; err == nil {
			continue
		}
		rule := domain.PriceRule{
			PriceBookID: b2bBook.ID,
			ProductID:   &pid,
			UnitID:      unitPtr,
			MinQuantity: r.MinQty,
			Price:       r.Price,
			Priority:    10,
			IsActive:    true,
			CreatedBy:   createdBy,
		}
		if err := db.Create(&rule).Error; err != nil {
			return fmt.Errorf("create price rule %s: %w", r.SKU, err)
		}
	}

	for _, spec := range customerSpecs {
		if !spec.Wholesale {
			continue
		}
		cid := custIDByUsername[spec.Username]
		if cid == 0 {
			continue
		}
		var link domain.CustomerPriceBook
		if err := db.Where("customer_id = ? AND price_book_id = ?", cid, b2bBook.ID).First(&link).Error; err == nil {
			continue
		}
		link = domain.CustomerPriceBook{
			CustomerID:  cid,
			PriceBookID: b2bBook.ID,
			Priority:    20,
			IsActive:    true,
			CreatedBy:   createdBy,
		}
		if err := db.Create(&link).Error; err != nil {
			return fmt.Errorf("assign price book to %s: %w", spec.Username, err)
		}
	}
	logger.Info("seeded commercial B2B price book & assignments", "code", b2bBook.Code)

	return nil
}
