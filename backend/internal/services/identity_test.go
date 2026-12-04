package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/keycloak"
)

type memoryUserRepo struct {
	users map[uint]*domain.User
	roles map[string]*domain.Role
	next  uint
}

func newMemoryUserRepo() *memoryUserRepo {
	repo := &memoryUserRepo{users: map[uint]*domain.User{}, roles: map[string]*domain.Role{}}
	for _, name := range []string{"Admin", "Manager", "Staff", "Customer", "AIService", "WarehouseLead"} {
		role := &domain.Role{Name: name}
		role.ID = uint(len(repo.roles) + 1)
		repo.roles[name] = role
	}
	return repo
}

func (r *memoryUserRepo) CreateUser(user *domain.User) error {
	r.next++
	user.ID = r.next
	r.users[user.ID] = user
	return nil
}

func (r *memoryUserRepo) UpdateUser(user *domain.User) error {
	r.users[user.ID] = user
	return nil
}

func (r *memoryUserRepo) DeleteUser(user *domain.User) error {
	delete(r.users, user.ID)
	return nil
}

func (r *memoryUserRepo) GetAllUsers() ([]domain.User, error) {
	out := make([]domain.User, 0, len(r.users))
	for _, user := range r.users {
		out = append(out, *user)
	}
	return out, nil
}

func (r *memoryUserRepo) ListUsers(int, int, string, string) ([]domain.User, int64, error) {
	out, _ := r.GetAllUsers()
	return out, int64(len(out)), nil
}

func (r *memoryUserRepo) GetUserByID(id string) (*domain.User, error) {
	parsed, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return nil, gorm.ErrRecordNotFound
	}
	user := r.users[uint(parsed)]
	if user == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return user, nil
}

