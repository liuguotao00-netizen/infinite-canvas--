package payment

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"mfncanvas/internal/shared/paymentrules"
	"mfncanvas/internal/shared/protocol"
	paymentsdk "mfncanvas/payment-sdk"
)

// PaymentMethod 描述渠道可选支付方式（复用 payment-sdk 权威定义）。
type PaymentMethod = paymentsdk.PaymentMethod

const maxPaymentMethodsPerProvider = 20

func SettlementCurrency(values Config) string {
	currency := strings.ToUpper(strings.TrimSpace(values["settlementCurrency"]))
	if currency == "" {
		return "CNY"
	}
	return currency
}

// MethodsFromConfig 解析渠道已启用的支付方式列表：
// 1. 优先读取插件 Descriptor 声明的 MethodsField（如易支付的 payTypes），未声明时默认回落 "methods"；
// 2. 字段值同时兼容 JSON 对象数组、JSON 字符串数组与逗号分隔字符串（如 "alipay,wxpay,qqpay,usdt" 或 "alipay,bank:网银"）；
// 3. 自动按 ID 匹配插件清单 Methods 目录中的名称与图标；当配置值为空且插件声明了目录时，默认启用目录中的全部方式。
func MethodsFromConfig(values Config, descriptors ...Descriptor) ([]PaymentMethod, error) {
	methodsField := "methods"
	var declared []PaymentMethod
	if len(descriptors) > 0 {
		if field := strings.TrimSpace(descriptors[0].MethodsField); field != "" {
			methodsField = field
		}
		declared = descriptors[0].Methods
	}
	catalog := make(map[string]PaymentMethod, len(declared))
	defaultMethods := make([]PaymentMethod, 0, len(declared))
	for _, method := range declared {
		id := strings.ToLower(strings.TrimSpace(method.ID))
		name := strings.TrimSpace(method.Name)
		if id == "" || name == "" {
			continue
		}
		if _, exists := catalog[id]; exists {
			continue
		}
		normalized := PaymentMethod{ID: id, Name: name, Icon: strings.TrimSpace(method.Icon)}
		catalog[id] = normalized
		defaultMethods = append(defaultMethods, normalized)
	}

	raw := strings.TrimSpace(values[methodsField])
	if raw == "" {
		if len(defaultMethods) == 0 {
			return nil, nil
		}
		if len(defaultMethods) > maxPaymentMethodsPerProvider {
			return nil, errors.New("同一渠道最多启用 20 种支付方式")
		}
		return defaultMethods, nil
	}

	if strings.HasPrefix(raw, "[") {
		var methods []PaymentMethod
		if err := json.Unmarshal([]byte(raw), &methods); err == nil {
			if len(methods) > maxPaymentMethodsPerProvider {
				return nil, errors.New("同一渠道最多启用 20 种支付方式")
			}
			out := make([]PaymentMethod, 0, len(methods))
			seen := make(map[string]struct{}, len(methods))
			for _, method := range methods {
				id := strings.ToLower(strings.TrimSpace(method.ID))
				if id == "" {
					continue
				}
				if !protocol.ValidPaymentMethodID(id) {
					return nil, fmt.Errorf("支付方式标识无效：%s", id)
				}
				if _, dup := seen[id]; dup {
					continue
				}
				name := strings.TrimSpace(method.Name)
				icon := strings.TrimSpace(method.Icon)
				if meta, ok := catalog[id]; ok {
					if name == "" {
						name = meta.Name
					}
					if icon == "" {
						icon = meta.Icon
					}
				}
				if name == "" {
					continue
				}
				seen[id] = struct{}{}
				out = append(out, PaymentMethod{ID: id, Name: name, Icon: icon})
			}
			return out, nil
		}
		var stringItems []string
		if err := json.Unmarshal([]byte(raw), &stringItems); err == nil {
			return parsePaymentMethodTokens(stringItems, catalog)
		}
		return nil, errors.New("支付方式配置无效")
	}

	tokens := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || r == ';' || r == '；' || r == '\n' || r == '\r'
	})
	return parsePaymentMethodTokens(tokens, catalog)
}

func parsePaymentMethodTokens(tokens []string, catalog map[string]PaymentMethod) ([]PaymentMethod, error) {
	out := make([]PaymentMethod, 0, len(tokens))
	seen := make(map[string]struct{}, len(tokens))
	for _, token := range tokens {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		idPart, namePart, hasColon := strings.Cut(token, ":")
		if !hasColon {
			idPart, namePart, _ = strings.Cut(token, "：")
		}
		id := strings.ToLower(strings.TrimSpace(idPart))
		if !protocol.ValidPaymentMethodID(id) {
			return nil, fmt.Errorf("支付方式标识无效：%s", token)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		name := strings.TrimSpace(namePart)
		icon := ""
		if meta, ok := catalog[id]; ok {
			if name == "" {
				name = meta.Name
			}
			icon = meta.Icon
		}
		if name == "" {
			name = id
		}
		seen[id] = struct{}{}
		out = append(out, PaymentMethod{ID: id, Name: name, Icon: icon})
		if len(out) > maxPaymentMethodsPerProvider {
			return nil, errors.New("同一渠道最多启用 20 种支付方式")
		}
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
