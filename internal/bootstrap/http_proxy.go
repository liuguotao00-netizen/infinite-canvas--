package bootstrap

import (
	"context"

	"gorm.io/gorm"

	channelsapp "mfncanvas/internal/modules/channels/application"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelshandlerproxy "mfncanvas/internal/modules/channels/handler/proxy"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationapp "mfncanvas/internal/modules/generation/application"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logsapp "mfncanvas/internal/modules/logs/application"
	logsdto "mfncanvas/internal/modules/logs/dto"
	usersapp "mfncanvas/internal/modules/users/application"
	userssvc "mfncanvas/internal/modules/users/service"
)

func bindProxyHTTP(store *gorm.DB, channelsApp channelsapp.Service, usersApp usersapp.Service, logsApp logsapp.Service, generationApp generationapp.Service) channelshandlerproxy.Endpoints {
	return channelshandlerproxy.Endpoints{
		OwnsVideoTask: generationApp.UserOwnsVideoTask,
		ResolveOwnedVideoTaskTarget: func(userID, id string) (channelshandlerproxy.VideoProxyTarget, bool, error) {
			target, ok, err := generationApp.ResolveOwnedVideoTaskTarget(userID, id)
			if err != nil || !ok {
				return channelshandlerproxy.VideoProxyTarget{}, ok, err
			}
			return channelshandlerproxy.VideoProxyTarget{
				ChannelID:         target.ChannelID,
				ChannelKeyID:      target.ChannelKeyID,
				ModelKey:          target.ModelKey,
				ProviderRequestID: target.ProviderRequestID,
			}, true, nil
		},
		IsMiniMaxTTSModelName:     generationsvc.IsMiniMaxTTSModelName,
		TokenDanceRecoveryMessage: generationsvc.TokenDanceRecoveryMessage,
		UserFromContext:           userssvc.UserFromContext,
		AiUseCases: channelshandlerproxy.AiUseCases{
			UserCanUseRemoteModelChannel:  channelsApp.UserCanUseRemoteModelChannel,
			SelectModelChannelForModel:    channelsApp.SelectModelChannelForModel,
			RequireAuthUserChannelAccess:  usersApp.RequireAuthUserChannelAccess,
			ApplyChannelModelOutboundAuth: channelsApp.ApplyChannelModelOutboundAuth,
			HTTPClientForChannel:          channelsApp.HTTPClientForChannel,
			IsGeminiChannel:               channelssvc.IsGeminiChannel,
			LogUpstreamCall:               logsApp.LogUpstreamCall,
			WithProviderAnalytics:         logsapp.WithProviderAnalytics,
			BuildModelChannelURL:          channelsApp.BuildModelChannelURL,
			AcquireChannelRuntime: func(ctx context.Context, channelID string, opts channelssvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
				return channelsApp.AcquireChannelRuntime(ctx, store, channelID, opts)
			},
			RecordUpstreamFailureWithKey: channelsApp.RecordLogicalRouteUpstreamFailureWithKey,
			ResolveChannelModelProtocol: func(channel channelsdto.ModelChannel, modelKey string) logsdto.APICallProtocol {
				meta := channelsApp.ResolveProxyChannelModelProtocol(channel, modelKey)
				return logsdto.APICallProtocol{
					ProtocolPluginID:      meta.PluginID,
					ProtocolPluginName:    meta.PluginName,
					ProtocolPluginVersion: meta.PluginVersion,
					ProtocolProviderID:    meta.ProviderID,
				}
			},
		},
	}
}
