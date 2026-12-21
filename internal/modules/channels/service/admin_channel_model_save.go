package service

import (
	channelsdto "mfncanvas/internal/modules/channels/dto"

	"strings"
)

func CascadeProviderModelKeyOnTiers(existing *channelsdto.ChannelModel, input *AdminChannelModelSaveInput) {
	if existing == nil {
		return
	}
	previous := strings.TrimPrefix(strings.TrimSpace(existing.ProviderModelKey), "models/")
	next := strings.TrimPrefix(strings.TrimSpace(input.ProviderModelKey), "models/")
	if previous == "" || next == "" || previous == next {
		return
	}
	for i := range input.PriceTiers {
		tierKey := strings.TrimPrefix(strings.TrimSpace(input.PriceTiers[i].ProviderModelKey), "models/")
		if tierKey == "" || tierKey == previous {
			input.PriceTiers[i].ProviderModelKey = next
		}
	}
}
