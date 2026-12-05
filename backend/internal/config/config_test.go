package config

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateConfig_RejectsDefaultSessionSecret(t *testing.T) {
	cfg := &Config{SessionSecret: "my_secret_key", MinioAccessKeyID: "unique_minio", MinioSecretAccessKey: "unique_minio_secret", RabbitMQURL: "amqp://x", SSLCommerzStorePassword: "unique_sslc"}
	err := validateCriticalConfig(cfg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "SESSION_SECRET")
}

func TestValidateConfig_RejectsPlaceholderSessionSecret(t *testing.T) {
	cfg := &Config{SessionSecret: "change-me-session-secret-at-least-32-chars", MinioAccessKeyID: "u", MinioSecretAccessKey: "u", RabbitMQURL: "amqp://x", SSLCommerzStorePassword: "uniquesslc"}
	err := validateCriticalConfig(cfg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "SESSION_SECRET")
}

func TestValidateConfig_RejectsDefaultMinioSecrets(t *testing.T) {
	cfg := &Config{SessionSecret: "unique", MinioAccessKeyID: "minioadmin", MinioSecretAccessKey: "minioadmin", RabbitMQURL: "amqp://x", SSLCommerzStorePassword: "unique"}
	err := validateCriticalConfig(cfg)
	assert.Error(t, err)
}

func TestValidateConfig_RejectsDockerComposeMinioCreds(t *testing.T) {
	cfg := &Config{SessionSecret: "unique", MinioAccessKeyID: "minioadmin4321", MinioSecretAccessKey: "minioadmin4321", RabbitMQURL: "amqp://x", SSLCommerzStorePassword: "unique"}
	err := validateCriticalConfig(cfg)
	assert.Error(t, err)
}

func TestValidateConfig_AcceptsUniqueSecrets(t *testing.T) {
	cfg := &Config{SessionSecret: "u1", MinioAccessKeyID: "u3", MinioSecretAccessKey: "u4", RabbitMQURL: "amqp://x", SSLCommerzStorePassword: "uniquesslc"}
	assert.NoError(t, validateCriticalConfig(cfg))
}

func TestValidateConfig_RejectsEmptySSLCommerzPassword(t *testing.T) {
	cfg := &Config{SessionSecret: "u1", MinioAccessKeyID: "u3", MinioSecretAccessKey: "u4", RabbitMQURL: "amqp://x", SSLCommerzStorePassword: ""}
	err := validateCriticalConfig(cfg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "SSLCOMMERZ_STORE_PASSWORD")
}

func TestValidateConfig_RejectsEmptySessionSecret(t *testing.T) {
	cfg := &Config{SessionSecret: "", MinioAccessKeyID: "u", MinioSecretAccessKey: "u", RabbitMQURL: "amqp://x", SSLCommerzStorePassword: "uniquesslc"}
	err := validateCriticalConfig(cfg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "SESSION_SECRET")
}

func TestValidateConfig_RejectsNegativeDatabasePool(t *testing.T) {
	cfg := &Config{
		SessionSecret: "u1", MinioAccessKeyID: "u3", MinioSecretAccessKey: "u4",
		RabbitMQURL: "amqp://x", SSLCommerzStorePassword: "uniquesslc",
		DBMaxOpenConns: -1,
	}
	err := validateCriticalConfig(cfg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "DB_MAX_OPEN_CONNS")
}

func TestLoadConfig_DatabasePoolDefaults(t *testing.T) {
	t.Setenv("RABBITMQ_URL", "amqp://x")
	t.Setenv("SSLCOMMERZ_STORE_PASSWORD", "uniquesslc")
	t.Setenv("SESSION_SECRET", "u1")
	t.Setenv("MINIO_ACCESS_KEY_ID", "u3")
	t.Setenv("MINIO_SECRET_ACCESS_KEY", "u4")

	cfg, err := LoadConfig("")
	assert.NoError(t, err)
	assert.Equal(t, 50, cfg.DBMaxOpenConns)
	assert.Equal(t, 10, cfg.DBMaxIdleConns)
	assert.Equal(t, "30m0s", cfg.DBConnMaxLifetime.String())
	assert.Equal(t, "5m0s", cfg.DBConnMaxIdleTime.String())
	assert.True(t, cfg.RoleSyncEnabled)
	assert.Equal(t, "5m0s", cfg.RoleSyncInterval.String())
	assert.True(t, cfg.RetentionEnabled)
	assert.Equal(t, 30, cfg.RetentionDays)
}

