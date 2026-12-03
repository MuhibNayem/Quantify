package services

import (
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/repository"
)

type cacheSettingsRepo struct {
	values    map[string]string
	getCalls  int
	allCalls  int
	updateLog []string
}

func (f *cacheSettingsRepo) GetSettingsByGroup(string) ([]domain.SystemSetting, error) {
	return nil, nil
}

func (f *cacheSettingsRepo) GetAllSettings() ([]domain.SystemSetting, error) {
	f.allCalls++
	settings := make([]domain.SystemSetting, 0, len(f.values))
	for key, value := range f.values {
		settings = append(settings, domain.SystemSetting{Key: key, Value: value})
	}
	return settings, nil
}

func (f *cacheSettingsRepo) GetSettingByKey(key string) (*domain.SystemSetting, error) {
	f.getCalls++
	return &domain.SystemSetting{Key: key, Value: f.values[key]}, nil
}

func (f *cacheSettingsRepo) UpdateSetting(key, value string, _ uint) error {
	f.updateLog = append(f.updateLog, key+"="+value)
	f.values[key] = value
	return nil
}

func useSettingsTestRedis(t *testing.T) {
	t.Helper()
	mr, err := miniredis.Run()
	require.NoError(t, err)
	t.Cleanup(mr.Close)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })
	previous := repository.RedisClient
	repository.RedisClient = &repository.UniversalClient{UniversalClient: rdb}
	t.Cleanup(func() { repository.RedisClient = previous })
}

func TestSettingsService_CachesAndInvalidatesSingleSetting(t *testing.T) {
	useSettingsTestRedis(t)
	repo := &cacheSettingsRepo{values: map[string]string{"currency_symbol": "$"}}
	service := NewSettingsService(repo)

	value, err := service.GetSetting("currency_symbol")
	require.NoError(t, err)
	assert.Equal(t, "$", value)
	value, err = service.GetSetting("currency_symbol")
	require.NoError(t, err)
	assert.Equal(t, "$", value)
	assert.Equal(t, 1, repo.getCalls, "second read must come from Redis")

	require.NoError(t, service.UpdateSetting("currency_symbol", "€", 1))
	value, err = service.GetSetting("currency_symbol")
	require.NoError(t, err)
	assert.Equal(t, "€", value)
	assert.Equal(t, 2, repo.getCalls, "update must invalidate the setting cache")
}

func TestSettingsService_CachesAndInvalidatesPublicSettings(t *testing.T) {
	useSettingsTestRedis(t)
	repo := &cacheSettingsRepo{values: map[string]string{"currency_symbol": "$", "timezone": "UTC"}}
	service := NewSettingsService(repo)

	first, err := service.GetPublicSettings()
	require.NoError(t, err)
	second, err := service.GetPublicSettings()
	require.NoError(t, err)
	assert.Equal(t, first, second)
	assert.Equal(t, 1, repo.allCalls, "second public read must come from Redis")

	require.NoError(t, service.UpdateSetting("currency_symbol", "€", 1))
	updated, err := service.GetPublicSettings()
	require.NoError(t, err)
	assert.Equal(t, "€", updated["currency_symbol"])
	assert.Equal(t, 2, repo.allCalls, "update must invalidate the public settings cache")
}
