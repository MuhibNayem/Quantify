package auth

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testSessionSecret = "test-session-secret-for-opaque-sessions"

func TestOpaqueSessionRoundTripAndRotation(t *testing.T) {
	_, rdb := setupTestRedis(t)

	session := OpaqueSession{
		UserID:                7,
		Role:                  "Staff",
		KeycloakSub:           "kc-7",
		EncryptedRefreshToken: "ciphertext",
	}
	id, err := CreateOpaqueSession(session, time.Hour, testSessionSecret)
	require.NoError(t, err)
	require.NotEmpty(t, id)

	raw, err := rdb.Get(context.Background(), sessionRedisKey(id)).Result()
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(raw, "v1:"))
	assert.NotContains(t, raw, "Staff")
	assert.NotContains(t, raw, "kc-7")

	loaded, err := GetOpaqueSession(id, testSessionSecret)
	require.NoError(t, err)
	require.NotNil(t, loaded)
	assert.Equal(t, uint(7), loaded.UserID)
	assert.Equal(t, "Staff", loaded.Role)
	assert.Equal(t, "kc-7", loaded.KeycloakSub)

	rotated, err := RotateOpaqueSession(id, *loaded, time.Hour, testSessionSecret)
	require.NoError(t, err)
	require.NotEmpty(t, rotated)
	assert.NotEqual(t, id, rotated)

	old, err := GetOpaqueSession(id, testSessionSecret)
	require.NoError(t, err)
	assert.Nil(t, old, "rotated handle must stop working")

	fresh, err := GetOpaqueSession(rotated, testSessionSecret)
	require.NoError(t, err)
	require.NotNil(t, fresh)
	assert.Equal(t, "Staff", fresh.Role)
}

func TestDeleteOpaqueSessionsForUser(t *testing.T) {
	setupTestRedis(t)

	first, err := CreateOpaqueSession(OpaqueSession{UserID: 1, Role: "Staff"}, time.Hour, testSessionSecret)
	require.NoError(t, err)
	second, err := CreateOpaqueSession(OpaqueSession{UserID: 1, Role: "Staff"}, time.Hour, testSessionSecret)
	require.NoError(t, err)
	other, err := CreateOpaqueSession(OpaqueSession{UserID: 2, Role: "Admin"}, time.Hour, testSessionSecret)
	require.NoError(t, err)

	require.NoError(t, DeleteOpaqueSessionsForUser(1, testSessionSecret))

	for _, id := range []string{first, second} {
		session, err := GetOpaqueSession(id, testSessionSecret)
		require.NoError(t, err)
		assert.Nil(t, session)
	}
	session, err := GetOpaqueSession(other, testSessionSecret)
	require.NoError(t, err)
	assert.NotNil(t, session, "other users' sessions must survive")
}

func TestOpaqueSessionCookieUsesHostPrefixWhenSecure(t *testing.T) {
	gin.SetMode(gin.TestMode)
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)

	SetOpaqueSessionCookies(c, "session-id", "csrf-id", time.Hour, true)

	var sessionCookie, csrfCookie bool
	for _, cookie := range w.Result().Cookies() {
		switch cookie.Name {
		case SecureOpaqueSessionCookie:
			sessionCookie = true
			assert.True(t, cookie.HttpOnly)
			assert.True(t, cookie.Secure)
			assert.Equal(t, "/", cookie.Path)
		case CSRFTokenCookie:
			csrfCookie = true
			assert.False(t, cookie.HttpOnly)
			assert.True(t, cookie.Secure)
		}
	}
	assert.True(t, sessionCookie)
	assert.True(t, csrfCookie)
}

func TestEncryptSecretRoundTripAndTamper(t *testing.T) {
	encoded, err := EncryptSecret("a-strong-secret", "refresh-token-value")
	require.NoError(t, err)
	require.NotContains(t, encoded, "refresh-token-value")

	decoded, err := DecryptSecret("a-strong-secret", encoded)
	require.NoError(t, err)
	assert.Equal(t, "refresh-token-value", decoded)

	_, err = DecryptSecret("a-different-secret", encoded)
	require.Error(t, err)
}
