package service

import (
	"context"
	logsdto "mfncanvas/internal/modules/logs/dto"
)

type ProviderAnalyticsKey struct{}

// providerAnalyticsContext 保存一次任务执行期间所有上游调用的归属信息。
type ProviderAnalyticsContext struct {
	UserID                string
	UserDisplayName       string
	TaskID                string
	TraceID               string
	RequestID             string
	BillingOrderID        string
	ChannelID             string
	ChannelName           string
	ChannelKeyID          string
	ChannelKeyMasked      string
	Model                 string
	Capability            string
	Operation             string
	ProviderRequestID     string
	VideoSeconds          int
	RouteRun              int
	GenerationContentJSON string
	APICallProtocol       logsdto.APICallProtocol
}

func ProviderAnalyticsFromContext(ctx context.Context) ProviderAnalyticsContext {
	if ctx == nil {
		return ProviderAnalyticsContext{}
	}
	meta, _ := ctx.Value(ProviderAnalyticsKey{}).(ProviderAnalyticsContext)
	return meta
}

// ProviderAnalyticsMeta 供 handler 等外部包写入上下文元信息。
type ProviderAnalyticsMeta = ProviderAnalyticsContext
