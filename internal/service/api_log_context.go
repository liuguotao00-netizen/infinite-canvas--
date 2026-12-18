package service

import (
	"context"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type providerAnalyticsKey struct{}

// providerAnalyticsContext 保存一次任务执行期间所有上游调用的归属信息（对齐 yingce）。
type providerAnalyticsContext struct {
	UserID                string
	UserDisplayName       string
	TaskID                string
	TraceID               string
	RequestID             string
	BillingOrderID        string
	ChannelID             string
	ChannelName           string
	Model                 string
	Capability            string
	Operation             string
	ProviderRequestID     string
	VideoSeconds          int
	RouteRun              int
	GenerationContentJSON string
	APICallProtocol       model.APICallProtocol
}

func withProviderAnalytics(ctx context.Context, meta providerAnalyticsContext) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	current, _ := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	merged := current
	if meta.UserID != "" {
		merged.UserID = meta.UserID
	}
	if meta.UserDisplayName != "" {
		merged.UserDisplayName = meta.UserDisplayName
	}
	if meta.TaskID != "" {
		merged.TaskID = meta.TaskID
	}
	if meta.TraceID != "" {
		merged.TraceID = meta.TraceID
	}
	if meta.RequestID != "" {
		merged.RequestID = meta.RequestID
	}
	if meta.BillingOrderID != "" {
		merged.BillingOrderID = meta.BillingOrderID
	}
	if meta.ChannelID != "" {
		merged.ChannelID = meta.ChannelID
	}
	if meta.ChannelName != "" {
		merged.ChannelName = meta.ChannelName
	}
	if meta.Model != "" {
		merged.Model = meta.Model
	}
	if meta.Capability != "" {
		merged.Capability = meta.Capability
	}
	if meta.Operation != "" {
		merged.Operation = meta.Operation
	}
	if meta.ProviderRequestID != "" {
		merged.ProviderRequestID = meta.ProviderRequestID
	}
	if meta.VideoSeconds > 0 {
		merged.VideoSeconds = meta.VideoSeconds
	}
	if meta.RouteRun > 0 {
		merged.RouteRun = meta.RouteRun
	}
	if meta.GenerationContentJSON != "" {
		merged.GenerationContentJSON = meta.GenerationContentJSON
	}
	if meta.APICallProtocol.ProtocolPluginID != "" || meta.APICallProtocol.ProtocolProviderID != "" {
		merged.APICallProtocol.ProtocolPluginID = firstNonEmpty(meta.APICallProtocol.ProtocolPluginID, merged.APICallProtocol.ProtocolPluginID)
		merged.APICallProtocol.ProtocolPluginName = firstNonEmpty(meta.APICallProtocol.ProtocolPluginName, merged.APICallProtocol.ProtocolPluginName)
		merged.APICallProtocol.ProtocolPluginVersion = firstNonEmpty(meta.APICallProtocol.ProtocolPluginVersion, merged.APICallProtocol.ProtocolPluginVersion)
		merged.APICallProtocol.ProtocolProviderID = firstNonEmpty(meta.APICallProtocol.ProtocolProviderID, merged.APICallProtocol.ProtocolProviderID)
	}
	return context.WithValue(ctx, providerAnalyticsKey{}, merged)
}

func providerAnalyticsFromContext(ctx context.Context) providerAnalyticsContext {
	if ctx == nil {
		return providerAnalyticsContext{}
	}
	meta, _ := ctx.Value(providerAnalyticsKey{}).(providerAnalyticsContext)
	return meta
}

// ProviderAnalyticsMeta 供 handler 等外部包写入上下文元信息。
type ProviderAnalyticsMeta = providerAnalyticsContext

// WithProviderAnalytics 供 handler 等外部包写入上下文元信息。
func WithProviderAnalytics(ctx context.Context, meta providerAnalyticsContext) context.Context {
	return withProviderAnalytics(ctx, meta)
}

// taskProviderAnalytics 根据任务和执行信封构造日志归属；补全用户名和账单信息。
func taskProviderAnalytics(task *model.Task, channel model.ModelChannel, modelKey, capability string) providerAnalyticsContext {
	meta := providerAnalyticsContext{
		ChannelID:   strings.TrimSpace(channel.ID),
		ChannelName: strings.TrimSpace(channel.Name),
		Model:       strings.TrimSpace(modelKey),
		Capability:  strings.TrimSpace(capability),
	}
	if task == nil {
		return meta
	}
	meta.UserID = strings.TrimSpace(task.UserID)
	meta.TaskID = strings.TrimSpace(task.ID)
	meta.TraceID = strings.TrimSpace(task.TraceID)
	meta.RequestID = strings.TrimSpace(task.RequestID)
	meta.BillingOrderID = strings.TrimSpace(task.BillingOrderID)
	meta.Operation = strings.TrimSpace(task.Operation)
	meta.ProviderRequestID = strings.TrimSpace(task.ProviderRequestID)
	meta.RouteRun = task.RouteRun
	meta.APICallProtocol = protocolAnalyticsMeta("", "", task.ProtocolBindingJSON)
	if meta.UserID != "" {
		if user, ok, err := repository.GetUserByID(meta.UserID); err == nil && ok {
			meta.UserDisplayName = strings.TrimSpace(user.Username)
		}
	}
	return meta
}
