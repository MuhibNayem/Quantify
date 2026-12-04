package domain

import (
	"time"

	"gorm.io/gorm"
)

const (
	StocktakeOpen      = "OPEN"
	StocktakeCounting  = "COUNTING"
	StocktakeFinalized = "FINALIZED"
	StocktakeCancelled = "CANCELLED"
)

// Stocktake is a batch-level cycle count snapshot for one location.
type Stocktake struct {
	gorm.Model
	Reference   string `gorm:"not null" json:"Reference"`
	LocationID  uint   `gorm:"not null;index" json:"LocationID"`
	Location    Location
	Status      string          `gorm:"not null;default:'OPEN';index" json:"Status"`
	Notes       string          `json:"Notes"`
	CreatedBy   uint            `json:"CreatedBy"`
	FinalizedBy *uint           `json:"FinalizedBy"`
	FinalizedAt *time.Time      `json:"FinalizedAt"`
	Lines       []StocktakeLine `gorm:"foreignKey:StocktakeID" json:"Lines,omitempty"`
}

// StocktakeLine snapshots one batch and records the physical count.
type StocktakeLine struct {
	gorm.Model
	StocktakeID     uint `gorm:"not null;index" json:"StocktakeID"`
	Stocktake       Stocktake
	ProductID       uint    `gorm:"not null;index" json:"ProductID"`
	Product         Product `json:"-"`
	ProductName     string  `gorm:"-" json:"ProductName,omitempty"`
	ProductSKU      string  `gorm:"-" json:"ProductSKU,omitempty"`
	BatchID         *uint   `gorm:"index" json:"BatchID"`
	Batch           *Batch  `json:"-"`
	BatchNumber     string  `json:"BatchNumber"`
	SystemQuantity  float64 `gorm:"type:numeric(18,6);not null" json:"SystemQuantity"`
	CountedQuantity float64 `gorm:"type:numeric(18,6);not null;default:0" json:"CountedQuantity"`
	Counted         bool    `gorm:"not null;default:false" json:"Counted"`
	Variance        float64 `gorm:"type:numeric(18,6);not null;default:0" json:"Variance"`
	UnitCost        float64 `gorm:"type:numeric(14,4);not null;default:0" json:"UnitCost"`
	Notes           string  `json:"Notes"`
}

// BatchSplit records splitting a batch into a new batch (for example, a wire
// coil into a cut piece and a remnant). The total stock quantity is unchanged.
type BatchSplit struct {
	gorm.Model
	SourceBatchID uint    `gorm:"not null;index" json:"SourceBatchID"`
	NewBatchID    uint    `gorm:"not null;index" json:"NewBatchID"`
	Quantity      float64 `gorm:"type:numeric(18,6);not null" json:"Quantity"`
	Reason        string  `json:"Reason"`
	CreatedBy     uint    `json:"CreatedBy"`
}
