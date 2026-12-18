package service

import (
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/storage"
)

func applyVendorLocation(provider model.StorageProvider) model.StorageProvider {
	vendor := strings.ToLower(strings.TrimSpace(provider.Vendor))
	provider.Region = strings.TrimSpace(provider.Region)
	provider.Endpoint = strings.TrimRight(strings.TrimSpace(provider.Endpoint), "/")
	provider.Bucket = strings.TrimSpace(provider.Bucket)
	switch vendor {
	case model.StorageVendorTencent:
		if provider.Endpoint == "" && provider.Region != "" {
			provider.Endpoint = "https://cos." + provider.Region + ".myqcloud.com"
		}
	case model.StorageVendorVolcengine:
		provider.Region, provider.Endpoint = storage.NormalizeVolcengineTOSLocation(provider.Region, provider.Endpoint, provider.Bucket)
		provider.PathStyle = false
		provider.BucketInHost = false
	case model.StorageVendorAliyun:
		if provider.Endpoint == "" && strings.HasPrefix(provider.Region, "oss-") {
			provider.Endpoint = "https://" + provider.Region + ".aliyuncs.com"
		}
		provider.BucketInHost = true
	case model.StorageVendorS3:
		if provider.PathStyle {
			provider.BucketInHost = false
		}
	}
	return provider
}

func volcengineTOSLocationError(region, endpoint string) string {
	if err := storage.ValidateVolcengineTOSLocation(region, endpoint); err != nil {
		return err.Error()
	}
	return ""
}

func validateEnabledStorageDraft(provider model.StorageProvider) error {
	provider = applyVendorLocation(normalizeStorageProvider(provider))
	vendor := strings.ToLower(strings.TrimSpace(provider.Vendor))
	if !storage.SupportedProvider(vendor) {
		return safeMessageError{message: "不支持的存储厂商"}
	}
	if !storage.SupportedS3Preset(provider.S3Preset) {
		return safeMessageError{message: "S3 预设无效"}
	}
	if strings.TrimSpace(provider.Bucket) == "" {
		return safeMessageError{message: "请填写对象存储 Bucket"}
	}
	if strings.TrimSpace(provider.Endpoint) == "" {
		switch vendor {
		case model.StorageVendorTencent:
			return safeMessageError{message: "请填写腾讯云 COS Region 或 Endpoint"}
		case model.StorageVendorQiniu:
			return safeMessageError{message: "请填写七牛云 Kodo 上传 Endpoint"}
		case model.StorageVendorVolcengine:
			return safeMessageError{message: "请填写火山引擎 TOS Region 或 Endpoint"}
		case model.StorageVendorS3:
			return safeMessageError{message: "请填写 S3 Endpoint 服务根 URL"}
		default:
			return safeMessageError{message: "请填写阿里云 OSS Endpoint"}
		}
	}
	if vendor == model.StorageVendorS3 && strings.TrimSpace(provider.Region) == "" {
		return safeMessageError{message: "请填写 S3 Region"}
	}
	if vendor == model.StorageVendorVolcengine {
		if strings.TrimSpace(provider.Region) == "" {
			return safeMessageError{message: "请填写火山引擎 TOS Region"}
		}
		if msg := volcengineTOSLocationError(provider.Region, provider.Endpoint); msg != "" {
			return safeMessageError{message: msg}
		}
	}
	if _, err := storage.ValidateStorageEndpoint(provider.Endpoint); err != nil {
		return safeMessageError{message: err.Error()}
	}
	if strings.TrimSpace(provider.AccessKeyID) == "" {
		return safeMessageError{message: "请填写 Access Key ID"}
	}
	if strings.TrimSpace(provider.SecretAccessKey) == "" {
		return safeMessageError{message: "请填写 Secret Access Key"}
	}
	if provider.SecretError != "" {
		return safeMessageError{message: provider.SecretError}
	}
	return nil
}
