package migrations

import (
	"inventory/backend/internal/domain"
	"inventory/backend/internal/repository"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"
)

func buildAIUser(role domain.Role) domain.User {
	return domain.User{
		Username:         "ai-agent",
		Email:            "ai-agent@quantify.com",
		RoleID:           role.ID,
		Role:             role,
		RoleName:         role.Name,
		LegacyRole:       role.Name,
		IsActive:         true,
		FirstName:        "AI",
		LastName:         "Agent",
		PhoneNumber:      "000-000-0000",
		Address:          "System",
		IdentityProvider: "keycloak",
	}
}

func SeedAIUser(db *gorm.DB) error {
	var role domain.Role
	if err := db.Where("name = ?", "AIService").First(&role).Error; err != nil {
		logrus.Errorf("AIService role not found: %v", err)
		return err
	}

	var user domain.User
	err := db.Where("email = ?", "ai-agent@quantify.com").First(&user).Error
	if err == nil {
		user.RoleID = role.ID
		user.Role = role
		user.RoleName = role.Name
		user.LegacyRole = role.Name
		user.IsActive = true
		user.IdentityProvider = "keycloak"
		if err := repository.NewUserRepository(db).UpdateUser(&user); err != nil {
			return err
		}
		logrus.Info("AI Agent user migrated to the AIService role.")
		return nil
	}
	if err != gorm.ErrRecordNotFound {
		return err
	}

	user = buildAIUser(role)
	if err := repository.NewUserRepository(db).CreateUser(&user); err != nil {
		return err
	}
	logrus.Info("AI Agent user created with the AIService role and no local password.")
	return nil
}
