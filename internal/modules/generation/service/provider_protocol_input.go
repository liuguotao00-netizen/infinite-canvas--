package service

import (
	channelsservice "mfncanvas/internal/modules/channels/service"
	"strings"
)

func ProtocolTransportFromInput(input channelsservice.Input) ProtocolTransportConfig {
	return ProtocolTransportConfig{
		BaseURL: strings.TrimSpace(input.Config.BaseURL),
		APIKey:  strings.TrimSpace(input.Config.APIKey),
		Headers: input.Config.Headers,
	}
}
