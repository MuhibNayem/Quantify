package domain

import (
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"inventory/backend/internal/pii"
)

// ProductSupplier is one row of a supplier price list: what a given vendor
// charges for a product, in which purchase unit, with MOQ and lead time.
// A product can have many suppliers; one may be marked preferred.
type ProductSupplier struct {
	gorm.Model
	ProductID   uint     `gorm:"not null;index;uniqueIndex:idx_product_supplier_unit" json:"ProductID"`
	Product     Product  `json:"Product,omitempty"`
	SupplierID  uint     `gorm:"not null;index;uniqueIndex:idx_product_supplier_unit" json:"SupplierID"`
	Supplier    Supplier `json:"Supplier,omitempty"`
	SupplierSKU string   `gorm:"default:''" json:"SupplierSKU"`
	// UnitID is the purchase unit the price is quoted in (nil = base unit).
	UnitID     *uint   `gorm:"uniqueIndex:idx_product_supplier_unit" json:"UnitID"`
	Unit       *Unit   `gorm:"foreignKey:UnitID" json:"Unit,omitempty"`
	UnitFactor float64 `gorm:"type:numeric(18,6);not null;default:1" json:"UnitFactor"`
	// Price is the agreed price per purchase unit.
	Price        float64 `gorm:"type:numeric(14,4);not null;default:0" json:"Price"`
	MinOrderQty  float64 `gorm:"type:numeric(18,6);not null;default:0" json:"MinOrderQty"`
	LeadTimeDays int     `gorm:"not null;default:0" json:"LeadTimeDays"`
	IsPreferred  bool    `gorm:"not null;default:false;index" json:"IsPreferred"`
	// LastPurchasePrice / LastPurchasedAt are refreshed every time a PO line
	// from this supplier is received, so the list never goes stale.
	LastPurchasePrice *float64   `gorm:"type:numeric(14,4)" json:"LastPurchasePrice,omitempty"`
	LastPurchasedAt   *time.Time `json:"LastPurchasedAt,omitempty"`
	Notes             string     `gorm:"type:text;default:''" json:"Notes"`
}

// Serial statuses.
const (
	SerialInStock    = "in_stock"
	SerialSold       = "sold"
	SerialReturned   = "returned"
	SerialUnderClaim = "under_claim"
	SerialReplaced   = "replaced"
	SerialScrapped   = "scrapped"
)

// ProductSerial is one physical unit identified by serial number or IMEI.
// Serials can be registered at receiving (a pool) or captured at the till.
type ProductSerial struct {
	gorm.Model
	ProductID       uint       `gorm:"not null;uniqueIndex:idx_product_serial" json:"ProductID"`
	SerialNumber    string     `gorm:"not null;uniqueIndex:idx_product_serial" json:"SerialNumber"`
	SecondaryID     string     `gorm:"default:''" json:"SecondaryID"` // e.g. IMEI 2
	BatchID         *uint      `gorm:"index" json:"BatchID,omitempty"`
	SupplierID      *uint      `gorm:"index" json:"SupplierID,omitempty"`
	PurchaseOrderID *uint      `gorm:"index" json:"PurchaseOrderID,omitempty"`
	Status          string     `gorm:"not null;default:'in_stock';index" json:"Status"`
	OrderID         *uint      `gorm:"index" json:"OrderID,omitempty"`
	OrderItemID     *uint      `gorm:"index" json:"OrderItemID,omitempty"`
	SoldAt          *time.Time `json:"SoldAt,omitempty"`
}

// Warranty statuses.
const (
	WarrantyActive  = "active"
	WarrantyClaimed = "claimed"
	WarrantyVoid    = "void"
)

// Warranty is the certificate issued for one sold unit (or one line when the
// product is not serial-tracked). Its period is frozen at sale time so a later
// change to the product policy never rewrites what the customer was promised.
type Warranty struct {
	gorm.Model
	WarrantyNumber string   `gorm:"not null;uniqueIndex" json:"WarrantyNumber"`
	OrderID        uint     `gorm:"not null;index" json:"OrderID"`
	OrderNumber    string   `gorm:"not null;index" json:"OrderNumber"`
	OrderItemID    uint     `gorm:"not null;index" json:"OrderItemID"`
	ProductID      uint     `gorm:"not null;index" json:"ProductID"`
	Product        *Product `json:"Product,omitempty"`
	SerialNumber   string   `gorm:"default:'';index" json:"SerialNumber"`
	Quantity       float64  `gorm:"type:numeric(18,6);not null;default:1" json:"Quantity"`
	CustomerID     *uint    `gorm:"index" json:"CustomerID,omitempty"`
	CustomerName   string   `gorm:"default:''" json:"CustomerName"`
	// CustomerPhone is deterministically encrypted so it can be searched.
	CustomerPhone string    `gorm:"default:'';index" json:"CustomerPhone"`
	StartDate     time.Time `gorm:"not null" json:"StartDate"`
	EndDate       time.Time `gorm:"not null;index" json:"EndDate"`
	DurationDays  int       `gorm:"not null" json:"DurationDays"`
	Type          string    `gorm:"default:''" json:"Type"`
	Provider      string    `gorm:"default:''" json:"Provider"`
	Terms         string    `gorm:"type:text;default:''" json:"Terms"`
	Status        string    `gorm:"not null;default:'active';index" json:"Status"`
	// Computed, not stored.
	DaysRemaining int  `gorm:"-" json:"DaysRemaining"`
	IsExpired     bool `gorm:"-" json:"IsExpired"`
}

