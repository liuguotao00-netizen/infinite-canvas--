package service

import (
	billingdto "mfncanvas/internal/modules/billing/dto"

	pricevalue "mfncanvas/internal/shared/pricing"
	"strings"
)

func ModelPriceTierSelectorKey(tier billingdto.ModelPriceTier) string {
	if key := strings.TrimSpace(tier.SelectorKey); key != "" {
		return key
	}
	_, key, err := pricevalue.CanonicalSKUSelector(tier.Selector)
	if err != nil || key == "" {
		return "{}"
	}
	return key
}
