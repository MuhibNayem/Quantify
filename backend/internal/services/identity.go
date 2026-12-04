package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sirupsen/logrus"
	"gorm.io/gorm"

	"inventory/backend/internal/auth"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/keycloak"
	"inventory/backend/internal/repository"
)

type IdentityClaims struct {
	Subject           string
	PreferredUsername string
	Email             string
	GivenName         string
	FamilyName        string
	RealmRoles        []string
}

type CreateIdentityInput struct {
	Username    string
	Email       string
	FirstName   string
	LastName    string
	PhoneNumber string
	Address     string
	Role        string
	Active      bool
}

type IdentityService struct {
	users         repository.UserRepository
	kc            *keycloak.Client
	db            *gorm.DB
	sessionSecret string
	roleSync      *RoleSyncService
}

func NewIdentityService(users repository.UserRepository, kc *keycloak.Client, db *gorm.DB, sessionSecret string) *IdentityService {
	return &IdentityService{users: users, kc: kc, db: db, sessionSecret: sessionSecret}
}

func (s *IdentityService) WithRoleSync(sync *RoleSyncService) *IdentityService {
	s.roleSync = sync
	return s
}

func (s *IdentityService) InvalidateUserSessions(userID uint) error {
	return auth.DeleteOpaqueSessionsForUser(userID, s.sessionSecret)
}

