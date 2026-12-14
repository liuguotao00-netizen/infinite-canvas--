package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

var TokenPricingLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

const MaxTokenPriceRules = 48

type TokenPriceRule struct {
	Enabled                          bool  `json:"enabled"`
	Weekdays                         []int `json:"weekdays"`
	Start                            string `json:"start"`
	End                              string `json:"end"`
	MinInputTokens                   int64 `json:"minInputTokens"`
	MaxInputTokens                   int64 `json:"maxInputTokens"`
	InputTokenPriceMicrocredits      int64 `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64 `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64 `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64 `json:"cacheWriteTokenPriceMicrocredits"`
}

func ParseTokenPriceClock(value string, allowEndOfDay bool) (int, error) {
	parts := strings.Split(strings.TrimSpace(value), ":")
	if len(parts) != 2 || len(parts[0]) != 2 || len(parts[1]) != 2 {
		return 0, fmt.Errorf("时间 %q 必须是 HH:MM", value)
	}
	hour, hourErr := strconv.Atoi(parts[0])
	minute, minuteErr := strconv.Atoi(parts[1])
	if hourErr != nil || minuteErr != nil || minute < 0 || minute > 59 || hour < 0 {
		return 0, fmt.Errorf("时间 %q 必须是 HH:MM", value)
	}
	total := hour*60 + minute
	if total > 24*60 || (total == 24*60 && !allowEndOfDay) || (hour == 24 && minute != 0) {
		return 0, fmt.Errorf("时间 %q 超出范围", value)
	}
	return total, nil
}

func (r TokenPriceRule) MatchesTime(at time.Time) bool {
	local := at.In(TokenPricingLocation)
	weekday := int(local.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	dayMatched := false
	for _, day := range r.Weekdays {
		if day == weekday {
			dayMatched = true
			break
		}
	}
	if !dayMatched {
		return false
	}
	start, startErr := ParseTokenPriceClock(r.Start, false)
	end, endErr := ParseTokenPriceClock(r.End, true)
	if startErr != nil || endErr != nil {
		return false
	}
	minute := local.Hour()*60 + local.Minute()
	return minute >= start && minute < end
}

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