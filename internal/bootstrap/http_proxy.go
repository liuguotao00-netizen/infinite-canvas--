package bootstrap

import (
	"context"
	"database/sql"
	"net/http"

	"gorm.io/gorm"

	channelsapp "mfncanvas/internal/modules/channels/application"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelshandlerproxy "mfncanvas/internal/modules/channels/handler/proxy"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsapp "mfncanvas/internal/modules/logs/application"
	logsdto "mfncanvas/internal/modules/logs/dto"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
)

func bindProxyHTTP(channelsApp channelsapp.Service, usersApp usersapp.Service, logsApp logsapp.Service) channelshandlerproxy.Endpoints {
	return channelshandlerproxy.Endpoints{
		IsMiniMaxTTSModelName: generationsvc.IsMiniMaxTTSModelName, TokenDanceRecoveryMessage: generationsvc.TokenDanceRecoveryMessage,
		UserFromContext: func(ctx context.Context) (channelshandlerproxy.AuthUser, bool) {
			result0, result1 := userssvc.UserFromContext(ctx)
			return result0, result1
		},
		AiUseCases: channelshandlerproxy.AiUseCases{
			UserCanUseRemoteModelChannel: func(user channelshandlerproxy.AuthUser) bool {
				return channelsApp.UserCanUseRemoteModelChannel(proxyActor(user))
			},
			SelectModelChannelForModel: func(modelName string, channelID string) (channelshandlerproxy.ModelChannel, error) {
				result0, result1 := channelsApp.SelectModelChannelForModel(modelName, channelID)
				return toProxyModelChannel(result0), result1
			},
			RequireAuthUserChannelAccess: func(actor channelshandlerproxy.AuthUser, channelID string) error {
				return usersApp.RequireAuthUserChannelAccess(actor, channelID)
			},
			ApplyChannelModelOutboundAuth: func(req *http.Request, channel channelshandlerproxy.ModelChannel, modelKey string) error {
				return channelsApp.ApplyChannelModelOutboundAuth(req, fromProxyModelChannel(channel), modelKey)
			},
			HTTPClientForChannel: func(channel channelshandlerproxy.ModelChannel) *http.Client {
				return channelsApp.HTTPClientForChannel(fromProxyModelChannel(channel))
			},
			IsGeminiChannel: func(channel channelshandlerproxy.ModelChannel) bool {
				return channelssvc.IsGeminiChannel(fromProxyModelChannel(channel))
			},
			LogUpstreamCall: func(ctx context.Context, call channelshandlerproxy.ApiCallLog) {
				logsApp.LogUpstreamCall(ctx, fromProxyApiCallLog(call))

			},
			WithProviderAnalytics: logsapp.WithProviderAnalytics,
			BuildModelChannelURL: func(channel channelshandlerproxy.ModelChannel, path string) string {
				return channelsApp.BuildModelChannelURL(fromProxyModelChannel(channel), path)
			},
		},
	}
}

func proxyActor(user channelshandlerproxy.AuthUser) channelsapp.Actor {
	return user.Actor()
}

func toProxyModelChannel(v channelsdto.ModelChannel) channelshandlerproxy.ModelChannel {
	return channelshandlerproxy.ModelChannel{
		ID:                  v.ID,
		APIFormat:           v.APIFormat,
		Name:                v.Name,
		BaseURL:             v.BaseURL,
		APIKey:              v.APIKey,
		Models:              v.Models,
		InventoryModelCount: v.InventoryModelCount,
		EnabledModelCount:   v.EnabledModelCount,
		Timeout:             v.Timeout,
		Enabled:             v.Enabled,
		Remark:              v.Remark,
		UploadAPIKey:        v.UploadAPIKey,
		BridgeID:            v.BridgeID,
		ModelCapabilities:   v.ModelCapabilities,
		RetiredModelsJSON:   v.RetiredModelsJSON,
		MediaTransport:      v.MediaTransport,
		RetiredModels:       v.RetiredModels,
		SortOrder:           v.SortOrder,
		CreatedAt:           v.CreatedAt,
		UpdatedAt:           v.UpdatedAt,
		DeletedAt:           sql.NullTime(v.DeletedAt),
	}
}

func fromProxyModelChannel(v channelshandlerproxy.ModelChannel) channelsdto.ModelChannel {
	return channelsdto.ModelChannel{
		ID:                  v.ID,
		APIFormat:           v.APIFormat,
		Name:                v.Name,
		BaseURL:             v.BaseURL,
		APIKey:              v.APIKey,
		Models:              v.Models,
		InventoryModelCount: v.InventoryModelCount,
		EnabledModelCount:   v.EnabledModelCount,
		Timeout:             v.Timeout,
		Enabled:             v.Enabled,
		Remark:              v.Remark,
		UploadAPIKey:        v.UploadAPIKey,
		BridgeID:            v.BridgeID,
		ModelCapabilities:   v.ModelCapabilities,
		RetiredModelsJSON:   v.RetiredModelsJSON,
		MediaTransport:      v.MediaTransport,
		RetiredModels:       v.RetiredModels,
		SortOrder:           v.SortOrder,
		CreatedAt:           v.CreatedAt,
		UpdatedAt:           v.UpdatedAt,
		DeletedAt:           gorm.DeletedAt(v.DeletedAt),
	}
}

func fromProxyApiCallLog(v channelshandlerproxy.ApiCallLog) logsdto.ApiCallLog {
	return logsdto.ApiCallLog{
		APICallProtocol:       logsdto.APICallProtocol(v.APICallProtocol),
		ID:                    v.ID,
		UserID:                v.UserID,
		TraceID:               v.TraceID,
		RequestID:             v.RequestID,
		ChannelID:             v.ChannelID,
		TaskID:                v.TaskID,
		BillingOrderID:        v.BillingOrderID,
		Source:                v.Source,
		Capability:            v.Capability,
		Operation:             v.Operation,
		RequestKind:           v.RequestKind,
		Billable:              v.Billable,
		APIFormat:             v.APIFormat,
		Method:                v.Method,
		Path:                  v.Path,
		Model:                 v.Model,
		Status:                logsdto.ApiCallStatus(v.Status),
		StatusCode:            v.StatusCode,
		DurationMs:            v.DurationMs,
		PollCount:             v.PollCount,
		ProviderStatus:        v.ProviderStatus,
		InputTokens:           v.InputTokens,
		OutputTokens:          v.OutputTokens,
		CachedTokens:          v.CachedTokens,
		CacheWriteTokens:      v.CacheWriteTokens,
		UsageAvailable:        v.UsageAvailable,
		MediaCount:            v.MediaCount,
		VideoSeconds:          v.VideoSeconds,
		ProviderRequestID:     v.ProviderRequestID,
		RouteRun:              v.RouteRun,
		EstimatedCostMicros:   v.EstimatedCostMicros,
		CostAvailable:         v.CostAvailable,
		Currency:              v.Currency,
		ErrorCode:             v.ErrorCode,
		Error:                 v.Error,
		ConcurrencyLimit:      v.ConcurrencyLimit,
		UpstreamURL:           v.UpstreamURL,
		RequestContentType:    v.RequestContentType,
		RequestBody:           v.RequestBody,
		ResponseBody:          v.ResponseBody,
		GenerationContentJSON: v.GenerationContentJSON,
		StartedAt:             v.StartedAt,
		CreatedAt:             v.CreatedAt,
		CreatedAtEpoch:        v.CreatedAtEpoch,
		StorageBytes:          v.StorageBytes,
	}
}
