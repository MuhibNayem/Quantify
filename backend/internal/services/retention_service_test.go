package services

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
)

type retentionUserRepo struct {
	db *gorm.DB
}

func (r *retentionUserRepo) CreateUser(user *domain.User) error { return r.db.Create(user).Error }
func (r *retentionUserRepo) UpdateUser(user *domain.User) error { return r.db.Save(user).Error }
func (r *retentionUserRepo) DeleteUser(user *domain.User) error { return r.db.Delete(user).Error }
func (r *retentionUserRepo) GetAllUsers() ([]domain.User, error) {
	var users []domain.User
	return users, r.db.Find(&users).Error
}
func (r *retentionUserRepo) ListUsers(int, int, string, string) ([]domain.User, int64, error) {
	return nil, 0, nil
}
func (r *retentionUserRepo) GetUserByID(id string) (*domain.User, error) {
	var user domain.User
	return &user, r.db.First(&user, id).Error
}
func (r *retentionUserRepo) GetUserByUsername(string) (*domain.User, error) {
	return nil, gorm.ErrRecordNotFound
}
func (r *retentionUserRepo) GetUserByEmail(string) (*domain.User, error) {
	return nil, gorm.ErrRecordNotFound
}
func (r *retentionUserRepo) GetUserByKeycloakSub(string) (*domain.User, error) {
	return nil, gorm.ErrRecordNotFound
}
func (r *retentionUserRepo) CountUsers() (int64, error) {
	var count int64
	return count, r.db.Model(&domain.User{}).Count(&count).Error
}
func (r *retentionUserRepo) GetRoleByName(string) (*domain.Role, error) {
	return nil, gorm.ErrRecordNotFound
}
func (r *retentionUserRepo) GetRoleByID(uint) (*domain.Role, error) {
	return nil, gorm.ErrRecordNotFound
}

func TestRetentionPurgesOnlyUsersPastBoundary(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:retention-test?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(
		&domain.User{}, &domain.Role{}, &domain.UserMFA{},
		&domain.UserNotificationSettings{}, &domain.AuditLog{},
	))

	old := time.Now().AddDate(0, 0, -45).UTC()
	recent := time.Now().AddDate(0, 0, -5).UTC()
	require.NoError(t, db.Create(&domain.User{
		Username: "old-deactivated", Email: "old@example.test", PhoneNumber: "111",
		Address: "old address", IsActive: false, DeactivatedAt: &old,
	}).Error)
	require.NoError(t, db.Create(&domain.User{
		Username: "recent-deactivated", Email: "recent@example.test", PhoneNumber: "222",
		IsActive: false, DeactivatedAt: &recent,
	}).Error)
	require.NoError(t, db.Create(&domain.User{
		Username: "active", Email: "active@example.test", PhoneNumber: "333", IsActive: true,
	}).Error)

	repo := &retentionUserRepo{db: db}
	service := NewRetentionService(db, nil, "test-session-secret", 30).WithUserRepository(repo)
	result, err := service.PurgeDeactivatedUsers(context.Background(), time.Now().UTC())
	require.NoError(t, err)
	assert.Equal(t, 1, result.Candidates)
	assert.Equal(t, 1, result.Purged)
	assert.Equal(t, 0, result.Failed)

	var purged domain.User
	require.NoError(t, db.Where("id = ?", 1).First(&purged).Error)
	assert.Equal(t, "Deleted", purged.FirstName)
	assert.Equal(t, "deleted-1@invalid.local", purged.Email)
	assert.Empty(t, purged.Address)
	assert.Equal(t, "deleted-user-1", purged.Username)

	var recentUser domain.User
	require.NoError(t, db.Where("username = ?", "recent-deactivated").First(&recentUser).Error)
	assert.Equal(t, "recent@example.test", recentUser.Email)
}
