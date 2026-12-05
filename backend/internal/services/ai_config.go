package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"syscall"
	"time"

	"inventory/backend/internal/pii"
)

// AI configuration is stored in system settings:
//   - ai_config            JSON AIConfig, never contains secrets
//   - ai_secret_<provider> API key, AES-GCM encrypted with the PII key
//
// Secrets are write-only from the browser: reads return only whether a key is
// set and its last four characters. The decrypted runtime view is served only
// to the AI service's own identity.
const (
	AIConfigKey       = "ai_config"
	AISecretKeyPrefix = "ai_secret_"
)

// AIProviderPreset describes a provider the settings screen can offer.
// Every provider is reached through an OpenAI-compatible chat completions API,
// so one client path in the AI service covers cloud and on-device runtimes.
type AIProviderPreset struct {
	Kind         string   `json:"kind"`
	Label        string   `json:"label"`
	Category     string   `json:"category"` // cloud | local | custom
	BaseURL      string   `json:"baseUrl"`
	DefaultModel string   `json:"defaultModel"`
	Models       []string `json:"models"`
	NeedsKey     bool     `json:"needsKey"`
	KeyURL       string   `json:"keyUrl,omitempty"`
	Note         string   `json:"note,omitempty"`
}

var aiProviderPresets = []AIProviderPreset{
	{Kind: "zai", Label: "Z.AI (GLM)", Category: "cloud", BaseURL: "https://api.z.ai/api/paas/v4/", DefaultModel: "glm-4.5-flash", Models: []string{"glm-4.5-flash", "glm-4.5-air", "glm-4.5", "glm-4.6"}, NeedsKey: true, KeyURL: "https://z.ai/manage-apikey/apikey-list", Note: "glm-4.5-flash is free to use."},
	{Kind: "openai", Label: "OpenAI", Category: "cloud", BaseURL: "https://api.openai.com/v1", DefaultModel: "gpt-4.1-mini", Models: []string{"gpt-4.1-mini", "gpt-4.1", "gpt-4o-mini", "gpt-4o"}, NeedsKey: true, KeyURL: "https://platform.openai.com/api-keys"},
	{Kind: "anthropic", Label: "Anthropic Claude", Category: "cloud", BaseURL: "https://api.anthropic.com/v1/", DefaultModel: "claude-haiku-5-5", Models: []string{"claude-haiku-5-5", "claude-sonnet-5-5", "claude-opus-5-5"}, NeedsKey: true, KeyURL: "https://console.anthropic.com/settings/keys", Note: "Uses Anthropic's OpenAI-compatible endpoint."},
	{Kind: "gemini", Label: "Google Gemini", Category: "cloud", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai/", DefaultModel: "gemini-2.5-flash", Models: []string{"gemini-2.5-flash", "gemini-2.5-flash-lite", "gemini-2.5-pro"}, NeedsKey: true, KeyURL: "https://aistudio.google.com/apikey"},
	{Kind: "openrouter", Label: "OpenRouter", Category: "cloud", BaseURL: "https://openrouter.ai/api/v1", DefaultModel: "openai/gpt-4.1-mini", NeedsKey: true, KeyURL: "https://openrouter.ai/keys", Note: "One key, hundreds of models."},
	{Kind: "groq", Label: "Groq", Category: "cloud", BaseURL: "https://api.groq.com/openai/v1", DefaultModel: "llama-3.3-70b-versatile", NeedsKey: true, KeyURL: "https://console.groq.com/keys"},
	{Kind: "deepseek", Label: "DeepSeek", Category: "cloud", BaseURL: "https://api.deepseek.com/v1", DefaultModel: "deepseek-chat", Models: []string{"deepseek-chat", "deepseek-reasoner"}, NeedsKey: true, KeyURL: "https://platform.deepseek.com/api_keys"},
	{Kind: "ollama", Label: "Ollama", Category: "local", BaseURL: "http://host.docker.internal:11434/v1", DefaultModel: "llama3.2", Models: []string{"llama3.2", "qwen2.5", "gemma3", "mistral"}, Note: "Runs models on this machine. Install from ollama.com, then run `ollama pull llama3.2`."},
	{Kind: "lmstudio", Label: "LM Studio", Category: "local", BaseURL: "http://host.docker.internal:1234/v1", DefaultModel: "local-model", Note: "Start the local server from LM Studio's Developer tab."},
	{Kind: "custom", Label: "Custom (OpenAI-compatible)", Category: "custom", BaseURL: "", DefaultModel: "", Note: "vLLM, LocalAI, Azure OpenAI proxies or any OpenAI-compatible endpoint."},
}

func AIProviderPresets() []AIProviderPreset { return aiProviderPresets }

func aiPreset(kind string) (AIProviderPreset, bool) {
	for _, p := range aiProviderPresets {
		if p.Kind == kind {
			return p, true
		}
	}
	return AIProviderPreset{}, false
}

type AIProviderConfig struct {
	Kind    string `json:"kind"`
	BaseURL string `json:"baseUrl"`
	Model   string `json:"model"`
	// Set on reads only.
	HasKey  bool   `json:"hasKey"`
	KeyHint string `json:"keyHint,omitempty"`
}

type AIFeatures struct {
	Insights    bool `json:"insights"`
	Forecasting bool `json:"forecasting"`
	Churn       bool `json:"churn"`
	Briefing    bool `json:"briefing"`
	Agent       bool `json:"agent"`
}

type AIConfig struct {
	Enabled        bool               `json:"enabled"`
	Primary        string             `json:"primary"`
	Fallback       string             `json:"fallback"`
	Providers      []AIProviderConfig `json:"providers"`
	Features       AIFeatures         `json:"features"`
	Temperature    float64            `json:"temperature"`
	TimeoutSeconds int                `json:"timeoutSeconds"`
	// Configured is false until an administrator saves AI settings; the AI
	// service then keeps using its environment configuration.
	Configured bool `json:"configured"`
}

// AIRuntimeProvider is the decrypted provider view served to the AI service.
type AIRuntimeProvider struct {
	Kind    string `json:"kind"`
	BaseURL string `json:"baseUrl"`
	Model   string `json:"model"`
	APIKey  string `json:"apiKey"`
}

type AIRuntimeConfig struct {
	Configured     bool                `json:"configured"`
	Enabled        bool                `json:"enabled"`
	Providers      []AIRuntimeProvider `json:"providers"` // primary first, then fallback
	Features       AIFeatures          `json:"features"`
	Temperature    float64             `json:"temperature"`
	TimeoutSeconds int                 `json:"timeoutSeconds"`
	WakeUpTime     string              `json:"wakeUpTime"`
	// Business timezone (IANA), so the morning briefing runs at local time.
	Timezone string `json:"timezone"`
}

// AIConfigUpdate is the write payload. APIKeys maps provider kind to a new key;
// ClearKeys lists provider kinds whose stored key is removed.
type AIConfigUpdate struct {
	AIConfig
	APIKeys   map[string]string `json:"apiKeys"`
	ClearKeys []string          `json:"clearKeys"`
}

type AITestResult struct {
	OK        bool     `json:"ok"`
	LatencyMs int64    `json:"latencyMs"`
	Model     string   `json:"model"`
	Reply     string   `json:"reply,omitempty"`
	Error     string   `json:"error,omitempty"`
	Models    []string `json:"models,omitempty"`
}

var ErrAIValidation = errors.New("invalid AI configuration")

func aiValidationError(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrAIValidation, fmt.Sprintf(format, args...))
}

