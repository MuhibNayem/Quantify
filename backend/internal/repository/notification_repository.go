package repository

import (
	"inventory/backend/internal/domain"
	"strings"
	"time"

	"gorm.io/gorm"
)

// NotificationFilter captures filter and pagination options for user notifications.
type NotificationFilter struct {
	IsRead *bool
	Type   string
	Search string
	Limit  int
	Offset int
}

// NotificationRepository defines methods for interacting with notifications.
type NotificationRepository interface {
	CreateNotification(notification *domain.Notification) error
	GetNotificationsByUserID(userID uint, isRead *bool, limit, offset int) ([]domain.Notification, error)
	QueryNotificationsByUserID(userID uint, filter NotificationFilter) ([]domain.Notification, int64, error)
	GetNotificationTypesByUserID(userID uint) ([]string, error)
	GetUnreadNotificationCountByUserID(userID uint) (int64, error)
	MarkNotificationAsRead(notificationID uint, userID uint) error
	MarkNotificationAsUnread(notificationID uint, userID uint) error
	MarkAllNotificationsAsRead(userID uint) error
	DeleteNotification(notificationID uint, userID uint) error
	DeleteReadNotifications(userID uint) (int64, error)
	CreateNotificationsForPermission(permission string, notification domain.Notification) error
}

// notificationRepository implements NotificationRepository using GORM.
type notificationRepository struct {
	db *gorm.DB
}

// NewNotificationRepository creates a new NotificationRepository.
func NewNotificationRepository(db *gorm.DB) NotificationRepository {
	return &notificationRepository{db: db}
}

// CreateNotification creates a new notification record.
func (r *notificationRepository) CreateNotification(notification *domain.Notification) error {
	return r.db.Create(notification).Error
}

// GetNotificationsByUserID retrieves notifications for a specific user.
func (r *notificationRepository) GetNotificationsByUserID(userID uint, isRead *bool, limit, offset int) ([]domain.Notification, error) {
	notifications, _, err := r.QueryNotificationsByUserID(userID, NotificationFilter{
		IsRead: isRead,
		Limit:  limit,
		Offset: offset,
	})
	return notifications, err
}

// QueryNotificationsByUserID retrieves filtered, paginated notifications and total count for a user.
func (r *notificationRepository) QueryNotificationsByUserID(userID uint, filter NotificationFilter) ([]domain.Notification, int64, error) {
	base := r.db.Model(&domain.Notification{}).Where("user_id = ?", userID)

	if filter.IsRead != nil {
		base = base.Where("is_read = ?", *filter.IsRead)
	}
	if t := strings.TrimSpace(filter.Type); t != "" {
		base = base.Where("type = ?", t)
	}
	if q := strings.TrimSpace(filter.Search); q != "" {
		pattern := "%" + strings.ToLower(q) + "%"
		base = base.Where("LOWER(title) LIKE ? OR LOWER(message) LIKE ?", pattern, pattern)
	}

	var total int64
	if err := base.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	notifications := make([]domain.Notification, 0)
	query := base.Order("triggered_at DESC, id DESC")
	if filter.Limit > 0 {
		query = query.Limit(filter.Limit)
	}
	if filter.Offset >= 0 {
		query = query.Offset(filter.Offset)
	}

	err := query.Find(&notifications).Error
	return notifications, total, err
}

// GetNotificationTypesByUserID returns distinct notification types present in a user's inbox.
func (r *notificationRepository) GetNotificationTypesByUserID(userID uint) ([]string, error) {
	types := make([]string, 0)
	err := r.db.Model(&domain.Notification{}).
		Where("user_id = ?", userID).
		Distinct("type").
		Order("type ASC").
		Pluck("type", &types).Error
	return types, err
}

// GetUnreadNotificationCountByUserID retrieves the count of unread notifications for a user.
func (r *notificationRepository) GetUnreadNotificationCountByUserID(userID uint) (int64, error) {
	var count int64
	err := r.db.Model(&domain.Notification{}).Where("user_id = ? AND is_read = ?", userID, false).Count(&count).Error
	return count, err
}

// MarkNotificationAsRead marks a specific notification as read.
func (r *notificationRepository) MarkNotificationAsRead(notificationID uint, userID uint) error {
	return r.db.Model(&domain.Notification{}).
		Where("id = ? AND user_id = ?", notificationID, userID).
		Updates(map[string]interface{}{"is_read": true, "read_at": time.Now()}).Error
}

// MarkNotificationAsUnread marks a specific notification as unread.
func (r *notificationRepository) MarkNotificationAsUnread(notificationID uint, userID uint) error {
	return r.db.Model(&domain.Notification{}).
		Where("id = ? AND user_id = ?", notificationID, userID).
		Updates(map[string]interface{}{"is_read": false, "read_at": nil}).Error
}

// MarkAllNotificationsAsRead marks all unread notifications for a user as read.
func (r *notificationRepository) MarkAllNotificationsAsRead(userID uint) error {
	return r.db.Model(&domain.Notification{}).
		Where("user_id = ? AND is_read = ?", userID, false).
		Updates(map[string]interface{}{"is_read": true, "read_at": time.Now()}).Error
}

// DeleteNotification deletes a single notification belonging to the user.
func (r *notificationRepository) DeleteNotification(notificationID uint, userID uint) error {
	return r.db.Where("id = ? AND user_id = ?", notificationID, userID).
		Delete(&domain.Notification{}).Error
}

// DeleteReadNotifications deletes all read notifications belonging to the user and returns the deleted count.
func (r *notificationRepository) DeleteReadNotifications(userID uint) (int64, error) {
	res := r.db.Where("user_id = ? AND is_read = ?", userID, true).
		Delete(&domain.Notification{})
	return res.RowsAffected, res.Error
}

// CreateNotificationsForPermission creates a notification for all users with a specific permission.
func (r *notificationRepository) CreateNotificationsForPermission(permission string, notification domain.Notification) error {
	var userIDs []uint
	// Find all users who have a role containing the given permission
	// This assumes the schema: Users -> Role -> RolePermissions -> Permissions
	// We use a subquery or join to find matching user IDs.
	// Since GORM Many2Many is "role_permissions", we query:
	err := r.db.Table("users").
		Select("users.id").
		Joins("JOIN roles ON users.role_id = roles.id").
		Joins("JOIN role_permissions ON roles.id = role_permissions.role_id").
		Joins("JOIN permissions ON role_permissions.permission_id = permissions.id").
		Where("permissions.name = ?", permission).
		Find(&userIDs).Error

	if err != nil {
		return err
	}

	if len(userIDs) == 0 {
		return nil
	}

	var notifications []domain.Notification
	for _, uid := range userIDs {
		n := notification // Copy struct
		n.ID = 0          // Reset ID for new creation
		n.UserID = uid
		notifications = append(notifications, n)
	}

	return r.db.CreateInBatches(notifications, 100).Error
}
