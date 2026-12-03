package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/keycloak"
)

type fakeRoleRepo struct {
	roles       []domain.Role
	permissions []domain.Permission
}

func (f *fakeRoleRepo) ListRoles() ([]domain.Role, error) { return f.roles, nil }
func (f *fakeRoleRepo) GetRoleByID(id uint) (*domain.Role, error) {
	for i := range f.roles {
		if f.roles[i].ID == id {
			return &f.roles[i], nil
		}
	}
	return nil, assert.AnError
}
func (f *fakeRoleRepo) GetRoleByName(name string) (*domain.Role, error) {
	for i := range f.roles {
		if f.roles[i].Name == name {
			return &f.roles[i], nil
		}
	}
	return nil, assert.AnError
}
func (f *fakeRoleRepo) CreateRole(*domain.Role) error                 { return nil }
func (f *fakeRoleRepo) UpdateRole(*domain.Role) error                 { return nil }
func (f *fakeRoleRepo) DeleteRole(uint) error                         { return nil }
func (f *fakeRoleRepo) ListPermissions() ([]domain.Permission, error) { return f.permissions, nil }
func (f *fakeRoleRepo) GetPermissionsByRoleID(uint) ([]domain.Permission, error) {
	return nil, nil
}
func (f *fakeRoleRepo) GetPermissionsByRoleName(string) ([]domain.Permission, error) {
	return nil, nil
}
func (f *fakeRoleRepo) AssignPermissions(uint, []uint, uint) error { return nil }

type fakeRoleDirectory struct {
	mu         sync.Mutex
	roles      map[string]keycloak.RoleRepresentation
	composites map[string]map[string]bool
	userRoles  map[string]map[string]bool
	nextID     int
}

func newFakeRoleDirectory() *fakeRoleDirectory {
	return &fakeRoleDirectory{
		roles:      map[string]keycloak.RoleRepresentation{},
		composites: map[string]map[string]bool{},
		userRoles:  map[string]map[string]bool{},
		nextID:     1,
	}
}

func (f *fakeRoleDirectory) handler(t *testing.T) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()

		switch {
		case r.URL.Path == "/realms/quantify/protocol/openid-connect/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"admin-token","expires_in":300}`))
		case r.URL.Path == "/admin/realms/quantify/roles" && r.Method == http.MethodGet:
			roles := make([]keycloak.RoleRepresentation, 0, len(f.roles))
			for _, role := range f.roles {
				roles = append(roles, role)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(roles)
		case r.URL.Path == "/admin/realms/quantify/roles" && r.Method == http.MethodPost:
			var role keycloak.RoleRepresentation
			require.NoError(t, json.NewDecoder(r.Body).Decode(&role))
			f.nextID++
			role.ID = "role-" + role.Name
			f.roles[role.Name] = role
			w.WriteHeader(http.StatusCreated)
		case strings.HasPrefix(r.URL.Path, "/admin/realms/quantify/roles/"):
			f.handleRole(t, w, r)
		case strings.HasPrefix(r.URL.Path, "/admin/realms/quantify/users/"):
			f.handleUserRoles(t, w, r)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	})
}

