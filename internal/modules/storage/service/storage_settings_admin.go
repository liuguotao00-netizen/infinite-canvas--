package service

import (
	"context"
	"encoding/json"
	"strings"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/config"
	"mfncanvas/internal/platform/kernel"
)

// HasStorageCapacityExceeded 以轻量只读方式检测是否存在已启用且容量超限的存储 provider，
// 仅解析 JSON 中的 enabled/capacityExceeded 观测字段，绝不解密任何访问密钥或 STS 令牌。
func (svc Service) HasStorageCapacityExceeded(ctx context.Context) (bool, error) {
	row, found, err := storagerepository.NewStore(svc.store).WithContext(ctx).GetStorageSetting()
	if err != nil || !found || strings.TrimSpace(row.ValueJSON) == "" {
		return false, err
	}
	var snapshot struct {
		Providers []struct {
			Enabled          bool `json:"enabled"`
			CapacityExceeded bool `json:"capacityExceeded"`
		} `json:"providers"`
	}
	if err := json.Unmarshal([]byte(row.ValueJSON), &snapshot); err != nil {
		return false, err
	}
	for _, provider := range snapshot.Providers {
		if provider.Enabled && provider.CapacityExceeded {
			return true, nil
		}
	}
	return false, nil
}

// AdminStorageSettingsView 返回脱敏后的管理端存储配置视图：凭据与测试票据永不返回。
func (svc Service) AdminStorageSettingsView() (storagedto.AdminPrivateStorageSettingView, error) {
	setting, err := svc.loadStorageSettings()
	if err != nil {
		return storagedto.AdminPrivateStorageSettingView{}, err
	}
	return adminStorageSettingViewFromModel(setting), nil
}

// SaveAdminStorageSettings 在单行锁事务内保存存储配置、同步 storage_locations 并强制写入管理员审计；
// 空 actorID 直接返回 403；仅按稳定 ID 且 Endpoint 未变更时允许留空沿用旧凭据；连接关键字段未发生实质变更时免重测连接票据。
func (svc Service) SaveAdminStorageSettings(actorID string, input storagedto.PrivateStorageSetting) (storagedto.AdminPrivateStorageSettingView, error) {
	actorID = strings.TrimSpace(actorID)
	if actorID == "" {
		return storagedto.AdminPrivateStorageSettingView{}, kernel.NewBusinessError(kernel.ReasonForbidden, "缺少操作者身份")
	}
	rawIDs := make([]string, len(input.Providers))
	for i, provider := range input.Providers {
		rawIDs[i] = strings.TrimSpace(provider.ID)
	}
	var savedView storagedto.AdminPrivateStorageSettingView
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		saved, _, err := svc.loadStorageSettingsTx(tx, true)
		if err != nil {
			return err
		}
		incoming := NormalizePrivateStorageSetting(input)
		keepPrivateStorageSecrets(&incoming, rawIDs, saved)
		incoming.Mode = StorageEffectiveMode(incoming)
		if err := ValidateEnabledStorageProviderTypes(incoming.Providers); err != nil {
			return err
		}
		if err := ValidateAdminStorageSettings(incoming, &saved, config.Cfg.PublicBaseURL); err != nil {
			return err
		}
		for i := range incoming.Providers {
			// 测试票据与清空指令只在保存校验时使用，不随配置持久化或返回。
			incoming.Providers[i].TestTicket = ""
			incoming.Providers[i].ClearSessionToken = false
			// 若该 provider 与已保存配置连接一致，保留最新容量观测结果并按新上限刷新告警标记。
			if i < len(rawIDs) {
				if prev, ok := findSavedStorageProviderByID(rawIDs[i], saved.Providers); ok && storageProviderConnectionEqual(incoming.Providers[i], prev) {
					incoming.Providers[i].CapacityBytes = prev.CapacityBytes
					incoming.Providers[i].CapacityCheckedAt = prev.CapacityCheckedAt
					incoming.Providers[i].CapacityExceeded = incoming.CapacityLimitBytes > 0 && prev.CapacityBytes >= incoming.CapacityLimitBytes
				}
			}
		}
		if err := svc.saveStorageSettingsTx(tx, incoming); err != nil {
			return err
		}
		if err := svc.syncPlatformStorageLocationTx(tx, incoming); err != nil {
			return err
		}
		if err := audit.AppendAdminAudit(tx, actorID, "settings.storage.update", "system_setting", "storage", "保存存储设置", nil); err != nil {
			return err
		}
		savedView = adminStorageSettingViewFromModel(incoming)
		return nil
	})
	if err != nil {
		return storagedto.AdminPrivateStorageSettingView{}, err
	}
	svc.runtime().InvalidateAll()
	if svc.deps.RefreshCapacity != nil {
		svc.deps.RefreshCapacity()
	}
	return savedView, nil
}

