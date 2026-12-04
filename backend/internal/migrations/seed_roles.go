package migrations

import (
	"inventory/backend/internal/domain"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

// SeedRoles ensures default roles exist in the database.
func SeedRoles(db *gorm.DB) error {
	roles := []string{"Admin", "Manager", "Staff", "Customer", "AIService"}

	for _, roleName := range roles {
		var role domain.Role
		err := db.Where("name = ?", roleName).First(&role).Error
		if err == nil {
			continue // Role already exists
		}
		if err != gorm.ErrRecordNotFound {
			logrus.Errorf("Failed to check for role %s: %v", roleName, err)
			return err
		}

		// Create role
		role = domain.Role{Name: roleName}
		if err := db.Create(&role).Error; err != nil {
			logrus.Errorf("Failed to create role %s: %v", roleName, err)
			return err
		}
		logrus.Infof("Role %s created successfully.", roleName)
	}

	var aiRole domain.Role
	if err := db.Where("name = ?", "AIService").First(&aiRole).Error; err != nil {
		return err
	}
	permissionNames := []string{
		"products.read",
		"inventory.read",
		"inventory.write",
		"replenishment.read",
		"replenishment.write",
		"reports.sales",
		"alerts.view",
		"notifications.write",
		"settings.view",
	}
	var permissions []domain.Permission
	if err := db.Where("name IN ?", permissionNames).Find(&permissions).Error; err != nil {
		return err
	}
	if len(permissions) != len(permissionNames) {
		logrus.WithFields(logrus.Fields{"expected": len(permissionNames), "found": len(permissions)}).Warn("AIService permissions are incomplete")
	}
	if err := db.Model(&aiRole).Association("Permissions").Replace(&permissions); err != nil {
		return err
	}
	return nil
}
