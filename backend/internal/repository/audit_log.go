package repository

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
)

// AuditLogFilter holds optional filters and pagination for listing audit logs.
type AuditLogFilter struct {
	Action    string
	Entity    string
	EntityID  string
	Search    string
	UserQuery string
	UserID    uint
	Start     time.Time
	End       time.Time
	SortBy    string
	SortDir   string
	Page      int
	Limit     int
}

// ListAuditLogs returns paginated, filtered audit logs (newest first by default).
func ListAuditLogs(ctx context.Context, db *gorm.DB, params AuditLogFilter) ([]domain.AuditLog, int64, error) {
	q := db.WithContext(ctx).Model(&domain.AuditLog{}).Preload("User")
	if params.Action != "" {
		q = q.Where("LOWER(audit_logs.action) LIKE ?", "%"+strings.ToLower(strings.TrimSpace(params.Action))+"%")
	}
	if params.Entity != "" {
		q = q.Where("LOWER(audit_logs.entity) LIKE ?", "%"+strings.ToLower(strings.TrimSpace(params.Entity))+"%")
	}
	if params.EntityID != "" {
		q = q.Where("LOWER(audit_logs.entity_id) LIKE ?", "%"+strings.ToLower(strings.TrimSpace(params.EntityID))+"%")
	}
	if params.UserQuery != "" {
		uq := strings.TrimSpace(params.UserQuery)
		like := "%" + strings.ToLower(uq) + "%"
		if uid, err := strconv.ParseUint(uq, 10, 64); err == nil && uid > 0 {
			q = q.Where("(audit_logs.user_id = ? OR EXISTS (SELECT 1 FROM users u WHERE u.id = audit_logs.user_id AND (LOWER(u.username) LIKE ? OR LOWER(u.email) LIKE ?)))", uid, like, like)
		} else {
			q = q.Where("EXISTS (SELECT 1 FROM users u WHERE u.id = audit_logs.user_id AND (LOWER(u.username) LIKE ? OR LOWER(u.email) LIKE ?))", like, like)
		}
	}
	if params.Search != "" {
		like := "%" + strings.ToLower(strings.TrimSpace(params.Search)) + "%"
		q = q.Where(
			"(LOWER(audit_logs.action) LIKE ? OR LOWER(audit_logs.entity) LIKE ? OR LOWER(audit_logs.entity_id) LIKE ? OR LOWER(COALESCE(audit_logs.ip_address, '')) LIKE ? OR EXISTS (SELECT 1 FROM users u WHERE u.id = audit_logs.user_id AND (LOWER(u.username) LIKE ? OR LOWER(u.email) LIKE ?)))",
			like, like, like, like, like, like,
		)
	}
	if params.UserID != 0 {
		q = q.Where("audit_logs.user_id = ?", params.UserID)
	}
	if !params.Start.IsZero() {
		q = q.Where("audit_logs.timestamp >= ?", params.Start)
	}
	if !params.End.IsZero() {
		q = q.Where("audit_logs.timestamp <= ?", params.End)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if params.Page < 1 {
		params.Page = 1
	}
	if params.Limit < 1 || params.Limit > 200 {
		params.Limit = 50
	}

	orderCol := "audit_logs.timestamp"
	switch strings.ToLower(strings.TrimSpace(params.SortBy)) {
	case "action":
		orderCol = "audit_logs.action"
	case "entity":
		orderCol = "audit_logs.entity"
	case "entityid", "entity_id":
		orderCol = "audit_logs.entity_id"
	case "userid", "user_id":
		orderCol = "audit_logs.user_id"
	case "timestamp", "time", "date":
		orderCol = "audit_logs.timestamp"
	}
	orderDir := "DESC"
	if strings.EqualFold(params.SortDir, "asc") || strings.EqualFold(params.SortDir, "ascending") {
		orderDir = "ASC"
	}

	var logs []domain.AuditLog
	err := q.Order(orderCol + " " + orderDir).
		Offset((params.Page - 1) * params.Limit).
		Limit(params.Limit).
		Find(&logs).Error
	return logs, total, err
}

// WriteAudit persists an audit log entry.
//
// Best-effort: the function is designed for sensitive action call-sites where
// the primary operation must not be blocked or rolled back by audit failure.
// On any error, the failure is logged via logrus.WithError(...).Warn and the
// function returns nil so the caller can continue.
//
// Callers should still populate as many fields as they have available
// (Entity, EntityID, UserID, Changes, IPAddress, UserAgent). The Timestamp
// field will be set to time.Now() if it is zero.
func WriteAudit(ctx context.Context, db *gorm.DB, entry *domain.AuditLog) error {
	if entry == nil {
		return nil
	}
	if entry.Timestamp.IsZero() {
		entry.Timestamp = nowFn()
	}
	if err := db.WithContext(ctx).Create(entry).Error; err != nil {
		logrus.WithError(err).WithFields(logrus.Fields{
			"action":    entry.Action,
			"entity":    entry.Entity,
			"entity_id": entry.EntityID,
			"user_id":   entry.UserID,
		}).Warn("audit log write failed")
		return nil
	}
	return nil
}
