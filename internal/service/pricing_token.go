package service

import (
	"errors"
	"math/big"
	"time"

	"mfncanvas/internal/kernel"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

var ErrBillingUsageUnavailable = repository.ErrBillingUsageUnavailable

type tierCreditPrices struct {
	Unit, Input, Output, Cached, CacheWrite int64
}

func tierBaseTokenPrices(tier *model.ModelPriceTier, unit int64) tierCreditPrices {
	return tierCreditPrices{
		Unit: unit, Input: tier.InputTokenPriceMicrocredits, Output: tier.OutputTokenPriceMicrocredits,
		Cached: tier.CachedTokenPriceMicrocredits, CacheWrite: tier.CacheWriteTokenPriceMicrocredits,
	}
}

func convertTierTokenPrices(pricing groupPricing, prices tierCreditPrices) (tierCreditPrices, error) {
	var err error
	out := prices
	out.Input, err = pricing.convertPrice(prices.Input)
	if err != nil {
		return out, err
	}
	out.Output, err = pricing.convertPrice(prices.Output)
	if err != nil {
		return out, err
	}
	out.Cached, err = pricing.convertPrice(prices.Cached)
	if err != nil {
		return out, err
	}
	out.CacheWrite, err = pricing.convertPrice(prices.CacheWrite)
	if err != nil {
		return out, err
	}
	return out, nil
}

func tokenPriceRuleSnapshot(pricing groupPricing, capability string, tier *model.ModelPriceTier, at time.Time) ([]model.BillingTokenPriceRule, error) {
	_ = capability
	if tier == nil || !tier.TokenPriceRulesEnabled || len(tier.TokenPriceRules) == 0 {
		return nil, nil
	}
	rules := make([]model.BillingTokenPriceRule, 0, len(tier.TokenPriceRules))
	ruleNo := 0
	for _, rule := range tier.TokenPriceRules {
		if !rule.Enabled {
			continue
		}
		if !rule.MatchesTime(at) {
			continue
		}
		converted, err := convertTierTokenPrices(pricing, tierCreditPrices{
			Input: rule.InputTokenPriceMicrocredits, Output: rule.OutputTokenPriceMicrocredits,
			Cached: rule.CachedTokenPriceMicrocredits, CacheWrite: rule.CacheWriteTokenPriceMicrocredits,
		})
		if err != nil {
			return nil, err
		}
		ruleNo++
		rules = append(rules, model.BillingTokenPriceRule{
			Rule: ruleNo, MinInputTokens: rule.MinInputTokens, MaxInputTokens: rule.MaxInputTokens,
			Input: converted.Input, Output: converted.Output, Cached: converted.Cached, CacheWrite: converted.CacheWrite,
		})
		if len(rules) >= model.MaxTokenPriceRules {
			break
		}
	}
	return rules, nil
}

func tokenEstimateAmount(capability string, prices tierCreditPrices, inputTokens, outputTokens, multiplierBPS int64) (int64, error) {
	if outputTokens < 0 || inputTokens < 0 {
		return 0, ErrInvalidTokenBillingArgs
	}
	terms := []kernel.TokenBillingTerm{{Tokens: outputTokens, PriceMicrocredits: prices.Output}}
	if capability != "video" {
		plainInput := inputTokens
		if plainInput < 0 {
			plainInput = 0
		}
		terms = append(terms,
			kernel.TokenBillingTerm{Tokens: plainInput, PriceMicrocredits: prices.Input},
		)
	}
	return kernel.TokenBillingAmount(multiplierBPS, terms...)
}

var ErrInvalidTokenBillingArgs = errors.New("token billing args invalid")

func applyVideoTokenHoldBuffer(amount int64) int64 {
	if amount <= 0 {
		return amount
	}
	product := new(big.Int).Mul(big.NewInt(amount), big.NewInt(11))
	product.Add(product, big.NewInt(9))
	product.Quo(product, big.NewInt(10))
	if !product.IsInt64() {
		return amount
	}
	return product.Int64()
}
