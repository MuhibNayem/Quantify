package services

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sirupsen/logrus"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/keycloak"
	"inventory/backend/internal/metrics"
	"inventory/backend/internal/repository"
)

const (
	// PermissionRolePrefix keeps permission roles out of the app-role
	// namespace. A local role may not use this prefix.
	PermissionRolePrefix = "permission."
	managedRoleAttribute = "quantify_managed"
	managedRoleValue     = "true"
)

var ErrRoleSyncDisabled = errors.New("keycloak role sync is not configured")

// RoleSyncResult describes one reconciliation pass.
type RoleSyncResult struct {
	RolesSynced           int       `json:"rolesSynced"`
	PermissionRolesSynced int       `json:"permissionRolesSynced"`
	CompositesUpdated     int       `json:"compositesUpdated"`
	RolesDeleted          int       `json:"rolesDeleted"`
	InSync                bool      `json:"inSync"`
	CheckedAt             time.Time `json:"checkedAt"`
}

// RoleSyncValidation is the read-only drift report used by the admin status
// endpoint and startup logs.
type RoleSyncValidation struct {
	InSync                  bool      `json:"inSync"`
	MissingRoles            []string  `json:"missingRoles,omitempty"`
	MissingPermissionRoles  []string  `json:"missingPermissionRoles,omitempty"`
	RoleMetadataDrift       []string  `json:"roleMetadataDrift,omitempty"`
	PermissionMetadataDrift []string  `json:"permissionMetadataDrift,omitempty"`
	CompositeDrift          []string  `json:"compositeDrift,omitempty"`
	OrphanedRoles           []string  `json:"orphanedRoles,omitempty"`
	CheckedAt               time.Time `json:"checkedAt"`
}

func (v RoleSyncValidation) String() string {
	parts := make([]string, 0, 4)
	if len(v.MissingRoles) > 0 {
		parts = append(parts, "missing roles: "+strings.Join(v.MissingRoles, ","))
	}
	if len(v.MissingPermissionRoles) > 0 {
		parts = append(parts, "missing permission roles: "+strings.Join(v.MissingPermissionRoles, ","))
	}
	if len(v.RoleMetadataDrift) > 0 {
		parts = append(parts, "role metadata drift: "+strings.Join(v.RoleMetadataDrift, ","))
	}
	if len(v.PermissionMetadataDrift) > 0 {
		parts = append(parts, "permission metadata drift: "+strings.Join(v.PermissionMetadataDrift, ","))
	}
	if len(v.CompositeDrift) > 0 {
		parts = append(parts, "composite drift: "+strings.Join(v.CompositeDrift, ","))
	}
	if len(v.OrphanedRoles) > 0 {
		parts = append(parts, "orphaned roles: "+strings.Join(v.OrphanedRoles, ","))
	}
	return strings.Join(parts, "; ")
}

// RoleSyncService mirrors the local RBAC model into Keycloak:
//   - every local role is a realm role;
//   - every local permission is a managed realm role named permission.<name>;
//   - an app role has its permission roles as Keycloak composites.
//
// The local database remains the authorization source of truth. Keycloak is
// the identity directory and the enterprise-visible role catalog.
type RoleSyncService struct {
	repo repository.RoleRepository
	kc   *keycloak.Client

	mu         sync.Mutex
	synced     atomic.Bool
	configured bool
}

func (s *RoleSyncService) IsSynced() bool {
	return s != nil && s.synced.Load()
}

func NewRoleSyncService(repo repository.RoleRepository, kc *keycloak.Client) *RoleSyncService {
	return &RoleSyncService{repo: repo, kc: kc, configured: true}
}

// WithEnabled applies the deployment-level ROLE_SYNC_ENABLED switch. Sync is
// enabled by default for tests and callers that construct the service directly.
func (s *RoleSyncService) WithEnabled(enabled bool) *RoleSyncService {
	s.configured = enabled
	return s
}

func (s *RoleSyncService) Enabled() bool {
	return s != nil && s.configured && s.repo != nil && s.kc != nil && s.kc.CanProvision()
}

func (s *RoleSyncService) Required() bool {
	return s != nil && s.configured
}

