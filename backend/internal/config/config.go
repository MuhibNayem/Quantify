package config

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/knadh/koanf/parsers/toml"
	"github.com/knadh/koanf/providers/confmap"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"
)

type Config struct {
	DBHost                    string        `koanf:"DB_HOST"`
	DBUser                    string        `koanf:"DB_USER"`
	DBPassword                string        `koanf:"DB_PASSWORD"`
	DBName                    string        `koanf:"DB_NAME"`
	DBPort                    string        `koanf:"DB_PORT"`
	DBMaxOpenConns            int           `koanf:"DB_MAX_OPEN_CONNS"`
	DBMaxIdleConns            int           `koanf:"DB_MAX_IDLE_CONNS"`
	DBConnMaxLifetime         time.Duration `koanf:"DB_CONN_MAX_LIFETIME"`
	DBConnMaxIdleTime         time.Duration `koanf:"DB_CONN_MAX_IDLE_TIME"`
	ServerPort                string        `koanf:"SERVER_PORT"`
	WSAllowedOrigins          []string      `koanf:"WS_ALLOWED_ORIGINS"`
	CORSAllowedOrigins        []string      `koanf:"CORS_ALLOWED_ORIGINS"`
	SMTPHost                  string        `koanf:"SMTP_HOST"`
	SMTPPort                  int           `koanf:"SMTP_PORT"`
	SMTPUser                  string        `koanf:"SMTP_USER"`
	SMTPPass                  string        `koanf:"SMTP_PASS"`
	SMTPSender                string        `koanf:"SMTPSENDER"`
	RedisAddr                 string        `koanf:"REDIS_ADDR"`
	RedisClusterAddrs         []string      `koanf:"REDIS_CLUSTER_ADDRS"`
	RedisPassword             string        `koanf:"REDIS_PASSWORD"`
	RabbitMQURL               string        `koanf:"RABBITMQ_URL"`
	SSLCommerzStoreID         string        `koanf:"SSLCOMMERZ_STORE_ID"`
	SSLCommerzStorePassword   string        `koanf:"SSLCOMMERZ_STORE_PASSWORD"`
	SSLCommerzAPIHost         string        `koanf:"SSLCOMMERZ_API_HOST"`
	SSLCommerzSuccessURL      string        `koanf:"SSLCOMMERZ_SUCCESS_URL"`
	SSLCommerzFailURL         string        `koanf:"SSLCOMMERZ_FAIL_URL"`
	SSLCommerzCancelURL       string        `koanf:"SSLCOMMERZ_CANCEL_URL"`
	SSLCommerzIPNURL          string        `koanf:"SSLCOMMERZ_IPN_URL"`
	BkashAPIKey               string        `koanf:"BKASH_API_KEY"`
	BkashAPISecret            string        `koanf:"BKASH_API_SECRET"`
	BkashUsername             string        `koanf:"BKASH_USERNAME"`
	BkashPassword             string        `koanf:"BKASH_PASSWORD"`
	BkashBaseURL              string        `koanf:"BKASH_BASE_URL"`
	MinioEndpoint             string        `koanf:"MINIO_ENDPOINT"`
	MinioAccessKeyID          string        `koanf:"MINIO_ACCESS_KEY_ID"`
	MinioSecretAccessKey      string        `koanf:"MINIO_SECRET_ACCESS_KEY"`
	MinioBucketName           string        `koanf:"MINIO_BUCKET_NAME"`
	MinioUseTLS               bool          `koanf:"MINIO_USE_TLS"`
	SalesTrendsCacheTTL       time.Duration `koanf:"SALES_TRENDS_CACHE_TTL"`
	InventoryTurnoverCacheTTL time.Duration `koanf:"INVENTORY_TURNOVER_CACHE_TTL"`
	ProfitMarginCacheTTL      time.Duration `koanf:"PROFIT_MARGIN_CACHE_TTL"`
	ConsumerConcurrency       int           `koanf:"CONSUMER_CONCURRENCY"`
	AIServiceURL              string        `koanf:"AI_SERVICE_URL"`
	// Shared secret the backend sends to the AI service (X-AI-Service-Key).
	AIServiceKey          string        `koanf:"AI_SERVICE_SHARED_KEY"`
	AppEnv                string        `koanf:"APP_ENV"`
	OTLPEndpoint          string        `koanf:"OTLP_ENDPOINT"`
	ServiceName           string        `koanf:"SERVICE_NAME"`
	RateLimitRequests     int           `koanf:"RATE_LIMIT_REQUESTS"`
	RateLimitWindow       time.Duration `koanf:"RATE_LIMIT_WINDOW"`
	AuthRateLimitRequests int           `koanf:"AUTH_RATE_LIMIT_REQUESTS"`
	AuthRateLimitWindow   time.Duration `koanf:"AUTH_RATE_LIMIT_WINDOW"`
	TrustedProxies        []string      `koanf:"TRUSTED_PROXIES"`
	MFAEnforcedRoles      []string      `koanf:"MFA_ENFORCED_ROLES"`

	PricingEngine                   bool          `koanf:"PRICING_ENGINE"`
	UOMPurchasing                   bool          `koanf:"UOM_PURCHASING"`
	OfflineIdempotency              bool          `koanf:"OFFLINE_IDEMPOTENCY"`
	KeycloakURL                     string        `koanf:"KEYCLOAK_URL"`
	KeycloakRealm                   string        `koanf:"KEYCLOAK_REALM"`
	KeycloakBackendClientID         string        `koanf:"KEYCLOAK_BACKEND_CLIENT_ID"`
	KeycloakBackendClientSecret     string        `koanf:"KEYCLOAK_BACKEND_CLIENT_SECRET"`
	KeycloakProvisionerClientID     string        `koanf:"KEYCLOAK_PROVISIONER_CLIENT_ID"`
	KeycloakProvisionerClientSecret string        `koanf:"KEYCLOAK_PROVISIONER_CLIENT_SECRET"`
	KeycloakTimeout                 time.Duration `koanf:"KEYCLOAK_TIMEOUT"`
	RoleSyncEnabled                 bool          `koanf:"ROLE_SYNC_ENABLED"`
	RoleSyncInterval                time.Duration `koanf:"ROLE_SYNC_INTERVAL"`
	RetentionEnabled                bool          `koanf:"RETENTION_ENABLED"`
	RetentionDays                   int           `koanf:"RETENTION_DAYS"`
	OIDCIssuerURL                   string        `koanf:"OIDC_ISSUER_URL"`
	OIDCAudience                    string        `koanf:"OIDC_AUDIENCE"`
	OIDCClientID                    string        `koanf:"OIDC_CLIENT_ID"`
	OIDCClientSecret                string        `koanf:"OIDC_CLIENT_SECRET"`
	OIDCRedirectURL                 string        `koanf:"OIDC_REDIRECT_URL"`
	OIDCScopes                      string        `koanf:"OIDC_SCOPES"`
	AppPublicURL                    string        `koanf:"APP_PUBLIC_URL"`
	SessionSecret                   string        `koanf:"SESSION_SECRET"`
	PIIEncryptionKey                string        `koanf:"PII_ENCRYPTION_KEY"`
}

