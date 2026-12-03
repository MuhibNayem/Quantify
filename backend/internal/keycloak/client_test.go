package keycloak

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoginUsesOpenIDScopeAndSendsTOTP(t *testing.T) {
	var form url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/realms/quantify/protocol/openid-connect/token", r.URL.Path)
		require.NoError(t, r.ParseForm())
		form = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"a.b.c","refresh_token":"r","expires_in":300}`))
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:             server.URL,
		Realm:               "quantify",
		BackendClientID:     "quantify-backend",
		BackendClientSecret: "secret",
	})
	token, err := client.Login(context.Background(), "qa@example.test", "password", "123456")
	require.NoError(t, err)
	assert.Equal(t, "a.b.c", token.AccessToken)
	assert.Equal(t, "password", form.Get("grant_type"))
	assert.Equal(t, "qa@example.test", form.Get("username"))
	assert.Equal(t, "123456", form.Get("totp"))
	assert.Equal(t, "openid", form.Get("scope"))
}

func TestLoginMapsKeycloakError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Invalid user credentials"}`))
	}))
	defer server.Close()

	client := NewClient(Config{BaseURL: server.URL, Realm: "quantify", BackendClientID: "b", BackendClientSecret: "s"})
	_, err := client.Login(context.Background(), "x", "y", "")
	require.Error(t, err)
	var apiErr *APIError
	require.ErrorAs(t, err, &apiErr)
	assert.Equal(t, http.StatusUnauthorized, apiErr.StatusCode)
	assert.Equal(t, "invalid_grant", apiErr.Code)
}

func TestAdminTokenIsCached(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_ = r.ParseForm()
		assert.Equal(t, "client_credentials", r.PostForm.Get("grant_type"))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token":"admin-token","expires_in":300}`))
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:                 server.URL,
		Realm:                   "quantify",
		ProvisionerClientID:     "quantify-provisioner",
		ProvisionerClientSecret: "secret",
	})
	first, err := client.AdminToken(context.Background())
	require.NoError(t, err)
	second, err := client.AdminToken(context.Background())
	require.NoError(t, err)
	assert.Equal(t, first, second)
	assert.EqualValues(t, 1, calls.Load())
}

func TestCreateUserReadsLocationAndSetPasswordUsesPut(t *testing.T) {
	var passwordPath, passwordMethod string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/realms/quantify/protocol/openid-connect/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"admin-token","expires_in":300}`))
		case r.URL.Path == "/admin/realms/quantify/users" && r.Method == http.MethodPost:
			require.Contains(t, r.Header.Get("Authorization"), "Bearer admin-token")
			var body UserRepresentation
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, "qa", body.Username)
			w.Header().Set("Location", "http://keycloak/admin/realms/quantify/users/kc-123")
			w.WriteHeader(http.StatusCreated)
		case strings.HasSuffix(r.URL.Path, "/reset-password"):
			passwordPath = r.URL.Path
			passwordMethod = r.Method
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:                 server.URL,
		Realm:                   "quantify",
		ProvisionerClientID:     "quantify-provisioner",
		ProvisionerClientSecret: "secret",
	})
	created, err := client.CreateUser(context.Background(), UserRepresentation{
		Username: "qa",
		Email:    "qa@example.test",
		Enabled:  true,
	})
	require.NoError(t, err)
	assert.Equal(t, "kc-123", created.ID)

	require.NoError(t, client.SetPassword(context.Background(), created.ID, "new-password", false))
	assert.Equal(t, http.MethodPut, passwordMethod)
	assert.Equal(t, "/admin/realms/quantify/users/kc-123/reset-password", passwordPath)
}

func TestAddOTPWritesCredentialOnlyPayload(t *testing.T) {
	var payload map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/realms/quantify/protocol/openid-connect/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"admin-token","expires_in":300}`))
		case r.URL.Path == "/admin/realms/quantify/users/kc-1" && r.Method == http.MethodPut:
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:                 server.URL,
		Realm:                   "quantify",
		ProvisionerClientID:     "quantify-provisioner",
		ProvisionerClientSecret: "secret",
	})
	require.NoError(t, client.AddOTP(context.Background(), "kc-1", "raw-secret", "Phone"))
	credentials, ok := payload["credentials"].([]any)
	require.True(t, ok)
	require.Len(t, credentials, 1)
	credential := credentials[0].(map[string]any)
	assert.Equal(t, "otp", credential["type"])
	assert.Equal(t, "Phone", credential["userLabel"])
	assert.NotContains(t, payload, "enabled")
	assert.NotContains(t, payload, "emailVerified")
}

func TestSendActionsEmailUsesClientAndRedirect(t *testing.T) {
	var actionPath, body string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/realms/quantify/protocol/openid-connect/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"access_token":"admin-token","expires_in":300}`))
		case strings.HasSuffix(r.URL.Path, "/execute-actions-email"):
			actionPath = r.URL.Path
			raw, _ := io.ReadAll(r.Body)
			body = string(raw)
			assert.Equal(t, "quantify-backend", r.URL.Query().Get("client_id"))
			assert.Equal(t, "http://localhost:3000/login?reset=1", r.URL.Query().Get("redirect_uri"))
			assert.Equal(t, "900", r.URL.Query().Get("lifespan"))
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	client := NewClient(Config{
		BaseURL:                 server.URL,
		Realm:                   "quantify",
		ProvisionerClientID:     "quantify-provisioner",
		ProvisionerClientSecret: "secret",
	})
	require.NoError(t, client.SendActionsEmail(context.Background(), "kc-1", []string{"UPDATE_PASSWORD"}, "quantify-backend", "http://localhost:3000/login?reset=1", 900))
	assert.Equal(t, "/admin/realms/quantify/users/kc-1/execute-actions-email", actionPath)
	assert.JSONEq(t, `["UPDATE_PASSWORD"]`, body)
}

func TestClaimsFromAccessToken(t *testing.T) {
	token := "x.eyJzdWIiOiJhYmMiLCJwcmVmZXJyZWRfdXNlcm5hbWUiOiJxYSIsImVtYWlsIjoicWFAZXhhbXBsZS50ZXN0IiwicmVhbG1fYWNjZXNzIjp7InJvbGVzIjpbIlN0YWZmIl19fQ.y"
	claims, err := ClaimsFromAccessToken(token)
	require.NoError(t, err)
	assert.Equal(t, "abc", claims.Subject)
	assert.Equal(t, "qa", claims.PreferredUsername)
	assert.Equal(t, []string{"Staff"}, claims.RealmAccess.Roles)
}
