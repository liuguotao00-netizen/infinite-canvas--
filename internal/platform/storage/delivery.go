package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

func PublicOrigin(setting Settings) bool {
	setting = NormalizeSettings(setting)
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
