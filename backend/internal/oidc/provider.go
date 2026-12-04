package oidc

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	coreoidc "github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

type Config struct {
	IssuerURL    string
	Audience     string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	Scopes       []string
}

type Provider struct {
	cfg Config

	mu       sync.Mutex
	provider *coreoidc.Provider
	verifier *coreoidc.IDTokenVerifier
	loadErr  error
	retryAt  time.Time
}

type Claims struct {
	Subject           string
	PreferredUsername string
	Email             string
	GivenName         string
	FamilyName        string
	RealmRoles        []string
	Audience          []string
	Issuer            string
	Expiry            time.Time
}

func New(cfg Config) *Provider {
	cfg.IssuerURL = strings.TrimRight(strings.TrimSpace(cfg.IssuerURL), "/")
	return &Provider{cfg: cfg}
}

func (p *Provider) Configured() bool {
	return p != nil && p.cfg.IssuerURL != ""
}

func (p *Provider) load(ctx context.Context) (*coreoidc.Provider, *coreoidc.IDTokenVerifier, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.provider != nil && p.verifier != nil {
		return p.provider, p.verifier, nil
	}
	if p.cfg.IssuerURL == "" {
		return nil, nil, fmt.Errorf("oidc issuer is not configured")
	}
	if p.loadErr != nil && time.Now().Before(p.retryAt) {
		return nil, nil, p.loadErr
	}
	provider, err := coreoidc.NewProvider(ctx, p.cfg.IssuerURL)
	if err != nil {
		p.loadErr = err
		p.retryAt = time.Now().Add(30 * time.Second)
		return nil, nil, err
	}
	p.provider = provider
	p.verifier = provider.Verifier(&coreoidc.Config{SkipClientIDCheck: true})
	p.loadErr = nil
	p.retryAt = time.Time{}
	return p.provider, p.verifier, nil
}

func (p *Provider) VerifyAccessToken(ctx context.Context, rawToken string) (*Claims, error) {
	provider, verifier, err := p.load(ctx)
	if err != nil {
		return nil, err
	}
	token, err := verifier.Verify(ctx, rawToken)
	if err != nil {
		return nil, fmt.Errorf("verify access token: %w", err)
	}
	if err := p.checkAudience(token.Audience, p.cfg.Audience); err != nil {
		return nil, err
	}

	var payload struct {
		Subject           string `json:"sub"`
		PreferredUsername string `json:"preferred_username"`
		Email             string `json:"email"`
		GivenName         string `json:"given_name"`
		FamilyName        string `json:"family_name"`
		RealmAccess       struct {
			Roles []string `json:"roles"`
		} `json:"realm_access"`
	}
	if err := token.Claims(&payload); err != nil {
		return nil, fmt.Errorf("decode access token claims: %w", err)
	}

	claims := &Claims{
		Subject:           payload.Subject,
		PreferredUsername: payload.PreferredUsername,
		Email:             payload.Email,
		GivenName:         payload.GivenName,
		FamilyName:        payload.FamilyName,
		RealmRoles:        payload.RealmAccess.Roles,
		Audience:          token.Audience,
		Issuer:            token.Issuer,
		Expiry:            token.Expiry,
	}

	if claims.Subject == "" {
		info, err := provider.UserInfo(ctx, oauth2.StaticTokenSource(&oauth2.Token{AccessToken: rawToken}))
		if err != nil {
			return nil, fmt.Errorf("resolve token subject through userinfo: %w", err)
		}
		claims.Subject = info.Subject
		if info.Email != "" {
			claims.Email = info.Email
		}
		var infoPayload struct {
			PreferredUsername string `json:"preferred_username"`
			GivenName         string `json:"given_name"`
			FamilyName        string `json:"family_name"`
			RealmAccess       struct {
				Roles []string `json:"roles"`
			} `json:"realm_access"`
		}
		if err := info.Claims(&infoPayload); err == nil {
			if infoPayload.PreferredUsername != "" {
				claims.PreferredUsername = infoPayload.PreferredUsername
			}
			if infoPayload.GivenName != "" {
				claims.GivenName = infoPayload.GivenName
			}
			if infoPayload.FamilyName != "" {
				claims.FamilyName = infoPayload.FamilyName
			}
			if len(infoPayload.RealmAccess.Roles) > 0 {
				claims.RealmRoles = infoPayload.RealmAccess.Roles
			}
		}
	}
	if claims.Subject == "" {
		return nil, fmt.Errorf("access token has no subject")
	}
	return claims, nil
}

