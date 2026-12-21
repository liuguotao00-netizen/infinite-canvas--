package repository

import (
	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// billingImagePricingProjection 把订单价格快照转成纯计费规则输入，避免 repository 规则化逻辑散落各处。
func BillingImagePricingProjection(p *pricevalue.ImagePricing) *billingrules.ImagePricing {
	if p == nil {
		return nil
	}
	tiers := make([]billingrules.ImagePriceTier, len(p.OutputTiers))
	for i, tier := range p.OutputTiers {
		tiers[i] = billingrules.ImagePriceTier{MaxPixels: tier.MaxPixels, UnitPriceMicrocredits: tier.UnitPriceMicrocredits}
	}
	return &billingrules.ImagePricing{InputPriceMicrocredits: p.InputPriceMicrocredits, FreeInputImages: p.FreeInputImages, OutputTiers: tiers}
}

func BillingImageUsageProjection(usage *billingdto.ImageBillingUsage) *billingrules.ImageBillingUsage {
	if usage == nil {
		return nil
	}
	outputs := make([]billingrules.ImageOutputUsage, len(usage.Outputs))
	for i, output := range usage.Outputs {
		outputs[i] = billingrules.ImageOutputUsage{Index: output.Index, Width: output.Width, Height: output.Height}
	}
	return &billingrules.ImageBillingUsage{InputImages: usage.InputImages, Outputs: outputs, Source: usage.Source}
}
