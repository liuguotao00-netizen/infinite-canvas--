package dto

import (
	"encoding/json"
	"errors"
	"strings"
)

type BillingTokenPriceRule struct {
	Rule           int   `json:"rule"`
	MinInputTokens int64 `json:"minInputTokens"`
	MaxInputTokens int64 `json:"maxInputTokens"`
	Input          int64 `json:"input"`
	Output         int64 `json:"output"`
	Cached         int64 `json:"cached"`
	CacheWrite     int64 `json:"cacheWrite"`
}

func MatchBillingTokenPriceRule(rules []BillingTokenPriceRule, inputTokens int64) (BillingTokenPriceRule, bool) {
	for _, rule := range rules {
		if inputTokens >= rule.MinInputTokens && (rule.MaxInputTokens <= 0 || inputTokens < rule.MaxInputTokens) {
			return rule, true
		}
	}
	return BillingTokenPriceRule{}, false
}

type TokenPriceSet struct {
	Input, Output, Cached, CacheWrite int64
}

func EncodeBillingTokenPriceRules(rules []BillingTokenPriceRule) (string, error) {
	if len(rules) == 0 {
		return "", nil
	}
	encoded, err := json.Marshal(rules)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func (o BillingOrder) BillingTokenPriceRules() ([]BillingTokenPriceRule, error) {
	raw := strings.TrimSpace(o.TokenPriceRulesJSON)
	if raw == "" {
		return nil, nil
	}
	var rules []BillingTokenPriceRule
	if err := json.Unmarshal([]byte(raw), &rules); err != nil {
		return nil, errors.New("订单分时 Token 价格快照无效")
	}
	return rules, nil
}

func (o BillingOrder) TokenPrices(inputTokens int64) (TokenPriceSet, int, error) {
	base := TokenPriceSet{
		Input: o.InputTokenPriceMicrocredits, Output: o.OutputTokenPriceMicrocredits,
		Cached: o.CachedTokenPriceMicrocredits, CacheWrite: o.CacheWriteTokenPriceMicrocredits,
	}
	rules, err := o.BillingTokenPriceRules()
	if err != nil {
		return base, 0, err
	}
	if rule, ok := MatchBillingTokenPriceRule(rules, inputTokens); ok {
		return TokenPriceSet{Input: rule.Input, Output: rule.Output, Cached: rule.Cached, CacheWrite: rule.CacheWrite}, rule.Rule, nil
	}
	return base, 0, nil
}
