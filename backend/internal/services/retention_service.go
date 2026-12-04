package services

import (
	"context"
	"fmt"
	"time"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"

	"inventory/backend/internal/auth"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/keycloak"
	"inventory/backend/internal/repository"
)

// RetentionResult is the auditable outcome of a retention pass.
type RetentionResult struct {
	Candidates int       `json:"candidates"`
	Purged     int       `json:"purged"`
	Failed     int       `json:"failed"`
	Cutoff     time.Time `json:"cutoff"`
	Errors     []string  `json:"errors,omitempty"`
}

// RetentionService enforces the deactivated-user retention boundary. It keeps
// the business row for order/audit integrity but removes identity PII and the
// linked Keycloak identity.
type RetentionService struct {
	db            *gorm.DB
	kc            *keycloak.Client
	sessionSecret string
	retentionDays int
	users         repository.UserRepository
}

func NewRetentionService(db *gorm.DB, kc *keycloak.Client, sessionSecret string, retentionDays int) *RetentionService {
	if retentionDays <= 0 {
		retentionDays = 30
	}
	return &RetentionService{
		db:            db,
		kc:            kc,
		sessionSecret: sessionSecret,
		retentionDays: retentionDays,
		users:         repository.NewUserRepository(db),
	}
}

func (s *RetentionService) WithUserRepository(users repository.UserRepository) *RetentionService {
	s.users = users
	return s
}

func (s *RetentionService) EligibleCount(ctx context.Context, now time.Time) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&domain.User{}).
		Where("is_active = ? AND deactivated_at IS NOT NULL AND deactivated_at <= ?", false, now.AddDate(0, 0, -s.retentionDays)).
		Count(&count).Error
	return count, err
}

func (s *RetentionService) PurgeDeactivatedUsers(ctx context.Context, now time.Time) (RetentionResult, error) {
	result := RetentionResult{Cutoff: now.AddDate(0, 0, -s.retentionDays)}
	var users []domain.User
	if err := s.db.WithContext(ctx).
		Where("is_active = ? AND deactivated_at IS NOT NULL AND deactivated_at <= ?", false, result.Cutoff).
		Order("id ASC").
		Limit(1000).
		Find(&users).Error; err != nil {
		return result, fmt.Errorf("list deactivated users: %w", err)
	}
	result.Candidates = len(users)
	for i := range users {
		if err := s.purgeOne(ctx, s.users, &users[i]); err != nil {
			result.Failed++
			result.Errors = append(result.Errors, fmt.Sprintf("user %d: %v", users[i].ID, err))
			logrus.WithError(err).WithField("user_id", users[i].ID).Warn("retention purge failed")
			continue
		}
		result.Purged++
	}
	return result, nil
}

func (s *RetentionService) purgeOne(ctx context.Context, users repository.UserRepository, user *domain.User) error {
	if user.KeycloakSub != "" {
		if s.kc == nil || !s.kc.Configured() {
			return fmt.Errorf("cannot remove Keycloak identity: identity provider is not configured")
		}
		if err := s.kc.DeleteUser(ctx, user.KeycloakSub); err != nil {
			return fmt.Errorf("delete Keycloak identity: %w", err)
		}
	}
	if err := auth.DeleteOpaqueSessionsForUser(user.ID, s.sessionSecret); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}

	user.Username = fmt.Sprintf("deleted-user-%d", user.ID)
	user.FirstName = "Deleted"
	user.LastName = "User"
	user.Email = fmt.Sprintf("deleted-%d@invalid.local", user.ID)
	user.PhoneNumber = fmt.Sprintf("deleted-%d", user.ID)
	user.Address = ""
	user.KeycloakSub = ""
	user.IdentityProvider = "deleted"
	user.EmailVerified = false
	user.IsActive = false
	user.LegacyRole = ""
	if err := users.UpdateUser(user); err != nil {
		return fmt.Errorf("anonymize local user: %w", err)
	}
	if err := s.db.WithContext(ctx).Where("user_id = ?", user.ID).Delete(&domain.UserMFA{}).Error; err != nil {
		return fmt.Errorf("delete MFA material: %w", err)
	}
	if err := s.db.WithContext(ctx).Where("user_id = ?", user.ID).Delete(&domain.UserNotificationSettings{}).Error; err != nil {
		return fmt.Errorf("delete notification PII: %w", err)
	}
	_ = repository.WriteAudit(ctx, s.db, &domain.AuditLog{
		Action:    "PII_PURGE",
		Entity:    "User",
		EntityID:  fmt.Sprintf("%d", user.ID),
		UserID:    user.ID,
		Changes:   `{"reason":"deactivated retention boundary","fields":["name","email","phone","address","mfa","notifications"]}`,
		Timestamp: time.Now().UTC(),
	})
	return nil
}