type AIConfigService struct {
	settings SettingsService
	// Outbound probes: cloud presets may only reach public addresses; local
	// and custom endpoints may reach private networks. Neither follows
	// redirects or reaches link-local / cloud-metadata addresses.
	cloudClient *http.Client
	localClient *http.Client
}

func NewAIConfigService(settings SettingsService) *AIConfigService {
	return &AIConfigService{
		settings:    settings,
		cloudClient: guardedClient(false, 60*time.Second),
		localClient: guardedClient(true, 60*time.Second),
	}
}

func defaultAIConfig() AIConfig {
	return AIConfig{
		Enabled:  true,
		Primary:  "zai",
		Features: AIFeatures{Insights: true, Forecasting: true, Churn: true, Briefing: true, Agent: true},
		Providers: []AIProviderConfig{
			{Kind: "zai", BaseURL: "https://api.z.ai/api/paas/v4/", Model: "glm-4.5-flash"},
		},
		Temperature:    0.3,
		TimeoutSeconds: 45,
	}
}

// Get returns the stored configuration with secrets reduced to hints.
func (s *AIConfigService) Get() (AIConfig, error) {
	cfg := defaultAIConfig()
	raw, err := s.settings.GetSetting(AIConfigKey)
	if err == nil && strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return AIConfig{}, fmt.Errorf("decode ai_config: %w", err)
		}
		cfg.Configured = true
	}
	for i := range cfg.Providers {
		key, _ := s.secret(cfg.Providers[i].Kind)
		cfg.Providers[i].HasKey = key != ""
		cfg.Providers[i].KeyHint = keyHint(key)
	}
	return cfg, nil
}

