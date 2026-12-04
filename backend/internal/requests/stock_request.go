package requests

import (
	"time"

	"github.com/shopspring/decimal"
)

// StockInBatchRequest represents the request body for adding new stock with batch information.
type StockInBatchRequest struct {
	Quantity      float64    `json:"quantity" binding:"required,gt=0"`
	UnitID        *uint      `json:"unitId,omitempty"`
	UnitCost      *float64   `json:"unitCost,omitempty"` // optional cost per entered unit (defaults to ProductUnit.PurchasePrice or Product.PurchasePrice * factor)
	BatchNumber   string     `json:"batchNumber" binding:"required"`
	ExpiryDate    *time.Time `json:"expiryDate"` // Optional for non-perishable
	FundingSource string     `json:"fundingSource" binding:"omitempty,oneof=opening_balance adjustment"`
	// Optional batch shelf price and MRP per entered unit, supplier and serials.
	SellingPrice  *float64 `json:"sellingPrice,omitempty" binding:"omitempty,gte=0"`
	MRP           *float64 `json:"mrp,omitempty" binding:"omitempty,gte=0"`
	SupplierID    *uint    `json:"supplierId,omitempty"`
	SerialNumbers []string `json:"serialNumbers,omitempty" binding:"omitempty,max=5000,dive,max=80"`
}

// StockAdjustmentRequest represents the request body for performing a manual stock adjustment.
type StockAdjustmentRequest struct {
	Type       string  `json:"type" binding:"required,oneof=STOCK_IN STOCK_OUT"` // "STOCK_IN" or "STOCK_OUT"
	Quantity   float64 `json:"quantity" binding:"required,gt=0"`
	UnitID     *uint   `json:"unitId,omitempty"`
	ReasonCode string  `json:"reasonCode" binding:"required"`
	Notes      string  `json:"notes"`
}

// CheckoutPayment represents a single tender leg in a split or single-method POS checkout.
type CheckoutPayment struct {
	Method    string          `json:"method" binding:"required,oneof=cash card bkash bank credit advance"`
	Amount    decimal.Decimal `json:"amount"`
	Reference string          `json:"reference"`
}

type CheckoutItem struct {
	ProductID            uint             `json:"productId" binding:"required"`
	Quantity             float64          `json:"quantity" binding:"required,gt=0"`
	UnitID               *uint            `json:"unitId"`                         // selling unit; nil/omitted = product base unit
	OverrideUnitPrice    *decimal.Decimal `json:"overrideUnitPrice,omitempty"`    // negotiated/bargained price per selling unit
	OverrideReason       string           `json:"overrideReason,omitempty"`       // audit reason for negotiated price
	OverrideApprovalCode string           `json:"overrideApprovalCode,omitempty"` // single-use manager approval code for floor/margin exceptions
	SaveAsCustomerPrice  bool             `json:"saveAsCustomerPrice,omitempty"`  // persist negotiated price as customer's default rate
	// BatchID pins this line to one batch (cashier batch picker). nil = automatic FEFO/FIFO.
	BatchID *uint `json:"batchId,omitempty"`
	// SerialNumbers lists the serial/IMEI of each unit handed over.
	SerialNumbers []string `json:"serialNumbers,omitempty" binding:"omitempty,max=500,dive,max=80"`
}

type CheckoutRequest struct {
	Items              []CheckoutItem    `json:"items" binding:"required,dive"`
	CustomerID         *uint             `json:"customerId"`
	PaymentMethod      string            `json:"paymentMethod" binding:"omitempty,oneof=bkash card cash bank credit advance split"` // "credit" = unpaid delivery (accounts receivable)
	Payments           []CheckoutPayment `json:"payments" binding:"omitempty,dive"`
	PointsToRedeem     int               `json:"pointsToRedeem"`                         // Optional points to redeem
	RegisterLocationID *uint             `json:"registerLocationId" binding:"omitempty"` // Register-specific location override for stock deduction
	DueDate            *time.Time        `json:"dueDate"`                                // for credit sales: when payment is due
	// Manual discount (admin opt-in; requires pos.discount permission).
	ManualDiscountType   string  `json:"manualDiscountType" binding:"omitempty,oneof=percent fixed"` // "" | "percent" | "fixed"
	ManualDiscountValue  float64 `json:"manualDiscountValue" binding:"omitempty,gte=0"`
	ManualDiscountReason string  `json:"manualDiscountReason"`
	// Offline POS reconciliation metadata (populated on offline-queued replays).
	// Optional warranty holder details for walk-in customers.
	WarrantyCustomerName  string     `json:"warrantyCustomerName,omitempty" binding:"omitempty,max=120"`
	WarrantyCustomerPhone string     `json:"warrantyCustomerPhone,omitempty" binding:"omitempty,max=40"`
	OfflineReplay         bool       `json:"offlineReplay,omitempty"`
	OfflineTerminalID     string     `json:"offlineTerminalId,omitempty" binding:"omitempty,max=64"`
	OfflineOrderRef       string     `json:"offlineOrderRef,omitempty" binding:"omitempty,max=80"`
	OfflineOccurredAt     *time.Time `json:"offlineOccurredAt,omitempty"`
}