func (r *memoryUserRepo) GetUserByUsername(username string) (*domain.User, error) {
	for _, user := range r.users {
		if strings.EqualFold(user.Username, username) {
			return user, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *memoryUserRepo) GetUserByEmail(email string) (*domain.User, error) {
	for _, user := range r.users {
		if strings.EqualFold(user.Email, email) {
			return user, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *memoryUserRepo) GetUserByKeycloakSub(sub string) (*domain.User, error) {
	for _, user := range r.users {
		if user.KeycloakSub == sub {
			return user, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func (r *memoryUserRepo) CountUsers() (int64, error) {
	return int64(len(r.users)), nil
}

func (r *memoryUserRepo) GetRoleByName(name string) (*domain.Role, error) {
	role := r.roles[name]
	if role == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return role, nil
}

func (r *memoryUserRepo) GetRoleByID(id uint) (*domain.Role, error) {
	for _, role := range r.roles {
		if role.ID == id {
			return role, nil
		}
	}
	return nil, gorm.ErrRecordNotFound
}

func newIdentityTestService() (*IdentityService, *memoryUserRepo) {
	repo := newMemoryUserRepo()
	return NewIdentityService(repo, nil, nil, "test-session-secret"), repo
}

func TestHighestRealmRole(t *testing.T) {
	assert.Equal(t, "Admin", HighestRealmRole([]string{"Staff", "Admin", "Customer"}))
	assert.Equal(t, "Manager", HighestRealmRole([]string{"Customer", "Manager"}))
	assert.Equal(t, "Staff", HighestRealmRole([]string{"Customer", "Staff"}))
	assert.Equal(t, "AIService", HighestRealmRole([]string{"offline_access", "AIService"}))
	assert.Empty(t, HighestRealmRole([]string{"offline_access"}))
}

func TestStartVerifiedRegistrationCreatesKeylessKeycloakUser(t *testing.T) {
	var created keycloak.UserRepresentation
	var verifyPath, redirect string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/realms/quantify/protocol/openid-connect/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"admin-token","expires_in":300}`))
		case r.URL.Path == "/admin/realms/quantify/users" && r.Method == http.MethodPost:
			require.NoError(t, json.NewDecoder(r.Body).Decode(&created))
			w.Header().Set("Location", "http://keycloak/admin/realms/quantify/users/kc-verified")
			w.WriteHeader(http.StatusCreated)
		case r.URL.Path == "/admin/realms/quantify/roles/Staff":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"role-staff","name":"Staff"}`))
		case r.URL.Path == "/admin/realms/quantify/users/kc-verified/role-mappings/realm":
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/admin/realms/quantify/users/kc-verified/send-verify-email":
			verifyPath = r.URL.Path
			redirect = r.URL.Query().Get("redirect_uri")
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	repo := newMemoryUserRepo()
	kc := keycloak.NewClient(keycloak.Config{
		BaseURL:                 server.URL,
		Realm:                   "quantify",
		ProvisionerClientID:     "quantify-provisioner",
		ProvisionerClientSecret: "secret",
	})
	service := NewIdentityService(repo, kc, nil, "test-session-secret")
	user, err := service.StartVerifiedRegistration(context.Background(), CreateIdentityInput{
		Username:    "verified-user",
		Email:       "verified@example.test",
		PhoneNumber: "5550100",
		FirstName:   "Verified",
		LastName:    "User",
		Role:        "Staff",
		Active:      false,
	}, "http://localhost:3000/login?verified=1")
	require.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, "kc-verified", user.KeycloakSub)
	assert.False(t, user.EmailVerified)
	assert.False(t, user.IsActive)
	assert.Equal(t, "Staff", user.Role.Name)
	assert.Empty(t, created.Credentials, "registration must not create a password")
	assert.Equal(t, []string{"VERIFY_EMAIL", "UPDATE_PASSWORD"}, created.RequiredActions)
	assert.False(t, created.EmailVerified)
	assert.Equal(t, "/admin/realms/quantify/users/kc-verified/send-verify-email", verifyPath)
	assert.Equal(t, "http://localhost:3000/login?verified=1", redirect)
}

func TestResolveCreatesBootstrapAdminWhenNoHumanAdminExists(t *testing.T) {
	service, _ := newIdentityTestService()
	user, err := service.Resolve(context.Background(), IdentityClaims{
		Subject:           "kc-bootstrap",
		PreferredUsername: "first-admin",
		Email:             "first-admin@example.test",
		RealmRoles:        []string{"Customer"},
	})
	require.NoError(t, err)
	require.NotNil(t, user)
	assert.Equal(t, "Admin", user.Role.Name)
	assert.True(t, user.IsActive)
	assert.Equal(t, "kc-bootstrap", user.KeycloakSub)
}

func TestResolveUsesHighestRealmRoleWhenAdminExists(t *testing.T) {
	service, repo := newIdentityTestService()
	adminRole := repo.roles["Admin"]
	require.NoError(t, repo.CreateUser(&domain.User{
		Username: "existing-admin",
		Email:    "existing-admin@example.test",
		RoleID:   adminRole.ID,
		Role:     *adminRole,
		RoleName: adminRole.Name,
		IsActive: true,
	}))
	require.NoError(t, repo.CreateUser(&domain.User{Username: "second-human", IsActive: true}))

	user, err := service.Resolve(context.Background(), IdentityClaims{
		Subject:           "kc-manager",
		PreferredUsername: "manager",
		Email:             "manager@example.test",
		RealmRoles:        []string{"Customer", "Manager"},
	})
	require.NoError(t, err)
	assert.Equal(t, "Manager", user.Role.Name)
}

func TestResolveLinksAIServiceToLocalAIAgentWithoutAdminEscalation(t *testing.T) {
	service, repo := newIdentityTestService()
	role := repo.roles["AIService"]
	aiUser := &domain.User{
		Username:    "ai-agent",
		Email:       "ai-agent@quantify.com",
		RoleID:      role.ID,
		Role:        *role,
		RoleName:    role.Name,
		IsActive:    true,
		PhoneNumber: "1009",
	}
	require.NoError(t, repo.CreateUser(aiUser))

	user, err := service.Resolve(context.Background(), IdentityClaims{
		Subject:    "kc-ai-service",
		RealmRoles: []string{"offline_access", "AIService"},
	})
	require.NoError(t, err)
	assert.Equal(t, "ai-agent", user.Username)
	assert.Equal(t, "AIService", user.Role.Name)
	assert.Equal(t, "kc-ai-service", user.KeycloakSub)
}

func TestResolveSupportsCustomRoleAndIgnoresPermissionRoles(t *testing.T) {
	service, repo := newIdentityTestService()
	adminRole := repo.roles["Admin"]
	require.NoError(t, repo.CreateUser(&domain.User{
		Username: "existing-admin", Email: "existing-admin@example.test",
		RoleID: adminRole.ID, Role: *adminRole, RoleName: adminRole.Name, IsActive: true,
	}))
	require.NoError(t, repo.CreateUser(&domain.User{Username: "second-human", IsActive: true}))

	user, err := service.Resolve(context.Background(), IdentityClaims{
		Subject:           "kc-warehouse",
		PreferredUsername: "warehouse",
		Email:             "warehouse@example.test",
		RealmRoles:        []string{"permission.products.read", "WarehouseLead"},
	})
	require.NoError(t, err)
	assert.Equal(t, "WarehouseLead", user.Role.Name)
}

func TestResolveRefreshesExistingRoleFromIdentityClaims(t *testing.T) {
	service, repo := newIdentityTestService()
	staff := repo.roles["Staff"]
	local := &domain.User{
		Username:    "promoted-user",
		KeycloakSub: "kc-promoted",
		RoleID:      staff.ID,
		Role:        *staff,
		RoleName:    staff.Name,
		IsActive:    true,
	}
	require.NoError(t, repo.CreateUser(local))

	user, err := service.Resolve(context.Background(), IdentityClaims{
		Subject:    "kc-promoted",
		RealmRoles: []string{"Admin"},
	})
	require.NoError(t, err)
	assert.Equal(t, "Admin", user.Role.Name)
	assert.Equal(t, repo.roles["Admin"].ID, user.RoleID)
}

func TestResolveLinksExistingLocalAccountByEmail(t *testing.T) {
	service, repo := newIdentityTestService()
	staff := repo.roles["Staff"]
	local := &domain.User{
		Username: "legacy-staff",
		Email:    "legacy@example.test",
		RoleID:   staff.ID,
		Role:     *staff,
		RoleName: staff.Name,
		IsActive: true,
	}
	require.NoError(t, repo.CreateUser(local))

	user, err := service.Resolve(context.Background(), IdentityClaims{
		Subject: "kc-linked",
		Email:   "legacy@example.test",
	})
	require.NoError(t, err)
	assert.Equal(t, local.ID, user.ID)
	assert.Equal(t, "kc-linked", user.KeycloakSub)
}
