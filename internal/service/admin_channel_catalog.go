package service

import (
	"net/http"
	"strings"
	"time"

	"mfncanvas/internal/model"
)

const (
	ChannelAPIFormatOpenAI = "openai"
	ChannelAPIFormatGemini = "gemini"
)

// 渠道拉目录只认 apiFormat（影策同构）；执行协议只在 channel_models.protocol。

var adminModelHTTPClient = &http.Client{Timeout: 30 * time.Second}

func normalizeChannelAPIFormat(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case ChannelAPIFormatGemini:
		return ChannelAPIFormatGemini
	default:
		return ChannelAPIFormatOpenAI
	}
}

// channelAPIFormatForCatalog 拉目录只接受 openai / gemini；空值视为 openai。
func channelAPIFormatForCatalog(value string) (string, error) {
	raw := strings.ToLower(strings.TrimSpace(value))
	if raw == "" {
		return ChannelAPIFormatOpenAI, nil
	}
	if raw == ChannelAPIFormatOpenAI || raw == ChannelAPIFormatGemini {
		return raw, nil
	}
	return "", safeMessageError{message: "接口协议不支持拉取模型"}
}

func applyChannelCatalogAuth(request *http.Request, channel model.ModelChannel) {
	apiKey := strings.TrimSpace(channel.APIKey)
	if apiKey == "" {
		return
	}
	if normalizeChannelAPIFormat(channel.APIFormat) == ChannelAPIFormatGemini {
		request.Header.Set("x-goog-api-key", apiKey)
		return
	}
	request.Header.Set("Authorization", "Bearer "+apiKey)
}

