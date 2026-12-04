package repository

import (
	"gorm.io/gorm"
	"inventory/backend/internal/domain"
	"strings"
)

type BarcodeRepository interface {
	GetProductBySKU(sku string) (*domain.Product, error)
	GetProductUnitByProductAndUnit(productID, unitID uint) (*domain.ProductUnit, error)
	GetProductByBarcode(barcode string) (*domain.Product, error)
	// ResolveBarcode returns the scanned product and, when the barcode belongs
	// to a selling unit, the matching ProductUnit (nil for product-level codes).
	ResolveBarcode(barcode string) (*domain.Product, *domain.ProductUnit, error)
}

type barcodeRepository struct {
	db *gorm.DB
}

func NewBarcodeRepository(db *gorm.DB) BarcodeRepository {
	return &barcodeRepository{db: db}
}

func (r *barcodeRepository) GetProductBySKU(sku string) (*domain.Product, error) {
	var product domain.Product
	if err := r.db.Where("sku = ?", sku).First(&product).Error; err != nil {
		return nil, err
	}
	return &product, nil
}

func (r *barcodeRepository) GetProductUnitByProductAndUnit(productID, unitID uint) (*domain.ProductUnit, error) {
	var pu domain.ProductUnit
	if err := r.db.Where("product_id = ? AND unit_id = ?", productID, unitID).First(&pu).Error; err != nil {
		return nil, err
	}
	return &pu, nil
}

func (r *barcodeRepository) GetProductByBarcode(barcode string) (*domain.Product, error) {
	product, _, err := r.ResolveBarcode(barcode)
	return product, err
}

func (r *barcodeRepository) ResolveBarcode(barcode string) (*domain.Product, *domain.ProductUnit, error) {
	hasTaxClasses := r.db.Migrator().HasTable(&domain.TaxClass{})
	productQuery := func() *gorm.DB {
		if hasTaxClasses {
			return r.db.Preload("TaxClass")
		}
		return r.db
	}

	barcode = strings.TrimSpace(barcode)
	candidates := BarcodeCandidates(barcode)

	// Product-level barcode wins over SKU, then SKU, then unit barcode.
	var product domain.Product
	err := productQuery().Where("barcode_upc IN ?", candidates).First(&product).Error
	if err == gorm.ErrRecordNotFound {
		err = productQuery().Where("sku = ?", barcode).First(&product).Error
	}
	if err == nil {
		return &product, nil, nil
	}
	if err != gorm.ErrRecordNotFound {
		return nil, nil, err
	}

	// Otherwise look for an active per-selling-unit barcode (a coil and a foot
	// of the same product scan differently).
	var unit domain.ProductUnit
	uq := r.db.Preload("Unit").Preload("Product")
	if hasTaxClasses {
		uq = uq.Preload("Product.TaxClass")
	}
	if err := uq.Where("barcode IN ? AND is_active = ?", candidates, true).
		First(&unit).Error; err != nil {
		return nil, nil, err
	}

	product = unit.Product
	return &product, &unit, nil
}

// BarcodeCandidates returns the forms one retail barcode can be stored or
// scanned as. A UPC-A (12 digits) is the same item as its EAN-13 with a leading
// zero, and GTIN-14 adds further leading zeros; scanners and suppliers differ
// in which form they emit, so lookups try all of them.
func BarcodeCandidates(code string) []string {
	code = strings.TrimSpace(code)
	out := []string{code}
	if code == "" || strings.Trim(code, "0123456789") != "" {
		return out
	}
	seen := map[string]bool{code: true}
	// An 8-digit code may be a UPC-E (small US/Canada packs); products are
	// usually stored under its full UPC-A / EAN-13 form.
	if upca := upcEToUpcA(code); upca != "" {
		for _, v := range []string{upca, "0" + upca} {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	core := strings.TrimLeft(code, "0")
	for _, n := range []int{8, 12, 13, 14} {
		if len(core) > n {
			continue
		}
		if n == 8 && len(code) > 8 {
			continue // EAN-8 is a distinct symbology; never pad into it
		}
		v := strings.Repeat("0", n-len(core)) + core
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// upcEToUpcA expands an 8-digit UPC-E (number system 0 or 1) to UPC-A.
func upcEToUpcA(e string) string {
	if len(e) != 8 || (e[0] != '0' && e[0] != '1') || strings.Trim(e, "0123456789") != "" {
		return ""
	}
	ns, d, check := e[:1], e[1:7], e[7:]
	var body string
	switch last := d[5]; {
	case last <= '2':
		body = d[0:2] + string(last) + "0000" + d[2:5]
	case last == '3':
		body = d[0:3] + "00000" + d[3:5]
	case last == '4':
		body = d[0:4] + "00000" + d[4:5]
	default:
		body = d[0:5] + "0000" + string(last)
	}
	return ns + body + check
}