// SyncAll reconciles every local role and permission into Keycloak. It is
// idempotent and safe to call from startup, an admin endpoint, or a retry job.
func (s *RoleSyncService) SyncAll(ctx context.Context) (result RoleSyncResult, err error) {
	result = RoleSyncResult{CheckedAt: time.Now().UTC()}
	status := "success"
	defer func() {
		if err != nil {
			status = "failure"
			s.synced.Store(false)
		}
		metrics.RoleSyncRunsTotal.WithLabelValues(status).Inc()
	}()
	if !s.Enabled() {
		err = ErrRoleSyncDisabled
		return result, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	roles, permissions, err := s.localModel()
	if err != nil {
		return result, err
	}

	permissionRoles := make(map[string]keycloak.RoleRepresentation, len(permissions))
	for _, permission := range permissions {
		roleName := PermissionRoleName(permission.Name)
		role, err := s.ensureRole(ctx, roleName, permission.Description, false, true)
		if err != nil {
			return result, fmt.Errorf("sync permission role %s: %w", roleName, err)
		}
		permissionRoles[permission.Name] = role
		result.PermissionRolesSynced++
	}

	desired := make(map[string]struct{}, len(roles)+len(permissionRoles))
	for name := range permissionRoles {
		desired[PermissionRoleName(name)] = struct{}{}
	}
	for _, role := range roles {
		kcRole, err := s.ensureRole(ctx, role.Name, role.Description, true, true)
		if err != nil {
			return result, fmt.Errorf("sync app role %s: %w", role.Name, err)
		}
		desired[role.Name] = struct{}{}
		changed, err := s.syncComposites(ctx, role, kcRole, permissionRoles)
		if err != nil {
			return result, fmt.Errorf("sync composites for %s: %w", role.Name, err)
		}
		if changed {
			result.CompositesUpdated++
		}
		result.RolesSynced++
	}

	remote, err := s.kc.ListRealmRoles(ctx)
	if err != nil {
		return result, fmt.Errorf("list keycloak realm roles: %w", err)
	}
	for _, role := range remote {
		if !isManagedRole(role) {
			continue
		}
		if _, keep := desired[role.Name]; keep {
			continue
		}
		if err := s.kc.DeleteRealmRole(ctx, role.Name); err != nil {
			logrus.WithError(err).WithField("role", role.Name).Warn("failed to delete stale Keycloak role")
			continue
		}
		result.RolesDeleted++
	}

	validation, err := s.validateLocked(ctx)
	if err != nil {
		return result, err
	}
	result.InSync = validation.InSync
	result.CheckedAt = validation.CheckedAt
	s.synced.Store(validation.InSync)
	metrics.RoleSyncInSync.Set(boolFloat(validation.InSync))
	if !validation.InSync {
		err = fmt.Errorf("role sync validation failed: %s", validation.String())
		return result, err
	}
	return result, nil
}

// Validate reports drift without changing Keycloak.
func (s *RoleSyncService) Validate(ctx context.Context) (RoleSyncValidation, error) {
	if !s.Enabled() {
		return RoleSyncValidation{}, ErrRoleSyncDisabled
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.validateLocked(ctx)
}

func (s *RoleSyncService) validateLocked(ctx context.Context) (RoleSyncValidation, error) {
	checkedAt := time.Now().UTC()
	roles, permissions, err := s.localModel()
	if err != nil {
		return RoleSyncValidation{}, err
	}
	remote, err := s.kc.ListRealmRoles(ctx)
	if err != nil {
		return RoleSyncValidation{}, fmt.Errorf("list keycloak realm roles: %w", err)
	}
	remoteByName := make(map[string]keycloak.RoleRepresentation, len(remote))
	for _, role := range remote {
		remoteByName[role.Name] = role
	}

	validation := RoleSyncValidation{InSync: true, CheckedAt: checkedAt}
	desired := make(map[string]struct{}, len(roles)+len(permissions))
	for _, permission := range permissions {
		name := PermissionRoleName(permission.Name)
		desired[name] = struct{}{}
		remoteRole, ok := remoteByName[name]
		if !ok {
			validation.MissingPermissionRoles = append(validation.MissingPermissionRoles, name)
			continue
		}
		if !isManagedRole(remoteRole) {
			validation.PermissionMetadataDrift = append(validation.PermissionMetadataDrift, name)
		}
	}
	for _, role := range roles {
		desired[role.Name] = struct{}{}
		remoteRole, ok := remoteByName[role.Name]
		if !ok {
			validation.MissingRoles = append(validation.MissingRoles, role.Name)
			continue
		}
		if !isManagedRole(remoteRole) {
			validation.RoleMetadataDrift = append(validation.RoleMetadataDrift, role.Name)
		}
		composites, err := s.kc.GetRoleComposites(ctx, role.Name)
		if err != nil {
			return RoleSyncValidation{}, fmt.Errorf("read composites for %s: %w", role.Name, err)
		}
		want := make(map[string]struct{}, len(role.Permissions))
		for _, permission := range role.Permissions {
			want[PermissionRoleName(permission.Name)] = struct{}{}
		}
		got := make(map[string]struct{}, len(composites))
		for _, composite := range composites {
			got[composite.Name] = struct{}{}
		}
		if !sameStringSet(want, got) {
			validation.CompositeDrift = append(validation.CompositeDrift, role.Name)
		}
	}
	for _, role := range remote {
		if !isManagedRole(role) {
			continue
		}
		if _, ok := desired[role.Name]; !ok {
			validation.OrphanedRoles = append(validation.OrphanedRoles, role.Name)
		}
	}
	sort.Strings(validation.MissingRoles)
	sort.Strings(validation.MissingPermissionRoles)
	sort.Strings(validation.RoleMetadataDrift)
	sort.Strings(validation.PermissionMetadataDrift)
	sort.Strings(validation.CompositeDrift)
	sort.Strings(validation.OrphanedRoles)
	validation.InSync = len(validation.MissingRoles) == 0 &&
		len(validation.MissingPermissionRoles) == 0 &&
		len(validation.RoleMetadataDrift) == 0 &&
		len(validation.PermissionMetadataDrift) == 0 &&
		len(validation.CompositeDrift) == 0 &&
		len(validation.OrphanedRoles) == 0
	s.synced.Store(validation.InSync)
	metrics.RoleSyncInSync.Set(boolFloat(validation.InSync))
	return validation, nil
}

func boolFloat(value bool) float64 {
	if value {
		return 1
	}
	return 0
}

// SyncUserRole makes the Keycloak direct realm-role mapping match the local
// single-role model. Permission roles are composites, never direct user
// mappings, so they are left alone.
func (s *RoleSyncService) SyncUserRole(ctx context.Context, keycloakSub, roleName string) error {
	if !s.Enabled() {
		return ErrRoleSyncDisabled
	}
	if strings.TrimSpace(keycloakSub) == "" {
		return errors.New("user is not linked to Keycloak")
	}
	role, err := s.repo.GetRoleByName(roleName)
	if err != nil || role == nil {
		return fmt.Errorf("local role %q does not exist", roleName)
	}
	roles, err := s.repo.ListRoles()
	if err != nil {
		return err
	}
	localRoles := make(map[string]struct{}, len(roles))
	for _, localRole := range roles {
		localRoles[localRole.Name] = struct{}{}
	}
	current, err := s.kc.GetUserRealmRoles(ctx, keycloakSub)
	if err != nil {
		return err
	}
	for _, currentRole := range current {
		if currentRole == roleName {
			continue
		}
		if !strings.HasPrefix(currentRole, PermissionRolePrefix) {
			if _, managed := localRoles[currentRole]; !managed {
				continue
			}
		}
		if err := s.kc.RemoveRealmRole(ctx, keycloakSub, currentRole); err != nil {
			return fmt.Errorf("remove old Keycloak role %s: %w", currentRole, err)
		}
	}
	if err := s.kc.AssignRealmRole(ctx, keycloakSub, roleName); err != nil {
		return fmt.Errorf("assign Keycloak role %s: %w", roleName, err)
	}
	return nil
}

func (s *RoleSyncService) localModel() ([]domain.Role, []domain.Permission, error) {
	roles, err := s.repo.ListRoles()
	if err != nil {
		return nil, nil, fmt.Errorf("list local roles: %w", err)
	}
	permissions, err := s.repo.ListPermissions()
	if err != nil {
		return nil, nil, fmt.Errorf("list local permissions: %w", err)
	}
	return roles, permissions, nil
}

func (s *RoleSyncService) ensureRole(ctx context.Context, name, description string, composite, managed bool) (keycloak.RoleRepresentation, error) {
	existing, err := s.kc.GetRealmRole(ctx, name)
	if err != nil {
		return keycloak.RoleRepresentation{}, err
	}
	representation := keycloak.RoleRepresentation{
		Name:        name,
		Description: description,
		Composite:   composite,
		ClientRole:  false,
	}
	if managed {
		representation.Attributes = map[string][]string{managedRoleAttribute: {managedRoleValue}}
	}
	if existing != nil && existing.Description == description && isManagedRole(*existing) {
		// Metadata already matches; composites are reconciled separately.
		return *existing, nil
	}
	if existing == nil {
		if err := s.kc.CreateRealmRole(ctx, representation); err != nil {
			var apiErr *keycloak.APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != 409 {
				return keycloak.RoleRepresentation{}, err
			}
			// Another replica created the role between our read and write.
			existing, err = s.kc.GetRealmRole(ctx, name)
			if err != nil {
				return keycloak.RoleRepresentation{}, err
			}
			if existing == nil {
				return keycloak.RoleRepresentation{}, fmt.Errorf("role %s was created concurrently but cannot be read", name)
			}
		} else {
			existing, err = s.kc.GetRealmRole(ctx, name)
			if err != nil {
				return keycloak.RoleRepresentation{}, err
			}
			if existing == nil {
				return keycloak.RoleRepresentation{}, fmt.Errorf("created role %s but Keycloak did not return it", name)
			}
			return *existing, nil
		}
	}
	if err := s.kc.UpdateRealmRole(ctx, name, representation); err != nil {
		return keycloak.RoleRepresentation{}, err
	}
	representation.ID = existing.ID
	return representation, nil
}

func (s *RoleSyncService) syncComposites(ctx context.Context, role domain.Role, kcRole keycloak.RoleRepresentation, permissions map[string]keycloak.RoleRepresentation) (bool, error) {
	existing, err := s.kc.GetRoleComposites(ctx, role.Name)
	if err != nil {
		return false, err
	}
	existingByName := make(map[string]keycloak.RoleRepresentation, len(existing))
	for _, composite := range existing {
		existingByName[composite.Name] = composite
	}
	wanted := make(map[string]keycloak.RoleRepresentation, len(role.Permissions))
	for _, permission := range role.Permissions {
		roleName := PermissionRoleName(permission.Name)
		permissionRole, ok := permissions[permission.Name]
		if !ok {
			return false, fmt.Errorf("permission role %s was not provisioned", roleName)
		}
		wanted[roleName] = permissionRole
	}
	toAdd := make([]keycloak.RoleRepresentation, 0)
	for name, permissionRole := range wanted {
		if _, exists := existingByName[name]; !exists {
			toAdd = append(toAdd, permissionRole)
		}
	}
	toRemove := make([]keycloak.RoleRepresentation, 0)
	for name, composite := range existingByName {
		if _, keep := wanted[name]; !keep {
			toRemove = append(toRemove, composite)
		}
	}
	if len(toAdd) == 0 && len(toRemove) == 0 {
		return false, nil
	}
	if err := s.kc.AddRoleComposites(ctx, role.Name, toAdd); err != nil {
		return false, err
	}
	if err := s.kc.RemoveRoleComposites(ctx, role.Name, toRemove); err != nil {
		return false, err
	}
	return true, nil
}

func PermissionRoleName(permissionName string) string {
	return PermissionRolePrefix + strings.TrimSpace(permissionName)
}

func isManagedRole(role keycloak.RoleRepresentation) bool {
	if strings.HasPrefix(role.Name, PermissionRolePrefix) {
		return true
	}
	for _, value := range role.Attributes[managedRoleAttribute] {
		if value == managedRoleValue {
			return true
		}
	}
	return false
}

func sameStringSet(a, b map[string]struct{}) bool {
	if len(a) != len(b) {
		return false
	}
	for key := range a {
		if _, ok := b[key]; !ok {
			return false
		}
	}
	return true
}
