package application

import (
	kernel "mfncanvas/internal/platform/kernel"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	"testing"
)

func TestPriceTierProviderModelKeyField(t *testing.T) {
	tier := channelsdto.ChannelModelPriceTier{ProviderModelKey: "gpt-image-2"}
	if kernel.FirstNonBlankRaw(tier.ProviderModelKey, "fallback") != "gpt-image-2" {
		t.Fatal("price tier providerModelKey must win")
	}
}
