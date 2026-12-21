package assets

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/storage"
)

// Resource 是资源交付策略所需的最小只读投影。
// shared 层不依赖持久化 model，由 service 负责把数据库实体映射到这里。
type Resource struct {
	ID                string
	Status            string
	Provider          string
	ObjectKey         string
	MimeType          string
	ETag              string
	PlaybackStatus    string
	PlaybackObjectKey string
}

const (
	ResourceStatusReady = "ready"
	PlaybackStatusReady = "ready"
)

type AccessPurpose string
type ResourceVariant string
type DeliveryMode string

const (
	PurposeDisplay  AccessPurpose = "display"
	PurposeCopy     AccessPurpose = "copy"
	PurposeDownload AccessPurpose = "download"
	PurposeProcess  AccessPurpose = "browser-process"
	PurposeProvider AccessPurpose = "provider-input"

	VariantOriginal ResourceVariant = "original"
	VariantPlayback ResourceVariant = "playback"

	DeliveryOrigin DeliveryMode = "origin"
	DeliveryLocal  DeliveryMode = "platform-local"
	DeliveryProxy  DeliveryMode = "platform-proxy"
)

// AccessOptions 只描述用途，不接受客户端直接指定授权或传输方式。
type AccessOptions struct {
	Purpose       AccessPurpose   `json:"purpose"`
	Variant       ResourceVariant `json:"variant"`
	DownloadName  string          `json:"downloadName,omitempty"`
	ExpiresAt     time.Time       `json:"-"`
	DescribeOnly  bool            `json:"-"`
	ForceProxy    bool            `json:"-"`
	AllowProvider bool            `json:"-"`
}

type AccessRequest struct {
	ResourceID string `json:"resourceId"`
	AccessOptions
}

type ResourceAccess struct {
	ResourceID       string          `json:"resourceId"`
	RequestedVariant ResourceVariant `json:"requestedVariant"`
	ActualVariant    ResourceVariant `json:"actualVariant"`
	URL              string          `json:"url"`
	Delivery         DeliveryMode    `json:"delivery"`
	IssuedAt         time.Time       `json:"issuedAt"`
	ExpiresAt        *time.Time      `json:"expiresAt"`
	RefreshAt        time.Time       `json:"refreshAt"`
	Revision         string          `json:"revision"`
	FallbackReason   string          `json:"fallbackReason,omitempty"`
	// DownloadName 是下载用途规范化后的附件名，调用方流式响应时直接复用。
	DownloadName string `json:"downloadName,omitempty"`
}

func accessError(status int, reason, message string) *kernel.AppError {
	err := kernel.NewAppError(status, message)
	err.Reason = kernel.ErrorReason(reason)
	return err
}

func NormalizeAccessOptions(options AccessOptions, allowProvider bool) (AccessOptions, error) {
	if options.Purpose == "" {
		options.Purpose = PurposeDisplay
	}
	if options.Variant == "" {
		options.Variant = VariantOriginal
	}
	switch options.Purpose {
	case PurposeDisplay, PurposeCopy, PurposeDownload, PurposeProcess:
	case PurposeProvider:
		if !allowProvider {
			return options, kernel.Forbidden("不允许请求模型输入凭据")
		}
	default:
		return options, kernel.BadRequest("资源访问用途无效")
	}
	if options.Variant != VariantOriginal && options.Variant != VariantPlayback {
		return options, kernel.BadRequest("资源变体无效")
	}
	if options.Purpose == PurposeCopy || options.Purpose == PurposeDownload || options.Purpose == PurposeProvider {
		options.Variant = VariantOriginal
	}
	if options.Purpose != PurposeDownload {
		options.DownloadName = ""
	}
	return options, nil
}

func isLocalResource(provider string) bool {
	return storage.IsLocalProvider(provider)
}

