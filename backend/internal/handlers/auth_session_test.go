package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/auth"
	"inventory/backend/internal/config"
	"inventory/backend/internal/domain"
	"inventory/backend/internal/repository"
)

type sessionUserRepo struct {
	repository.UserRepository
	updated *domain.User
}

func (r *sessionUserRepo) UpdateUser(user *domain.User) error {
	r.updated = user
	return nil
}

func TestIssueSessionRecordsLoginMetadata(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	repository.RedisClient = &repository.UniversalClient{UniversalClient: rdb}
	defer func() { repository.RedisClient = nil }()

	fixed := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	repo := &sessionUserRepo{}
	handler := &AuthHandler{
		cfg:   &config.Config{SessionSecret: "phase3-session-secret"},
		users: repo,
		now:   func() time.Time { return fixed },
	}
	user := &domain.User{
		Username: "phase3-user",
		Role:     domain.Role{Name: "Staff"},
		IsActive: true,
	}
	user.ID = 42

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/auth/session", nil)

	handler.issueSessionWithEncryptedRefresh(c, user, "kc-phase3", "", false)

	assert.Equal(t, 200, w.Code)
	require.NotNil(t, repo.updated)
	require.NotNil(t, repo.updated.LastLoginAt)
	assert.Equal(t, fixed, *repo.updated.LastLoginAt)
	assert.Equal(t, "keycloak", repo.updated.IdentityProvider)
	assert.Contains(t, w.Body.String(), "csrfToken")
}

func TestIssueSessionFlagsMFAEnrollmentForEnforcedRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	repository.RedisClient = &repository.UniversalClient{UniversalClient: rdb}
	defer func() { repository.RedisClient = nil }()

	secret := "phase5-session-secret"
	repo := &sessionUserRepo{}
	handler := &AuthHandler{
		cfg:   &config.Config{SessionSecret: secret, MFAEnforcedRoles: []string{"Admin", "Manager"}},
		users: repo,
		now:   time.Now,
	}
	user := &domain.User{
		Username: "admin-no-mfa",
		Role:     domain.Role{Name: "Admin"},
		IsActive: true,
	}
	user.ID = 77

	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/auth/session", nil)
	handler.issueSessionWithEncryptedRefresh(c, user, "kc-admin", "", false)

	var body map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, true, body["mfaSetupRequired"])

	var sessionID string
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == auth.OpaqueSessionCookie {
			sessionID = cookie.Value
		}
	}
	require.NotEmpty(t, sessionID)
	session, err := auth.GetOpaqueSession(sessionID, secret)
	require.NoError(t, err)
	require.NotNil(t, session)
	assert.True(t, session.MFASetupRequired)
}

func TestIssueSessionDoesNotFlagMFAForUnenforcedRole(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr, err := miniredis.Run()
	require.NoError(t, err)
	defer mr.Close()
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	repository.RedisClient = &repository.UniversalClient{UniversalClient: rdb}
	defer func() { repository.RedisClient = nil }()

	handler := &AuthHandler{
		cfg:   &config.Config{SessionSecret: "phase5-session-secret", MFAEnforcedRoles: []string{"Admin"}},
		users: &sessionUserRepo{},
		now:   time.Now,
	}
	user := &domain.User{Username: "staff", Role: domain.Role{Name: "Staff"}, IsActive: true}
	user.ID = 78
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest("GET", "/auth/session", nil)
	handler.issueSessionWithEncryptedRefresh(c, user, "kc-staff", "", false)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.NotContains(t, w.Body.String(), "mfaSetupRequired")
}
