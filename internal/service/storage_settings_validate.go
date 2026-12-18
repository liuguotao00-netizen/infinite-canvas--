package service

import (
	"net/url"
	"os"
	"strings"

	"mfncanvas/internal/model"
)

func validateServerPublicBaseURL(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return safeMessageError{message: "服务器本地存储需要填写服务器访问地址"}
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return safeMessageError{message: "服务器访问地址必须是完整的 http/https 地址"}
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return safeMessageError{message: "服务器访问地址只支持 HTTP 或 HTTPS"}
	}
	if parsed.User != nil {
		return safeMessageError{message: "服务器访问地址不能包含认证信息"}
	}
	if parsed.RawQuery != "" || parsed.Fragment != "" {
		return safeMessageError{message: "服务器访问地址不能包含查询参数或片段"}
	}
	if path := strings.TrimRight(parsed.Path, "/"); strings.HasSuffix(path, "/api") {
		return safeMessageError{message: "服务器访问地址请填写站点根地址，不要包含 /api"}
	}
	return nil
}

func validateAdminStorageSettings(storage model.PrivateStorageSetting) error {
	if len(storage.Providers) == 0 || !HasAdminStorageProvider(storage) {
		base := strings.TrimSpace(storage.ServerPublicBaseURL)
		if base == "" {
			base = strings.TrimSpace(os.Getenv("CANVAS_PUBLIC_BASE_URL"))
		}
		return validateServerPublicBaseURL(base)
	}
	if strings.TrimSpace(storage.ServerPublicBaseURL) != "" {
		if err := validateServerPublicBaseURL(storage.ServerPublicBaseURL); err != nil {
			return err
		}
	}
	for _, provider := range storage.Providers {
		if !provider.Enabled {
			continue
		}
		if err := validateEnabledStorageDraft(provider); err != nil {
			return err
		}
		if !storageProviderTestMatches(provider) {
			return safeMessageError{message: "对象存储尚未通过连接测试"}
		}
	}
	return nil
}
