package service

import (
	"strings"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/config"
)

// AdminStorageSettingsView 返回脱敏后的管理端存储配置视图：凭据与测试票据永不返回。
func (svc Service) AdminStorageSettingsView() (storagedto.AdminPrivateStorageSettingView, error) {
	setting, err := svc.loadStorageSettings()
	if err != nil {
		return storagedto.AdminPrivateStorageSettingView{}, err
	}
	return adminStorageSettingViewFromModel(setting), nil
}

// SaveAdminStorageSettings 在单事务内保存存储配置、同步 storage_locations 并写入管理员审计；
// 凭据留空沿用旧值，密钥加密落库，票据仅在保存校验时使用不持久化。
func (svc Service) SaveAdminStorageSettings(actorID string, input storagedto.PrivateStorageSetting) (storagedto.AdminPrivateStorageSettingView, error) {
	saved, err := svc.loadStorageSettings()
	if err != nil {
		return storagedto.AdminPrivateStorageSettingView{}, err
	}
	incoming := NormalizePrivateStorageSetting(input)
	keepPrivateStorageSecrets(&incoming, saved)
	incoming.Mode = StorageEffectiveMode(incoming)
	if err := ValidateEnabledStorageProviderTypes(incoming.Providers); err != nil {
		return storagedto.AdminPrivateStorageSettingView{}, err
	}
	if err := ValidateAdminStorageSettings(incoming, config.Cfg.PublicBaseURL); err != nil {
		return storagedto.AdminPrivateStorageSettingView{}, err
	}
	for i := range incoming.Providers {
		// 测试票据只在保存校验时使用，不随配置持久化或返回。
		incoming.Providers[i].TestTicket = ""
	}
	err = svc.store.Transaction(func(tx *gorm.DB) error {
		if err := svc.saveStorageSettingsTx(tx, incoming); err != nil {
			return err
		}
		if err := svc.syncPlatformStorageLocationTx(tx, incoming); err != nil {
			return err
		}
		if actorID = strings.TrimSpace(actorID); actorID != "" {
			return audit.AppendAdminAudit(tx, actorID, "settings.storage.update", "system_setting", "storage", "保存存储设置", nil)
		}
		return nil
	})
	if err != nil {
		return storagedto.AdminPrivateStorageSettingView{}, err
	}
	if svc.deps.RefreshCapacity != nil {
		svc.deps.RefreshCapacity()
	}
	return adminStorageSettingViewFromModel(incoming), nil
}

// keepPrivateStorageSecrets 保存时凭据留空沿用旧值；按 ID 或类型+名称+Endpoint+Bucket 匹配。
func keepPrivateStorageSecrets(current *storagedto.PrivateStorageSetting, saved storagedto.PrivateStorageSetting) {
	if current == nil {
		return
	}
	for i := range current.Providers {
		provider := &current.Providers[i]
		if strings.TrimSpace(provider.SecretAccessKey) != "" && strings.TrimSpace(provider.SessionToken) != "" {
			continue
		}
		if previous, ok := findSavedStorageProvider(*provider, saved.Providers, i); ok {
			if strings.TrimSpace(provider.SecretAccessKey) == "" {
				provider.SecretAccessKey = previous.SecretAccessKey
			}
			if strings.TrimSpace(provider.SessionToken) == "" {
				provider.SessionToken = previous.SessionToken
			}
			if provider.SecretAccessKey == previous.SecretAccessKey && provider.SecretError == "" {
				provider.SecretError = previous.SecretError
			}
		}
	}
}

func findSavedStorageProvider(provider storagedto.StorageProvider, saved []storagedto.StorageProvider, index int) (storagedto.StorageProvider, bool) {
	for _, item := range saved {
		if provider.ID != "" && item.ID == provider.ID {
			return item, true
		}
		if item.Type == provider.Type && item.Name == provider.Name && item.Endpoint == provider.Endpoint && item.Bucket == provider.Bucket {
			return item, true
		}
	}
	if index >= 0 && index < len(saved) && saved[index].Type == provider.Type {
		return saved[index], true
	}
	return storagedto.StorageProvider{}, false
}

// adminStorageSettingViewFromModel 生成凭据脱敏响应：只暴露 hasSecretAccessKey/hasSessionToken 布尔标记。
func adminStorageSettingViewFromModel(setting storagedto.PrivateStorageSetting) storagedto.AdminPrivateStorageSettingView {
	providers := make([]storagedto.AdminStorageProviderView, 0, len(setting.Providers))
	for _, provider := range setting.Providers {
		providers = append(providers, adminStorageProviderViewFromModel(provider))
	}
	return storagedto.AdminPrivateStorageSettingView{
		Mode:                    setting.Mode,
		ServerPublicBaseURL:     setting.ServerPublicBaseURL,
		AllowPrivateProxy:       setting.AllowPrivateProxy,
		LocalOffloadBudgetBytes: setting.LocalOffloadBudgetBytes,
		OffloadEnabled:          setting.OffloadEnabled,
		Providers:               providers,
		CapacityCheck:           setting.CapacityCheck,
		CapacityLimitBytes:      setting.CapacityLimitBytes,
	}
}

func adminStorageProviderViewFromModel(provider storagedto.StorageProvider) storagedto.AdminStorageProviderView {
	hasSecret := provider.SecretError == "" && strings.TrimSpace(provider.SecretAccessKey) != ""
	hasToken := provider.SecretError == "" && strings.TrimSpace(provider.SessionToken) != ""
	return storagedto.AdminStorageProviderView{
		StorageProvider: storagedto.StorageProvider{
			ID: provider.ID, Name: provider.Name, Vendor: provider.Vendor, Type: provider.Type,
			Endpoint: provider.Endpoint, Region: provider.Region, Bucket: provider.Bucket,
			BucketInHost: provider.BucketInHost, AccessKeyID: provider.AccessKeyID,
			S3Preset: provider.S3Preset, PathStyle: provider.PathStyle, PathPrefix: provider.PathPrefix,
			Enabled: provider.Enabled, OwnerUserID: provider.OwnerUserID,
			CapacityBytes: provider.CapacityBytes, CapacityCheckedAt: provider.CapacityCheckedAt,
			CapacityExceeded: provider.CapacityExceeded, SecretError: provider.SecretError,
		},
		HasSecretAccessKey: hasSecret,
		HasSessionToken:    hasToken,
	}
}
