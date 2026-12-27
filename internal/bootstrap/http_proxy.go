package bootstrap

import (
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

func bindProxyHTTP(channelsApp channelsapp.Service, usersApp usersapp.Service, logsApp logsapp.Service, ownsVideoTask func(userID, id string) (bool, error)) channelshandlerproxy.Endpoints {
	return channelshandlerproxy.Endpoints{
		OwnsVideoTask:             ownsVideoTask,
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
