package services

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/pii"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type memSettings struct{ m map[string]string }

func (s *memSettings) GetAllSettings() (map[string][]domain.SystemSetting, error) { return nil, nil }
func (s *memSettings) GetPublicSettings() (map[string]string, error)              { return nil, nil }
func (s *memSettings) GetSetting(k string) (string, error) {
	v, ok := s.m[k]
	if !ok {
		return "", errors.New("not found")
	}
	return v, nil
}
func (s *memSettings) UpdateSetting(k, v string, _ uint) error { s.m[k] = v; return nil }

func newAITestService(t *testing.T) (*AIConfigService, *memSettings) {
	t.Helper()
	require.NoError(t, pii.Init("test-secret-for-ai-config"))
	t.Cleanup(func() { _ = pii.Init("") })
	store := &memSettings{m: map[string]string{}}
	return NewAIConfigService(store), store
}

func validUpdate() AIConfigUpdate {
	return AIConfigUpdate{
		AIConfig: AIConfig{
			Enabled:  true,
			Primary:  "openai",
			Fallback: "ollama",
			Providers: []AIProviderConfig{
				{Kind: "openai", BaseURL: "https://api.openai.com/v1", Model: "gpt-4.1-mini"},
				{Kind: "ollama", BaseURL: "http://host.docker.internal:11434/v1", Model: "llama3.2"},
			},
			Features:    AIFeatures{Insights: true, Forecasting: true},
			Temperature: 0.2,
		},
		APIKeys: map[string]string{"openai": "sk-test-1234567890abcd"},
	}
}

func TestAIConfigDefaultsWhenUnconfigured(t *testing.T) {
	svc, _ := newAITestService(t)
	cfg, err := svc.Get()
	require.NoError(t, err)
	assert.False(t, cfg.Configured)
	assert.Equal(t, "zai", cfg.Primary)
}

func TestAIConfigKeysAreEncryptedAndNeverReturned(t *testing.T) {
	svc, store := newAITestService(t)
	cfg, err := svc.Save(validUpdate(), 1)
	require.NoError(t, err)

	stored := store.m[AISecretKeyPrefix+"openai"]
	assert.True(t, pii.IsEncrypted(stored), "key must be encrypted at rest")
	assert.NotContains(t, stored, "sk-test")
	assert.NotContains(t, store.m[AIConfigKey], "sk-test", "config JSON must not hold keys")

	encoded, _ := json.Marshal(cfg)
	assert.NotContains(t, string(encoded), "sk-test-1234567890abcd")
	for _, p := range cfg.Providers {
		if p.Kind == "openai" {
			assert.True(t, p.HasKey)
			assert.Equal(t, "••••abcd", p.KeyHint)
		} else {
			assert.False(t, p.HasKey)
		}
	}
}

func TestAIRuntimeOrdersPrimaryThenFallbackWithDecryptedKeys(t *testing.T) {
	svc, _ := newAITestService(t)
	_, err := svc.Save(validUpdate(), 1)
	require.NoError(t, err)
	rt, err := svc.Runtime()
	require.NoError(t, err)
	require.Len(t, rt.Providers, 2)
	assert.Equal(t, "openai", rt.Providers[0].Kind)
	assert.Equal(t, "sk-test-1234567890abcd", rt.Providers[0].APIKey)
	assert.Equal(t, "ollama", rt.Providers[1].Kind)
	assert.Equal(t, "", rt.Providers[1].APIKey)
	assert.Equal(t, "07:00", rt.WakeUpTime)
}

func TestAIConfigClearKeyAndKeepExistingKey(t *testing.T) {
	svc, _ := newAITestService(t)
	_, err := svc.Save(validUpdate(), 1)
	require.NoError(t, err)

	keep := validUpdate()
	keep.APIKeys = nil // saving without a new key keeps the stored one
	cfg, err := svc.Save(keep, 1)
	require.NoError(t, err)
	assert.True(t, cfg.Providers[1].HasKey || cfg.Providers[0].HasKey)

	clear := validUpdate()
	clear.APIKeys = nil
	clear.ClearKeys = []string{"openai"}
	cfg, err = svc.Save(clear, 1)
	require.NoError(t, err)
	for _, p := range cfg.Providers {
		assert.False(t, p.HasKey)
	}
}

func TestAIConfigValidation(t *testing.T) {
	svc, _ := newAITestService(t)
	cases := map[string]func(u *AIConfigUpdate){
		"unknown provider":   func(u *AIConfigUpdate) { u.Providers[0].Kind = "skynet" },
		"bad url scheme":     func(u *AIConfigUpdate) { u.Providers[0].BaseURL = "file:///etc/passwd" },
		"credentials in url": func(u *AIConfigUpdate) { u.Providers[0].BaseURL = "https://a:b@example.com/v1" },
		"missing model":      func(u *AIConfigUpdate) { u.Providers[0].Model = " " },
		"primary missing":    func(u *AIConfigUpdate) { u.Primary = "gemini" },
		"fallback same":      func(u *AIConfigUpdate) { u.Fallback = u.Primary },
		"temperature":        func(u *AIConfigUpdate) { u.Temperature = 3 },
	}
	for name, mutate := range cases {
		u := validUpdate()
		mutate(&u)
		_, err := svc.Save(u, 1)
		assert.ErrorIs(t, err, ErrAIValidation, name)
	}
}

