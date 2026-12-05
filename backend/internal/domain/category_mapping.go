package domain

import (
	"time"

	"gorm.io/gorm"
)

// CategoryMapping links a category from the global product databases used by
// barcode lookup (e.g. "Personal Care > Lotion & Moisturizer") to this
// store's own category and sub-category. Rows are recorded the first time a
// scan sees a global category; once mapped, later scans fill the local
// category automatically.
type CategoryMapping struct {
	gorm.Model
	GlobalKey      string       `gorm:"uniqueIndex;not null;size:300" json:"GlobalKey"`
	GlobalCategory string       `gorm:"not null;size:150" json:"GlobalCategory"`
	GlobalSub      string       `gorm:"size:150" json:"GlobalSub"`
	GlobalPath     string       `gorm:"type:text" json:"GlobalPath"`
	CategoryID     *uint        `gorm:"index" json:"CategoryID"`
	Category       *Category    `json:"Category,omitempty"`
	SubCategoryID  *uint        `gorm:"index" json:"SubCategoryID"`
	SubCategory    *SubCategory `json:"SubCategory,omitempty"`
	SeenCount      int          `gorm:"not null;default:0" json:"SeenCount"`
	LastSeenAt     time.Time    `json:"LastSeenAt"`
	ExampleProduct string       `gorm:"size:200" json:"ExampleProduct"`
}
