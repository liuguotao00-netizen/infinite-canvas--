package service

import (
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// toBillingImagePricing 将持久化计价配置投影为纯计费规则输入。
func ToBillingImagePricing(p *pricevalue.ImagePricing) *billingrules.ImagePricing {
	if p == nil {
		return nil
	}
	tiers := make([]billingrules.ImagePriceTier, len(p.OutputTiers))
	for i, tier := range p.OutputTiers {
		tiers[i] = billingrules.ImagePriceTier{MaxPixels: tier.MaxPixels, UnitPriceMicrocredits: tier.UnitPriceMicrocredits}
	}
	return &billingrules.ImagePricing{
		InputPriceMicrocredits: p.InputPriceMicrocredits,
		FreeInputImages:        p.FreeInputImages,
		OutputTiers:            tiers,
	}
}

// fromBillingImagePricing 将换算后的纯计费结果转回模型快照，保持订单/目录输出结构不变。
func FromBillingImagePricing(p *billingrules.ImagePricing) *pricevalue.ImagePricing {
	if p == nil {
		return nil
	}
	tiers := make([]pricevalue.ImagePriceTier, len(p.OutputTiers))
	for i, tier := range p.OutputTiers {
		tiers[i] = pricevalue.ImagePriceTier{MaxPixels: tier.MaxPixels, UnitPriceMicrocredits: tier.UnitPriceMicrocredits}
	}
	return &pricevalue.ImagePricing{
		InputPriceMicrocredits: p.InputPriceMicrocredits,
		FreeInputImages:        p.FreeInputImages,
		OutputTiers:            tiers,
	}
}
