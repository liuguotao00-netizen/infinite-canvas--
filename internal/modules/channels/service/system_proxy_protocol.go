package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"net/http"
)

// 出站鉴权合同：channel_models 绑定协议时按 Registry 声明鉴权；否则回退渠道目录 apiFormat。

func ApplySystemProxyBuiltinAuth(req *http.Request, apiKey string, protocolID channelsdto.ChannelInterfaceType) {
	switch protocolID {
	case channelsdto.ChannelInterfaceGeminiVeo, channelsdto.ChannelInterfaceGeminiImage:
		req.Header.Set("x-goog-api-key", apiKey)
	case channelsdto.ChannelInterfaceClaudeAPI:
		req.Header.Set("x-api-key", apiKey)
		req.Header.Set("anthropic-version", "2023-06-01")
	default:
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}
}
