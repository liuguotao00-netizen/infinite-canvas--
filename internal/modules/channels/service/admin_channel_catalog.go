package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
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

func ApplyChannelCatalogAuth(request *http.Request, channel channelsdto.ModelChannel) {
	apiKey := strings.TrimSpace(channel.APIKey)
	if apiKey == "" {
		return
	}
	if NormalizeChannelAPIFormat(channel.APIFormat) == ChannelAPIFormatGemini {
		request.Header.Set("x-goog-api-key", apiKey)
		return
	}
	request.Header.Set("Authorization", "Bearer "+apiKey)
}
