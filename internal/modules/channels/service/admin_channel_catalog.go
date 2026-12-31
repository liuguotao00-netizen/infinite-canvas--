package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/shared/protocol"
	"net/http"
	"strings"
)

const (
	ChannelAPIFormatOpenAI = "openai"
	ChannelAPIFormatGemini = "gemini"
)

func NormalizeChannelAPIFormat(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case ChannelAPIFormatGemini:
		return ChannelAPIFormatGemini
	default:
		return ChannelAPIFormatOpenAI
	}
}

// ApplyChannelCatalogAuth 统一委托 protocol.ApplyBuiltinFormatAuth 写入渠道目录出站鉴权头。
func ApplyChannelCatalogAuth(request *http.Request, channel channelsdto.ModelChannel) {
	protocol.ApplyBuiltinFormatAuth(request, NormalizeChannelAPIFormat(channel.APIFormat), channel.APIKey)
}
