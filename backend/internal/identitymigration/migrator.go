package identitymigration

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/csv"
	"fmt"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/keycloak"
)

type Status string

const (
	StatusCreated          Status = "created"
	StatusWouldCreate      Status = "would_create"
	StatusLinked           Status = "linked"
	StatusWouldLink        Status = "would_link"
	StatusAlreadyLinked    Status = "already_linked"
	StatusMissingEmail     Status = "missing_email"
	StatusInvalidEmail     Status = "invalid_email"
	StatusDuplicateEmail   Status = "duplicate_email"
	StatusUnsupportedRole  Status = "unsupported_role"
	StatusIdentityConflict Status = "identity_conflict"
	StatusSkippedAI        Status = "skipped_ai_phase4"
	StatusFailed           Status = "failed"
)

type Options struct {
	DryRun        bool
	ReportPath    string
	SendAppResets bool
}

type ResetRequester interface {
	RequestReset(context.Context, string) error
}

type Record struct {
	UserID      uint
	Username    string
	Email       string
	Role        string
	Active      bool
	Status      Status
	KeycloakSub string
	Detail      string
}

type Summary struct {
	Scanned          int
	Created          int
	WouldCreate      int
	Linked           int
	WouldLink        int
	AlreadyLinked    int
	MissingEmail     int
	InvalidEmail     int
	DuplicateEmail   int
	UnsupportedRole  int
	IdentityConflict int
	SkippedAI        int
	Failed           int
	ResetRequests    int
	ResetFailures    int
	ActiveIncomplete int
}

type Migrator struct {
	db     *gorm.DB
	kc     *keycloak.Client
	resets ResetRequester
}

func New(db *gorm.DB, kc *keycloak.Client) *Migrator {
	return &Migrator{db: db, kc: kc}
}

func (m *Migrator) WithResetRequester(requester ResetRequester) *Migrator {
	m.resets = requester
	return m
}

func (m *Migrator) Run(ctx context.Context, opts Options) (Summary, []Record, error) {
	var summary Summary
	if opts.SendAppResets && !opts.DryRun && m.resets == nil {
		return summary, nil, fmt.Errorf("app reset requester is not configured")
	}
	var users []domain.User
	if err := m.db.Preload("Role").Where("deleted_at IS NULL").Order("id ASC").Find(&users).Error; err != nil {
		return summary, nil, err
	}
	summary.Scanned = len(users)

	emailCounts := map[string]int{}
	for i := range users {
		if isAIUser(&users[i]) {
			continue
		}
		email := normalizeEmail(users[i].Email)
		if email != "" {
			emailCounts[email]++
		}
	}

	records := make([]Record, 0, len(users))
	for i := range users {
		user := &users[i]
		record := Record{
			UserID:   user.ID,
			Username: user.Username,
			Email:    normalizeEmail(user.Email),
			Role:     localRole(user),
			Active:   user.IsActive,
		}

		if isAIUser(user) {
			record.Status = StatusSkippedAI
			record.Detail = "AI service account is deferred to Phase 4"
			summary.SkippedAI++
			records = append(records, record)
			continue
		}
		if strings.TrimSpace(user.KeycloakSub) != "" {
			record.Status = StatusAlreadyLinked
			record.KeycloakSub = user.KeycloakSub
			summary.AlreadyLinked++
			if user.IsActive && opts.SendAppResets {
				m.requestReset(ctx, record.Email, &summary, &record)
			}
			records = append(records, record)
			continue
		}

		email := normalizeEmail(user.Email)
		if email == "" {
			record.Status = StatusMissingEmail
			record.Detail = "user has no email address"
			summary.MissingEmail++
			records = append(records, record)
			continue
		}
		if !validEmail(email) {
			record.Status = StatusInvalidEmail
			record.Detail = "email address is not a single valid mailbox"
			summary.InvalidEmail++
			records = append(records, record)
			continue
		}
		if emailCounts[email] > 1 {
			record.Status = StatusDuplicateEmail
			record.Detail = "email is shared by more than one local user"
			summary.DuplicateEmail++
			records = append(records, record)
			continue
		}
		role := record.Role
		if !allowedRole(role) {
			record.Status = StatusUnsupportedRole
			record.Detail = "local role cannot be mapped to a Keycloak realm role"
			summary.UnsupportedRole++
			records = append(records, record)
			continue
		}

		existing, err := m.findExisting(ctx, user)
		if err != nil {
			record.Status = StatusFailed
			record.Detail = err.Error()
			summary.Failed++
			records = append(records, record)
			continue
		}
		if existing != nil {
			if opts.DryRun {
				record.Status = StatusWouldLink
				record.KeycloakSub = existing.ID
				summary.WouldLink++
				records = append(records, record)
				continue
			}
			if err := m.link(ctx, user, existing, role, &record); err != nil {
				record.Status = StatusFailed
				record.Detail = err.Error()
				summary.Failed++
			} else {
				record.Status = StatusLinked
				record.KeycloakSub = existing.ID
				summary.Linked++
				if user.IsActive && opts.SendAppResets {
					m.requestReset(ctx, record.Email, &summary, &record)
				}
			}
			records = append(records, record)
			continue
		}

		if opts.DryRun {
			record.Status = StatusWouldCreate
			summary.WouldCreate++
			records = append(records, record)
			continue
		}
		if err := m.create(ctx, user, role, &record); err != nil {
			record.Status = StatusFailed
			record.Detail = err.Error()
			summary.Failed++
		} else {
			record.Status = StatusCreated
			summary.Created++
			if user.IsActive && opts.SendAppResets {
				m.requestReset(ctx, record.Email, &summary, &record)
			}
		}
		records = append(records, record)
	}

	if opts.ReportPath != "" {
		if err := writeReport(opts.ReportPath, records); err != nil {
			return summary, records, err
		}
	}
	if !opts.DryRun {
		var incomplete int64
		err := m.db.Model(&domain.User{}).
			Where("deleted_at IS NULL AND is_active = ? AND username <> ? AND (keycloak_sub IS NULL OR keycloak_sub = '')", true, "ai-agent").
			Count(&incomplete).Error
		if err != nil {
			return summary, records, err
		}
		summary.ActiveIncomplete = int(incomplete)
	}
	return summary, records, nil
}

