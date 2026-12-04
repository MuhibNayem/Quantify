package identitymigration

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/keycloak"
)

type fakeResetRequester struct {
	emails []string
	err    error
}

func (f *fakeResetRequester) RequestReset(_ context.Context, email string) error {
	if f.err != nil {
		return f.err
	}
	f.emails = append(f.emails, email)
	return nil
}

type fakeKeycloak struct {
	mu     sync.Mutex
	users  map[string]keycloak.UserRepresentation
	nextID int
	server *httptest.Server
}

func newFakeKeycloak(t *testing.T) *fakeKeycloak {
	t.Helper()
	fake := &fakeKeycloak{users: map[string]keycloak.UserRepresentation{}}
	fake.server = httptest.NewServer(http.HandlerFunc(fake.handle))
	t.Cleanup(fake.server.Close)
	return fake
}

func (f *fakeKeycloak) handle(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/realms/quantify/protocol/openid-connect/token":
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "admin-token", "expires_in": 300})
	case r.URL.Path == "/admin/realms/quantify/users" && r.Method == http.MethodGet:
		username := r.URL.Query().Get("username")
		email := r.URL.Query().Get("email")
		var result []keycloak.UserRepresentation
		for _, user := range f.users {
			if (username != "" && strings.EqualFold(user.Username, username)) || (email != "" && strings.EqualFold(user.Email, email)) {
				result = append(result, user)
			}
		}
		_ = json.NewEncoder(w).Encode(result)
	case r.URL.Path == "/admin/realms/quantify/users" && r.Method == http.MethodPost:
		var user keycloak.UserRepresentation
		if err := json.NewDecoder(r.Body).Decode(&user); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		f.nextID++
		user.ID = "kc-" + string(rune('0'+f.nextID))
		f.users[user.ID] = user
		w.Header().Set("Location", "/admin/realms/quantify/users/"+user.ID)
		w.WriteHeader(http.StatusCreated)
	case strings.HasPrefix(r.URL.Path, "/admin/realms/quantify/roles/"):
		name := strings.TrimPrefix(r.URL.Path, "/admin/realms/quantify/roles/")
		_ = json.NewEncoder(w).Encode(map[string]string{"id": "role-" + name, "name": name})
	case strings.HasPrefix(r.URL.Path, "/admin/realms/quantify/users/") && strings.HasSuffix(r.URL.Path, "/reset-password") && r.Method == http.MethodPut:
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(r.URL.Path, "/admin/realms/quantify/users/") && r.Method == http.MethodPut:
		id := strings.TrimPrefix(r.URL.Path, "/admin/realms/quantify/users/")
		var user keycloak.UserRepresentation
		if err := json.NewDecoder(r.Body).Decode(&user); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		user.ID = id
		f.users[id] = user
		w.WriteHeader(http.StatusNoContent)
	case strings.Contains(r.URL.Path, "/role-mappings/realm"):
		w.WriteHeader(http.StatusNoContent)
	case strings.HasSuffix(r.URL.Path, "/execute-actions-email"):
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeKeycloak) client() *keycloak.Client {
	return keycloak.NewClient(keycloak.Config{
		BaseURL:                 f.server.URL,
		Realm:                   "quantify",
		ProvisionerClientID:     "quantify-provisioner",
		ProvisionerClientSecret: "secret",
	})
}

func (f *fakeKeycloak) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.users)
}

func setupMigrator(t *testing.T) (*Migrator, *gorm.DB, *fakeKeycloak) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&domain.Role{}, &domain.User{}))
	roles := map[string]domain.Role{}
	for _, name := range []string{"Admin", "Manager", "Staff", "Customer"} {
		role := domain.Role{Name: name}
		require.NoError(t, db.Create(&role).Error)
		roles[name] = role
	}
	custom := domain.Role{Name: "Custom"}
	require.NoError(t, db.Create(&custom).Error)
	roles["Custom"] = custom

	makeUser := func(username, email, role string, active bool, phone string) *domain.User {
		user := &domain.User{
			Username:    username,
			Email:       email,
			RoleID:      roles[role].ID,
			Role:        roles[role],
			RoleName:    role,
			LegacyRole:  role,
			IsActive:    active,
			PhoneNumber: phone,
		}
		require.NoError(t, db.Create(user).Error)
		return user
	}
	makeUser("existing", "existing@example.test", "Staff", true, "1001")
	makeUser("create-me", "create@example.test", "Staff", true, "1002")
	makeUser("link-me", "link@example.test", "Customer", true, "1003")
	makeUser("missing-email", "", "Staff", true, "1004")
	makeUser("invalid-email", "not-an-email", "Staff", true, "1005")
	makeUser("custom-role", "custom@example.test", "Custom", true, "1006")
	makeUser("ai-agent", "ai-agent@quantify.com", "Admin", true, "1007")
	require.NoError(t, db.Model(&domain.User{}).Where("username = ?", "existing").Update("keycloak_sub", "kc-existing").Error)

	fake := newFakeKeycloak(t)
	fake.users["kc-existing"] = keycloak.UserRepresentation{ID: "kc-existing", Username: "existing", Email: "existing@example.test", EmailVerified: true}
	fake.users["kc-link"] = keycloak.UserRepresentation{ID: "kc-link", Username: "link-me", Email: "link@example.test", EmailVerified: true}
	return New(db, fake.client()), db, fake
}

