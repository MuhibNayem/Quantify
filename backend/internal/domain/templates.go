package domain

import "time"

// DocumentTemplate stores maintainable email and invoice/document templates
// customizable by store owners and rendered with live business & entity context.
type DocumentTemplate struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	Code        string    `gorm:"type:varchar(64);uniqueIndex;not null" json:"code"`
	Kind        string    `gorm:"type:varchar(24);not null;index" json:"kind"` // "email" | "invoice"
	Name        string    `gorm:"type:varchar(120);not null" json:"name"`
	Description string    `gorm:"type:text;not null;default:''" json:"description"`
	Subject     string    `gorm:"type:varchar(255);not null;default:''" json:"subject"`
	BodyHTML    string    `gorm:"column:body_html;type:text;not null;default:''" json:"body_html"`
	AccentColor string    `gorm:"type:varchar(32);not null;default:'#4f46e5'" json:"accent_color"`
	ConfigJSON  string    `gorm:"column:config_json;type:jsonb;not null;default:'{}'" json:"config_json"`
	IsActive    bool      `gorm:"not null;default:true" json:"is_active"`
	UpdatedBy   *uint     `json:"updated_by,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

func (DocumentTemplate) TableName() string {
	return "document_templates"
}