// applyInheritedStorageProviderSecrets 在保存与测试草稿解析时统一处理隐藏凭据继承：
//  1. 仅在 Endpoint/Vendor/Type 未变更时允许沿用旧 SecretAccessKey；
//  2. 显式传 ClearSessionToken=true，或更换了新 AccessKeyID / 新 SecretAccessKey 且未提供新 SessionToken 时，
//     自动清空旧 SessionToken（支持从 STS 临时凭据无缝切回永久 AK/SK）；
//  3. 仅当凭据主体未变更且未显式清空时才沿用旧 SessionToken。
func applyInheritedStorageProviderSecrets(provider *storagedto.StorageProvider, previous storagedto.StorageProvider) {
	if provider == nil || !storageProviderSecretInheritable(*provider, previous) {
		return
	}
	incomingAK := strings.TrimSpace(provider.AccessKeyID)
	previousAK := strings.TrimSpace(previous.AccessKeyID)
	providedNewSK := strings.TrimSpace(provider.SecretAccessKey) != ""
	providedNewToken := strings.TrimSpace(provider.SessionToken) != ""
	akChanged := incomingAK != "" && previousAK != "" && incomingAK != previousAK

	if !providedNewSK {
		provider.SecretAccessKey = previous.SecretAccessKey
	}
	switch {
	case provider.ClearSessionToken:
		provider.SessionToken = ""
	case !providedNewToken && (akChanged || providedNewSK):
		// 更换 AK 或 SK 且未传入新 STS Token，视作切换新凭据（如永久 AK/SK），绝不残留旧 SessionToken。
		provider.SessionToken = ""
	case !providedNewToken:
		provider.SessionToken = previous.SessionToken
	}
	if provider.SecretAccessKey == previous.SecretAccessKey && provider.SecretError == "" {
		provider.SecretError = previous.SecretError
	}
}

// keepPrivateStorageSecrets 保存时凭据留空仅在稳定 ID 精确匹配且 Endpoint/Vendor/Type 未变更时沿用旧值；
// 严禁按数组下标兜底回填，严禁在修改 Endpoint 后携带隐藏旧密钥。
func keepPrivateStorageSecrets(current *storagedto.PrivateStorageSetting, rawIDs []string, saved storagedto.PrivateStorageSetting) {
	if current == nil {
		return
	}
	for i := range current.Providers {
		provider := &current.Providers[i]
		rawID := ""
		if i < len(rawIDs) {
			rawID = rawIDs[i]
		}
		previous, ok := findSavedStorageProviderByID(rawID, saved.Providers)
		if !ok {
			if provider.ClearSessionToken {
				provider.SessionToken = ""
			}
			continue
		}
		applyInheritedStorageProviderSecrets(provider, previous)
	}
}

// findSavedStorageProviderByID 仅允许按非空稳定 ID 精确匹配已保存的存储提供商，禁止下标或模糊回填。
func findSavedStorageProviderByID(id string, saved []storagedto.StorageProvider) (storagedto.StorageProvider, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return storagedto.StorageProvider{}, false
	}
	for _, item := range saved {
		if item.ID == id {
			return item, true
		}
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