func keyHint(key string) string {
	if len(key) < 8 {
		if key == "" {
			return ""
		}
		return "••••"
	}
	return "••••" + key[len(key)-4:]
}

func (s *AIConfigService) secret(kind string) (string, error) {
	raw, err := s.settings.GetSetting(AISecretKeyPrefix + kind)
	if err != nil || raw == "" {
		return "", nil
	}
	return pii.Decrypt(raw)
}

func validBaseURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("base URL must be an absolute http(s) URL")
	}
	if u.User != nil {
		return errors.New("base URL must not contain credentials")
	}
	return nil
}

func normalizeAIConfig(in AIConfig) (AIConfig, error) {
	out := in
	out.Configured = true
	seen := map[string]bool{}
	providers := make([]AIProviderConfig, 0, len(in.Providers))
	for _, p := range in.Providers {
		p.Kind = strings.TrimSpace(p.Kind)
		if _, ok := aiPreset(p.Kind); !ok {
			return out, aiValidationError("unknown provider %q", p.Kind)
		}
		if seen[p.Kind] {
			return out, aiValidationError("provider %q is listed twice", p.Kind)
		}
		seen[p.Kind] = true
		p.BaseURL = strings.TrimSpace(p.BaseURL)
		p.Model = strings.TrimSpace(p.Model)
		if err := validBaseURL(p.BaseURL); err != nil {
			return out, aiValidationError("%s: %v", p.Kind, err)
		}
		if p.Model == "" || len(p.Model) > 200 {
			return out, aiValidationError("%s: model is required", p.Kind)
		}
		p.HasKey, p.KeyHint = false, ""
		providers = append(providers, p)
	}
	sort.SliceStable(providers, func(i, j int) bool { return providers[i].Kind < providers[j].Kind })
	out.Providers = providers
	if out.Enabled {
		if !seen[out.Primary] {
			return out, aiValidationError("choose a primary provider")
		}
	} else if out.Primary != "" && !seen[out.Primary] {
		out.Primary = ""
	}
	if out.Fallback != "" && (!seen[out.Fallback] || out.Fallback == out.Primary) {
		return out, aiValidationError("fallback must be a different configured provider")
	}
	if out.Temperature < 0 || out.Temperature > 1.5 {
		return out, aiValidationError("temperature must be between 0 and 1.5")
	}
	if out.TimeoutSeconds == 0 {
		out.TimeoutSeconds = 45
	}
	if out.TimeoutSeconds < 5 || out.TimeoutSeconds > 300 {
		return out, aiValidationError("timeout must be between 5 and 300 seconds")
	}
	return out, nil
}

// Save validates and stores the configuration and any key changes.
func (s *AIConfigService) Save(update AIConfigUpdate, userID uint) (AIConfig, error) {
	cfg, err := normalizeAIConfig(update.AIConfig)
	if err != nil {
		return AIConfig{}, err
	}
	for kind, key := range update.APIKeys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if _, ok := aiPreset(kind); !ok {
			return AIConfig{}, aiValidationError("unknown provider %q", kind)
		}
		if len(key) > 4096 {
			return AIConfig{}, aiValidationError("%s: API key is too long", kind)
		}
		if !pii.Enabled() {
			return AIConfig{}, errors.New("cannot store API keys: PII_ENCRYPTION_KEY is not configured")
		}
		sealed, err := pii.Encrypt(key)
		if err != nil {
			return AIConfig{}, err
		}
		if err := s.settings.UpdateSetting(AISecretKeyPrefix+kind, sealed, userID); err != nil {
			return AIConfig{}, err
		}
	}
	for _, kind := range update.ClearKeys {
		if _, ok := aiPreset(kind); !ok {
			continue
		}
		if err := s.settings.UpdateSetting(AISecretKeyPrefix+kind, "", userID); err != nil {
			return AIConfig{}, err
		}
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return AIConfig{}, err
	}
	if err := s.settings.UpdateSetting(AIConfigKey, string(encoded), userID); err != nil {
		return AIConfig{}, err
	}
	return s.Get()
}

