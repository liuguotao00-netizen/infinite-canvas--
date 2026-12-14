package service

import (
	"net/url"
	"regexp"
	"strings"

	"mfncanvas/internal/model"
)

var (
	volcengineTOSHostPattern   = regexp.MustCompile(`^(?:([a-z0-9][a-z0-9-]*)\.)?tos-(?:s3-)?([a-z0-9-]+)\.(volces\.com|ivolces\.com)$`)
	volcengineTOSRegionPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)+$`)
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
		provider = applyVolcengineTOSLocation(provider)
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

func applyVolcengineTOSLocation(provider model.StorageProvider) model.StorageProvider {
	region := strings.ToLower(provider.Region)
	endpoint := provider.Endpoint
	if endpoint == "" {
		if volcengineTOSRegionPattern.MatchString(region) {
			provider.Region = region
			provider.Endpoint = "https://tos-s3-" + region + ".volces.com"
		}
		return provider
	}
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return provider
	}
	match := volcengineTOSHostPattern.FindStringSubmatch(strings.TrimSuffix(parsed.Hostname(), "."))
	if match == nil || (match[1] != "" && match[1] != strings.ToLower(provider.Bucket)) {
		provider.Endpoint = strings.TrimRight(endpoint, "/")
		provider.Region = region
		return provider
	}
	if region == "" {
		region = match[2]
	}
	host := "tos-s3-" + match[2] + "." + match[3]
	if parsed.Port() != "" {
		host += ":" + parsed.Port()
	}
	path := parsed.Path
	if path == "/" {
		path = ""
	}
	provider.Region = region
	provider.Endpoint = strings.TrimRight(parsed.Scheme+"://"+host+path, "/")
	return provider
}

func volcengineTOSLocationError(region, endpoint string) string {
	region = strings.ToLower(strings.TrimSpace(region))
	if region != "" && !volcengineTOSRegionPattern.MatchString(region) {
		return "火山引擎 TOS Region 格式不正确，例如 cn-beijing"
	}
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Host == "" {
		return "火山引擎 TOS Endpoint 格式不正确"
	}
	if !volcengineTOSHostPattern.MatchString(parsed.Hostname()) {
		return "火山引擎 TOS 仅支持官方 Endpoint（tos-s3-<地域>.volces.com），其他服务请选择 S3 兼容存储"
	}
	return ""
}

func validateEnabledStorageDraft(provider model.StorageProvider) error {
	provider = applyVendorLocation(normalizeStorageProvider(provider))
	vendor := strings.ToLower(strings.TrimSpace(provider.Vendor))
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
	if _, err := url.Parse(provider.Endpoint); err != nil || !strings.HasPrefix(provider.Endpoint, "http") {
		return safeMessageError{message: "Endpoint 必须是完整的 http/https 地址"}
	}
	if strings.TrimSpace(provider.AccessKeyID) == "" {
		return safeMessageError{message: "请填写 Access Key ID"}
	}
	if strings.TrimSpace(provider.SecretAccessKey) == "" {
		return safeMessageError{message: "请填写 Secret Access Key"}
	}
	return nil
}