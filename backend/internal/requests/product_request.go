package requests

// ProductCreateRequest represents the request body for creating a new product.
type ProductCreateRequest struct {
	SKU             string  `json:"sku" binding:"required"`
	Name            string  `json:"name" binding:"required"`
	Description     string  `json:"description"`
	CategoryID      uint    `json:"categoryId" binding:"required"`
	SubCategoryID   *uint   `json:"subCategoryId"`
	SupplierID      uint    `json:"supplierId" binding:"required"`
	Brand           string  `json:"brand"`
	PurchasePrice   float64 `json:"purchasePrice"`
	SellingPrice    float64 `json:"sellingPrice" binding:"required"`
	BarcodeUPC      string  `json:"barcodeUpc"`
	ImageURLs       string  `json:"imageUrls"`
	Status          string  `json:"status"`
	LocationID      uint    `json:"locationId" binding:"required"`
	BaseUnitID      *uint   `json:"baseUnitId"`
	AllowFractional *bool   `json:"allowFractional"`
	TaxClassID      *uint   `json:"taxClassId"`
	// Warranty & serial policy.
	WarrantyDays     *int    `json:"warrantyDays" binding:"omitempty,gte=0,lte=3650"`
	WarrantyType     *string `json:"warrantyType" binding:"omitempty,oneof='' replacement repair replacement_then_repair"`
	WarrantyProvider *string `json:"warrantyProvider" binding:"omitempty,oneof='' shop brand supplier"`
	WarrantyTerms    *string `json:"warrantyTerms" binding:"omitempty,max=4000"`
	SerialTracking   *string `json:"serialTracking" binding:"omitempty,oneof=none optional required"`
}

// ProductUpdateRequest represents the request body for updating an existing product.
type ProductUpdateRequest struct {
	Name            string  `json:"name"`
	Description     string  `json:"description"`
	CategoryID      uint    `json:"categoryId"`
	SubCategoryID   *uint   `json:"subCategoryId"`
	SupplierID      uint    `json:"supplierId"`
	Brand           string  `json:"brand"`
	PurchasePrice   float64 `json:"purchasePrice"`
	SellingPrice    float64 `json:"sellingPrice"`
	BarcodeUPC      string  `json:"barcodeUpc"`
	ImageURLs       string  `json:"imageUrls"` // Comma-separated or JSON array string
	Status          string  `json:"status"`
	LocationID      uint    `json:"locationId"`
	BaseUnitID      *uint   `json:"baseUnitId"`
	AllowFractional *bool   `json:"allowFractional"`
	TaxClassID      *uint   `json:"taxClassId"`
	// Warranty & serial policy.
	WarrantyDays     *int    `json:"warrantyDays" binding:"omitempty,gte=0,lte=3650"`
	WarrantyType     *string `json:"warrantyType" binding:"omitempty,oneof='' replacement repair replacement_then_repair"`
	WarrantyProvider *string `json:"warrantyProvider" binding:"omitempty,oneof='' shop brand supplier"`
	WarrantyTerms    *string `json:"warrantyTerms" binding:"omitempty,max=4000"`
	SerialTracking   *string `json:"serialTracking" binding:"omitempty,oneof=none optional required"`
}

// ProductArchiveRequest represents the request body for archiving a product.
type ProductArchiveRequest struct {
	Status string `json:"status" binding:"required,eq=Archived"`
}
