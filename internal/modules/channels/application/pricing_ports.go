package application

import (
	"errors"
	"math/big"
	"strings"
)

const creditsScale int64 = 1_000_000

var (
	errModelPriceNotConfigured = errors.New("模型价格未配置")
	errGroupFXNotConfigured    = errors.New("当前用户组未配置该货币兑换比例")
)

func (svc Service) normalizePriceCurrency(currency string) (string, error) {
	if svc.deps.NormalizePriceCurrency != nil {
		return svc.deps.NormalizePriceCurrency(currency)
	}
	return defaultNormalizePriceCurrency(currency)
}

func (svc Service) combineMultipliers(parts ...int64) int64 {
	if svc.deps.CombineMultipliers != nil {
		return svc.deps.CombineMultipliers(parts...)
	}
	result := big.NewInt(10_000)
	scale := big.NewInt(10_000)
	for _, value := range parts {
		if value <= 0 {
			continue
		}
		result.Mul(result, big.NewInt(value))
		result.Add(result, big.NewInt(9_999))
		result.Quo(result, scale)
	}
	if !result.IsInt64() || result.Int64() > 1<<40 {
		return 1 << 40
	}
	if result.Int64() < 1 {
		return 1
	}
	return result.Int64()
}

func (svc Service) creditAmount(unit, qty, multiplierBPS int64) (int64, error) {
	if svc.deps.CreditAmount != nil {
		return svc.deps.CreditAmount(unit, qty, multiplierBPS)
	}
	if unit < 0 || qty < 0 || multiplierBPS <= 0 {
		return 0, errors.New("计费参数无效")
	}
	if unit == 0 || qty == 0 {
		return 0, nil
	}
	product := new(big.Int).Mul(big.NewInt(unit), big.NewInt(qty))
	product.Mul(product, big.NewInt(multiplierBPS))
	product.Add(product, big.NewInt(9_999))
	product.Quo(product, big.NewInt(10_000))
	if !product.IsInt64() {
		return 0, errors.New("计费金额溢出")
	}
	return product.Int64(), nil
}

func (svc Service) convertPrice(rateMicrocredits int64, raw int64) (int64, error) {
	if svc.deps.ConvertPrice != nil {
		return svc.deps.ConvertPrice(rateMicrocredits, raw)
	}
	if raw < 0 {
		return 0, errors.New("模型价格无效")
	}
	if rateMicrocredits == creditsScale || raw == 0 {
		return raw, nil
	}
	product := new(big.Int).Mul(big.NewInt(raw), big.NewInt(rateMicrocredits))
	scale := big.NewInt(creditsScale)
	product.Add(product, new(big.Int).Sub(scale, big.NewInt(1)))
	product.Quo(product, scale)
	if !product.IsInt64() {
		return 0, errors.New("模型价格换算溢出")
	}
	return product.Int64(), nil
}

func (svc Service) normalizeResolution(raw string) string {
	if svc.deps.NormalizeResolution != nil {
		return svc.deps.NormalizeResolution(raw)
	}
	value := strings.TrimSpace(raw)
	if value == "" {
		return ""
	}
	lower := strings.ToLower(value)
	trimmed := strings.TrimSuffix(lower, "p")
	if trimmed != lower && trimmed != "" {
		return trimmed + "p"
	}
	return value
}

func (svc Service) groupPricing(userID, currency, modelKey string) (GroupPricing, error) {
	normalized, err := svc.normalizePriceCurrency(currency)
	if err != nil {
		return GroupPricing{}, err
	}
	if svc.deps.GroupPricing != nil {
		result, pricingErr := svc.deps.GroupPricing(svc.store, userID, normalized, modelKey)
		if pricingErr != nil {
			return GroupPricing{}, pricingErr
		}
		if result.Currency == "" {
			result.Currency = normalized
		}
		if result.MultiplierBPS <= 0 {
			result.MultiplierBPS = 10_000
		}
		if result.RateMicrocredits <= 0 {
			return GroupPricing{}, errGroupFXNotConfigured
		}
		return result, nil
	}
	// 无端口时按默认分组计算：积分 1:1，其余货币按 1:1 兜底仅用于单测。
	return GroupPricing{GroupCode: "default", Currency: normalized, RateMicrocredits: creditsScale, MultiplierBPS: 10_000}, nil
}

func (svc Service) creditPolicyMultiplier(modelKey string) int64 {
	if svc.deps.CreditPolicyMultiplier == nil {
		return 10_000
	}
	value, err := svc.deps.CreditPolicyMultiplier(svc.store, modelKey)
	if err != nil || value <= 0 {
		return 10_000
	}
	return value
}

func (svc Service) userGroupAccess(userID string) (UserGroupAccess, error) {
	if svc.deps.ResolveUserGroupAccess != nil {
		return svc.deps.ResolveUserGroupAccess(svc.store, userID)
	}
	if strings.TrimSpace(userID) == "" {
		return UserGroupAccess{}, errors.New("用户不存在")
	}
	return UserGroupAccess{UserID: strings.TrimSpace(userID), GroupCode: "default", AllChannels: true, MultiplierBPS: 10_000}, nil
}