// Runtime returns the decrypted, ordered provider list for the AI service.
func (s *AIConfigService) Runtime() (AIRuntimeConfig, error) {
	cfg, err := s.Get()
	if err != nil {
		return AIRuntimeConfig{}, err
	}
	wake, _ := s.settings.GetSetting("ai_wake_up_time")
	if wake == "" {
		wake = "07:00"
	}
	rt := AIRuntimeConfig{
		Configured:     cfg.Configured,
		Enabled:        cfg.Enabled,
		Features:       cfg.Features,
		Temperature:    cfg.Temperature,
		TimeoutSeconds: cfg.TimeoutSeconds,
		WakeUpTime:     wake,
	}
	if tz, _ := s.settings.GetSetting("timezone"); tz != "" {
		rt.Timezone = tz
	} else {
		rt.Timezone = "UTC"
	}
	for _, kind := range []string{cfg.Primary, cfg.Fallback} {
		if kind == "" {
			continue
		}
		for _, p := range cfg.Providers {
			if p.Kind != kind {
				continue
			}
			key, err := s.secret(kind)
			if err != nil {
				return AIRuntimeConfig{}, fmt.Errorf("decrypt %s key: %w", kind, err)
			}
			rt.Providers = append(rt.Providers, AIRuntimeProvider{Kind: p.Kind, BaseURL: p.BaseURL, Model: p.Model, APIKey: key})
		}
	}
	return rt, nil
}

// TestProvider sends a tiny chat completion to a provider. When apiKey is
// empty the stored key is used, so a saved provider can be re-tested.
func (s *AIConfigService) TestProvider(ctx context.Context, p AIProviderConfig, apiKey string) AITestResult {
	res := AITestResult{Model: p.Model}
	if _, ok := aiPreset(p.Kind); !ok {
		res.Error = "unknown provider"
		return res
	}
	if err := validBaseURL(p.BaseURL); err != nil {
		res.Error = err.Error()
		return res
	}
	if strings.TrimSpace(apiKey) == "" {
		apiKey = s.storedKeyFor(p)
	}
	body, _ := json.Marshal(map[string]any{
		"model":      p.Model,
		"max_tokens": 16,
		"messages": []map[string]string{
			{"role": "user", "content": "Reply with the single word: ready"},
		},
	})
	start := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, joinURL(p.BaseURL, "chat/completions"), bytes.NewReader(body))
	if err != nil {
		res.Error = err.Error()
		return res
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := s.clientFor(p.Kind).Do(req)
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = friendlyNetError(err)
		return res
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		res.Error = providerError(resp.StatusCode, data)
		return res
	}
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(data, &out); err != nil || len(out.Choices) == 0 {
		res.Error = "provider returned an unexpected response"
		return res
	}
	res.OK = true
	if out.Model != "" {
		res.Model = out.Model
	}
	res.Reply = strings.TrimSpace(out.Choices[0].Message.Content)
	if len(res.Reply) > 200 {
		res.Reply = res.Reply[:200]
	}
	return res
}