func (c *Config) IdentityIssuerURL() string {
	if c == nil {
		return ""
	}
	if strings.TrimSpace(c.OIDCIssuerURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.OIDCIssuerURL), "/")
	}
	if strings.TrimSpace(c.KeycloakURL) == "" {
		return ""
	}
	return strings.TrimRight(c.KeycloakURL, "/") + "/realms/" + strings.TrimSpace(c.KeycloakRealm)
}

func (c *Config) IdentityClientSecret() string {
	if c == nil {
		return ""
	}
	if strings.TrimSpace(c.OIDCClientSecret) != "" {
		return c.OIDCClientSecret
	}
	return c.KeycloakBackendClientSecret
}

func (c *Config) SessionKey() string {
	if c == nil {
		return ""
	}
	return strings.TrimSpace(c.SessionSecret)
}

func LoadConfig(path string) (*Config, error) {
	k := koanf.New(".")

	_ = k.Load(confmap.Provider(defaults(), "."), nil)

	if path != "" {
		_ = k.Load(file.Provider(path), toml.Parser())
	}

	_ = k.Load(env.Provider("", ".", nil), nil)

	var cfg Config
	if err := k.UnmarshalWithConf("", &cfg, koanf.UnmarshalConf{
		DecoderConfig: &mapstructure.DecoderConfig{
			Result:           &cfg,
			WeaklyTypedInput: true,
			DecodeHook: mapstructure.ComposeDecodeHookFunc(
				mapstructure.StringToTimeDurationHookFunc(),
				mapstructure.StringToSliceHookFunc(","),
			),
		},
	}); err != nil {
		return nil, err
	}

	cfg.WSAllowedOrigins = trimSlice(cfg.WSAllowedOrigins)
	cfg.CORSAllowedOrigins = trimSlice(cfg.CORSAllowedOrigins)
	cfg.RedisClusterAddrs = trimSlice(cfg.RedisClusterAddrs)
	cfg.TrustedProxies = trimSlice(cfg.TrustedProxies)
	cfg.MFAEnforcedRoles = trimSlice(cfg.MFAEnforcedRoles)

	if err := validateCriticalConfig(&cfg); err != nil {
		return nil, fmt.Errorf("config validation failed: %w", err)
	}
	return &cfg, nil
}

