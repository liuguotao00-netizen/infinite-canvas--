package service

import (
	"encoding/json"
	"errors"
	"mfncanvas/internal/service/audit"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const (
	FeatureCustomChannels = "customChannels"
	FeatureCredits        = "credits"
	FeatureFrontendModels = "frontendModels"
	FeaturePluginCenter   = "pluginCenter"
	FeatureSystemPlugins  = "systemPluginsVisibleToUsers"
)

// FeatureAvailability 功能开放开关，存 settings key=feature_availability。
type FeatureAvailability struct {
	CustomChannelsEnabled       bool `json:"customChannelsEnabled"`
	CreditsEnabled              bool `json:"creditsEnabled"`
	FrontendModelsEnabled       bool `json:"frontendModelsEnabled"`
	PluginCenterEnabled         bool `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers bool `json:"systemPluginsVisibleToUsers"`
}

// DefaultFeatureAvailability 缺配置时的产品默认值。
func DefaultFeatureAvailability() FeatureAvailability {
	return FeatureAvailability{
		CustomChannelsEnabled:       true,
		CreditsEnabled:              true,
		FrontendModelsEnabled:       false,
		PluginCenterEnabled:         false,
		SystemPluginsVisibleToUsers: true,
	}
}

// GetFeatureAvailability 读取功能开关；无记录时返回默认值。
func GetFeatureAvailability() (FeatureAvailability, error) {
	raw, found, err := repository.GetSettingByKey(string(model.SettingKeyFeatureAvailability))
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

// FeatureEnabled 按功能名查询开关。接受短名或 JSON 字段名。
func FeatureEnabled(name string) (bool, error) {
	value, err := GetFeatureAvailability()
	if err != nil {
		return false, err
	}
	return value.Enabled(name)
}

// Enabled 解析功能名。未知名称返回错误。
func (value FeatureAvailability) Enabled(name string) (bool, error) {
	switch strings.TrimSpace(name) {
	case FeatureCustomChannels, "customChannelsEnabled":
		return value.CustomChannelsEnabled, nil
	case FeatureCredits, "creditsEnabled":
		return value.CreditsEnabled, nil
	case FeatureFrontendModels, "frontendModelsEnabled":
		return value.FrontendModelsEnabled, nil
	case FeaturePluginCenter, "pluginCenterEnabled":
		return value.PluginCenterEnabled, nil
	case FeatureSystemPlugins:
		return value.SystemPluginsVisibleToUsers, nil
	default:
		return false, errors.New("未知功能开放配置")
	}
}

// FeatureAvailabilityPatch 只覆盖出现的字段，避免 PUT 把缺省布尔写成 false。
type FeatureAvailabilityPatch struct {
	CustomChannelsEnabled       *bool `json:"customChannelsEnabled"`
	CreditsEnabled              *bool `json:"creditsEnabled"`
	FrontendModelsEnabled       *bool `json:"frontendModelsEnabled"`
	PluginCenterEnabled         *bool `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers *bool `json:"systemPluginsVisibleToUsers"`
}

// ApplyFeatureAvailabilityPatch 在当前配置上覆盖传入字段。
func ApplyFeatureAvailabilityPatch(current FeatureAvailability, patch FeatureAvailabilityPatch) FeatureAvailability {
	if patch.CustomChannelsEnabled != nil {
		current.CustomChannelsEnabled = *patch.CustomChannelsEnabled
	}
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
	return current
}

// AdminFeatureAvailability 管理员读取功能开关。
func AdminFeatureAvailability(actor model.AuthUser) (FeatureAvailability, error) {
	if err := requireAdminAuth(actor); err != nil {
		return FeatureAvailability{}, err
	}
	return GetFeatureAvailability()
}

// UpdateFeatureAvailability 管理员更新功能开关并记审计。
func UpdateFeatureAvailability(actor model.AuthUser, value FeatureAvailability) (FeatureAvailability, error) {
	if err := requireAdminAuth(actor); err != nil {
		return FeatureAvailability{}, err
	}
	before, err := GetFeatureAvailability()
	if err != nil {
		return FeatureAvailability{}, err
	}
	if err := saveFeatureAvailability(value); err != nil {
		return FeatureAvailability{}, err
	}
	_ = audit.AppendAdminAudit(actor.ID, "feature_availability.update", "system_setting", string(model.SettingKeyFeatureAvailability), "更新功能开放配置", map[string]any{
		"before": before, "after": value,
	})
	return value, nil
}

func saveFeatureAvailability(value FeatureAvailability) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return repository.SaveSettingByKey(string(model.SettingKeyFeatureAvailability), raw, time.Now().UTC().Format(time.RFC3339))
}
