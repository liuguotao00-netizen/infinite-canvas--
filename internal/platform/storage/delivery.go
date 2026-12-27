package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

func PublicOrigin(setting Settings) bool {
	setting = NormalizeSettings(setting)
	if setting.Provider == ProviderQiniu {
		// 七牛云 Kodo 全链路走 S3 兼容协议：
		// 若已显式配置合法公网 HTTPS Endpoint，即使区域不在预设 6 区域列表也放行；
		// 未配置 Endpoint 时由 NormalizeSettings 按预设区域推导，无法推导则拒绝。
		if setting.Endpoint != "" {
			return publicHTTPSStorageEndpoint(setting.Endpoint)
		}
		return false
	}
	if setting.Provider == ProviderVolcengine && volcengineTOSInternalEndpoint(setting.Endpoint) {
		return false
	}
	return publicHTTPSStorageEndpoint(setting.Endpoint)
}

// DeliveryRevision 只输出非敏感配置摘要，不把访问密钥纳入客户端可见 revision。
func DeliveryRevision(setting Settings) string {
	setting = NormalizeSettings(setting)
	payload := struct {
		Provider          string `json:"provider"`
		Region            string `json:"region"`
		Endpoint          string `json:"endpoint"`
		Bucket            string `json:"bucket"`
		PathStyle         bool   `json:"pathStyle"`
		PathPrefix        string `json:"pathPrefix"`
		S3Preset          string `json:"s3Preset"`
		StorageLocationID string `json:"storageLocationId"`
	}{
		Provider: setting.Provider, Region: setting.Region, Endpoint: setting.Endpoint, Bucket: setting.Bucket,
		PathStyle: setting.PathStyle, PathPrefix: setting.PathPrefix, S3Preset: setting.S3Preset, StorageLocationID: setting.StorageLocationID,
	}
	data, _ := json.Marshal(payload)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}
