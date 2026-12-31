package proxy

import (
	context "context"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	userprincipal "mfncanvas/internal/shared/userprincipal"
	http "net/http"
	"time"
)

// VideoProxyTarget 是视频内容代理从归属任务解析出的权威上游目标，严禁信任客户端传入的 channel/model/id。
type VideoProxyTarget struct {
	ChannelID         string
	ChannelKeyID      string
	ModelKey          string
	ProviderRequestID string
}

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	IsMiniMaxTTSModelName     func(string) bool
	TokenDanceRecoveryMessage func(string) string
	UserFromContext           func(ctx context.Context) (AuthUser, bool)
	AiUseCases                AiUseCases
	// OwnsVideoTask 兼容仅校验视频归属的旧端口；生产优先注入 ResolveOwnedVideoTaskTarget。
	OwnsVideoTask func(userID, id string) (bool, error)
	// ResolveOwnedVideoTaskTarget 由 bootstrap 注入（generation 公开能力），校验归属并返回任务的权威上游目标与绑定 Key。
	ResolveOwnedVideoTaskTarget func(userID, id string) (VideoProxyTarget, bool, error)
}

type AiUseCases struct {
	UserCanUseRemoteModelChannel  func(actor userprincipal.Actor) bool
	SelectModelChannelForModel    func(modelName string, channelID string) (channelsdto.ModelChannel, error)
	RequireAuthUserChannelAccess  func(actor AuthUser, channelID string) error
	ApplyChannelModelOutboundAuth func(req *http.Request, channel channelsdto.ModelChannel, modelKey string) error
	HTTPClientForChannel          func(channel channelsdto.ModelChannel) *http.Client
	IsGeminiChannel               func(channel channelsdto.ModelChannel) bool
	LogUpstreamCall               func(ctx context.Context, call logsdto.ApiCallLog)
	WithProviderAnalytics         func(ctx context.Context, meta logssvc.ProviderAnalyticsContext) context.Context
	BuildModelChannelURL          func(channel channelsdto.ModelChannel, path string) string
	ResolveChannelModelProtocol   func(channel channelsdto.ModelChannel, modelKey string) logsdto.APICallProtocol
	// AcquireChannelRuntime 按需单把选/钉 Key 并返回解密后的运行时凭据。
	AcquireChannelRuntime func(ctx context.Context, channelID string, opts channelssvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error)
	// RecordUpstreamFailureWithKey 在代理请求遇到上游错误时上报单 Key / 渠道级熔断。
	RecordUpstreamFailureWithKey func(ctx context.Context, channelID, channelModelID, channelKeyID string, statusCode int, errorText string, retryAfter time.Duration)
}