func (m *Migrator) findExisting(ctx context.Context, user *domain.User) (*keycloak.UserRepresentation, error) {
	if m.kc == nil || !m.kc.Configured() {
		return nil, fmt.Errorf("identity provider is not configured")
	}
	byUsername, err := m.kc.FindUserByUsername(ctx, user.Username)
	if err != nil {
		return nil, err
	}
	byEmail, err := m.kc.FindUserByEmail(ctx, normalizeEmail(user.Email))
	if err != nil {
		return nil, err
	}
	if byUsername != nil && byEmail != nil && byUsername.ID != byEmail.ID {
		return nil, fmt.Errorf("username and email resolve to different Keycloak users")
	}
	if byUsername != nil {
		if normalizeEmail(byUsername.Email) != "" && normalizeEmail(byUsername.Email) != normalizeEmail(user.Email) {
			return nil, fmt.Errorf("Keycloak username is already paired with a different email")
		}
		return byUsername, nil
	}
	if byEmail != nil {
		if !byEmail.EmailVerified {
			return nil, fmt.Errorf("Keycloak email identity is not verified")
		}
		return byEmail, nil
	}
	return nil, nil
}

func (m *Migrator) create(ctx context.Context, user *domain.User, role string, record *Record) error {
	created, err := m.kc.CreateUser(ctx, keycloak.UserRepresentation{
		Username:        user.Username,
		Email:           normalizeEmail(user.Email),
		FirstName:       user.FirstName,
		LastName:        user.LastName,
		Enabled:         true,
		EmailVerified:   true,
		RequiredActions: []string{},
	})
	if err != nil {
		return err
	}
	if err := m.kc.AssignRealmRole(ctx, created.ID, role); err != nil {
		return err
	}
	if err := m.persistLink(user, created.ID, true); err != nil {
		return err
	}
	record.KeycloakSub = created.ID
	record.Detail = "created without a password; app-owned reset required"
	return nil
}

func (m *Migrator) link(ctx context.Context, user *domain.User, existing *keycloak.UserRepresentation, role string, record *Record) error {
	existing.RequiredActions = []string{}
	existing.EmailVerified = true
	if err := m.kc.UpdateUser(ctx, existing.ID, *existing); err != nil {
		return err
	}
	random := make([]byte, 32)
	if _, err := rand.Read(random); err != nil {
		return err
	}
	if err := m.kc.SetPassword(ctx, existing.ID, base64.RawURLEncoding.EncodeToString(random), false); err != nil {
		return err
	}
	if err := m.kc.AssignRealmRole(ctx, existing.ID, role); err != nil {
		return err
	}
	if err := m.persistLink(user, existing.ID, true); err != nil {
		return err
	}
	record.KeycloakSub = existing.ID
	record.Detail = "linked existing Keycloak user; existing password invalidated; app-owned reset required"
	return nil
}

func (m *Migrator) requestReset(ctx context.Context, email string, summary *Summary, record *Record) {
	if strings.TrimSpace(email) == "" {
		record.Detail += "; app_reset_failed: missing email"
		summary.ResetFailures++
		return
	}
	if m.resets == nil {
		record.Detail += "; app_reset_failed: requester is not configured"
		summary.ResetFailures++
		return
	}
	if err := m.resets.RequestReset(ctx, email); err != nil {
		record.Detail += "; app_reset_failed: " + err.Error()
		summary.ResetFailures++
		return
	}
	record.Detail += "; app_reset_requested"
	summary.ResetRequests++
}

func (m *Migrator) persistLink(user *domain.User, subject string, emailVerified bool) error {
	return m.db.Model(&domain.User{}).
		Where("id = ?", user.ID).
		Updates(map[string]any{
			"keycloak_sub":      subject,
			"email_verified":    emailVerified,
			"identity_provider": "keycloak",
		}).Error
}

func localRole(user *domain.User) string {
	if user.Role.Name != "" {
		return user.Role.Name
	}
	if user.RoleName != "" {
		return user.RoleName
	}
	return user.LegacyRole
}

func allowedRole(role string) bool {
	switch role {
	case "Admin", "Manager", "Staff", "Customer":
		return true
	default:
		return false
	}
}

func isAIUser(user *domain.User) bool {
	return strings.EqualFold(user.Username, "ai-agent") || strings.EqualFold(user.Email, "ai-agent@quantify.com")
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validEmail(email string) bool {
	address, err := mail.ParseAddress(email)
	if err != nil {
		return false
	}
	return strings.EqualFold(address.Address, email) && !strings.Contains(address.Name, "@")
}

func writeReport(path string, records []Record) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()
	if err := writer.Write([]string{"user_id", "username", "email", "role", "active", "status", "keycloak_sub", "detail"}); err != nil {
		return err
	}
	for _, record := range records {
		if err := writer.Write([]string{
			strconv.FormatUint(uint64(record.UserID), 10),
			record.Username,
			record.Email,
			record.Role,
			strconv.FormatBool(record.Active),
			string(record.Status),
			record.KeycloakSub,
			record.Detail,
		}); err != nil {
			return err
		}
	}
	return writer.Error()
}
