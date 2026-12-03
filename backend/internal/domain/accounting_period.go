package domain

import (
	"time"

	"gorm.io/gorm"
)

const (
	AccountingPeriodOpen   = "OPEN"
	AccountingPeriodClosed = "CLOSED"
)

// AccountingPeriod is an inclusive date range in which journal entries may be
// posted. Closing a period blocks backdated and current-date postings until it
// is explicitly reopened by an authorized operator.
type AccountingPeriod struct {
	gorm.Model
	Name      string     `gorm:"not null" json:"Name"`
	StartDate time.Time  `gorm:"not null;index" json:"StartDate"`
	EndDate   time.Time  `gorm:"not null;index" json:"EndDate"`
	Status    string     `gorm:"not null;default:'OPEN';index" json:"Status"`
	Notes     string     `json:"Notes"`
	ClosedBy  *uint      `json:"ClosedBy"`
	ClosedAt  *time.Time `json:"ClosedAt"`
}
