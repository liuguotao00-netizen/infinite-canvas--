package service

import (
	"net/url"
	"strings"

	"mfncanvas/model"
)

func validateServerPublicBaseURL(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return safeMessageError{message: "服务器本地模式需要填写站点根地址"}
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return safeMessageError{message: "站点根地址必须是完整的 http/https 地址"}
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return safeMessageError{message: "站点根地址仅支持 HTTP 或 HTTPS"}
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return safeMessageError{message: "站点根地址不能包含查询参数或片段"}
	}
	path := strings.TrimSuffix(parsed.Path, "/")
	if strings.HasSuffix(path, "/api") {
		return safeMessageError{message: "站点根地址请填写站点根路径，不要包含 /api"}
	}
	return nil
}

func validateAdminStorageSettings(storage model.PrivateStorageSetting) error {
	storage = normalizePrivateStorageSetting(storage)
	if len(storage.Providers) == 0 {
		return validateServerPublicBaseURL(storage.ServerPublicBaseURL)
	}
	for _, provider := range storage.Providers {
		if !provider.Enabled {
			continue
		}
		if err := validateEnabledStorageDraft(provider); err != nil {
			return err
		}
		if !storageProviderTestMatches(provider) {
			return safeMessageError{message: "对象存储配置或凭据已变化，请先通过连接测试再保存"}
		}
	}
	return nil
}

func archiveLegacyStorageProviders(saved, next model.PrivateStorageSetting) []model.StorageProvider {
	activeID := ""
	for _, provider := range next.Providers {
		if provider.Enabled {
			activeID = provider.ID
			break
		}
	}
	legacy := append([]model.StorageProvider{}, saved.LegacyProviders...)
	seen := map[string]struct{}{}
	for _, item := range legacy {
		if item.ID != "" {
			seen[item.ID] = struct{}{}
		}
	}
	for _, provider := range saved.Providers {
		if provider.ID == "" || provider.ID == activeID {
			continue
		}
		if _, ok := seen[provider.ID]; ok {
			continue
		}
		provider.Enabled = false
		legacy = append(legacy, normalizeStorageProvider(provider))
		seen[provider.ID] = struct{}{}
	}
	return legacy
}