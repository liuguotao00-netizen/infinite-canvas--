package service

import (
	"encoding/json"
	"errors"
	"math/big"
	"strings"
	"time"

	"mfncanvas/imagebilling"
	"mfncanvas/model"
	"mfncanvas/repository"
)

var (
	ErrModelPriceNotConfigured = errors.New("模型价格未配置")
	ErrGroupFXNotConfigured    = errors.New("当前用户组未配置该货币兑换比例")
)

type groupPricing struct {
	GroupCode        string
	Currency         string
	RateMicrocredits int64
	MultiplierBPS    int64
}

type QuotedPrice struct {
	ModelKey              string `json:"modelKey"`
	BillingMode           string `json:"billingMode"`
	PriceCurrency         string `json:"priceCurrency"`
	UnitPriceMicrocredits int64  `json:"unitPriceMicrocredits"`
	MultiplierBPS         int64  `json:"multiplierBasisPoints"`
	Quantity              int64  `json:"quantity"`
	AmountMicrocredits    int64  `json:"amountMicrocredits"`
	Credits               float64 `json:"credits"`
	Capability            string `json:"capability"`
	TierID                string `json:"tierId,omitempty"`
	ImagePricing          *model.ImagePricing `json:"-"`
	CostPricing           model.CreditCostPricing `json:"-"`
	CostBillingMode       string `json:"-"`
}

type QuoteRequest struct {
	UserID       string
	ModelKey     string
	Quantity     int64 // fixed: count; per_second: seconds; token: estimated tokens
	Resolution   string
	Context      map[string]string
	ImageInputs  int64
	ImageOutputs int64
	At           time.Time
}

func normalizePriceCurrency(currency string) (string, error) {
	switch strings.TrimSpace(currency) {
	case "", model.PriceCurrencyCredits, "积分", "算力":
		return model.PriceCurrencyCredits, nil
	case model.PriceCurrencyUSD, "usd":
		return model.PriceCurrencyUSD, nil
	case model.PriceCurrencyCNY, "cny":
		return model.PriceCurrencyCNY, nil
	default:
		return "", errors.New("不支持的计价货币")
	}
}

