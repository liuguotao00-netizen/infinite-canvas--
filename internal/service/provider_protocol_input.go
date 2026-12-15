package service

import (
	"strings"

	"mfncanvas/internal/generation"
)

func protocolTransportFromInput(input generation.Input) protocolTransportConfig {
	return protocolTransportConfig{
		BaseURL:   strings.TrimSpace(input.Config.BaseURL),
		APIKey:    strings.TrimSpace(input.Config.APIKey),
		SecretKey: strings.TrimSpace(input.Config.SecretKey),
		Headers:   input.Config.Headers,
	}
}
