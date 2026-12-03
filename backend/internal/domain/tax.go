package domain

import "gorm.io/gorm"

// TaxClass defines a reusable product tax profile (exempt, exclusive, or
// tax-inclusive VAT/sales tax).
type TaxClass struct {
	gorm.Model
	Code        string  `gorm:"not null;index" json:"Code"`
	Name        string  `gorm:"not null" json:"Name"`
	Rate        float64 `gorm:"type:numeric(8,4);not null;default:0" json:"Rate"`
	IsInclusive bool    `gorm:"not null;default:false" json:"IsInclusive"`
	IsDefault   bool    `gorm:"not null;default:false" json:"IsDefault"`
	IsActive    bool    `gorm:"not null;default:true" json:"IsActive"`
}
