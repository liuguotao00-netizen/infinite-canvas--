package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"net/http"
	"strings"
)

func IsGeminiChannel(channel channelsdto.ModelChannel) bool {
	return NormalizeChannelAPIFormat(channel.APIFormat) == ChannelAPIFormatGemini
}

func BuildGeminiChannelURL(channel channelsdto.ModelChannel, path string) string {
	baseURL := strings.TrimRight(strings.TrimSpace(channel.BaseURL), "/")
	if strings.HasSuffix(strings.ToLower(baseURL), "/v1beta") {
		baseURL = baseURL[:len(baseURL)-len("/v1beta")]
	}
	return baseURL + path
}

func SetModelChannelAuthHeader(request *http.Request, channel channelsdto.ModelChannel) {
	ApplyChannelCatalogAuth(request, channel)
}
