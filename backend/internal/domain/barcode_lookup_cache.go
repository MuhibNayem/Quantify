package domain

import (
	"time"

	"gorm.io/gorm"
)

// BarcodeLookupCache permanently stores successful global barcode lookups
// (from both free Open Facts / UPCitemdb and paid commercial APIs) so the store
// never pays twice or repeats outbound requests for the same barcode.
type BarcodeLookupCache struct {
	gorm.Model
	Code       string    `gorm:"uniqueIndex;not null;size:64" json:"Code"`
	Found      bool      `gorm:"not null;default:true;index" json:"Found"`
	Provider   string    `gorm:"size:80;index" json:"Provider"`
	ResultJSON string    `gorm:"type:text;not null" json:"ResultJSON"`
	HitCount   uint      `gorm:"not null;default:1" json:"HitCount"`
	LastHitAt  time.Time `json:"LastHitAt"`
}
