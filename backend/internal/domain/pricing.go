package domain

import (
	"time"

	"gorm.io/gorm"
)

const (
	PriceSourceCatalog        = "catalog"
	PriceSourcePromotion      = "promotion"
	PriceSourcePriceBook      = "price_book"
	PriceSourceCustomerRate   = "customer_price"
	PriceSourceManualOverride = "manual_override"
	PriceSourceBatch          = "batch"
)

// PriceBook is a named commercial price list. It is attached to customers
// through CustomerPriceBook so catalog prices remain the safe default.
type PriceBook struct {
	gorm.Model
	Code        string      `gorm:"not null" json:"Code"`
	Name        string      `gorm:"not null" json:"Name"`
	Description string      `json:"Description"`
	Currency    string      `gorm:"size:3;not null;default:'USD'" json:"Currency"`
	Priority    int         `gorm:"default:0" json:"Priority"`
	IsActive    bool        `gorm:"default:true;index" json:"IsActive"`
	ValidFrom   *time.Time  `gorm:"index" json:"ValidFrom"`
	ValidTo     *time.Time  `gorm:"index" json:"ValidTo"`
	CreatedBy   uint        `json:"CreatedBy"`
	Rules       []PriceRule `gorm:"foreignKey:PriceBookID" json:"Rules,omitempty"`
}

// PriceRule is one quantity-tiered price in a price book. Exactly one target
// (product, subcategory, or category) should be set.
type PriceRule struct {
	gorm.Model
	PriceBookID   uint         `gorm:"not null;index" json:"PriceBookID"`
	PriceBook     PriceBook    `gorm:"foreignKey:PriceBookID" json:"-"`
	ProductID     *uint        `gorm:"index" json:"ProductID"`
	Product       *Product     `json:"-"`
	CategoryID    *uint        `gorm:"index" json:"CategoryID"`
	Category      *Category    `json:"-"`
	SubCategoryID *uint        `gorm:"index" json:"SubCategoryID"`
	SubCategory   *SubCategory `json:"-"`
	UnitID        *uint        `gorm:"index" json:"UnitID"`
	Unit          *Unit        `json:"-"`
	MinQuantity   float64      `gorm:"type:numeric(14,4);default:1" json:"MinQuantity"`
	MaxQuantity   *float64     `gorm:"type:numeric(14,4)" json:"MaxQuantity"`
	Price         float64      `gorm:"type:numeric(14,4);not null" json:"Price"`
	Priority      int          `gorm:"default:0" json:"Priority"`
	IsActive      bool         `gorm:"default:true;index" json:"IsActive"`
	ValidFrom     *time.Time   `gorm:"index" json:"ValidFrom"`
	ValidTo       *time.Time   `gorm:"index" json:"ValidTo"`
	CreatedBy     uint         `json:"CreatedBy"`
}

// CustomerPriceBook assigns a price book to a customer for a date window.
type CustomerPriceBook struct {
	gorm.Model
	CustomerID  uint       `gorm:"not null;index" json:"CustomerID"`
	Customer    User       `gorm:"foreignKey:CustomerID" json:"-"`
	PriceBookID uint       `gorm:"not null;index" json:"PriceBookID"`
	PriceBook   PriceBook  `gorm:"foreignKey:PriceBookID" json:"PriceBook,omitempty"`
	Priority    int        `gorm:"default:0" json:"Priority"`
	IsActive    bool       `gorm:"default:true;index" json:"IsActive"`
	ValidFrom   *time.Time `gorm:"index" json:"ValidFrom"`
	ValidTo     *time.Time `gorm:"index" json:"ValidTo"`
	CreatedBy   uint       `json:"CreatedBy"`
}

// CustomerPrice is a direct, quantity-tiered negotiated price for one
// customer/product. It takes precedence over assigned price books.
type CustomerPrice struct {
	gorm.Model
	CustomerID  uint       `gorm:"not null;index" json:"CustomerID"`
	Customer    User       `gorm:"foreignKey:CustomerID" json:"-"`
	ProductID   uint       `gorm:"not null;index" json:"ProductID"`
	Product     Product    `gorm:"foreignKey:ProductID" json:"-"`
	UnitID      *uint      `gorm:"index" json:"UnitID"`
	Unit        *Unit      `json:"-"`
	MinQuantity float64    `gorm:"type:numeric(14,4);default:1" json:"MinQuantity"`
	MaxQuantity *float64   `gorm:"type:numeric(14,4)" json:"MaxQuantity"`
	Price       float64    `gorm:"type:numeric(14,4);not null" json:"Price"`
	Priority    int        `gorm:"default:0" json:"Priority"`
	IsActive    bool       `gorm:"default:true;index" json:"IsActive"`
	ValidFrom   *time.Time `gorm:"index" json:"ValidFrom"`
	ValidTo     *time.Time `gorm:"index" json:"ValidTo"`
	CreatedBy   uint       `json:"CreatedBy"`
}

// PriceOverrideApproval is a single-use, time-limited manager authorization
// code allowing a cashier to complete a per-line price override that breaches
// standard discount or cost/margin floor guardrails.
type PriceOverrideApproval struct {
	gorm.Model
	Code              string     `gorm:"uniqueIndex;not null" json:"Code"`
	ProductID         uint       `gorm:"index;not null" json:"ProductID"`
	UnitID            *uint      `json:"UnitID,omitempty"`
	CustomerID        *uint      `json:"CustomerID,omitempty"`
	ApprovedUnitPrice float64    `gorm:"type:numeric(14,4);not null" json:"ApprovedUnitPrice"`
	Reason            string     `gorm:"default:''" json:"Reason"`
	ApproverID        uint       `gorm:"not null" json:"ApproverID"`
	ExpiresAt         time.Time  `gorm:"not null" json:"ExpiresAt"`
	UsedAt            *time.Time `json:"UsedAt,omitempty"`
	UsedByOrderID     *uint      `json:"UsedByOrderID,omitempty"`
}
