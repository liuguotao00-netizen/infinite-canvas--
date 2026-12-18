package service

import (
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/outbound"
)

// ChannelModelsRequest 用户/代拉模型目录请求（影策同构）。
type ChannelModelsRequest struct {
	BaseURL   string                    `json:"baseUrl"`
	APIKey    string                    `json:"apiKey"`
	APIFormat string                    `json:"apiFormat"`
	Headers   []outbound.OutboundHeader `json:"headers"`
}

func (r ChannelModelsRequest) toModelChannel() model.ModelChannel {
	return model.ModelChannel{
		BaseURL:   strings.TrimSpace(r.BaseURL),
		APIKey:    strings.TrimSpace(r.APIKey),
		APIFormat: strings.TrimSpace(r.APIFormat),
	}
}
