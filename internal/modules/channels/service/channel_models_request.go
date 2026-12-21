package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"
	"mfncanvas/internal/platform/outbound"
	"strings"
)

// ChannelModelsRequest 用户/代拉模型目录请求（影策同构）。
type ChannelModelsRequest struct {
	BaseURL   string                    `json:"baseUrl"`
	APIKey    string                    `json:"apiKey"`
	APIFormat string                    `json:"apiFormat"`
	Headers   []outbound.OutboundHeader `json:"headers"`
}

func (r ChannelModelsRequest) ToModelChannel() channelsdto.ModelChannel {
	return channelsdto.ModelChannel{
		BaseURL:   strings.TrimSpace(r.BaseURL),
		APIKey:    strings.TrimSpace(r.APIKey),
		APIFormat: strings.TrimSpace(r.APIFormat),
	}
}
