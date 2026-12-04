package domain

import (
	"time"

	"gorm.io/gorm"
)

// OrderItemBatch records which stock batch a sold line was drawn from (FEFO
// can split one line across several batches), with that batch's cost. It is
// what lets a seller see, per product, which batch each sale came from and
// what it cost to buy versus the price it sold at.
type OrderItemBatch struct {
	gorm.Model
	OrderItemID uint    `gorm:"not null;index" json:"OrderItemID"`
	ProductID   uint    `gorm:"not null;index" json:"ProductID"`
	BatchID     uint    `gorm:"not null;index" json:"BatchID"`
	BatchNumber string  `gorm:"not null" json:"BatchNumber"`
	Quantity    float64 `gorm:"type:numeric(18,6);not null" json:"Quantity"` // base units taken from the batch
	UnitCost    float64 `gorm:"type:numeric(14,4);not null;default:0" json:"UnitCost"`
	// UnitPrice is the per-base-unit shelf price this batch was charged at
	// (batch price, or the catalog price when the batch has none).
	UnitPrice  float64    `gorm:"type:numeric(14,4);not null;default:0" json:"UnitPrice"`
	MRP        *float64   `gorm:"type:numeric(14,4)" json:"MRP,omitempty"`
	ExpiryDate *time.Time `json:"ExpiryDate,omitempty"`
}