func defaults() map[string]any {
	return map[string]any{
		"DB_HOST":                        "localhost",
		"DB_USER":                        "user",
		"DB_PASSWORD":                    "password",
		"DB_NAME":                        "inventory_db",
		"DB_PORT":                        "5432",
		"DB_MAX_OPEN_CONNS":              50,
		"DB_MAX_IDLE_CONNS":              10,
		"DB_CONN_MAX_LIFETIME":           "30m",
		"DB_CONN_MAX_IDLE_TIME":          "5m",
		"SERVER_PORT":                    "8080",
		"WS_ALLOWED_ORIGINS":             "http://localhost:5173,http://localhost:3000,http://127.0.0.1:5173,http://127.0.0.1:3000",
		"CORS_ALLOWED_ORIGINS":           "http://localhost:5173,http://localhost:3000,http://127.0.0.1:5173,http://127.0.0.1:3000",
		"SMTP_HOST":                      "",
		"SMTP_PORT":                      587,
		"SMTP_USER":                      "",
		"SMTP_PASS":                      "",
		"SMTPSENDER":                     "",
		"REDIS_ADDR":                     "",
		"REDIS_CLUSTER_ADDRS":            "redis1:6379,redis2:6379,redis3:6379",
		"REDIS_PASSWORD":                 "redispass",
		"RABBITMQ_URL":                   "",
		"SSLCOMMERZ_STORE_ID":            "",
		"SSLCOMMERZ_STORE_PASSWORD":      "",
		"SSLCOMMERZ_API_HOST":            "https://sandbox.sslcommerz.com",
		"SSLCOMMERZ_SUCCESS_URL":         "http://localhost:8080/payment/success",
		"SSLCOMMERZ_FAIL_URL":            "http://localhost:8080/payment/fail",
		"SSLCOMMERZ_CANCEL_URL":          "http://localhost:8080/payment/cancel",
		"SSLCOMMERZ_IPN_URL":             "http://localhost:8080/payment/ipn",
		"BKASH_API_KEY":                  "",
		"BKASH_API_SECRET":               "",
		"BKASH_USERNAME":                 "",
		"BKASH_PASSWORD":                 "",
		"BKASH_BASE_URL":                 "https://sandbox.bkash.com/v1.2.0-beta",
		"MINIO_ENDPOINT":                 "localhost:9000",
		"MINIO_ACCESS_KEY_ID":            "minioadmin",
		"MINIO_SECRET_ACCESS_KEY":        "minioadmin",
		"MINIO_BUCKET_NAME":              "reports",
		"MINIO_USE_TLS":                  false,
		"SALES_TRENDS_CACHE_TTL":         "5m",
		"INVENTORY_TURNOVER_CACHE_TTL":   "5m",
		"PROFIT_MARGIN_CACHE_TTL":        "5m",
		"CONSUMER_CONCURRENCY":           1,
		"AI_SERVICE_URL":                 "http://localhost:8001",
		"APP_ENV":                        "dev",
		"OTLP_ENDPOINT":                  "",
		"SERVICE_NAME":                   "quantify-backend",
		"RATE_LIMIT_REQUESTS":            300,
		"RATE_LIMIT_WINDOW":              "1m",
		"AUTH_RATE_LIMIT_REQUESTS":       10,
		"AUTH_RATE_LIMIT_WINDOW":         "1m",
		"TRUSTED_PROXIES":                "",
		"MFA_ENFORCED_ROLES":             "Admin,Manager",
		"PRICING_ENGINE":                 false,
		"UOM_PURCHASING":                 false,
		"OFFLINE_IDEMPOTENCY":            false,
		"KEYCLOAK_URL":                   "http://localhost:8081",
		"KEYCLOAK_REALM":                 "quantify",
		"KEYCLOAK_BACKEND_CLIENT_ID":     "quantify-backend",
		"KEYCLOAK_PROVISIONER_CLIENT_ID": "quantify-provisioner",
		"KEYCLOAK_TIMEOUT":               "10s",
		"ROLE_SYNC_ENABLED":              true,
		"ROLE_SYNC_INTERVAL":             "5m",
		"RETENTION_ENABLED":              true,
		"RETENTION_DAYS":                 30,
		"OIDC_ISSUER_URL":                "",
		"OIDC_AUDIENCE":                  "quantify-api",
		"OIDC_CLIENT_ID":                 "quantify-backend",
		"OIDC_CLIENT_SECRET":             "",
		"OIDC_REDIRECT_URL":              "",
		"OIDC_SCOPES":                    "openid profile email",
		"APP_PUBLIC_URL":                 "http://localhost:5175",
		"SESSION_SECRET":                 "",
		"PII_ENCRYPTION_KEY":             "",
	}
}

