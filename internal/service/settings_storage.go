package service

import (
	"strings"

	"github.com/google/uuid"
	"mfncanvas/internal/model"
	"mfncanvas/internal/storage"
)

func backfillStorageTestState(settings *model.Settings) {
	for i := range settings.Private.Storage.Providers {
		provider := &settings.Private.Storage.Providers[i]
		if testedAt, testedDigest, ok := storageLocationTestState(*provider); ok {
			provider.TestedAt = testedAt
			provider.TestedDigest = testedDigest
		} else {
			provider.TestedAt = ""
			provider.TestedDigest = ""
		}
	}
}

func keepPrivateStorageSecrets(settings *model.Settings, saved model.Settings) {
	for i := range settings.Private.Storage.Providers {
		current := &settings.Private.Storage.Providers[i]
		if strings.TrimSpace(current.SecretAccessKey) != "" && strings.TrimSpace(current.SessionToken) != "" {
			continue
		}
		if provider, ok := findSavedStorageProvider(*current, saved.Private.Storage.Providers, i); ok {
			if strings.TrimSpace(current.SecretAccessKey) == "" {
				current.SecretAccessKey = provider.SecretAccessKey
			}
			if strings.TrimSpace(current.SessionToken) == "" {
				current.SessionToken = provider.SessionToken
			}
		}
	}
}

func findSavedStorageProvider(provider model.StorageProvider, saved []model.StorageProvider, index int) (model.StorageProvider, bool) {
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
	return model.StorageProvider{}, false
}

func validateEnabledStorageProviderTypes(providers []model.StorageProvider) error {
	enabled := 0
	for _, provider := range providers {
		if provider.Type != model.StorageProviderTypeS3 {
			return safeMessageError{message: "仅支持 S3 兼容对象存储"}
		}
		if provider.Enabled {
			enabled++
		}
	}
	if enabled > 1 {
		return safeMessageError{message: "只能启用一个对象存储配置"}
	}
	return nil
}

func hardCutPrivateStorageProviders(providers []model.StorageProvider) []model.StorageProvider {
	result := make([]model.StorageProvider, 0, len(providers))
	for _, provider := range providers {
		if provider.Type != model.StorageProviderTypeS3 {
			continue
		}
		normalized := normalizeStorageProvider(provider)
		if normalized.ID == "" {
			normalized.ID = uuid.NewString()
		}
		result = append(result, normalized)
	}
	return result
}

func storageEffectiveMode(storage model.PrivateStorageSetting) string {
	if HasAdminStorageProvider(storage) {
		return "server_sqlite_s3"
	}
	// 影策同构：无云存储时默认本机 Resource / 本地盘，不再卡在 local_indexeddb。
	return "server_local"
}

func normalizePrivateStorageSetting(setting model.PrivateStorageSetting) model.PrivateStorageSetting {
	if setting.Mode == "" {
		setting.Mode = "server_local"
	}
	if setting.AllowPrivateProxy == nil {
		enabled := true
		setting.AllowPrivateProxy = &enabled
	}
	if setting.CapacityLimitBytes <= 0 {
		setting.CapacityLimitBytes = 9 * 1024 * 1024 * 1024
	}
	if setting.LocalOffloadBudgetBytes <= 0 {
		setting.LocalOffloadBudgetBytes = 10 << 30
	}
	if setting.OffloadEnabled == nil {
		enabled := true
		setting.OffloadEnabled = &enabled
	}
	setting.CapacityCheck = normalizeStorageCapacityCheckSetting(setting.CapacityCheck)
	setting.ServerPublicBaseURL = strings.TrimRight(strings.TrimSpace(setting.ServerPublicBaseURL), "/")
	if setting.Providers == nil {
		setting.Providers = []model.StorageProvider{}
	}
	for i := range setting.Providers {
		setting.Providers[i] = normalizeStorageProvider(setting.Providers[i])
	}
	setting.Mode = storageEffectiveMode(setting)
	return setting
}

func normalizeStorageCapacityCheckSetting(setting model.StorageCapacityCheckSetting) model.StorageCapacityCheckSetting {
	if setting.Cron == "" {
		setting.Cron = "0 */6 * * *"
	}
	if setting.Enabled == nil {
		enabled := false
		setting.Enabled = &enabled
	}
	return setting
}

func normalizeStorageProvider(provider model.StorageProvider) model.StorageProvider {
	if provider.SecretError != "" {
		// 保留原始密文与错误标记，避免无关保存覆盖损坏凭据。
	} else {
		provider.SecretAccessKey = strings.TrimSpace(provider.SecretAccessKey)
		provider.SessionToken = strings.TrimSpace(provider.SessionToken)
	}
	provider.Name = strings.TrimSpace(provider.Name)
	provider.Vendor = strings.ToLower(strings.TrimSpace(provider.Vendor))
	provider.Type = strings.ToLower(strings.TrimSpace(provider.Type))
	if provider.Type == "" {
		provider.Type = model.StorageProviderTypeS3
	}
	if provider.Vendor == "" && provider.Type == model.StorageProviderTypeS3 {
		provider.Vendor = model.StorageVendorS3
	}
	provider.Endpoint = strings.TrimRight(strings.TrimSpace(provider.Endpoint), "/")
	provider.Bucket = strings.TrimSpace(provider.Bucket)
	provider.AccessKeyID = strings.TrimSpace(provider.AccessKeyID)
	provider.PathPrefix = strings.Trim(strings.TrimSpace(provider.PathPrefix), "/")
	if provider.PathPrefix == "" {
		provider.PathPrefix = storage.DefaultPathPrefix
	}
	provider.SessionToken = strings.TrimSpace(provider.SessionToken)
	provider.S3Preset = strings.ToLower(strings.TrimSpace(provider.S3Preset))
	if provider.S3Preset == "" {
		provider.S3Preset = "custom"
	}
	if provider.Type == model.StorageProviderTypeS3 && provider.Region == "" && provider.Vendor != model.StorageVendorVolcengine && provider.Vendor != model.StorageVendorTencent {
		provider.Region = "auto"
	}
	if provider.Type == model.StorageProviderTypeS3 {
		provider = applyVendorLocation(provider)
	}
	if provider.ID == "" {
		provider.ID = stableStorageProviderID(provider)
	}
	return provider
}

func stableStorageProviderID(provider model.StorageProvider) string {
	return "storage-" + providerSecureHash([]string{provider.OwnerUserID, provider.Type, provider.Name, provider.Endpoint, provider.Bucket, provider.PathPrefix})
}
