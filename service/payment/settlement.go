package payment

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

const paymentRateScale int64 = 1_000_000

var paymentRatePattern = regexp.MustCompile(`^(\d{1,5})(?:\.(\d{1,6}))?$`)

type PaymentMethod struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon,omitempty"`
}

func SettlementCurrency(values Config) string {
	currency := strings.ToUpper(strings.TrimSpace(values["settlementCurrency"]))
	if currency == "" {
		return "CNY"
	}
	return currency
}

func MethodsFromConfig(values Config) ([]PaymentMethod, error) {
	raw := strings.TrimSpace(values["methods"])
	if raw == "" {
		return nil, nil
	}
	var methods []PaymentMethod
	if err := json.Unmarshal([]byte(raw), &methods); err != nil {
		return nil, errors.New("支付方式配置无效")
	}
	if len(methods) > 20 {
		return nil, errors.New("同一渠道最多启用 20 种支付方式")
	}
	out := make([]PaymentMethod, 0, len(methods))
	for _, method := range methods {
		id := strings.ToLower(strings.TrimSpace(method.ID))
		name := strings.TrimSpace(method.Name)
		if id == "" || name == "" {
			continue
		}
		out = append(out, PaymentMethod{ID: id, Name: name, Icon: strings.TrimSpace(method.Icon)})
	}
	return out, nil
}

func ResolvePaymentMethod(methods []PaymentMethod, requested string) (string, error) {
	requested = strings.ToLower(strings.TrimSpace(requested))
	if len(methods) == 0 {
		if requested != "" {
			return "", errors.New("该支付渠道不支持选择支付方式")
		}
		return "", nil
	}
	if requested == "" {
		if len(methods) == 1 {
			return methods[0].ID, nil
		}
		return "", errors.New("请选择支付方式")
	}
	for _, method := range methods {
		if method.ID == requested {
			return requested, nil
		}
	}
	return "", errors.New("所选支付方式不可用，请刷新后重试")
}

// ConvertPaymentAmount 商品金额换算为渠道结算货币分；同币种汇率为 0。
func ConvertPaymentAmount(amountFen int64, from, to string, rateMicros int64) (int64, int64, error) {
	from = strings.ToUpper(strings.TrimSpace(from))
	to = strings.ToUpper(strings.TrimSpace(to))
	if from == "" {
		from = "CNY"
	}
	if to == "" {
		to = "CNY"
	}
	if from == to {
		return amountFen, 0, nil
	}
	if rateMicros <= 0 {
		return 0, 0, fmt.Errorf("该支付渠道以 %s 结算，尚未配置 USD/CNY 汇率，暂不能购买 %s 商品", to, from)
	}
	amount := big.NewInt(amountFen)
	rate := big.NewInt(rateMicros)
	scale := big.NewInt(paymentRateScale)
	numerator, denominator := new(big.Int), new(big.Int)
	switch {
	case from == "USD" && to == "CNY":
		numerator.Mul(amount, rate)
		denominator.Set(scale)
	case from == "CNY" && to == "USD":
		numerator.Mul(amount, scale)
		denominator.Set(rate)
	default:
		return 0, 0, fmt.Errorf("不支持从 %s 换算为 %s", from, to)
	}
	numerator.Add(numerator, new(big.Int).Quo(denominator, big.NewInt(2)))
	charge := new(big.Int).Quo(numerator, denominator)
	if !charge.IsInt64() || charge.Int64() <= 0 {
		return 0, 0, errors.New("换算后的支付金额无效，请检查汇率或商品价格")
	}
	return charge.Int64(), rateMicros, nil
}

// ParseUSDCnyRateMicros 解析 1 USD = N CNY；空串返回 0；非法返回错误。
func ParseUSDCnyRateMicros(raw string) (int64, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, nil
	}
	match := paymentRatePattern.FindStringSubmatch(raw)
	if match == nil {
		return 0, errors.New("USD/CNY 汇率格式无效，最多 6 位小数")
	}
	whole, _ := strconv.ParseInt(match[1], 10, 64)
	frac := match[2] + "000000"
	frac = frac[:6]
	fraction, _ := strconv.ParseInt(frac, 10, 64)
	micros := whole*paymentRateScale + fraction
	if micros <= 0 || micros > 10_000*paymentRateScale {
		return 0, errors.New("USD/CNY 汇率必须大于 0 且不超过 10000")
	}
	return micros, nil
}

func FormatUSDCnyRate(micros int64) string {
	if micros <= 0 {
		return ""
	}
	whole := micros / paymentRateScale
	frac := micros % paymentRateScale
	if frac == 0 {
		return strconv.FormatInt(whole, 10)
	}
	text := fmt.Sprintf("%d.%06d", whole, frac)
	return strings.TrimRight(strings.TrimRight(text, "0"), ".")
}