func (s *IdentityService) Resolve(ctx context.Context, claims IdentityClaims) (*domain.User, error) {
	if strings.TrimSpace(claims.Subject) == "" {
		return nil, fmt.Errorf("identity has no subject")
	}
	if user, err := s.users.GetUserByKeycloakSub(claims.Subject); err == nil && user != nil {
		return s.refreshRole(ctx, user, claims)
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	claims = s.enrichClaims(ctx, claims)
	if claims.Email != "" {
		if user, err := s.users.GetUserByEmail(claims.Email); err == nil && user != nil {
			linked, err := s.link(user, claims.Subject)
			if err != nil {
				return nil, err
			}
			return s.refreshRole(ctx, linked, claims)
		}
	}
	if claims.PreferredUsername != "" {
		if user, err := s.users.GetUserByUsername(claims.PreferredUsername); err == nil && user != nil {
			linked, err := s.link(user, claims.Subject)
			if err != nil {
				return nil, err
			}
			return s.refreshRole(ctx, linked, claims)
		}
	}

	roles := s.realmRoles(ctx, claims)
	mapped := s.resolveMappedRole(ctx, roles)
	if mapped == "AIService" {
		return s.resolveAIService(ctx, claims.Subject)
	}
	roleName := "Staff"
	if !s.HasHumanAdmin() {
		roleName = "Admin"
	} else if mapped != "" {
		roleName = mapped
	}
	role, err := s.users.GetRoleByName(roleName)
	if err != nil || role == nil {
		role, err = s.users.GetRoleByName("Staff")
		if err != nil || role == nil {
			return nil, fmt.Errorf("default role not found")
		}
	}

	username := strings.TrimSpace(claims.PreferredUsername)
	if username == "" {
		username = "user-" + strings.TrimSpace(claims.Subject)
	}
	user := domain.User{
		Username:         username,
		Email:            strings.TrimSpace(strings.ToLower(claims.Email)),
		FirstName:        strings.TrimSpace(claims.GivenName),
		LastName:         strings.TrimSpace(claims.FamilyName),
		KeycloakSub:      claims.Subject,
		RoleID:           role.ID,
		Role:             *role,
		RoleName:         role.Name,
		LegacyRole:       role.Name,
		IsActive:         true,
		IdentityProvider: "keycloak",
		EmailVerified:    false,
	}
	if err := s.users.CreateUser(&user); err != nil {
		return nil, err
	}
	return s.users.GetUserByKeycloakSub(claims.Subject)
}

func (s *IdentityService) enrichClaims(ctx context.Context, claims IdentityClaims) IdentityClaims {
	if s.kc == nil || !s.kc.Configured() || (claims.Email != "" && claims.PreferredUsername != "") {
		return claims
	}
	profile, err := s.kc.GetUser(ctx, claims.Subject)
	if err != nil || profile == nil {
		return claims
	}
	if claims.PreferredUsername == "" {
		claims.PreferredUsername = profile.Username
	}
	if claims.Email == "" {
		claims.Email = profile.Email
	}
	if claims.GivenName == "" {
		claims.GivenName = profile.FirstName
	}
	if claims.FamilyName == "" {
		claims.FamilyName = profile.LastName
	}
	return claims
}

func (s *IdentityService) resolveAIService(ctx context.Context, subject string) (*domain.User, error) {
	user, err := s.users.GetUserByUsername("ai-agent")
	if err != nil || user == nil {
		return nil, fmt.Errorf("AIService local identity is not provisioned")
	}
	if user.KeycloakSub != "" && user.KeycloakSub != subject {
		return nil, fmt.Errorf("AIService local identity is linked to a different subject")
	}
	if user.KeycloakSub == subject && user.Role.Name == "AIService" {
		return user, nil
	}
	role, err := s.users.GetRoleByName("AIService")
	if err != nil || role == nil {
		return nil, fmt.Errorf("AIService role is not provisioned")
	}
	user.KeycloakSub = subject
	user.RoleID = role.ID
	user.Role = *role
	user.RoleName = role.Name
	user.LegacyRole = role.Name
	user.IdentityProvider = "keycloak"
	if err := s.users.UpdateUser(user); err != nil {
		return nil, err
	}
	return user, nil
}

func (s *IdentityService) realmRoles(ctx context.Context, claims IdentityClaims) []string {
	roles := append([]string(nil), claims.RealmRoles...)
	if s.kc != nil && s.kc.Configured() {
		resolved, err := s.kc.GetUserRealmRoles(ctx, claims.Subject)
		if err != nil {
			logrus.WithError(err).Warn("failed to resolve Keycloak realm roles")
		} else {
			roles = append(roles, resolved...)
		}
	}
	return roles
}

func (s *IdentityService) refreshRole(ctx context.Context, user *domain.User, claims IdentityClaims) (*domain.User, error) {
	roles := s.realmRoles(ctx, claims)
	mapped := s.resolveMappedRole(ctx, roles)
	logrus.WithFields(logrus.Fields{"user_id": user.ID, "subject": claims.Subject, "roles": roles, "mapped": mapped, "current": user.Role.Name}).Debug("resolved Keycloak role mapping")
	if mapped == "" || user.Role.Name == mapped {
		return user, nil
	}
	role, err := s.users.GetRoleByName(mapped)
	if err != nil || role == nil {
		logrus.WithFields(logrus.Fields{"user_id": user.ID, "role": mapped}).Warn("mapped Keycloak role does not exist locally")
		return user, nil
	}
	user.RoleID = role.ID
	user.Role = *role
	user.RoleName = role.Name
	user.LegacyRole = role.Name
	if err := s.users.UpdateUser(user); err != nil {
		return nil, err
	}
	return user, nil
}

// resolveMappedRole chooses the app role represented by the Keycloak realm
// roles. Permission roles are composites and must never become the user's app
// role. Custom local roles are supported; system roles retain their existing
// precedence when more than one app role is present.
func (s *IdentityService) resolveMappedRole(ctx context.Context, roles []string) string {
	best := ""
	bestRank := -1
	for _, roleName := range roles {
		if strings.HasPrefix(roleName, PermissionRolePrefix) {
			continue
		}
		role, err := s.users.GetRoleByName(roleName)
		if err != nil || role == nil {
			continue
		}
		rank := realmRoleRank(roleName)
		if rank > bestRank {
			best = role.Name
			bestRank = rank
		}
	}
	return best
}

func realmRoleRank(roleName string) int {
	switch roleName {
	case "Admin":
		return 4
	case "Manager":
		return 3
	case "Staff":
		return 2
	case "Customer", "AIService":
		return 1
	default:
		return 0
	}
}

func (s *IdentityService) link(user *domain.User, subject string) (*domain.User, error) {
	if user.KeycloakSub != "" && user.KeycloakSub != subject {
		return nil, fmt.Errorf("local account is linked to a different identity")
	}
	if user.KeycloakSub == subject {
		return user, nil
	}
	user.KeycloakSub = subject
	user.IdentityProvider = "keycloak"
	if err := s.users.UpdateUser(user); err != nil {
		return nil, err
	}
	return user, nil
}

// StartVerifiedRegistration follows the Keycloak-owned sign-up pattern: the
// identity is created with no password and required actions that force address
// verification and password creation on Keycloak's hosted pages. The local row
// exists only to carry product roles/approval state; it cannot authenticate
// until Keycloak completes the actions.
func (s *IdentityService) StartVerifiedRegistration(ctx context.Context, input CreateIdentityInput, redirectURI string) (*domain.User, error) {
	if s.kc == nil || !s.kc.Configured() {
		return nil, fmt.Errorf("identity provider is not configured")
	}
	if strings.TrimSpace(input.Username) == "" || strings.TrimSpace(input.Email) == "" {
		return nil, fmt.Errorf("username and email are required")
	}
	roleName := strings.TrimSpace(input.Role)
	if roleName == "" {
		roleName = "Staff"
	}
	firstName := strings.TrimSpace(input.FirstName)
	if firstName == "" {
		firstName = strings.TrimSpace(input.Username)
	}
	lastName := strings.TrimSpace(input.LastName)
	if lastName == "" {
		lastName = "-"
	}
	role, err := s.users.GetRoleByName(roleName)
	if err != nil || role == nil {
		return nil, fmt.Errorf("invalid role")
	}
	if existing, _ := s.users.GetUserByUsername(input.Username); existing != nil {
		return nil, fmt.Errorf("username is already in use")
	}
	if existing, _ := s.users.GetUserByEmail(input.Email); existing != nil {
		return nil, fmt.Errorf("email is already in use")
	}
	if s.roleSync != nil && s.roleSync.Enabled() {
		if _, err := s.roleSync.SyncAll(ctx); err != nil {
			return nil, fmt.Errorf("synchronize Keycloak roles before registration: %w", err)
		}
	}

	kcUser, err := s.kc.CreateUser(ctx, keycloak.UserRepresentation{
		Username:        strings.TrimSpace(input.Username),
		Email:           strings.TrimSpace(strings.ToLower(input.Email)),
		FirstName:       firstName,
		LastName:        lastName,
		Enabled:         true,
		EmailVerified:   false,
		RequiredActions: []string{"VERIFY_EMAIL", "UPDATE_PASSWORD"},
		Attributes:      map[string][]string{"quantify_role": {roleName}},
	})
	if err != nil {
		return nil, err
	}
	cleanup := func() { _ = s.kc.DeleteUser(ctx, kcUser.ID) }
	if err := s.kc.AssignRealmRole(ctx, kcUser.ID, roleName); err != nil {
		cleanup()
		return nil, err
	}
	redirectURI = strings.TrimSpace(redirectURI)
	if redirectURI == "" {
		cleanup()
		return nil, fmt.Errorf("registration redirect URI is required")
	}
	if err := s.kc.SendVerifyEmail(ctx, kcUser.ID, s.kc.BackendClientID(), redirectURI, 24*60*60); err != nil {
		cleanup()
		return nil, fmt.Errorf("send registration verification email: %w", err)
	}

	user := domain.User{
		Username:         strings.TrimSpace(input.Username),
		Email:            strings.TrimSpace(strings.ToLower(input.Email)),
		PhoneNumber:      strings.TrimSpace(input.PhoneNumber),
		FirstName:        firstName,
		LastName:         lastName,
		Address:          strings.TrimSpace(input.Address),
		KeycloakSub:      kcUser.ID,
		RoleID:           role.ID,
		Role:             *role,
		RoleName:         role.Name,
		LegacyRole:       role.Name,
		IsActive:         input.Active,
		EmailVerified:    false,
		IdentityProvider: "keycloak",
	}
	if err := s.users.CreateUser(&user); err != nil {
		cleanup()
		return nil, err
	}
	return s.users.GetUserByKeycloakSub(kcUser.ID)
}

func (s *IdentityService) ResetPassword(ctx context.Context, userID uint, password string) error {
	user, err := s.users.GetUserByID(fmt.Sprintf("%d", userID))
	if err != nil {
		return err
	}
	if user.KeycloakSub == "" {
		return fmt.Errorf("user is not linked to the identity provider")
	}
	if s.kc == nil || !s.kc.Configured() {
		return fmt.Errorf("identity provider is not configured")
	}
	if err := s.kc.SetPassword(ctx, user.KeycloakSub, password, false); err != nil {
		return err
	}
	return auth.DeleteOpaqueSessionsForUser(user.ID, s.sessionSecret)
}

func (s *IdentityService) DeleteManagedUser(ctx context.Context, user *domain.User) error {
	if user == nil {
		return nil
	}
	if user.KeycloakSub != "" && s.kc != nil && s.kc.Configured() {
		if err := s.kc.DeleteUser(ctx, user.KeycloakSub); err != nil {
			var apiErr *keycloak.APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != 404 {
				return err
			}
		}
	}
	if err := s.users.DeleteUser(user); err != nil {
		return err
	}
	return auth.DeleteOpaqueSessionsForUser(user.ID, s.sessionSecret)
}

func (s *IdentityService) HasHumanAdmin() bool {
	if s.db != nil {
		var count int64
		err := s.db.Table("users").
			Joins("JOIN roles ON roles.id = users.role_id").
			Where("roles.name = ? AND users.username <> ? AND users.deleted_at IS NULL", "Admin", "ai-agent").
			Count(&count).Error
		if err == nil {
			return count > 0
		}
	}
	count, err := s.users.CountUsers()
	return err == nil && count > 1
}

func HighestRealmRole(roles []string) string {
	priority := map[string]int{"Admin": 4, "Manager": 3, "Staff": 2, "Customer": 1, "AIService": 1}
	best := ""
	bestRank := 0
	for _, role := range roles {
		if rank := priority[role]; rank > bestRank {
			best = role
			bestRank = rank
		}
	}
	return best
}