func (w *Warranty) BeforeSave(tx *gorm.DB) error {
	if w.CustomerPhone != "" {
		enc, err := pii.EncryptDeterministic(strings.TrimSpace(w.CustomerPhone))
		if err != nil {
			return err
		}
		w.CustomerPhone = enc
	}
	enc, err := pii.Encrypt(w.CustomerName)
	if err != nil {
		return err
	}
	w.CustomerName = enc
	return nil
}

func (w *Warranty) AfterFind(tx *gorm.DB) error {
	var err error
	if w.CustomerPhone, err = pii.Decrypt(w.CustomerPhone); err != nil {
		return err
	}
	if w.CustomerName, err = pii.Decrypt(w.CustomerName); err != nil {
		return err
	}
	w.Compute(time.Now())
	return nil
}

// Compute fills the derived expiry fields relative to now.
func (w *Warranty) Compute(now time.Time) {
	if now.After(w.EndDate) {
		w.IsExpired = true
		w.DaysRemaining = 0
		return
	}
	w.IsExpired = false
	w.DaysRemaining = int(w.EndDate.Sub(now).Hours()/24) + 1
}

// Warranty claim statuses, in workflow order.
const (
	ClaimReceived     = "received"
	ClaimDiagnosing   = "diagnosing"
	ClaimSentToVendor = "sent_to_vendor"
	ClaimInRepair     = "in_repair"
	ClaimRepaired     = "repaired"
	ClaimReplaced     = "replaced"
	ClaimRejected     = "rejected"
	ClaimHandedOver   = "handed_over"
	ClaimCancelled    = "cancelled"
)

// WarrantyClaim tracks one service ticket from intake to hand-over.
type WarrantyClaim struct {
	gorm.Model
	ClaimNumber      string    `gorm:"not null;uniqueIndex" json:"ClaimNumber"`
	WarrantyID       uint      `gorm:"not null;index" json:"WarrantyID"`
	Warranty         *Warranty `json:"Warranty,omitempty"`
	ProductID        uint      `gorm:"not null;index" json:"ProductID"`
	Product          *Product  `json:"Product,omitempty"`
	SerialNumber     string    `gorm:"default:'';index" json:"SerialNumber"`
	Status           string    `gorm:"not null;default:'received';index" json:"Status"`
	IssueDescription string    `gorm:"type:text;not null" json:"IssueDescription"`
	Diagnosis        string    `gorm:"type:text;default:''" json:"Diagnosis"`
	Resolution       string    `gorm:"type:text;default:''" json:"Resolution"`
	// Vendor / brand service-centre claim.
	VendorSupplierID *uint      `gorm:"index" json:"VendorSupplierID,omitempty"`
	VendorSupplier   *Supplier  `gorm:"foreignKey:VendorSupplierID" json:"VendorSupplier,omitempty"`
	VendorReference  string     `gorm:"default:''" json:"VendorReference"`
	VendorSentAt     *time.Time `json:"VendorSentAt,omitempty"`
	// Replacement handed to the customer (stock-out from this batch).
	ReplacementBatchID *uint                `gorm:"index" json:"ReplacementBatchID,omitempty"`
	ReplacementSerial  string               `gorm:"default:''" json:"ReplacementSerial"`
	ReplacementCost    decimal.Decimal      `gorm:"type:numeric(19,4);not null;default:0" json:"ReplacementCost"`
	RepairCost         decimal.Decimal      `gorm:"type:numeric(19,4);not null;default:0" json:"RepairCost"`
	ChargeToVendor     bool                 `gorm:"not null;default:false" json:"ChargeToVendor"`
	JournalEntryID     *uint                `gorm:"index" json:"JournalEntryID,omitempty"`
	ReceivedBy         uint                 `json:"ReceivedBy"`
	HandedOverAt       *time.Time           `json:"HandedOverAt,omitempty"`
	Events             []WarrantyClaimEvent `gorm:"foreignKey:ClaimID" json:"Events,omitempty"`
}

// WarrantyClaimEvent is the audit trail of a claim's status changes.
type WarrantyClaimEvent struct {
	gorm.Model
	ClaimID    uint   `gorm:"not null;index" json:"ClaimID"`
	FromStatus string `gorm:"default:''" json:"FromStatus"`
	ToStatus   string `gorm:"not null" json:"ToStatus"`
	Note       string `gorm:"type:text;default:''" json:"Note"`
	UserID     uint   `json:"UserID"`
}
