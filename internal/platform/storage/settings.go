package storage

import (
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
	"strings"
	"time"
)

const (
	ProviderAliyun     = "aliyun"
	ProviderTencent    = "tencent"
	ProviderQiniu      = "qiniu"
	ProviderVolcengine = "volcengine"
	ProviderS3         = "s3"

	DefaultPathPrefix = "mfncanvas"
	defaultAccessTTL  = 4 * time.Hour
)

func SupportedProvider(provider string) bool {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case ProviderAliyun, ProviderTencent, ProviderQiniu, ProviderVolcengine, ProviderS3:
		return true
	default:
		return false
	}
}

func SupportedS3Preset(preset string) bool {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "aws", "r2", "b2", "rustfs", "custom":
		return true
	default:
		return false
	}
}

// IsLocalProvider 判断资源 provider 字段是否指向本地磁盘存储。
func IsLocalProvider(provider string) bool {
	switch strings.TrimSpace(provider) {
	case "", "local", "local-disk":
		return true
	default:
		return false
	}
}

type RuntimePolicy struct {
	Pool                   *outbound.Pool
	TransferTimeout        time.Duration
	AccessURLTTL           time.Duration
	ProviderAccessURLTTL   time.Duration
	NonSeekableBufferBytes int64
}

type Settings struct {
	Provider          string
	Region            string
	Endpoint          string
	Bucket            string
	AccessKeyID       string
	AccessKeySecret   string
	SessionToken      string
	PathStyle         bool
	PathPrefix        string
	S3Preset          string
	StorageLocationID string
	AllowPrivateProxy bool
	Runtime           RuntimePolicy
}

// ProviderConfig 是存储驱动需要的纯配置投影，避免 shared 层依赖持久化 model。
type ProviderConfig struct {
	ID              string
	Vendor          string
	Type            string
	Region          string
	Endpoint        string
	Bucket          string
	AccessKeyID     string
	AccessKeySecret string
	SessionToken    string
	PathStyle       bool
	PathPrefix      string
	S3Preset        string
}

func SettingsFromProvider(provider ProviderConfig, runtime RuntimePolicy, allowPrivateProxy bool) Settings {
	return NormalizeSettings(Settings{
		Provider:          kernel.FirstNonEmpty(provider.Vendor, provider.Type, ProviderS3),
		Region:            provider.Region,
		Endpoint:          provider.Endpoint,
		Bucket:            provider.Bucket,
		AccessKeyID:       provider.AccessKeyID,
		AccessKeySecret:   provider.AccessKeySecret,
		SessionToken:      provider.SessionToken,
		PathStyle:         provider.PathStyle,
		PathPrefix:        provider.PathPrefix,
		S3Preset:          provider.S3Preset,
		StorageLocationID: provider.ID,
		AllowPrivateProxy: allowPrivateProxy,
		Runtime:           runtime,
	})
}

func (s Settings) ServiceName() string {
	switch s.Provider {
	case ProviderVolcengine:
		return "火山引擎 TOS"
	case ProviderQiniu:
		return "七牛云 Kodo"
	default:
		return "对象存储"
	}
}

// qiniuS3Region 将七牛旧区域代号（z0/z1 等）或标准 S3 Region 归一化为七牛 S3 兼容 Region；无法识别返回空串。
func qiniuS3Region(region, endpoint string) string {
	region = strings.ToLower(strings.TrimSpace(region))
	if region == "" {
		lowerEndpoint := strings.ToLower(strings.TrimSpace(endpoint))
		for _, candidate := range []string{"cn-east-2", "cn-east-1", "cn-north-1", "cn-south-1", "us-north-1", "ap-southeast-1", "z0", "z1", "z2", "na0", "as0", "zhejiang2"} {
			if strings.Contains(lowerEndpoint, candidate) {
				region = candidate
				break
			}
		}
	}
	switch region {
	case "z0", "cn-east-1":
		return "cn-east-1"
	case "z1", "cn-north-1":
		return "cn-north-1"
	case "z2", "cn-south-1":
		return "cn-south-1"
	case "na0", "us-north-1":
		return "us-north-1"
	case "as0", "ap-southeast-1":
		return "ap-southeast-1"
	case "cn-east-2", "zhejiang2":
		return "cn-east-2"
	default:
		return ""
	}
}

// NormalizeQiniuLocation 统一归一化七牛云 Kodo 的 S3 兼容 Region 与默认 Endpoint（https://s3.<region>.qiniucs.com）。
func NormalizeQiniuLocation(region, endpoint string) (string, string) {
	region = strings.TrimSpace(region)
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	mapped := qiniuS3Region(region, endpoint)
	if mapped == "" {
		return region, endpoint
	}
	if endpoint == "" {
		endpoint = "https://s3." + mapped + ".qiniucs.com"
	}
	return mapped, endpoint
}

func NormalizeSettings(value Settings) Settings {
	value.Provider = strings.ToLower(strings.TrimSpace(value.Provider))
	if !SupportedProvider(value.Provider) {
		value.Provider = ProviderS3
	}
	value.Region = strings.TrimSpace(value.Region)
	value.Endpoint = strings.TrimRight(strings.TrimSpace(value.Endpoint), "/")
	if value.Provider == ProviderTencent && value.Endpoint == "" && value.Region != "" {
		value.Endpoint = "https://cos." + value.Region + ".myqcloud.com"
	}
	if value.Provider == ProviderAliyun && value.Endpoint == "" && strings.HasPrefix(value.Region, "oss-") {
		value.Endpoint = "https://" + value.Region + ".aliyuncs.com"
	}
	if value.Provider == ProviderQiniu {
		value.Region, value.Endpoint = NormalizeQiniuLocation(value.Region, value.Endpoint)
	}
	value.Bucket = strings.TrimSpace(value.Bucket)
	if value.Provider == ProviderVolcengine {
		value.Region, value.Endpoint = NormalizeVolcengineTOSLocation(value.Region, value.Endpoint, value.Bucket)
	}
	value.AccessKeyID = strings.TrimSpace(value.AccessKeyID)
	value.AccessKeySecret = strings.TrimSpace(value.AccessKeySecret)
	value.SessionToken = strings.TrimSpace(value.SessionToken)
	value.PathPrefix = strings.Trim(strings.TrimSpace(value.PathPrefix), "/")
	if value.PathPrefix == "" {
		value.PathPrefix = DefaultPathPrefix
	}
	value.S3Preset = strings.ToLower(strings.TrimSpace(value.S3Preset))
	if value.S3Preset == "" {
		value.S3Preset = "custom"
	}
	if value.Runtime.TransferTimeout <= 0 {
		value.Runtime.TransferTimeout = 2 * time.Minute
	}
	if value.Runtime.AccessURLTTL <= 0 {
		value.Runtime.AccessURLTTL = defaultAccessTTL
	}
	if value.Runtime.ProviderAccessURLTTL <= 0 {
		value.Runtime.ProviderAccessURLTTL = defaultAccessTTL
	}
	return value
}
