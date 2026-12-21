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
	Pool                 *outbound.Pool
	TransferTimeout      time.Duration
	AccessURLTTL         time.Duration
	ProviderAccessURLTTL time.Duration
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
	if s.Provider == ProviderVolcengine {
		return "火山引擎 TOS"
	}
	return "对象存储"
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