func TestDryRunClassifiesUsersAndWritesReport(t *testing.T) {
	migrator, _, fake := setupMigrator(t)
	report := filepath.Join(t.TempDir(), "report.csv")
	summary, records, err := migrator.Run(context.Background(), Options{DryRun: true, ReportPath: report})
	require.NoError(t, err)
	assert.Equal(t, 1, summary.WouldCreate)
	assert.Equal(t, 1, summary.WouldLink)
	assert.Equal(t, 1, summary.AlreadyLinked)
	assert.Equal(t, 1, summary.MissingEmail)
	assert.Equal(t, 1, summary.InvalidEmail)
	assert.Equal(t, 1, summary.UnsupportedRole)
	assert.Equal(t, 1, summary.SkippedAI)
	assert.Equal(t, 0, fake.count()-2)

	statuses := map[string]Status{}
	for _, record := range records {
		statuses[record.Username] = record.Status
	}
	assert.Equal(t, StatusWouldCreate, statuses["create-me"])
	assert.Equal(t, StatusWouldLink, statuses["link-me"])
	assert.Equal(t, StatusAlreadyLinked, statuses["existing"])
	assert.Equal(t, StatusMissingEmail, statuses["missing-email"])
	assert.Equal(t, StatusInvalidEmail, statuses["invalid-email"])
	assert.Equal(t, StatusUnsupportedRole, statuses["custom-role"])
	assert.Equal(t, StatusSkippedAI, statuses["ai-agent"])

	file, err := os.Open(report)
	require.NoError(t, err)
	defer file.Close()
	rows, err := csv.NewReader(file).ReadAll()
	require.NoError(t, err)
	require.NotEmpty(t, rows)
	assert.Equal(t, "user_id", rows[0][0])
	assert.Len(t, rows, len(records)+1)
}

func TestFindExistingRejectsUnverifiedEmailFallback(t *testing.T) {
	migrator, _, fake := setupMigrator(t)
	fake.users["kc-unverified"] = keycloak.UserRepresentation{
		ID:            "kc-unverified",
		Username:      "different-username",
		Email:         "unverified@example.test",
		EmailVerified: false,
	}
	user := &domain.User{Username: "local-username", Email: "unverified@example.test"}
	_, err := migrator.findExisting(context.Background(), user)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not verified")
}

func TestLiveMigrationIsIdempotentAndLinksSubjects(t *testing.T) {
	migrator, db, fake := setupMigrator(t)
	resets := &fakeResetRequester{}
	migrator.WithResetRequester(resets)
	report := filepath.Join(t.TempDir(), "report.csv")
	summary, _, err := migrator.Run(context.Background(), Options{ReportPath: report, SendAppResets: true})
	require.NoError(t, err)
	assert.Equal(t, 1, summary.Created)
	assert.Equal(t, 1, summary.Linked)
	assert.Equal(t, 1, summary.AlreadyLinked)
	assert.Equal(t, 3, summary.ResetRequests)
	assert.Len(t, resets.emails, 3)
	assert.Equal(t, 3, fake.count())
	assert.Equal(t, 3, summary.ActiveIncomplete)

	var created domain.User
	require.NoError(t, db.Where("username = ?", "create-me").First(&created).Error)
	assert.Equal(t, "kc-1", created.KeycloakSub)
	assert.Equal(t, "keycloak", created.IdentityProvider)
	assert.True(t, created.EmailVerified)

	var linked domain.User
	require.NoError(t, db.Where("username = ?", "link-me").First(&linked).Error)
	assert.Equal(t, "kc-link", linked.KeycloakSub)
	assert.True(t, linked.EmailVerified)

	second, _, err := migrator.Run(context.Background(), Options{ReportPath: report})
	require.NoError(t, err)
	assert.Equal(t, 0, second.Created)
	assert.Equal(t, 0, second.Linked)
	assert.Equal(t, 3, second.AlreadyLinked)
	assert.Equal(t, 3, fake.count())
}
