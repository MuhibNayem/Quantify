package domain

import (
	"time"

	"gorm.io/gorm"
)

// PeriodicReport is one generated sales & purchase report (daily, weekly or
// monthly). Data holds the report content as JSON so it can be reopened
// exactly as it was sent.
type PeriodicReport struct {
	gorm.Model
	Frequency    string     `gorm:"not null;size:10;uniqueIndex:idx_periodic_report_period" json:"Frequency"`
	PeriodStart  time.Time  `gorm:"not null;uniqueIndex:idx_periodic_report_period" json:"PeriodStart"`
	PeriodEnd    time.Time  `gorm:"not null" json:"PeriodEnd"`
	Label        string     `gorm:"not null" json:"Label"`
	Data         string     `gorm:"type:text;not null" json:"-"`
	Trigger      string     `gorm:"size:20" json:"Trigger"` // schedule | manual
	DeliveredVia string     `gorm:"type:text" json:"DeliveredVia"`
	SentAt       *time.Time `json:"SentAt"`
}
