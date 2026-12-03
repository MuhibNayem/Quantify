package oidc

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testProvider struct {
	server *httptest.Server
	key    *rsa.PrivateKey
}

func newTestProvider(t *testing.T) *testProvider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	tp := &testProvider{key: key}
	tp.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 tp.server.URL,
				"authorization_endpoint": tp.server.URL + "/authorize",
				"token_endpoint":         tp.server.URL + "/token",
				"userinfo_endpoint":      tp.server.URL + "/userinfo",
				"jwks_uri":               tp.server.URL + "/certs",
			})
		case "/certs":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"keys": []map[string]any{{
					"kty": "RSA",
					"kid": "test-key",
					"use": "sig",
					"alg": "RS256",
					"n":   base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
					"e":   base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
				}},
			})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":                "subject-2",
				"preferred_username": "userinfo-user",
				"email":              "userinfo@example.test",
			})
		case "/token":
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			assert.Equal(t, "authorization-code", r.Form.Get("code"))
			assert.Equal(t, "verifier-123", r.Form.Get("code_verifier"))
			idToken := tp.signToken(t, map[string]any{
				"iss": tp.server.URL,
				"aud": "quantify-backend",
				"sub": "code-subject",
				"exp": time.Now().Add(time.Minute).Unix(),
			})
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "access-token",
				"token_type":   "Bearer",
				"id_token":     idToken,
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(tp.server.Close)
	return tp
}

func (tp *testProvider) signToken(t *testing.T, claims map[string]any) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims(claims))
	token.Header["kid"] = "test-key"
	signed, err := token.SignedString(tp.key)
	require.NoError(t, err)
	return signed
}

func (tp *testProvider) provider() *Provider {
	return New(Config{
		IssuerURL:    tp.server.URL,
		Audience:     "quantify-api",
		ClientID:     "quantify-backend",
		ClientSecret: "client-secret",
		RedirectURL:  "https://app.example.test/auth/callback",
		Scopes:       []string{"openid", "profile", "email"},
	})
}

func TestVerifyAccessToken(t *testing.T) {
	tp := newTestProvider(t)
	token := tp.signToken(t, map[string]any{
		"iss":                tp.server.URL,
		"aud":                "quantify-api",
		"sub":                "subject-1",
		"preferred_username": "qa",
		"email":              "qa@example.test",
		"realm_access":       map[string]any{"roles": []string{"Staff"}},
		"exp":                time.Now().Add(time.Minute).Unix(),
	})

	claims, err := tp.provider().VerifyAccessToken(context.Background(), token)
	require.NoError(t, err)
	assert.Equal(t, "subject-1", claims.Subject)
	assert.Equal(t, "qa", claims.PreferredUsername)
	assert.Equal(t, []string{"Staff"}, claims.RealmRoles)
}

func TestVerifyAccessTokenUsesUserInfoWhenSubjectIsLightweight(t *testing.T) {
	tp := newTestProvider(t)
	token := tp.signToken(t, map[string]any{
		"iss": tp.server.URL,
		"aud": "quantify-api",
		"exp": time.Now().Add(time.Minute).Unix(),
	})

	claims, err := tp.provider().VerifyAccessToken(context.Background(), token)
	require.NoError(t, err)
	assert.Equal(t, "subject-2", claims.Subject)
	assert.Equal(t, "userinfo-user", claims.PreferredUsername)
}

func TestVerifyAccessTokenRejectsWrongAudience(t *testing.T) {
	tp := newTestProvider(t)
	token := tp.signToken(t, map[string]any{
		"iss": tp.server.URL,
		"aud": "other-client",
		"sub": "subject-1",
		"exp": time.Now().Add(time.Minute).Unix(),
	})

	_, err := tp.provider().VerifyAccessToken(context.Background(), token)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "audience")
}

func TestVerifyAccessTokenRejectsIDTokenAudience(t *testing.T) {
	tp := newTestProvider(t)
	token := tp.signToken(t, map[string]any{
		"iss": tp.server.URL,
		"aud": "quantify-backend",
		"sub": "subject-1",
		"exp": time.Now().Add(time.Minute).Unix(),
	})

	_, err := tp.provider().VerifyAccessToken(context.Background(), token)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "audience")
}

func TestVerifyAccessTokenRejectsExpiredToken(t *testing.T) {
	tp := newTestProvider(t)
	token := tp.signToken(t, map[string]any{
		"iss": tp.server.URL,
		"aud": "quantify-api",
		"sub": "subject-1",
		"exp": time.Now().Add(-time.Minute).Unix(),
	})

	_, err := tp.provider().VerifyAccessToken(context.Background(), token)
	require.Error(t, err)
}

func TestExchangeCodeVerifiesIDToken(t *testing.T) {
	tp := newTestProvider(t)
	claims, token, err := tp.provider().ExchangeCode(context.Background(), "authorization-code", "verifier-123", "")
	require.NoError(t, err)
	require.NotNil(t, token)
	assert.Equal(t, "code-subject", claims.Subject)
}

func TestAuthorizationURLUsesPKCEAndNonce(t *testing.T) {
	tp := newTestProvider(t)
	raw, err := tp.provider().AuthorizationURL("state", "nonce", "verifier-123")
	require.NoError(t, err)
	assert.True(t, strings.Contains(raw, "code_challenge="))
	assert.True(t, strings.Contains(raw, "code_challenge_method=S256"))
	assert.True(t, strings.Contains(raw, "nonce=nonce"))
	assert.True(t, strings.Contains(raw, "state=state"))
}
