package oidc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	coreoidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

// discoveryDocument is the subset of /.well-known/openid-configuration we use.
type discoveryDocument struct {
	Issuer        string   `json:"issuer"`
	AuthURL       string   `json:"authorization_endpoint"`
	TokenURL      string   `json:"token_endpoint"`
	DeviceAuthURL string   `json:"device_authorization_endpoint"`
	UserInfoURL   string   `json:"userinfo_endpoint"`
	JWKSURL       string   `json:"jwks_uri"`
	Algorithms    []string `json:"id_token_signing_alg_values_supported"`
}

// discoverProvider loads the OIDC provider from configuredURL.
//
// In containerised deployments the backend reaches the identity provider on an
// internal address (http://keycloak:8080/realms/x) while the provider stamps
// tokens with its public issuer (http://localhost:8081/realms/x). go-oidc's
// NewProvider rejects that mismatch, and the discovered JWKS/token/userinfo URLs
// point at the public host, which is often unreachable from inside the network.
//
// We trust the issuer advertised by the discovery document fetched from the
// configured (operator-controlled) URL, keep the authorization endpoint public
// for browser redirects, and rewrite server-to-server endpoints onto the
// configured base so key fetches and code exchanges stay on the internal network.
func discoverProvider(ctx context.Context, configuredURL string) (*coreoidc.Provider, error) {
	configuredURL = strings.TrimRight(configuredURL, "/")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, configuredURL+"/.well-known/openid-configuration", nil)
	if err != nil {
		return nil, err
	}
	client := http.DefaultClient
	if c, ok := ctx.Value(oauth2.HTTPClient).(*http.Client); ok && c != nil {
		client = c
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("oidc discovery: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("oidc discovery: read body: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("oidc discovery: %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var doc discoveryDocument
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("oidc discovery: decode: %w", err)
	}
	issuer := strings.TrimRight(doc.Issuer, "/")
	if issuer == "" || doc.JWKSURL == "" {
		return nil, fmt.Errorf("oidc discovery: document is missing issuer or jwks_uri")
	}

	internal := func(u string) string {
		if issuer != configuredURL && strings.HasPrefix(u, issuer) {
			return configuredURL + strings.TrimPrefix(u, issuer)
		}
		return u
	}
	pc := &coreoidc.ProviderConfig{
		IssuerURL:     issuer,
		AuthURL:       doc.AuthURL,
		TokenURL:      internal(doc.TokenURL),
		DeviceAuthURL: internal(doc.DeviceAuthURL),
		UserInfoURL:   internal(doc.UserInfoURL),
		JWKSURL:       internal(doc.JWKSURL),
		Algorithms:    doc.Algorithms,
	}
	return pc.NewProvider(ctx), nil
}