func (f *fakeRoleDirectory) handleRole(t *testing.T, w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/admin/realms/quantify/roles/")
	if strings.HasSuffix(path, "/composites") {
		name := strings.TrimSuffix(path, "/composites")
		switch r.Method {
		case http.MethodGet:
			names := make([]keycloak.RoleRepresentation, 0)
			for composite := range f.composites[name] {
				names = append(names, f.roles[composite])
			}
			_ = json.NewEncoder(w).Encode(names)
		case http.MethodPost:
			var roles []keycloak.RoleRepresentation
			require.NoError(t, json.NewDecoder(r.Body).Decode(&roles))
			if f.composites[name] == nil {
				f.composites[name] = map[string]bool{}
			}
			for _, role := range roles {
				f.composites[name][role.Name] = true
			}
			w.WriteHeader(http.StatusNoContent)
		case http.MethodDelete:
			var roles []keycloak.RoleRepresentation
			require.NoError(t, json.NewDecoder(r.Body).Decode(&roles))
			for _, role := range roles {
				delete(f.composites[name], role.Name)
			}
			w.WriteHeader(http.StatusNoContent)
		}
		return
	}
	name := path
	switch r.Method {
	case http.MethodGet:
		role, ok := f.roles[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.NewEncoder(w).Encode(role)
	case http.MethodPut:
		var role keycloak.RoleRepresentation
		require.NoError(t, json.NewDecoder(r.Body).Decode(&role))
		role.ID = f.roles[name].ID
		f.roles[name] = role
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		delete(f.roles, name)
		delete(f.composites, name)
		w.WriteHeader(http.StatusNoContent)
	}
}

func (f *fakeRoleDirectory) handleUserRoles(t *testing.T, w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/admin/realms/quantify/users/")
	userID := strings.TrimSuffix(path, "/role-mappings/realm")
	if f.userRoles[userID] == nil {
		f.userRoles[userID] = map[string]bool{}
	}
	switch r.Method {
	case http.MethodGet:
		roles := make([]keycloak.RoleRepresentation, 0, len(f.userRoles[userID]))
		for name := range f.userRoles[userID] {
			roles = append(roles, f.roles[name])
		}
		_ = json.NewEncoder(w).Encode(roles)
	case http.MethodPost:
		var roles []keycloak.RoleRepresentation
		require.NoError(t, json.NewDecoder(r.Body).Decode(&roles))
		for _, role := range roles {
			f.userRoles[userID][role.Name] = true
		}
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		var roles []keycloak.RoleRepresentation
		require.NoError(t, json.NewDecoder(r.Body).Decode(&roles))
		for _, role := range roles {
			delete(f.userRoles[userID], role.Name)
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func testRoleSyncService(t *testing.T, repo *fakeRoleRepo, directory *fakeRoleDirectory) *RoleSyncService {
	t.Helper()
	server := httptest.NewServer(directory.handler(t))
	t.Cleanup(server.Close)
	client := keycloak.NewClient(keycloak.Config{
		BaseURL:                 server.URL,
		Realm:                   "quantify",
		ProvisionerClientID:     "quantify-provisioner",
		ProvisionerClientSecret: "secret",
	})
	return NewRoleSyncService(repo, client)
}

func TestRoleSync_SyncsCustomRolesPermissionsAndComposites(t *testing.T) {
	repo := &fakeRoleRepo{
		roles: []domain.Role{{
			Name: "Operator", Description: "Operations",
			Permissions: []domain.Permission{{Name: "products.read"}, {Name: "inventory.write"}},
		}},
		permissions: []domain.Permission{{Name: "products.read"}, {Name: "inventory.write"}},
	}
	directory := newFakeRoleDirectory()
	service := testRoleSyncService(t, repo, directory)

	result, err := service.SyncAll(context.Background())
	require.NoError(t, err)
	assert.True(t, result.InSync)
	assert.Equal(t, 1, result.RolesSynced)
	assert.Equal(t, 2, result.PermissionRolesSynced)
	assert.Contains(t, directory.roles, "Operator")
	assert.Contains(t, directory.roles, PermissionRoleName("products.read"))
	assert.True(t, directory.composites["Operator"][PermissionRoleName("products.read")])
	assert.True(t, directory.composites["Operator"][PermissionRoleName("inventory.write")])

	validation, err := service.Validate(context.Background())
	require.NoError(t, err)
	assert.True(t, validation.InSync)
}

func TestRoleSync_RemovesExtraComposites(t *testing.T) {
	repo := &fakeRoleRepo{
		roles: []domain.Role{{
			Name:        "Operator",
			Permissions: []domain.Permission{{Name: "products.read"}},
		}},
		permissions: []domain.Permission{{Name: "products.read"}},
	}
	directory := newFakeRoleDirectory()
	directory.roles["Operator"] = keycloak.RoleRepresentation{ID: "operator", Name: "Operator"}
	directory.roles["permission.legacy"] = keycloak.RoleRepresentation{ID: "legacy", Name: "permission.legacy"}
	directory.composites["Operator"] = map[string]bool{"permission.legacy": true}
	service := testRoleSyncService(t, repo, directory)

	_, err := service.SyncAll(context.Background())
	require.NoError(t, err)
	assert.False(t, directory.composites["Operator"]["permission.legacy"])
	assert.True(t, directory.composites["Operator"][PermissionRoleName("products.read")])
}

func TestValidate_ReportsMissingRolesAndOrphans(t *testing.T) {
	repo := &fakeRoleRepo{
		roles:       []domain.Role{{Name: "Operator", Permissions: []domain.Permission{{Name: "products.read"}}}},
		permissions: []domain.Permission{{Name: "products.read"}},
	}
	directory := newFakeRoleDirectory()
	directory.roles["Stale"] = keycloak.RoleRepresentation{
		ID: "stale", Name: "Stale",
		Attributes: map[string][]string{managedRoleAttribute: {managedRoleValue}},
	}
	service := testRoleSyncService(t, repo, directory)

	validation, err := service.Validate(context.Background())
	require.NoError(t, err)
	assert.False(t, validation.InSync)
	assert.Contains(t, validation.MissingRoles, "Operator")
	assert.Contains(t, validation.MissingPermissionRoles, PermissionRoleName("products.read"))
	assert.Contains(t, validation.OrphanedRoles, "Stale")
}

func TestRoleSync_RemovesStaleManagedRoles(t *testing.T) {
	repo := &fakeRoleRepo{
		roles:       []domain.Role{{Name: "Operator"}},
		permissions: []domain.Permission{},
	}
	directory := newFakeRoleDirectory()
	directory.roles["OldRole"] = keycloak.RoleRepresentation{
		ID: "old", Name: "OldRole",
		Attributes: map[string][]string{managedRoleAttribute: {managedRoleValue}},
	}
	service := testRoleSyncService(t, repo, directory)

	_, err := service.SyncAll(context.Background())
	require.NoError(t, err)
	assert.NotContains(t, directory.roles, "OldRole")
}

func TestRoleSync_SyncUserRoleRemovesOldManagedRole(t *testing.T) {
	repo := &fakeRoleRepo{
		roles: []domain.Role{
			{Name: "OldRole"},
			{Name: "Operator"},
		},
	}
	directory := newFakeRoleDirectory()
	directory.roles["OldRole"] = keycloak.RoleRepresentation{ID: "old", Name: "OldRole"}
	directory.roles["Operator"] = keycloak.RoleRepresentation{ID: "operator", Name: "Operator"}
	directory.userRoles["kc-1"] = map[string]bool{"OldRole": true}
	service := testRoleSyncService(t, repo, directory)

	require.NoError(t, service.SyncUserRole(context.Background(), "kc-1", "Operator"))
	assert.False(t, directory.userRoles["kc-1"]["OldRole"])
	assert.True(t, directory.userRoles["kc-1"]["Operator"])
}

func TestValidateRoleName_ReservesPermissionNamespace(t *testing.T) {
	assert.NoError(t, ValidateRoleName("WarehouseLead"))
	assert.NoError(t, ValidateRoleName("Store.Manager-1"))
	assert.Error(t, ValidateRoleName("permission.products.read"))
	assert.Error(t, ValidateRoleName("bad role"))
	assert.Error(t, ValidateRoleName("1BadRole"))
}