func combineMultiplierBPS(values ...int64) int64 {
	result := big.NewInt(10_000)
	scale := big.NewInt(10_000)
	for _, value := range values {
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

func creditAmount(unit, qty, multiplierBPS int64) (int64, error) {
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

func (p groupPricing) convertPrice(price int64) (int64, error) {
	if price < 0 {
		return 0, errors.New("模型价格无效")
	}
	if p.RateMicrocredits == model.CreditScale || price == 0 {
		return price, nil
	}
	product := new(big.Int).Mul(big.NewInt(price), big.NewInt(p.RateMicrocredits))
	scale := big.NewInt(model.CreditScale)
	product.Add(product, new(big.Int).Sub(scale, big.NewInt(1)))
	product.Quo(product, scale)
	if !product.IsInt64() {
		return 0, errors.New("模型价格换算溢出")
	}
	return product.Int64(), nil
}

func loadGroupPricing(userID, currency, modelKey string) (groupPricing, error) {
	normalized, err := normalizePriceCurrency(currency)
	if err != nil {
		return groupPricing{}, err
	}
	code := model.DefaultUserGroupCode
	if userID != "" {
		user, ok, err := repository.GetUserByID(userID)
		if err == nil && ok {
			code, _ = EffectiveUserGroupCode(user, time.Now().UTC())
		}
	}
	group, err := repository.GetUserGroupByCode(code)
	if err != nil || group == nil {
		group = &model.UserGroup{Code: model.DefaultUserGroupCode, RatioBasisPoints: 10000, PointsPerUSDMicrocredits: 7 * model.CreditScale, PointsPerCNYMicrocredits: model.CreditScale}
	}
	result := groupPricing{GroupCode: group.Code, Currency: normalized, MultiplierBPS: group.RatioBasisPoints}
	if result.MultiplierBPS <= 0 {
		result.MultiplierBPS = 10000
	}
	var override *model.UserGroupModelOverride
	if strings.TrimSpace(group.ModelOverridesJSON) != "" {
		var overrides []model.UserGroupModelOverride
		if json.Unmarshal([]byte(group.ModelOverridesJSON), &overrides) == nil {
			for i := range overrides {
				if strings.TrimSpace(overrides[i].ModelKey) == strings.TrimSpace(modelKey) {
					override = &overrides[i]
					break
				}
			}
		}
	}
	if override != nil && override.RatioBasisPoints > 0 {
		result.MultiplierBPS = combineMultiplierBPS(group.RatioBasisPoints, override.RatioBasisPoints)
	}
	switch normalized {
	case model.PriceCurrencyCredits:
		result.RateMicrocredits = model.CreditScale
	case model.PriceCurrencyUSD:
		result.RateMicrocredits = group.PointsPerUSDMicrocredits
		if override != nil && override.PointsPerUSDMicrocredits > 0 {
			result.RateMicrocredits = override.PointsPerUSDMicrocredits
		}
	case model.PriceCurrencyCNY:
		result.RateMicrocredits = group.PointsPerCNYMicrocredits
		if override != nil && override.PointsPerCNYMicrocredits > 0 {
			result.RateMicrocredits = override.PointsPerCNYMicrocredits
		}
	}
	if result.RateMicrocredits <= 0 {
		return groupPricing{}, ErrGroupFXNotConfigured
	}
	return result, nil
}

func selectPriceTier(tiers []model.ModelPriceTier, resolution string, at time.Time, context map[string]string) *model.ModelPriceTier {
	var candidates []*model.ModelPriceTier
	for i := range tiers {
		tier := &tiers[i]
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		if resolution != "" && tier.SelectorJSON != "" {
			var sel map[string]string
			if json.Unmarshal([]byte(tier.SelectorJSON), &sel) == nil {
				if want, ok := sel["resolution"]; ok && want != "" {
					got := strings.TrimSuffix(strings.ToLower(resolution), "p")
					wantN := strings.TrimSuffix(strings.ToLower(want), "p")
					if got != wantN {
						continue
					}
				}
			}
		}
		candidates = append(candidates, tier)
	}
	if len(candidates) == 0 {
		for i := range tiers {
			if tiers[i].Enabled && tiers[i].PriceConfigured && tiers[i].SelectorJSON == "" {
				candidates = append(candidates, &tiers[i])
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	chosen := candidates[0]
	// 上下文规则：命中则覆盖单价（写回拷贝字段由调用方读 Alternate）
	_ = at
	_ = context
	return chosen
}

func applyTimeAndContext(tier *model.ModelPriceTier, unit int64, at time.Time, context map[string]string) (int64, int64) {
	extraBPS := int64(10000)
	if tier.ContextRulesJSON != "" && len(context) > 0 {
		var rules []model.PriceContextRule
		if json.Unmarshal([]byte(tier.ContextRulesJSON), &rules) == nil {
			for _, rule := range rules {
				ok := true
				for k, v := range rule.Match {
					if context[k] != v {
						ok = false
						break
					}
				}
				if ok {
					if rule.UnitPriceMicrocredits > 0 {
						unit = rule.UnitPriceMicrocredits
					}
					if rule.MultiplierBPS > 0 {
						extraBPS = combineMultiplierBPS(extraBPS, rule.MultiplierBPS)
					}
					break
				}
			}
		}
	}
	if tier.TimeRulesJSON != "" {
		var rules []model.PriceTimeRule
		if json.Unmarshal([]byte(tier.TimeRulesJSON), &rules) == nil {
			minute := at.Hour()*60 + at.Minute()
			weekday := int(at.Weekday())
			for _, rule := range rules {
				dayOK := len(rule.DaysOfWeek) == 0
				for _, d := range rule.DaysOfWeek {
					if d == weekday {
						dayOK = true
						break
					}
				}
				if !dayOK {
					continue
				}
				start, end := rule.StartMinute, rule.EndMinute
				inWindow := false
				if end > start {
					inWindow = minute >= start && minute < end
				} else if end < start {
					inWindow = minute >= start || minute < end
				}
				if !inWindow {
					continue
				}
				if rule.AlternateUnitMicrocredits > 0 {
					unit = rule.AlternateUnitMicrocredits
				}
				if rule.MultiplierBPS > 0 {
					extraBPS = combineMultiplierBPS(extraBPS, rule.MultiplierBPS)
				}
				break
			}
		}
	}
	return unit, extraBPS
}

// QuoteModelPrice 统一定价：模型价格档 × 货币兑换 × 全局/分组/模型倍率 × 分时/上下文。
func QuoteModelPrice(req QuoteRequest) (*QuotedPrice, error) {
	modelKey := strings.TrimSpace(req.ModelKey)
	if modelKey == "" {
		return nil, ErrModelPriceNotConfigured
	}
	lm, err := repository.GetLogicalModelByKey(modelKey)
	if err != nil {
		return nil, err
	}
	if lm == nil || !lm.Enabled {
		return nil, ErrModelPriceNotConfigured
	}
	at := req.At
	if at.IsZero() {
		at = time.Now()
	}
	tier := selectPriceTier(lm.PriceTiers, req.Resolution, at, req.Context)
	if tier == nil {
		return nil, ErrModelPriceNotConfigured
	}
	billingMode := tier.BillingMode
	if billingMode == "" {
		billingMode = lm.BillingMode
	}
	pricing, err := loadGroupPricing(req.UserID, lm.PriceCurrency, modelKey)
	if err != nil {
		return nil, err
	}
	policy, err := repository.GetCreditPolicy()
	if err != nil {
		return nil, err
	}
	policyBPS := policy.DefaultMultiplierBPS
	if v := policy.ModelMultiplierBPS[modelKey]; v > 0 {
		policyBPS = v
	}
	unit := tier.UnitPriceMicrocredits
	unit, timeBPS := applyTimeAndContext(tier, unit, at, req.Context)
	unit, err = pricing.convertPrice(unit)
	if err != nil {
		return nil, err
	}
	multiplier := combineMultiplierBPS(policyBPS, pricing.MultiplierBPS, timeBPS)

	qty := req.Quantity
	if qty <= 0 {
		qty = 1
	}
	var amount int64
	var imagePricing *model.ImagePricing
	switch billingMode {
	case model.BillingModeImageUsage:
		ip := tier.ImagePricing
		if ip == nil {
			return nil, ErrModelPriceNotConfigured
		}
		mapped, mapErr := imagebilling.MapPrices(ip, pricing.convertPrice)
		if mapErr != nil {
			return nil, mapErr
		}
		imagePricing = mapped
		inputs := req.ImageInputs
		if inputs < 0 {
			inputs = 0
		}
		outputs := req.ImageOutputs
		if outputs <= 0 {
			outputs = qty
		}
		amount, err = imagebilling.Reserve(mapped, inputs, outputs, multiplier)
		if err != nil {
			return nil, err
		}
		qty = outputs
	case model.BillingModeToken:
		// 预授权：按输出 token 单价 × 估算量（调用方可传 quantity）
		outUnit, convErr := pricing.convertPrice(tier.OutputTokenPriceMicrocredits)
		if convErr != nil {
			return nil, convErr
		}
		if outUnit <= 0 {
			outUnit = unit
		}
		amount, err = creditAmount(outUnit, qty, multiplier)
		unit = outUnit
	default:
		// fixed_request / per_second
		amount, err = creditAmount(unit, qty, multiplier)
	}
	if err != nil {
		return nil, err
	}
	if amount <= 0 && billingMode != model.BillingModeImageUsage {
		return nil, ErrModelPriceNotConfigured
	}
	return &QuotedPrice{
		ModelKey:              modelKey,
		BillingMode:           billingMode,
		PriceCurrency:         lm.PriceCurrency,
		UnitPriceMicrocredits: unit,
		MultiplierBPS:         multiplier,
		Quantity:              qty,
		AmountMicrocredits:    amount,
		Credits:               model.MicroToCredits(amount),
		Capability:            lm.Capability,
		TierID:                tier.ID,
		ImagePricing:          imagePricing,
		CostPricing:           tier.CostPricing,
		CostBillingMode:       billingMode,
	}, nil
}

