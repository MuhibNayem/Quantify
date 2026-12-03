package repository

import (
	"context"
	"fmt"
	"inventory/backend/internal/domain"

	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

type RoleRepository interface {
	ListRoles() ([]domain.Role, error)
	GetRoleByID(id uint) (*domain.Role, error)
	GetRoleByName(name string) (*domain.Role, error)
	CreateRole(role *domain.Role) error
	UpdateRole(role *domain.Role) error
	DeleteRole(id uint) error
	ListPermissions() ([]domain.Permission, error)
	GetPermissionsByRoleID(roleID uint) ([]domain.Permission, error)
	GetPermissionsByRoleName(roleName string) ([]domain.Permission, error)
	AssignPermissions(roleID uint, permissionIDs []uint, userID uint) error
}

type roleRepository struct {
	db    *gorm.DB
	redis redis.UniversalClient
}

func NewRoleRepository(db *gorm.DB, redisClient redis.UniversalClient) RoleRepository {
	return &roleRepository{db: db, redis: redisClient}
}

func (r *roleRepository) ListRoles() ([]domain.Role, error) {
	var roles []domain.Role
	// Preload permissions count or details if needed. For list, maybe just count.
	// But specific requirement might need list of perms.
	err := r.db.Preload("Permissions").Find(&roles).Error
	return roles, err
}

func (r *roleRepository) GetRoleByID(id uint) (*domain.Role, error) {
	var role domain.Role
	err := r.db.Preload("Permissions").First(&role, id).Error
	return &role, err
}

func (r *roleRepository) GetRoleByName(name string) (*domain.Role, error) {
	var role domain.Role
	err := r.db.Preload("Permissions").Where("name = ?", name).First(&role).Error
	return &role, err
}

func (r *roleRepository) CreateRole(role *domain.Role) error {
	return r.db.Create(role).Error
}

func (r *roleRepository) UpdateRole(role *domain.Role) error {
	// Invalidate cache before/after update
	// ideally we know the OLD name if it changed, but for now just invalidate current name in struct
	// If name changes, the middleware won't find the old key anyway.
	if err := r.db.Save(role).Error; err != nil {
		return err
	}
	if err := r.InvalidateRoleCache(context.Background(), role.Name); err != nil {
		return err
	}
	r.rotateCSRFForRole(context.Background(), role.ID)
	return nil
}

func (r *roleRepository) DeleteRole(id uint) error {
	// Get role first to invalidate cache
	var role domain.Role
	if err := r.db.First(&role, id).Error; err != nil {
		return err // Or ignore if not found
	}

	if err := r.db.Delete(&domain.Role{}, id).Error; err != nil {
		return err
	}

	return r.InvalidateRoleCache(context.Background(), role.Name)
}

func (r *roleRepository) ListPermissions() ([]domain.Permission, error) {
	var perms []domain.Permission
	// Order by group for easier frontend display
	err := r.db.Order("\"group\", name").Find(&perms).Error
	return perms, err
}

func (r *roleRepository) GetPermissionsByRoleID(roleID uint) ([]domain.Permission, error) {
	var role domain.Role
	if err := r.db.Preload("Permissions").First(&role, roleID).Error; err != nil {
		return nil, err
	}
	return role.Permissions, nil
}

func (r *roleRepository) AssignPermissions(roleID uint, permissionIDs []uint, userID uint) error {
	var role domain.Role
	if err := r.db.First(&role, roleID).Error; err != nil {
		return err
	}

	// Capture the pre-change permission names for the audit row.
	oldPerms, err := r.GetPermissionsByRoleID(roleID)
	if err != nil {
		return err
	}
	oldNames := make([]string, 0, len(oldPerms))
	for _, p := range oldPerms {
		oldNames = append(oldNames, p.Name)
	}

	uniqueIDs := make([]uint, 0, len(permissionIDs))
	seen := make(map[uint]struct{}, len(permissionIDs))
	for _, id := range permissionIDs {
		if id == 0 {
			return fmt.Errorf("permission id 0 is invalid")
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		uniqueIDs = append(uniqueIDs, id)
	}
	var perms []domain.Permission
	if len(uniqueIDs) > 0 {
		if err := r.db.Where("id IN ?", uniqueIDs).Find(&perms).Error; err != nil {
			return err
		}
		if len(perms) != len(uniqueIDs) {
			return fmt.Errorf("one or more permission ids do not exist")
		}
	}

	// Explicitly clear existing permissions first to ensure no duplicates
	if err := r.db.Model(&role).Association("Permissions").Clear(); err != nil {
		return err
	}

	// Add new permissions
	if len(perms) > 0 {
		if err := r.db.Model(&role).Association("Permissions").Append(perms); err != nil {
			return err
		}
	}

	// Invalidate Cache
	if err := r.InvalidateRoleCache(context.Background(), role.Name); err != nil {
		return err
	}
	r.rotateCSRFForRole(context.Background(), role.ID)

	// Emit the audit row AFTER the change is committed, with the diff
	// (old vs new permission names). Best-effort: WriteAudit returns nil
	// on failure and logs internally.
	newNames := make([]string, 0, len(perms))
	for _, p := range perms {
		newNames = append(newNames, p.Name)
	}
	r.writeRolePermissionsAudit(context.Background(), roleID, userID, oldNames, newNames)
	return nil
}
