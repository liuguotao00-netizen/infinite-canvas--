package service

import "mfncanvas/internal/model"

func effectiveCatalogPrice(price int64, multiplierBPS int64) int64 {
	if price <= 0 {
		return price
	}
	amount, err := creditAmount(price, 1, multiplierBPS)
	if err != nil {
		return price
	}
	return amount
}

func groupTierPricesWithPolicy(policy model.CreditPolicy, access *logicalGroupAccess, item *model.ChannelModel, tier *model.ChannelModelPriceTier, modelKey string) (groupPricing, tierCreditPrices, error) {
	pricing, err := access.pricing(item.PriceCurrency, modelKey)
	if err != nil {
		return groupPricing{}, tierCreditPrices{}, err
	}
	policyBPS := policy.DefaultMultiplierBPS
	if configured := policy.ModelMultiplierBPS[modelKey]; configured > 0 {
		policyBPS = configured
	}
	pricing.MultiplierBPS = combineMultiplierBPS(policyBPS, pricing.MultiplierBPS)
	var prices tierCreditPrices
	for _, pair := range []struct {
		source int64
		target *int64
	}{
		{tier.UnitPriceMicrocredits, &prices.Unit},
		{tier.InputTokenPriceMicrocredits, &prices.Input},
		{tier.OutputTokenPriceMicrocredits, &prices.Output},
		{tier.CachedTokenPriceMicrocredits, &prices.Cached},
		{tier.CacheWriteTokenPriceMicrocredits, &prices.CacheWrite},
	} {
		converted, convertErr := pricing.convertPrice(pair.source)
		if convertErr != nil {
			return groupPricing{}, tierCreditPrices{}, convertErr
		}
		*pair.target = converted
	}
	return pricing, prices, nil
}
