package domain

import (
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Order represents a sales order.
type Order struct {
	gorm.Model
	OrderNumber string `gorm:"uniqueIndex;not null"`
	UserID      uint   `gorm:"index"` // Staff ID (logged in user)
	// IdempotencyKey deduplicates offline checkout replays. The SQL migration
	// owns the unique index; tests and dev AutoMigrate treat it as a normal column.
	IdempotencyKey      *string `gorm:"index" json:"IdempotencyKey,omitempty"`
	IdempotencyHash     string  `gorm:"type:text" json:"-"`
	OfflineTerminalID   string  `gorm:"size:64;index;default:''" json:"OfflineTerminalID,omitempty"`
	OfflineOrderRef     string  `gorm:"size:80;index;default:''" json:"OfflineOrderRef,omitempty"`
	StockOversold       bool    `gorm:"default:false;index" json:"StockOversold"`
	ReconciliationNotes string  `gorm:"type:text;default:''" json:"ReconciliationNotes,omitempty"`
	User                User
	CustomerID          *uint     `gorm:"index"` // Customer ID (nullable)
	Customer            *User     `gorm:"foreignKey:CustomerID"`
	Subtotal            float64   `gorm:"type:decimal(12,2);default:0"` // Pre-tax, post-promo-discount
	TaxAmount           float64   `gorm:"type:decimal(10,2);default:0"` // Tax portion captured at checkout (P3.T7)
	TotalAmount         float64   `gorm:"not null"`                     // Post-tax, post-loyalty-discount
	Status              string    `gorm:"default:'COMPLETED';index"`    // PENDING, COMPLETED, CANCELLED, RETURNED
	PaymentMethod       string    `gorm:"not null"`
	OrderDate           time.Time `gorm:"index"`
	PointsRedeemed      int       `gorm:"default:0"`
	DiscountAmount      float64   `gorm:"default:0"`
	// Manual discount applied by an employee at checkout (admin opt-in).
	ManualDiscountType   string  `gorm:"default:''" json:"ManualDiscountType"`                     // "percent" | "fixed" | ""
	ManualDiscountValue  float64 `gorm:"default:0" json:"ManualDiscountValue"`                     // the entered value (% or amount)
	ManualDiscountAmount float64 `gorm:"type:decimal(12,2);default:0" json:"ManualDiscountAmount"` // computed currency amount
	ManualDiscountReason string  `json:"ManualDiscountReason"`
	ManualDiscountBy     uint    `json:"ManualDiscountBy"` // employee who applied it
	OrderItems           []OrderItem
	Payments             []OrderPayment `gorm:"foreignKey:OrderID" json:"Payments,omitempty"`
	Returns              []Return       `gorm:"foreignKey:OrderID" json:"Returns"`
	HasPendingReturn     bool           `gorm:"-" json:"HasPendingReturn"`
	AdjustedTotal        float64        `gorm:"-" json:"AdjustedTotal"`
}

// OrderPayment records one tender leg of a checkout (supports split tenders
// such as partial cash + partial credit/baki or cash + bKash).
type OrderPayment struct {
	gorm.Model
	OrderID   uint            `gorm:"not null;index" json:"OrderID"`
	Method    string          `gorm:"not null;index" json:"Method"`
	Amount    decimal.Decimal `gorm:"type:decimal(19,4);not null" json:"Amount"`
	Reference string          `gorm:"default:''" json:"Reference,omitempty"`
}

// OrderItem represents an item within an order.
type OrderItem struct {
	gorm.Model
	OrderID      uint `gorm:"not null;index"`
	Order        Order
	ProductID    uint `gorm:"not null;index"`
	Product      Product
	Quantity     float64 `gorm:"not null"`
	UnitID       *uint   `json:"UnitID"` // selling unit (nil = base unit)
	Unit         Unit    `json:"Unit"`
	BaseQuantity float64 `gorm:"type:numeric(18,6)" json:"BaseQuantity"`       // quantity deducted in base stock units
	LocationID   uint    `gorm:"index" json:"LocationID"`                      // location stock was deducted from, used to restock returns correctly
	UnitCost     float64 `gorm:"type:numeric(14,4);default:0" json:"UnitCost"` // batch cost per base unit at sale time
	// LineCost is the exact 4dp COGS / Inventory credit posted for this line at
	// sale time. Tracking it alongside ReturnedCost eliminates rounding drift on
	// customer returns of repeating-cost PO batches (e.g. $100 / 300 m).
	LineCost     *decimal.Decimal `gorm:"type:numeric(19,4)" json:"LineCost,omitempty"`
	ReturnedCost decimal.Decimal  `gorm:"type:numeric(19,4);not null;default:0" json:"ReturnedCost"`
	UnitPrice    float64          `gorm:"not null"`
	// Batches this line was drawn from. Filled by checkout and saved to
	// order_item_batches right after the line (not auto-saved by GORM).
	Batches    []OrderItemBatch `gorm:"-" json:"Batches,omitempty"`
	TotalPrice float64          `gorm:"not null"`
	// CatalogUnitPrice is the untiered catalog price at sale time. PriceSource
	// records which commercial rule produced UnitPrice for audit/replay.
	CatalogUnitPrice float64 `gorm:"type:numeric(14,4);default:0" json:"CatalogUnitPrice"`
	PriceSource      string  `gorm:"default:'catalog';index" json:"PriceSource"`
	PriceBookID      *uint   `gorm:"index" json:"PriceBookID,omitempty"`
	PriceRuleID      *uint   `gorm:"index" json:"PriceRuleID,omitempty"`
	CustomerPriceID  *uint   `gorm:"index" json:"CustomerPriceID,omitempty"`
	// Per-line bargaining / manual price override audit trail.
	OverrideReason string  `gorm:"default:''" json:"OverrideReason,omitempty"`
	OverrideBy     *uint   `json:"OverrideBy,omitempty"`
	ApprovedBy     *uint   `json:"ApprovedBy,omitempty"`
	TaxClassID     *uint   `gorm:"index" json:"TaxClassID,omitempty"`
	TaxRate        float64 `gorm:"type:numeric(8,4);default:0" json:"TaxRate"`
	TaxAmount      float64 `gorm:"type:numeric(19,4);default:0" json:"TaxAmount"`
	TaxInclusive   bool    `gorm:"default:false" json:"TaxInclusive"`
	IsReturned     bool    `gorm:"default:false"`
	ReturnedQty    float64 `gorm:"default:0"`
	// SerialNumbers sold on this line (serial/IMEI), comma separated, so
	// receipts, invoices and warranty lookups need no extra join.
	SerialNumbers string `gorm:"type:text;default:''" json:"SerialNumbers"`
	// Warranties issued for this line; loaded on demand, never auto-saved.
	Warranties []Warranty `gorm:"-" json:"Warranties,omitempty"`
}

// Return represents a return request or processed return.
type Return struct {
	gorm.Model
	OrderID        uint `gorm:"not null;index"`
	Order          Order
	UserID         uint `gorm:"not null;index"` // User who requested the return (Customer)
	User           User
	Status         string          `gorm:"default:'PENDING';index"` // PENDING, APPROVED, REJECTED, COMPLETED
	Reason         string          `gorm:"not null"`
	RefundAmount   float64         `gorm:"not null"`
	AdvanceCredit  decimal.Decimal `gorm:"type:decimal(19,4);default:0" json:"AdvanceCredit"`
	ApprovedBy     *uint           // UserID of the approver (Staff/Manager)
	ApprovedAt     *time.Time
	JournalEntryID *uint // ledger entry posted on approval
	ReturnItems    []ReturnItem
}

// ReturnItem represents an item within a return.
type ReturnItem struct {
	gorm.Model
	ReturnID    uint `gorm:"not null;index"`
	Return      Return
	OrderItemID uint `gorm:"not null;index"`
	OrderItem   OrderItem
	ProductID   uint `gorm:"not null"`
	Product     Product
	Quantity    float64 `gorm:"not null"`
	Condition   string  `gorm:"default:'GOOD'"` // GOOD, DAMAGED, OPENED
	Reason      string  `gorm:"not null"`
}
