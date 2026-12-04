package services

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"inventory/backend/internal/domain"
	"inventory/backend/internal/repository"
)

const settingsCacheTTL = 30 * time.Second

type SettingsService interface {
	GetAllSettings() (map[string][]domain.SystemSetting, error)
	GetSetting(key string) (string, error)
	GetPublicSettings() (map[string]string, error)
	UpdateSetting(key, value string, userID uint) error
}

type settingsService struct {
	repo repository.SettingsRepository
}

func NewSettingsService(repo repository.SettingsRepository) SettingsService {
	return &settingsService{repo: repo}
}

func (s *settingsService) GetAllSettings() (map[string][]domain.SystemSetting, error) {
	settings, err := s.repo.GetAllSettings()
	if err != nil {
		return nil, err
	}
	// Group settings
	grouped := make(map[string][]domain.SystemSetting)
	for _, setting := range settings {
		// AI settings have their own endpoint; secrets must never be listed.
		if setting.Key == AIConfigKey || strings.HasPrefix(setting.Key, AISecretKeyPrefix) {
			continue
		}
		grouped[setting.Group] = append(grouped[setting.Group], setting)
	}
	return grouped, nil
}

func (s *settingsService) UpdateSetting(key, value string, userID uint) error {
	if err := s.repo.UpdateSetting(key, value, userID); err != nil {
		return err
	}
	_ = repository.DeleteCache(settingsKeyCacheKey(key))
	_ = repository.DeleteCache(publicSettingsCacheKey)
	return nil
}

func (s *settingsService) GetSetting(key string) (string, error) {
	cacheKey := settingsKeyCacheKey(key)
	if cached, err := repository.GetCache(cacheKey); err == nil && cached != "" {
		return cached, nil
	}
	setting, err := s.repo.GetSettingByKey(key)
	if err != nil {
		return "", err
	}
	_ = repository.SetCache(cacheKey, setting.Value, settingsCacheTTL)
	return setting.Value, nil
}

func (s *settingsService) GetPublicSettings() (map[string]string, error) {
	if cached, err := repository.GetCache(publicSettingsCacheKey); err == nil && cached != "" {
		var settings map[string]string
		if json.Unmarshal([]byte(cached), &settings) == nil {
			return settings, nil
		}
	}
	settings, err := s.repo.GetAllSettings()
	if err != nil {
		return nil, err
	}

	publicKeys := map[string]bool{
		"currency_symbol":                true,
		"currency_code":                  true,
		"timezone":                       true,
		"locale":                         true,
		"business_name":                  true,
		"return_window_days":             true,
		"tax_rate_percentage":            true,
		"loyalty_points_earning_rate":    true,
		"loyalty_points_redemption_rate": true,
		"loyalty_tier_silver":            true,
		"loyalty_tier_gold":              true,
		"loyalty_tier_platinum":          true,
		"manual_discount_enabled":             true,
		"manual_discount_max_percent":         true,
		"manual_discount_max_amount":          true,
		"manual_discount_require_reason":      true,
		"price_override_enabled":              true,
		"price_override_require_reason":       true,
		"price_override_max_discount_percent": true,
		"price_override_min_margin_percent":   true,
		"price_override_allow_below_cost":     true,
	}

	publicSettings := make(map[string]string)
	for _, setting := range settings {
		if publicKeys[setting.Key] {
			publicSettings[setting.Key] = setting.Value
		}
	}
	if encoded, err := json.Marshal(publicSettings); err == nil {
		_ = repository.SetCache(publicSettingsCacheKey, string(encoded), settingsCacheTTL)
	}
	return publicSettings, nil
}

const publicSettingsCacheKey = "settings:public"

func settingsKeyCacheKey(key string) string {
	return fmt.Sprintf("settings:key:%s", key)
}
