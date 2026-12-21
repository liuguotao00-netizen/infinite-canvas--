package payment

import (
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/shared/paymentrules"
)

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

// ConvertPaymentAmount 商品金额换算为渠道结算货币分；规则统一收敛到 shared/paymentrules。
func ConvertPaymentAmount(amountFen int64, from, to string, rateMicros int64) (int64, int64, error) {
	return paymentrules.ConvertPaymentAmount(amountFen, from, to, rateMicros)
}

// ParseUSDCnyRateMicros 解析 1 USD = N CNY；空串返回 0；非法返回错误。
func ParseUSDCnyRateMicros(raw string) (int64, error) {
	return paymentrules.ParseUSDCnyRateMicros(raw)
}

func FormatUSDCnyRate(micros int64) string {
	return paymentrules.FormatUSDCnyRate(micros)
}