func TestAIConfigRefusesKeysWithoutEncryption(t *testing.T) {
	svc, store := newAITestService(t)
	require.NoError(t, pii.Init(""))
	_, err := svc.Save(validUpdate(), 1)
	require.Error(t, err)
	_, saved := store.m[AISecretKeyPrefix+"openai"]
	assert.False(t, saved, "plaintext keys must never be written")
}

func TestAITestProviderAndListModels(t *testing.T) {
	svc, _ := newAITestService(t)
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch {
		case strings.HasSuffix(r.URL.Path, "/chat/completions"):
			_, _ = w.Write([]byte(`{"model":"m1","choices":[{"message":{"content":"ready"}}]}`))
		case strings.HasSuffix(r.URL.Path, "/models"):
			_, _ = w.Write([]byte(`{"data":[{"id":"b"},{"id":"models/a"}]}`))
		}
	}))
	defer srv.Close()
	p := AIProviderConfig{Kind: "custom", BaseURL: srv.URL + "/v1", Model: "m1"}

	res := svc.TestProvider(context.Background(), p, "k-123")
	assert.True(t, res.OK, res.Error)
	assert.Equal(t, "ready", res.Reply)
	assert.Equal(t, "Bearer k-123", gotAuth)

	models, err := svc.ListModels(context.Background(), p, "")
	require.NoError(t, err)
	assert.Equal(t, []string{"a", "b"}, models)
}

func TestAITestProviderReportsRejectedKey(t *testing.T) {
	svc, _ := newAITestService(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key"}}`))
	}))
	defer srv.Close()
	res := svc.TestProvider(context.Background(), AIProviderConfig{Kind: "custom", BaseURL: srv.URL, Model: "x"}, "bad")
	assert.False(t, res.OK)
	assert.Contains(t, res.Error, "API key was rejected")
	assert.Contains(t, res.Error, "Incorrect API key")
}

func TestAIProbeBlocksDangerousDestinations(t *testing.T) {
	svc, _ := newAITestService(t)
	// A cloud preset may not be pointed at a private / loopback address.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ready"}}]}`))
	}))
	defer srv.Close()
	res := svc.TestProvider(context.Background(), AIProviderConfig{Kind: "openai", BaseURL: srv.URL, Model: "m"}, "k")
	assert.False(t, res.OK)
	assert.Contains(t, res.Error, "public internet address")

	// Link-local / cloud metadata is blocked for every provider kind.
	assert.ErrorIs(t, checkProbeIP(net.ParseIP("169.254.169.254"), true), errBlockedDestination)
	assert.ErrorIs(t, checkProbeIP(net.ParseIP("fd00:ec2::254"), true), errBlockedDestination)
	assert.ErrorIs(t, checkProbeIP(net.ParseIP("127.0.0.1"), false), errBlockedDestination)
	assert.NoError(t, checkProbeIP(net.ParseIP("192.168.1.20"), true), "LAN model servers are fine for local/custom")
	assert.NoError(t, checkProbeIP(net.ParseIP("8.8.8.8"), false))
}

func TestStoredKeyIsNeverSentToAnotherHost(t *testing.T) {
	svc, _ := newAITestService(t)
	var gotAuth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = append(gotAuth, r.Header.Get("Authorization"))
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ready"}}]}`))
	}))
	defer srv.Close()
	_, err := svc.Save(AIConfigUpdate{
		AIConfig: AIConfig{Enabled: true, Primary: "custom", Providers: []AIProviderConfig{{Kind: "custom", BaseURL: srv.URL + "/v1", Model: "m"}}},
		APIKeys:  map[string]string{"custom": "stored-secret-key"},
	}, 1)
	require.NoError(t, err)

	// Same endpoint: the stored key is used.
	svc.TestProvider(context.Background(), AIProviderConfig{Kind: "custom", BaseURL: srv.URL + "/v1/", Model: "m"}, "")
	// Different endpoint (attacker-controlled): no key is sent.
	svc.TestProvider(context.Background(), AIProviderConfig{Kind: "custom", BaseURL: srv.URL + "/other", Model: "m"}, "")
	require.Len(t, gotAuth, 2)
	assert.Equal(t, "Bearer stored-secret-key", gotAuth[0])
	assert.Equal(t, "", gotAuth[1])
}

func TestAIProbeDoesNotFollowRedirectsOrEchoBodies(t *testing.T) {
	svc, _ := newAITestService(t)
	hit := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer target.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirect.Close()
	res := svc.TestProvider(context.Background(), AIProviderConfig{Kind: "custom", BaseURL: redirect.URL, Model: "m"}, "k")
	assert.False(t, res.OK)
	assert.False(t, hit, "redirects are not followed")

	secretPage := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("internal admin page: db_password=hunter2"))
	}))
	defer secretPage.Close()
	res = svc.TestProvider(context.Background(), AIProviderConfig{Kind: "custom", BaseURL: secretPage.URL, Model: "m"}, "k")
	assert.NotContains(t, res.Error, "hunter2", "raw upstream bodies are not echoed")
}