func (p *Provider) VerifyIDToken(ctx context.Context, rawToken string) (*Claims, error) {
	_, verifier, err := p.load(ctx)
	if err != nil {
		return nil, err
	}
	token, err := verifier.Verify(ctx, rawToken)
	if err != nil {
		return nil, fmt.Errorf("verify id token: %w", err)
	}
	if err := p.checkAudience(token.Audience, p.cfg.ClientID); err != nil {
		return nil, err
	}
	var payload struct {
		Subject           string `json:"sub"`
		PreferredUsername string `json:"preferred_username"`
		Email             string `json:"email"`
		GivenName         string `json:"given_name"`
		FamilyName        string `json:"family_name"`
		RealmAccess       struct {
			Roles []string `json:"roles"`
		} `json:"realm_access"`
	}
	if err := token.Claims(&payload); err != nil {
		return nil, fmt.Errorf("decode id token claims: %w", err)
	}
	if payload.Subject == "" {
		payload.Subject = token.Subject
	}
	return &Claims{
		Subject:           payload.Subject,
		PreferredUsername: payload.PreferredUsername,
		Email:             payload.Email,
		GivenName:         payload.GivenName,
		FamilyName:        payload.FamilyName,
		RealmRoles:        payload.RealmAccess.Roles,
		Audience:          token.Audience,
		Issuer:            token.Issuer,
		Expiry:            token.Expiry,
	}, nil
}

func (p *Provider) checkAudience(audience []string, required string) error {
	if len(audience) == 0 {
		return fmt.Errorf("token has no audience")
	}
	if required == "" {
		return fmt.Errorf("token audience is not configured")
	}
	for _, aud := range audience {
		if aud == required {
			return nil
		}
	}
	return fmt.Errorf("token audience is not allowed")
}

func (p *Provider) AuthorizationURL(state, nonce, codeVerifier string) (string, error) {
	provider, _, err := p.load(context.Background())
	if err != nil {
		return "", err
	}
	cfg := p.oauth2Config(provider)
	opts := []oauth2.AuthCodeOption{
		oauth2.SetAuthURLParam("nonce", nonce),
		oauth2.S256ChallengeOption(codeVerifier),
	}
	return cfg.AuthCodeURL(state, opts...), nil
}

func (p *Provider) ExchangeCode(ctx context.Context, code, codeVerifier, redirectURI string) (*Claims, *oauth2.Token, error) {
	provider, _, err := p.load(ctx)
	if err != nil {
		return nil, nil, err
	}
	cfg := p.oauth2Config(provider)
	if redirectURI != "" {
		cfg.RedirectURL = redirectURI
	}
	if cfg.RedirectURL == "" {
		return nil, nil, fmt.Errorf("redirect URI is required for authorization code exchange")
	}
	token, err := cfg.Exchange(ctx, code, oauth2.SetAuthURLParam("code_verifier", codeVerifier))
	if err != nil {
		return nil, nil, fmt.Errorf("exchange authorization code: %w", err)
	}
	rawIDToken, ok := token.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		return nil, nil, fmt.Errorf("token response has no id_token")
	}
	claims, err := p.VerifyIDToken(ctx, rawIDToken)
	if err != nil {
		return nil, nil, err
	}
	return claims, token, nil
}

func (p *Provider) oauth2Config(provider *coreoidc.Provider) *oauth2.Config {
	scopes := p.cfg.Scopes
	if len(scopes) == 0 {
		scopes = []string{coreoidc.ScopeOpenID, "profile", "email"}
	}
	return &oauth2.Config{
		ClientID:     p.cfg.ClientID,
		ClientSecret: p.cfg.ClientSecret,
		Endpoint:     provider.Endpoint(),
		RedirectURL:  p.cfg.RedirectURL,
		Scopes:       scopes,
	}
}

func (p *Provider) Issuer() string {
	return p.cfg.IssuerURL
}

func (p *Provider) JWKSURL() string {
	if !p.Configured() {
		return ""
	}
	u, err := url.Parse(p.cfg.IssuerURL)
	if err != nil {
		return ""
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/protocol/openid-connect/certs"
	return u.String()
}