func TestLoadConfig_AppEnvDefaultsToDev(t *testing.T) {
	os.Unsetenv("APP_ENV")
	t.Setenv("RABBITMQ_URL", "amqp://x")
	t.Setenv("SSLCOMMERZ_STORE_PASSWORD", "uniquesslc")
	t.Setenv("SESSION_SECRET", "u1")
	t.Setenv("MINIO_ACCESS_KEY_ID", "u3")
	t.Setenv("MINIO_SECRET_ACCESS_KEY", "u4")

	cfg, err := LoadConfig("")
	assert.NoError(t, err)
	assert.Equal(t, "dev", cfg.AppEnv)
}

func TestLoadConfig_AppEnvHonoredFromEnv(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv("OIDC_ISSUER_URL", "https://identity.example.test/realms/quantify")
	t.Setenv("AI_SERVICE_SHARED_KEY", "a-strong-shared-key-123")
	t.Setenv("RABBITMQ_URL", "amqp://x")
	t.Setenv("SSLCOMMERZ_STORE_PASSWORD", "uniquesslc")
	t.Setenv("SESSION_SECRET", "u1")
	t.Setenv("MINIO_ACCESS_KEY_ID", "u3")
	t.Setenv("MINIO_SECRET_ACCESS_KEY", "u4")

	cfg, err := LoadConfig("")
	assert.NoError(t, err)
	assert.Equal(t, "production", cfg.AppEnv)
}

func TestLoadConfig_FeatureFlagsDefaultOff(t *testing.T) {
	t.Setenv("RABBITMQ_URL", "amqp://x")
	t.Setenv("SSLCOMMERZ_STORE_PASSWORD", "uniquesslc")
	t.Setenv("SESSION_SECRET", "u1")
	t.Setenv("MINIO_ACCESS_KEY_ID", "u3")
	t.Setenv("MINIO_SECRET_ACCESS_KEY", "u4")

	cfg, err := LoadConfig("")
	assert.NoError(t, err)
	assert.False(t, cfg.PricingEngine)
	assert.False(t, cfg.UOMPurchasing)
	assert.False(t, cfg.OfflineIdempotency)
}

func TestLoadConfig_FeatureFlagsFromEnvironment(t *testing.T) {
	t.Setenv("RABBITMQ_URL", "amqp://x")
	t.Setenv("SSLCOMMERZ_STORE_PASSWORD", "uniquesslc")
	t.Setenv("SESSION_SECRET", "u1")
	t.Setenv("MINIO_ACCESS_KEY_ID", "u3")
	t.Setenv("MINIO_SECRET_ACCESS_KEY", "u4")
	t.Setenv("PRICING_ENGINE", "true")
	t.Setenv("UOM_PURCHASING", "true")
	t.Setenv("OFFLINE_IDEMPOTENCY", "true")

	cfg, err := LoadConfig("")
	assert.NoError(t, err)
	assert.True(t, cfg.PricingEngine)
	assert.True(t, cfg.UOMPurchasing)
	assert.True(t, cfg.OfflineIdempotency)
}

func TestValidateConfig_RequiresOIDCIssuerInProduction(t *testing.T) {
	cfg := &Config{
		AppEnv:                  "production",
		SessionSecret:           "u1",
		MinioAccessKeyID:        "u3",
		MinioSecretAccessKey:    "u4",
		RabbitMQURL:             "amqp://x",
		SSLCommerzStorePassword: "uniquesslc",
	}
	err := validateCriticalConfig(cfg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "OIDC_ISSUER_URL")

	cfg.OIDCIssuerURL = "http://identity.example.test/realms/quantify"
	err = validateCriticalConfig(cfg)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "https")

	cfg.OIDCIssuerURL = "https://identity.example.test/realms/quantify"
	assert.NoError(t, validateCriticalConfig(cfg))
}

func setProdBase(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "production")
	t.Setenv("OIDC_ISSUER_URL", "https://identity.example.test/realms/quantify")
	t.Setenv("RABBITMQ_URL", "amqp://x")
	t.Setenv("SSLCOMMERZ_STORE_PASSWORD", "uniquesslc")
	t.Setenv("SESSION_SECRET", "u1")
	t.Setenv("MINIO_ACCESS_KEY_ID", "u3")
	t.Setenv("MINIO_SECRET_ACCESS_KEY", "u4")
}

func TestLoadConfig_ProductionRequiresAIServiceKey(t *testing.T) {
	setProdBase(t)
	t.Setenv("AI_SERVICE_URL", "http://ai-service:8000")
	t.Setenv("AI_SERVICE_SHARED_KEY", "short")
	_, err := LoadConfig("")
	if assert.Error(t, err) {
		assert.Contains(t, err.Error(), "AI_SERVICE_SHARED_KEY")
	}
}

func TestLoadConfig_ProductionWithoutAIServiceNeedsNoKey(t *testing.T) {
	setProdBase(t)
	t.Setenv("AI_SERVICE_URL", "")
	t.Setenv("AI_SERVICE_SHARED_KEY", "")
	_, err := LoadConfig("")
	assert.NoError(t, err)
}
