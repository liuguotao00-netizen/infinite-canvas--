package dto

import (
	pricevalue "mfncanvas/internal/shared/pricing"
	"strings"
)

// ChannelModelPriceTierSelector 返回价档规格选择器（优先内存 Selector，否则解析 SelectorJSON）。
func ChannelModelPriceTierSelector(tier ChannelModelPriceTier) map[string]string {
	if len(tier.Selector) > 0 {
		return tier.Selector
	}
	return pricevalue.DecodeSKUSelector(tier.SelectorJSON)
}

// HydrateChannelModelPriceTier 只填充存储用的 selector / selectorKey / selectorJSON。
// Resolution 与 VideoSeconds 是数据库占位列，不从 selector 回填。
func HydrateChannelModelPriceTier(tier *ChannelModelPriceTier) {
	if tier == nil {
		return
	}
	if len(tier.Selector) == 0 {
		tier.Selector = pricevalue.DecodeSKUSelector(tier.SelectorJSON)
	}
	if strings.TrimSpace(tier.SelectorKey) == "" {
		if _, key, err := pricevalue.CanonicalSKUSelector(tier.Selector); err == nil {
			tier.SelectorKey = key
		}
	}
	if strings.TrimSpace(tier.SelectorJSON) == "" && tier.SelectorKey != "" {
		tier.SelectorJSON = tier.SelectorKey
	}
}