// ListModels asks an OpenAI-compatible endpoint for its model ids.
func (s *AIConfigService) ListModels(ctx context.Context, p AIProviderConfig, apiKey string) ([]string, error) {
	if err := validBaseURL(p.BaseURL); err != nil {
		return nil, aiValidationError("%v", err)
	}
	if strings.TrimSpace(apiKey) == "" {
		apiKey = s.storedKeyFor(p)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, joinURL(p.BaseURL, "models"), nil)
	if err != nil {
		return nil, err
	}
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
	resp, err := s.clientFor(p.Kind).Do(req)
	if err != nil {
		return nil, errors.New(friendlyNetError(err))
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		return nil, errors.New(providerError(resp.StatusCode, data))
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, errors.New("provider returned an unexpected model list")
	}
	ids := make([]string, 0, len(out.Data))
	for _, m := range out.Data {
		if m.ID != "" {
			ids = append(ids, strings.TrimPrefix(m.ID, "models/"))
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func joinURL(base, path string) string {
	return strings.TrimRight(strings.TrimSpace(base), "/") + "/" + path
}

func friendlyNetError(err error) string {
	msg := err.Error()
	switch {
	case errors.Is(err, errBlockedDestination) || strings.Contains(msg, errBlockedDestination.Error()):
		if strings.Contains(msg, "public address") {
			return "Cloud providers must use a public internet address."
		}
		return "This address is not allowed for AI providers."
	case strings.Contains(msg, "connection refused"):
		return "Connection refused. Is the server running at this address?"
	case strings.Contains(msg, "no such host"):
		return "Host not found. Check the base URL."
	case strings.Contains(msg, "deadline exceeded"), strings.Contains(msg, "Timeout"):
		return "The provider did not respond in time."
	}
	return "Could not reach the provider. Check the address."
}

func providerError(status int, body []byte) string {
	var e struct {
		Error any `json:"error"`
	}
	detail := ""
	if json.Unmarshal(body, &e) == nil && e.Error != nil {
		switch v := e.Error.(type) {
		case string:
			detail = v
		case map[string]any:
			if m, ok := v["message"].(string); ok {
				detail = m
			}
		}
	}
	// Only a provider's structured error message is shown; raw response
	// bodies are never echoed (the probe must not become a way to read
	// arbitrary internal pages).
	if len(detail) > 300 {
		detail = detail[:300]
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "The API key was rejected (" + fmt.Sprint(status) + "). " + detail
	case http.StatusNotFound:
		return "Model or endpoint not found (404). " + detail
	case http.StatusTooManyRequests:
		return "Rate limited or out of credit (429). " + detail
	}
	return fmt.Sprintf("Provider error %d. %s", status, detail)
}

// storedKeyFor returns the saved key for a provider only when the probe
// targets the endpoint that key was saved for. Testing a different URL needs
// the key typed in, so a stored (write-only) key can never be sent to an
// arbitrary host.
func (s *AIConfigService) storedKeyFor(p AIProviderConfig) string {
	cfg, err := s.Get()
	if err != nil {
		return ""
	}
	target := normalizeBaseURL(p.BaseURL)
	for _, saved := range cfg.Providers {
		if saved.Kind == p.Kind && normalizeBaseURL(saved.BaseURL) == target {
			key, _ := s.secret(p.Kind)
			return key
		}
	}
	return ""
}

func normalizeBaseURL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host) + strings.TrimRight(u.EscapedPath(), "/")
}

func (s *AIConfigService) clientFor(kind string) *http.Client {
	if preset, ok := aiPreset(kind); ok && preset.Category == "cloud" {
		return s.cloudClient
	}
	return s.localClient
}

// guardedClient checks every address actually dialled (after DNS
// resolution, so rebinding can't bypass it) and never follows redirects.
func guardedClient(allowPrivate bool, timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil {
				return fmt.Errorf("blocked address %q", host)
			}
			return checkProbeIP(ip, allowPrivate)
		},
	}
	transport := &http.Transport{
		Proxy:                 nil,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          10,
		IdleConnTimeout:       60 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

var errBlockedDestination = errors.New("this address is not allowed for AI providers")

func checkProbeIP(ip net.IP, allowPrivate bool) error {
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	switch {
	case ip.IsUnspecified(), ip.IsMulticast(), ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast():
		// Includes 169.254.169.254 (cloud metadata) and fe80::/10.
		return errBlockedDestination
	case ip.Equal(net.ParseIP("fd00:ec2::254")):
		return errBlockedDestination
	}
	if !allowPrivate && (ip.IsLoopback() || ip.IsPrivate()) {
		return fmt.Errorf("%w: cloud providers must use a public address", errBlockedDestination)
	}
	return nil
}
