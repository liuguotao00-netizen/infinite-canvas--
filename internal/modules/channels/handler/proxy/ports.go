package proxy

import (
	context "context"
	logssvc "mfncanvas/internal/modules/logs/service"
	http "net/http"
)

// 按用例显式绑定依赖，处理请求时不再查找服务。
type Endpoints struct {
	IsMiniMaxTTSModelName     func(string) bool
	TokenDanceRecoveryMessage func(string) string
	UserFromContext           func(ctx context.Context) (AuthUser, bool)
	AiUseCases                AiUseCases
}

type AiUseCases struct {
	UserCanUseRemoteModelChannel  func(user AuthUser) bool
	SelectModelChannelForModel    func(modelName string, channelID string) (ModelChannel, error)
	RequireAuthUserChannelAccess  func(actor AuthUser, channelID string) error
	ApplyChannelModelOutboundAuth func(req *http.Request, channel ModelChannel, modelKey string) error
	HTTPClientForChannel          func(channel ModelChannel) *http.Client
	IsGeminiChannel               func(channel ModelChannel) bool
	LogUpstreamCall               func(ctx context.Context, call ApiCallLog)
	WithProviderAnalytics         func(ctx context.Context, meta logssvc.ProviderAnalyticsContext) context.Context
	BuildModelChannelURL          func(channel ModelChannel, path string) string
}