func trimSlice(s []string) []string {
	out := make([]string, 0, len(s))
	for _, v := range s {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func validateCriticalConfig(cfg *Config) error {
	if cfg.RabbitMQURL == "" {
		return fmt.Errorf("RABBITMQ_URL is required")
	}
	if cfg.DBMaxOpenConns < 0 || cfg.DBMaxIdleConns < 0 {
		return fmt.Errorf("DB_MAX_OPEN_CONNS and DB_MAX_IDLE_CONNS must be non-negative")
	}
	if strings.EqualFold(strings.TrimSpace(cfg.AppEnv), "production") {
		issuer := strings.TrimSpace(cfg.OIDCIssuerURL)
		if issuer == "" {
			return fmt.Errorf("OIDC_ISSUER_URL is required in production")
		}
		parsed, err := url.Parse(issuer)
		if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
			return fmt.Errorf("OIDC_ISSUER_URL must be an absolute https URL in production")
		}
		if strings.TrimSpace(cfg.AIServiceURL) != "" && len(strings.TrimSpace(cfg.AIServiceKey)) < 16 {
			return fmt.Errorf("AI_SERVICE_SHARED_KEY (at least 16 characters) is required in production when AI_SERVICE_URL is set")
		}
	}
	if strings.TrimSpace(cfg.SSLCommerzStorePassword) == "" {
		return fmt.Errorf("SSLCOMMERZ_STORE_PASSWORD is required (set in env or .env)")
	}

	disallowedSecrets := map[string][]string{
		"SESSION_SECRET":          {"my_secret_key", "secret", "changeme", "password", "12345", "", "change-me-session-secret-at-least-32-chars"},
		"MINIO_ACCESS_KEY_ID":     {"minioadmin", "minioadmin4321"},
		"MINIO_SECRET_ACCESS_KEY": {"minioadmin", "minioadmin4321"},
	}

	for field, badValues := range disallowedSecrets {
		actual := strings.TrimSpace(secretValueFor(cfg, field))
		for _, bad := range badValues {
			if actual == bad {
				return fmt.Errorf("%s must not use default value %q (set a strong unique value)", field, bad)
			}
		}
	}
	return nil
}

func secretValueFor(c *Config, field string) string {
	switch field {
	case "SESSION_SECRET":
		return c.SessionSecret
	case "MINIO_ACCESS_KEY_ID":
		return c.MinioAccessKeyID
	case "MINIO_SECRET_ACCESS_KEY":
		return c.MinioSecretAccessKey
	}
	return ""
}
