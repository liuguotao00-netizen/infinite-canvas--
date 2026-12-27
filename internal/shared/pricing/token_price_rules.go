package pricing

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

var TokenPricingLocation = time.FixedZone("Asia/Shanghai", 8*60*60)

const (
	MaxTokenPriceRules = 48
	// MaxUnitPriceMicrocredits 单次/每秒/每百万 Token 单价上限（1,000,000 算力点 = 1e12 microcredits），防止配置误填溢出。
	MaxUnitPriceMicrocredits int64 = 1_000_000 * 1_000_000
)

type TokenPriceRule struct {
	Enabled                          bool   `json:"enabled"`
	Weekdays                         []int  `json:"weekdays"`
	Start                            string `json:"start"`
	End                              string `json:"end"`
	MinInputTokens                   int64  `json:"minInputTokens"`
	MaxInputTokens                   int64  `json:"maxInputTokens"`
	InputTokenPriceMicrocredits      int64  `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits     int64  `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits     int64  `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits int64  `json:"cacheWriteTokenPriceMicrocredits"`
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

// ValidateTokenPriceRules 校验文本分时/上下文阶梯规则的星期、时间区间（HH:MM 且不跨零点）、上下文范围与非负单价。
func ValidateTokenPriceRules(rules []TokenPriceRule) error {
	if len(rules) > MaxTokenPriceRules {
		return fmt.Errorf("分时 Token 规则最多 %d 条", MaxTokenPriceRules)
	}
	for i, rule := range rules {
		idx := i + 1
		if len(rule.Weekdays) == 0 {
			return fmt.Errorf("第 %d 条分时规则至少选择一个星期", idx)
		}
		seenDay := make(map[int]struct{}, len(rule.Weekdays))
		for _, day := range rule.Weekdays {
			if day < 1 || day > 7 {
				return fmt.Errorf("第 %d 条分时规则包含非法星期 %d（仅支持 1-7）", idx, day)
			}
			if _, dup := seenDay[day]; dup {
				return fmt.Errorf("第 %d 条分时规则包含重复星期 %d", idx, day)
			}
			seenDay[day] = struct{}{}
		}
		start, err := ParseTokenPriceClock(rule.Start, false)
		if err != nil {
			return fmt.Errorf("第 %d 条分时规则开始时间无效：%w", idx, err)
		}
		end, err := ParseTokenPriceClock(rule.End, true)
		if err != nil {
			return fmt.Errorf("第 %d 条分时规则结束时间无效：%w", idx, err)
		}
		if end <= start {
			return fmt.Errorf("第 %d 条分时规则结束时间必须晚于开始时间（不允许跨零点）", idx)
		}
		if rule.MinInputTokens < 0 || rule.MaxInputTokens < 0 {
			return fmt.Errorf("第 %d 条分时规则上下文 Token 上下限不能为负数", idx)
		}
		if rule.MaxInputTokens > 0 && rule.MaxInputTokens <= rule.MinInputTokens {
			return fmt.Errorf("第 %d 条分时规则上下文上限必须大于下限", idx)
		}
		for _, price := range []int64{
			rule.InputTokenPriceMicrocredits,
			rule.OutputTokenPriceMicrocredits,
			rule.CachedTokenPriceMicrocredits,
			rule.CacheWriteTokenPriceMicrocredits,
		} {
			if price < 0 {
				return fmt.Errorf("第 %d 条分时规则单价不能小于 0", idx)
			}
			if price > MaxUnitPriceMicrocredits {
				return fmt.Errorf("第 %d 条分时规则单价超出允许上限", idx)
			}
		}
	}
	return nil
}