// ResolveAccess 是唯一的资源交付策略；调用方必须先完成资源归属校验。
// 本地资源通过注入的 platformURL 回调签发平台代理地址，storage 不接触应用签名密钥。
func ResolveAccess(resource *Resource, setting storage.Settings, options AccessOptions, now time.Time,
	platformURL func(ResourceVariant, time.Time) (string, error)) (*ResourceAccess, error) {
	options, err := NormalizeAccessOptions(options, options.AllowProvider)
	if err != nil {
		return nil, err
	}
	if resource == nil {
		return nil, kernel.NotFound("资源不存在")
	}
	if resource.Status != ResourceStatusReady {
		return nil, accessError(http.StatusConflict, "resource_not_ready", "资源尚未上传完成")
	}
	runtime := storage.NormalizeSettings(storage.Settings{Runtime: setting.Runtime}).Runtime
	ttl := runtime.AccessURLTTL
	if options.Purpose == PurposeProvider {
		ttl = runtime.ProviderAccessURLTTL
	}
	signedAt := time.Time{}
	if browserCacheable(options.Purpose) && !options.ForceProxy {
		signedAt = alignedSigningTime(now, ttl)
	}
	expires := now.Add(ttl)
	if !signedAt.IsZero() {
		expires = signedAt.Add(ttl)
	}
	if !options.ExpiresAt.IsZero() && options.ExpiresAt.Before(expires) {
		expires = options.ExpiresAt
	}
	if !expires.After(now) {
		return nil, kernel.Forbidden("资源授权已过期")
	}
	access := &ResourceAccess{
		ResourceID: resource.ID, RequestedVariant: options.Variant, ActualVariant: VariantOriginal,
		IssuedAt: now, ExpiresAt: &expires, RefreshAt: now.Add(expires.Sub(now) * 4 / 5),
		Revision: resource.ETag + ":" + resource.PlaybackStatus + ":" + storage.DeliveryRevision(setting),
	}
	if options.Variant == VariantPlayback {
		if isLocalResource(resource.Provider) && resource.PlaybackStatus == PlaybackStatusReady && resource.PlaybackObjectKey != "" {
			access.ActualVariant = VariantPlayback
		} else {
			access.FallbackReason = "playback_not_ready"
		}
	}
	objectKey := resource.ObjectKey
	if isLocalResource(resource.Provider) {
		access.Delivery = DeliveryLocal
		if !IsInlineMediaType(resource.MimeType) && options.Purpose != PurposeDownload {
			access.FallbackReason = "attachment_required"
		}
	} else if !storage.PublicOrigin(setting) {
		if setting.AllowPrivateProxy {
			access.Delivery = DeliveryProxy
			access.FallbackReason = "private_origin"
		} else {
			return nil, accessError(503, "resource_origin_private", "对象存储源站不可由浏览器直连，请配置公网源站或开启内网代理")
		}
	} else if !inlineMediaType(resource.MimeType) && options.Purpose != PurposeProvider {
		// 重定向无法强制附加附件响应头，非内联类型统一走后端流式代理。
		access.Delivery = DeliveryProxy
		access.FallbackReason = "attachment_required"
	} else if options.ForceProxy {
		access.Delivery = DeliveryProxy
		access.FallbackReason = "forced_proxy"
	} else if options.Purpose == PurposeDownload {
		access.URL, err = storage.SignedOriginObjectDownloadURL(setting, objectKey, expires, options.DownloadName)
		access.Delivery = DeliveryOrigin
	} else {
		if signedAt.IsZero() {
			access.URL, err = storage.SignedOriginObjectURL(setting, objectKey, expires)
		} else {
			access.URL, err = storage.SignedOriginObjectDisplayURL(setting, objectKey, signedAt, expires)
		}
		access.Delivery = DeliveryOrigin
	}
	if err != nil {
		failure := accessError(503, "resource_signing_failed", "资源访问地址签发失败，请检查存储配置")
		failure.Cause = err
		return nil, failure
	}
	if options.Purpose == PurposeDownload && options.DownloadName != "" {
		access.DownloadName = options.DownloadName
	}
	if access.Delivery == DeliveryLocal || access.Delivery == DeliveryProxy {
		access.URL, err = platformURL(access.ActualVariant, expires)
		if err != nil {
			return nil, err
		}
		if options.Purpose == PurposeDownload {
			access.URL, err = withDownloadQuery(access.URL, options.DownloadName)
			if err != nil {
				return nil, accessError(503, "resource_signing_failed", "资源访问地址签发失败，请检查存储配置")
			}
		}
	}
	return access, nil
}

func browserCacheable(purpose AccessPurpose) bool {
	return purpose == PurposeDisplay || purpose == PurposeProcess || purpose == PurposeCopy
}

// alignedSigningTime 把签名起始时间对齐到 ttl/4 的时间窗，同一窗口内签出地址稳定。
func alignedSigningTime(now time.Time, ttl time.Duration) time.Time {
	window := ttl / 4
	if window < time.Second {
		return now.UTC()
	}
	unix := now.UTC().UnixNano()
	return time.Unix(0, unix-unix%int64(window)).UTC()
}

// withDownloadQuery 为本地/代理平台地址附加下载标记与文件名，确保浏览器拿到附件响应而不是内联预览。
func withDownloadQuery(rawURL, downloadName string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	query := parsed.Query()
	query.Set("download", "1")
	if strings.TrimSpace(downloadName) != "" {
		query.Set("downloadName", downloadName)
	}
	parsed.RawQuery = query.Encode()
	return parsed.String(), nil
}
