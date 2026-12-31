package service

import (
	settingsrepository "mfncanvas/internal/modules/settings/repository"

	gorm "gorm.io/gorm"

	"encoding/json"
	"errors"
	settingsdto "mfncanvas/internal/modules/settings/dto"

	"strings"
	"time"
)

const (
	FeatureCredits        = "credits"
	FeatureFrontendModels = "frontendModels"
	FeaturePluginCenter   = "pluginCenter"
	FeatureSystemPlugins  = "systemPluginsVisibleToUsers"
	FeatureLocalBridge    = "localBridge"
)

// FeatureAvailability 功能开放开关，存 settings key=feature_availability。
type FeatureAvailability struct {
	CreditsEnabled              bool `json:"creditsEnabled"`
	FrontendModelsEnabled       bool `json:"frontendModelsEnabled"`
	PluginCenterEnabled         bool `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers bool `json:"systemPluginsVisibleToUsers"`
	LocalBridgeEnabled          bool `json:"localBridgeEnabled"`
}

// DefaultFeatureAvailability 缺配置时的产品默认值。
func DefaultFeatureAvailability() FeatureAvailability {
	return FeatureAvailability{
		CreditsEnabled:              true,
		FrontendModelsEnabled:       false,
		PluginCenterEnabled:         false,
		SystemPluginsVisibleToUsers: true,
		LocalBridgeEnabled:          false,
	}
}

// GetFeatureAvailability 读取功能开关；无记录时返回默认值。
func GetFeatureAvailability(store *gorm.DB) (FeatureAvailability, error) {
	raw, found, err := settingsrepository.NewStore(store).GetSettingByKey(string(settingsdto.SettingKeyFeatureAvailability))
	if err != nil {
		return FeatureAvailability{}, err
	}
	if !found || len(raw) == 0 {
		return DefaultFeatureAvailability(), nil
	}
	value := DefaultFeatureAvailability()
	if json.Unmarshal(raw, &value) != nil {
		return FeatureAvailability{}, errors.New("功能开放配置格式无效")
	}
	return value, nil
}

// Enabled 解析功能名。未知名称返回错误。
func (value FeatureAvailability) Enabled(name string) (bool, error) {
	switch strings.TrimSpace(name) {
	case FeatureCredits, "creditsEnabled":
		return value.CreditsEnabled, nil
	case FeatureFrontendModels, "frontendModelsEnabled":
		return value.FrontendModelsEnabled, nil
	case FeaturePluginCenter, "pluginCenterEnabled":
		return value.PluginCenterEnabled, nil
	case FeatureSystemPlugins:
		return value.SystemPluginsVisibleToUsers, nil
	case FeatureLocalBridge, "localBridgeEnabled":
		return value.LocalBridgeEnabled, nil
	default:
		return false, errors.New("未知功能开放配置")
	}
}

// FeatureAvailabilityPatch 只覆盖出现的字段，避免 PUT 把缺省布尔写成 false。
type FeatureAvailabilityPatch struct {
	CreditsEnabled              *bool `json:"creditsEnabled"`
	FrontendModelsEnabled       *bool `json:"frontendModelsEnabled"`
	PluginCenterEnabled         *bool `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers *bool `json:"systemPluginsVisibleToUsers"`
	LocalBridgeEnabled          *bool `json:"localBridgeEnabled"`
}

// ApplyFeatureAvailabilityPatch 在当前配置上覆盖传入字段。
func ApplyFeatureAvailabilityPatch(current FeatureAvailability, patch FeatureAvailabilityPatch) FeatureAvailability {
	if patch.CreditsEnabled != nil {
		current.CreditsEnabled = *patch.CreditsEnabled
	}
	if patch.FrontendModelsEnabled != nil {
		current.FrontendModelsEnabled = *patch.FrontendModelsEnabled
	}
	if patch.PluginCenterEnabled != nil {
		current.PluginCenterEnabled = *patch.PluginCenterEnabled
	}
	if patch.SystemPluginsVisibleToUsers != nil {
		current.SystemPluginsVisibleToUsers = *patch.SystemPluginsVisibleToUsers
	}
	if patch.LocalBridgeEnabled != nil {
		current.LocalBridgeEnabled = *patch.LocalBridgeEnabled
	}
	return current
}

func SaveFeatureAvailability(store *gorm.DB, value FeatureAvailability) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return settingsrepository.NewStore(store).SaveSettingByKey(string(settingsdto.SettingKeyFeatureAvailability), raw, time.Now().UTC().Format(time.RFC3339))
}
