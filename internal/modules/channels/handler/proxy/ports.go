package proxy

import (
	context "context"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	logsdto "mfncanvas/internal/modules/logs/dto"
	logssvc "mfncanvas/internal/modules/logs/service"
	userprincipal "mfncanvas/internal/shared/userprincipal"
	http "net/http"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	IsMiniMaxTTSModelName     func(string) bool
	TokenDanceRecoveryMessage func(string) string
	UserFromContext           func(ctx context.Context) (AuthUser, bool)
	AiUseCases                AiUseCases
	// OwnsVideoTask 由 bootstrap 注入（generation 公开能力），校验视频任务归属当前用户。
	OwnsVideoTask func(userID, id string) (bool, error)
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
}
