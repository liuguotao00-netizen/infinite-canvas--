package paymentrules

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// RateScale 是 USD/CNY 汇率的微单位换算比例（1 USD = N CNY，保留 6 位小数）。
const RateScale int64 = 1_000_000

var ratePattern = regexp.MustCompile(`^(\d{1,5})(?:\.(\d{1,6}))?$`)

// ConvertPaymentAmount 创建订单和校验快照使用同一舍入规则；空币种严格 fail-closed 拒单。
func ConvertPaymentAmount(amountFen int64, from, to string, rateMicros int64) (int64, int64, error) {
	from = strings.ToUpper(strings.TrimSpace(from))
	to = strings.ToUpper(strings.TrimSpace(to))
	if from == "" || to == "" {
		return 0, 0, errors.New("支付币种不能为空")
	}
	if from == to {
		return amountFen, 0, nil
	}
	if rateMicros <= 0 || rateMicros > 10_000*RateScale {
		return 0, 0, fmt.Errorf("该支付渠道以 %s 结算，USD/CNY 汇率无效，暂不能购买 %s 商品", to, from)
	}
	numerator, denominator := big.NewInt(rateMicros), big.NewInt(RateScale)
	switch {
	case from == "CNY" && to == "USD":
		numerator, denominator = denominator, numerator
	case from == "USD" && to == "CNY":
	default:
		return 0, 0, fmt.Errorf("不支持从 %s 换算为 %s", from, to)
	}
	numerator.Mul(numerator, big.NewInt(amountFen))
	numerator.Add(numerator, new(big.Int).Quo(denominator, big.NewInt(2)))
	charge := new(big.Int).Quo(numerator, denominator)
	if !charge.IsInt64() || charge.Sign() <= 0 {
		return 0, 0, errors.New("换算后的支付金额无效，请检查汇率或商品价格")
	}
	return charge.Int64(), rateMicros, nil
}

// ParseUSDCnyRateMicros 解析 1 USD = N CNY；空串返回 0；非法或超过上限返回错误。
func ParseUSDCnyRateMicros(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	match := ratePattern.FindStringSubmatch(raw)
	if match == nil {
		return 0, errors.New("USD/CNY 汇率格式无效，最多 6 位小数")
	}
	whole, _ := strconv.ParseInt(match[1], 10, 64)
	frac := match[2] + "000000"
	frac = frac[:6]
	fraction, _ := strconv.ParseInt(frac, 10, 64)
	micros := whole*RateScale + fraction
	if micros <= 0 || micros > 10_000*RateScale {
		return 0, errors.New("USD/CNY 汇率必须大于 0 且不超过 10000")
	}
	return micros, nil
}

// FormatUSDCnyRate 把微单位汇率格式化为去掉尾随 0 的十进制文本。
func FormatUSDCnyRate(micros int64) string {
	if micros <= 0 {
		return ""
	}
	whole := micros / RateScale
	frac := micros % RateScale
	if frac == 0 {
		return strconv.FormatInt(whole, 10)
	}
	fracText := strconv.FormatInt(frac, 10)
	for len(fracText) < 6 {
		fracText = "0" + fracText
	}
	text := strconv.FormatInt(whole, 10) + "." + fracText
	return strings.TrimRight(strings.TrimRight(text, "0"), ".")
}
