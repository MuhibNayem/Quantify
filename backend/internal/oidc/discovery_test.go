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
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The identity provider is reached internally but advertises a public issuer
// (e.g. Keycloak behind Docker: keycloak:8080 vs localhost:8081). Tokens carry
// the public issuer and must still verify, fetching keys via the internal URL.
func TestVerifyAccessTokenWithPublicIssuerBehindInternalURL(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	const public = "http://public.invalid/realms/quantify"
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                 public,
				"authorization_endpoint": public + "/auth",
				"token_endpoint":         public + "/token",
				"userinfo_endpoint":      public + "/userinfo",
				"jwks_uri":               public + "/certs",
			})
		case "/certs":
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]any{{
				"kty": "RSA", "kid": "k", "use": "sig", "alg": "RS256",
				"n": base64.RawURLEncoding.EncodeToString(key.PublicKey.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.PublicKey.E)).Bytes()),
			}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	sign := func(iss string) string {
		tok := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
			"iss": iss, "aud": "quantify-api", "sub": "svc",
			"exp": time.Now().Add(time.Minute).Unix(),
		})
		tok.Header["kid"] = "k"
		s, err := tok.SignedString(key)
		require.NoError(t, err)
		return s
	}
	p := New(Config{IssuerURL: server.URL, Audience: "quantify-api", ClientID: "quantify-backend"})

	claims, err := p.VerifyAccessToken(context.Background(), sign(public))
	require.NoError(t, err)
	assert.Equal(t, "svc", claims.Subject)

	_, err = p.VerifyAccessToken(context.Background(), sign("http://evil.invalid/realms/quantify"))
	require.Error(t, err, "tokens from any other issuer must be rejected")

	authURL, err := p.AuthorizationURL("s", "n", "verifier-verifier-verifier-verifier-verifier")
	require.NoError(t, err)
	assert.Contains(t, authURL, public+"/auth", "browser redirects keep the public authorization endpoint")
}
