package application

import (
	"context"
	"strings"

	"gorm.io/gorm"

	logssvc "mfncanvas/internal/modules/logs/service"
	kernel "mfncanvas/internal/platform/kernel"
)

func withProviderAnalytics(ctx context.Context, meta logssvc.ProviderAnalyticsContext) context.Context {
	ctx = kernel.EnsureContext(ctx)
	current, _ := ctx.Value(logssvc.ProviderAnalyticsKey{}).(logssvc.ProviderAnalyticsContext)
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
		merged.APICallProtocol.ProtocolPluginID = kernel.FirstNonBlankRaw(meta.APICallProtocol.ProtocolPluginID, merged.APICallProtocol.ProtocolPluginID)
		merged.APICallProtocol.ProtocolPluginName = kernel.FirstNonBlankRaw(meta.APICallProtocol.ProtocolPluginName, merged.APICallProtocol.ProtocolPluginName)
		merged.APICallProtocol.ProtocolPluginVersion = kernel.FirstNonBlankRaw(meta.APICallProtocol.ProtocolPluginVersion, merged.APICallProtocol.ProtocolPluginVersion)
		merged.APICallProtocol.ProtocolProviderID = kernel.FirstNonBlankRaw(meta.APICallProtocol.ProtocolProviderID, merged.APICallProtocol.ProtocolProviderID)
	}
	return context.WithValue(ctx, logssvc.ProviderAnalyticsKey{}, merged)
}

// WithProviderAnalytics 供 handler 等外部包写入上下文元信息。
func WithProviderAnalytics(ctx context.Context, meta logssvc.ProviderAnalyticsContext) context.Context {
	return withProviderAnalytics(ctx, meta)
}

// TaskProviderAnalytics 根据任务快照与渠道信息构造日志归属；补全用户名和账单信息。
func (svc Service) TaskProviderAnalytics(store *gorm.DB, task *TaskInfo, channelID, channelName, modelKey, capability string) logssvc.ProviderAnalyticsContext {
	meta := logssvc.ProviderAnalyticsContext{
		ChannelID:   strings.TrimSpace(channelID),
		ChannelName: strings.TrimSpace(channelName),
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
	meta.APICallProtocol = svc.protocolAnalyticsMeta("", "", task.ProtocolBindingJSON)
	if meta.UserID != "" && svc.deps.UsersByIDs != nil {
		if users, err := svc.deps.UsersByIDs(store, []string{meta.UserID}); err == nil {
			if user, ok := users[meta.UserID]; ok {
				meta.UserDisplayName = strings.TrimSpace(user.Username)
			}
		}
	}
	return meta
}
