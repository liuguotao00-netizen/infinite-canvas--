package service

import (
	billingdto "mfncanvas/internal/modules/billing/dto"

	"errors"
	"math/big"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
	"strings"
	"time"
)

type TierCreditPrices struct {
	Unit, Input, Output, Cached, CacheWrite int64
}

func TierBaseTokenPrices(tier *billingdto.ModelPriceTier, unit int64) TierCreditPrices {
	return TierCreditPrices{
		Unit: unit, Input: tier.InputTokenPriceMicrocredits, Output: tier.OutputTokenPriceMicrocredits,
		Cached: tier.CachedTokenPriceMicrocredits, CacheWrite: tier.CacheWriteTokenPriceMicrocredits,
	}
}

func ConvertTierTokenPrices(pricing GroupPricing, prices TierCreditPrices) (TierCreditPrices, error) {
	var err error
	out := prices
	out.Input, err = pricing.ConvertPrice(prices.Input)
	if err != nil {
		return out, err
	}
	out.Output, err = pricing.ConvertPrice(prices.Output)
	if err != nil {
		return out, err
	}
	out.Cached, err = pricing.ConvertPrice(prices.Cached)
	if err != nil {
		return out, err
	}
	out.CacheWrite, err = pricing.ConvertPrice(prices.CacheWrite)
	if err != nil {
		return out, err
	}
	return out, nil
}

func TokenPriceRuleSnapshot(pricing GroupPricing, capability string, tier *billingdto.ModelPriceTier, at time.Time) ([]billingdto.BillingTokenPriceRule, error) {
	_ = capability
	if tier == nil || !tier.TokenPriceRulesEnabled || len(tier.TokenPriceRules) == 0 {
		return nil, nil
	}
	rules := make([]billingdto.BillingTokenPriceRule, 0, len(tier.TokenPriceRules))
	ruleNo := 0
	for _, rule := range tier.TokenPriceRules {
		if !rule.Enabled {
			continue
		}
		if !rule.MatchesTime(at) {
			continue
		}
		converted, err := ConvertTierTokenPrices(pricing, TierCreditPrices{
			Input: rule.InputTokenPriceMicrocredits, Output: rule.OutputTokenPriceMicrocredits,
			Cached: rule.CachedTokenPriceMicrocredits, CacheWrite: rule.CacheWriteTokenPriceMicrocredits,
		})
		if err != nil {
			return nil, err
		}
		ruleNo++
		rules = append(rules, billingdto.BillingTokenPriceRule{
			Rule: ruleNo, MinInputTokens: rule.MinInputTokens, MaxInputTokens: rule.MaxInputTokens,
			Input: converted.Input, Output: converted.Output, Cached: converted.Cached, CacheWrite: converted.CacheWrite,
		})
		if len(rules) >= pricevalue.MaxTokenPriceRules {
			break
		}
	}
	return rules, nil
}

func TokenEstimateAmount(capability string, prices TierCreditPrices, inputTokens, outputTokens, multiplierBPS int64) (int64, error) {
	if outputTokens < 0 || inputTokens < 0 {
		return 0, ErrInvalidTokenBillingArgs
	}
	usage := billingrules.TokenUsage{OutputTokens: outputTokens}
	if strings.ToLower(strings.TrimSpace(capability)) != "video" {
		usage.InputTokens = inputTokens
	}
	terms := billingrules.TokenTerms(capability, usage, billingrules.TokenPriceSet{
		Input: prices.Input, Output: prices.Output, Cached: prices.Cached, CacheWrite: prices.CacheWrite,
	})
	return billingrules.TokenAmount(multiplierBPS, terms...)
}

var ErrInvalidTokenBillingArgs = errors.New("token billing args invalid")

// ApplyVideoTokenHoldBuffer 为视频 Token 预授权增加 10% 缓冲；溢出必须显式报错，禁止静默回退原金额。
func ApplyVideoTokenHoldBuffer(amount int64) (int64, error) {
	if amount < 0 {
		return 0, errors.New("计费金额无效")
	}
	if amount == 0 {
		return 0, nil
	}
	product := new(big.Int).Mul(big.NewInt(amount), big.NewInt(11))
	product.Add(product, big.NewInt(9))
	product.Quo(product, big.NewInt(10))
	if !product.IsInt64() {
		return 0, errors.New("视频 Token 预授权金额溢出")
	}
	return product.Int64(), nil
}
