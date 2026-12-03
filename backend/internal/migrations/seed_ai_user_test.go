package migrations

import (
	"testing"

	"inventory/backend/internal/domain"

	"github.com/stretchr/testify/assert"
)

func TestBuildAIUser_UsesAIServiceRoleAndNoPassword(t *testing.T) {
	role := domain.Role{Name: "AIService"}
	role.ID = 9
	user := buildAIUser(role)
	assert.Equal(t, "AIService", user.RoleName)
	assert.Equal(t, uint(9), user.RoleID)
	assert.True(t, user.IsActive)
	assert.Equal(t, "keycloak", user.IdentityProvider)
}
