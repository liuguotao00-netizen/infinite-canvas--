package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/imagebilling"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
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
	ChannelID             string `json:"channelId,omitempty"`
	PriceVersion          int64  `json:"priceVersion,omitempty"`
	GroupCode             string `json:"groupCode,omitempty"`
	ImagePricing          *model.ImagePricing `json:"-"`
	CostPricing           model.CreditCostPricing `json:"-"`
	CostBillingMode       string `json:"-"`
	InputTokenPriceMicrocredits      int64  `json:"-"`
	OutputTokenPriceMicrocredits     int64  `json:"-"`
	CachedTokenPriceMicrocredits     int64  `json:"-"`
	CacheWriteTokenPriceMicrocredits int64  `json:"-"`
	TokenPriceRulesJSON              string `json:"-"`
	VideoFormulaTokens               int64  `json:"-"`
	ChargeLimitMicrocredits          int64  `json:"-"`
	ReservedHoldMicrocredits         int64  `json:"-"`
	ImageInputImages                 int64  `json:"-"`
	ImageMaxOutputImages             int64  `json:"-"`
	PriceSelectorJSON                string `json:"-"`
	CurrencyRateMicrocredits         int64  `json:"-"`
}

type QuoteRequest struct {
	UserID       string
	ModelKey     string
	ChannelID    string // 跟随渠道售价时必填：按实际渠道模型取档
	PriceTierID  string // admission 钉住的价档；创作路径必须非空
	Quantity     int64  // fixed: count; per_second: seconds; token: estimated tokens
	Resolution   string
	Context      map[string]string
	ImageInputs  int64
	ImageOutputs int64
	ReferenceVideoCount   int64
	ReferenceVideoSeconds int64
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

func decodePriceTierSelector(selectorJSON string) (map[string]string, bool) {
	selectorJSON = strings.TrimSpace(selectorJSON)
	if selectorJSON == "" || selectorJSON == "{}" {
		return nil, true
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(selectorJSON), &raw); err != nil {
		// 非法选择器永不匹配（硬切：禁止当通配兜底）。
		return nil, false
	}
	if len(raw) == 0 {
		return nil, true
	}
	sel := map[string]string{}
	for key, value := range raw {
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" || text == "*" || text == "<nil>" {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "resolution" {
			text = normalizeBillingResolution(text)
		}
		sel[key] = text
	}
	if len(sel) == 0 {
		return nil, true
	}
	return sel, true
}

func matchPriceTierSelector(sel map[string]string, resolution string, context map[string]string) (bool, int) {
	if len(sel) == 0 {
		return true, 0
	}
	score := 0
	for key, want := range sel {
		want = strings.TrimSpace(want)
		if want == "" {
			continue
		}
		got := ""
		switch strings.ToLower(key) {
		case "resolution":
			got = normalizeBillingResolution(resolution)
			if context != nil {
				if alt := normalizeBillingResolution(context["resolution"]); alt != "" {
					got = alt
				}
			}
			got = strings.TrimSuffix(strings.ToLower(got), "p")
			want = strings.TrimSuffix(strings.ToLower(want), "p")
		default:
			if context != nil {
				got = strings.TrimSpace(context[key])
			}
		}
		if got != want {
			return false, 0
		}
		score++
	}
	return true, score
}

func parsePositiveInt64(value any) int64 {
	if value == nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(stringifyCatalogValue(value)), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func billingQuantityFromMaps(input map[string]any, quoteContext map[string]string, key string) int64 {
	if input != nil {
		if v, ok := input[key]; ok {
			if q := parsePositiveInt64(v); q > 0 {
				return q
			}
		}
	}
	if quoteContext != nil {
		if v := strings.TrimSpace(quoteContext[key]); v != "" {
			if q := parsePositiveInt64(v); q > 0 {
				return q
			}
		}
	}
	return 0
}

// RequestedBillingQuantity 预授权用量：与影策一致，视频缺秒数返回 0。
func RequestedBillingQuantity(capability string, input map[string]any, quoteContext map[string]string) int64 {
	capability = strings.ToLower(strings.TrimSpace(capability))
	switch capability {
	case "audio":
		if q := billingQuantityFromMaps(input, quoteContext, "audioSeconds"); q > 0 {
			return q
		}
		return 1
	case "video":
		for _, key := range []string{"videoSeconds", "seconds"} {
			if q := billingQuantityFromMaps(input, quoteContext, key); q > 0 {
				return q
			}
		}
		return 0
	default:
		if input != nil {
			for _, key := range []string{"n", "count"} {
				if v, ok := input[key]; ok {
					if q := parsePositiveInt64(v); q > 0 {
						return q
					}
				}
			}
		}
		return 1
	}
}

// QuoteModelPrice 统一定价：模型价格档 × 货币兑换 × 全局/分组/模型倍率。
func QuoteModelPrice(req QuoteRequest) (*QuotedPrice, error) {
	modelKey := strings.TrimSpace(req.ModelKey)
	if modelKey == "" {
		return nil, ErrModelPriceNotConfigured
	}
	at := time.Now()
	preferredChannelID := strings.TrimSpace(req.ChannelID)
	var tiers []model.ModelPriceTier
	var channelModel *model.ChannelModel
	var capability string
	var defaultBillingMode string
	var currency string
	var priceVersion int64
	channelID := ""
	if preferredChannelID != "" {
		row, found, err := repository.GetChannelModel(preferredChannelID, modelKey)
		if err != nil {
			return nil, err
		}
		if !found || !row.Enabled {
			return nil, ErrModelPriceNotConfigured
		}
		if err := repository.AttachChannelModelPriceTiers(&row); err != nil {
			return nil, err
		}
		if len(row.PriceTiers) == 0 {
			return nil, ErrModelPriceNotConfigured
		}
		hasConfigured := false
		for _, t := range row.PriceTiers {
			if t.Enabled && t.PriceConfigured {
				hasConfigured = true
				break
			}
		}
		if !hasConfigured {
			return nil, ErrModelPriceNotConfigured
		}
		channelModel = &row
		channelID = row.ChannelID
		tiers = channelModelTiersToModelTiers(row.PriceTiers)
		capability = strings.TrimSpace(row.Capability)
		defaultBillingMode = row.BillingMode
		currency = row.PriceCurrency
		priceVersion = row.PriceVersion
	} else {
		lm, err := repository.GetLogicalModelByKey(modelKey)
		if err != nil {
			return nil, err
		}
		if lm == nil || !lm.Enabled {
			return nil, ErrModelPriceNotConfigured
		}
		if strings.TrimSpace(lm.PricePolicy) != model.PricePolicyUnified {
			return nil, ErrModelPriceNotConfigured
		}
		if len(lm.PriceTiers) == 0 {
			return nil, ErrModelPriceNotConfigured
		}
		tiers = lm.PriceTiers
		capability = lm.Capability
		defaultBillingMode = lm.BillingMode
		currency = lm.PriceCurrency
	}
	id := strings.TrimSpace(req.PriceTierID)
	if id == "" {
		return nil, ErrModelPriceNotConfigured
	}
	var tier *model.ModelPriceTier
	for i := range tiers {
		if tiers[i].ID == id && tiers[i].Enabled && tiers[i].PriceConfigured {
			tier = &tiers[i]
			break
		}
	}
	if tier == nil {
		return nil, ErrModelPriceNotConfigured
	}
	billingMode := tier.BillingMode
	if billingMode == "" {
		billingMode = defaultBillingMode
	}
	pricedTier := tier
	if referenceVideoBilled(channelModel, billingMode, req.ReferenceVideoCount) {
		pricedTier = applyReferenceVideoModelTierPrices(tier, billingMode)
	}
	pricing, err := loadGroupPricing(req.UserID, currency, modelKey)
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
	unit := pricedTier.UnitPriceMicrocredits
	unit, err = pricing.convertPrice(unit)
	if err != nil {
		return nil, err
	}
	multiplier := combineMultiplierBPS(policyBPS, pricing.MultiplierBPS, 10_000)

	qty := req.Quantity
	if qty <= 0 {
		qty = 1
	}
	if billingMode == model.BillingModePerSecond && referenceVideoBilled(channelModel, billingMode, req.ReferenceVideoCount) && req.ReferenceVideoSeconds > 0 {
		if req.ReferenceVideoSeconds > (1<<62)-qty {
			return nil, errors.New("计费参数无效")
		}
		qty += req.ReferenceVideoSeconds
	}
	var amount int64
	var imagePricing *model.ImagePricing
	var videoFormulaTokens int64
	var imageInputs, imageMaxOutputs int64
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
		if maxOut := channelModelImageMaxOutputs(capability, channelModel); maxOut > 0 && outputs > int64(maxOut) {
			outputs = int64(maxOut)
		}
		amount, err = imagebilling.Reserve(mapped, inputs, outputs, multiplier)
		if err != nil {
			return nil, err
		}
		imageInputs, imageMaxOutputs = inputs, outputs
		qty = outputs
	case model.BillingModeToken:
		basePrices, convErr := convertTierTokenPrices(pricing, tierBaseTokenPrices(pricedTier, unit))
		if convErr != nil {
			return nil, convErr
		}
		if basePrices.Output <= 0 && basePrices.Input <= 0 {
			return nil, ErrModelPriceNotConfigured
		}
		tokenRules, ruleErr := tokenPriceRuleSnapshot(pricing, capability, pricedTier, at)
		if ruleErr != nil {
			return nil, ruleErr
		}
		holdPrices := basePrices
		estimateInput := int64(0)
		if req.Context != nil {
			if v := strings.TrimSpace(req.Context["estimatedInputTokens"]); v != "" {
				if n, parseErr := strconv.ParseInt(v, 10, 64); parseErr == nil && n >= 0 {
					estimateInput = n
				}
			}
		}
		if rule, ok := model.MatchBillingTokenPriceRule(tokenRules, estimateInput); ok {
			holdPrices = tierCreditPrices{Input: rule.Input, Output: rule.Output, Cached: rule.Cached, CacheWrite: rule.CacheWrite}
		}
		outputEst := qty
		if outputEst <= 0 {
			outputEst = 1
		}
		if capability == "video" {
			videoFormulaTokens = outputEst
		}
		amount, err = tokenEstimateAmount(capability, holdPrices, estimateInput, outputEst, multiplier)
		if err != nil {
			return nil, err
		}
		chargeLimit := amount
		reserved := amount
		if capability == "video" {
			reserved = applyVideoTokenHoldBuffer(amount)
		}
		tokenRulesJSON, encErr := model.EncodeBillingTokenPriceRules(tokenRules)
		if encErr != nil {
			return nil, encErr
		}
		return &QuotedPrice{
			ModelKey: modelKey, BillingMode: billingMode, PriceCurrency: currency,
			UnitPriceMicrocredits: unit, MultiplierBPS: multiplier, Quantity: outputEst,
			AmountMicrocredits: chargeLimit, ReservedHoldMicrocredits: reserved,
			ChargeLimitMicrocredits: chargeLimit, Credits: model.MicroToCredits(chargeLimit),
			Capability: capability, TierID: tier.ID, ChannelID: channelID, PriceVersion: priceVersion, GroupCode: pricing.GroupCode,
			ImagePricing: imagePricing, CostPricing: pricedTier.CostPricing, CostBillingMode: billingMode,
			InputTokenPriceMicrocredits: basePrices.Input, OutputTokenPriceMicrocredits: basePrices.Output,
			CachedTokenPriceMicrocredits: basePrices.Cached, CacheWriteTokenPriceMicrocredits: basePrices.CacheWrite,
			TokenPriceRulesJSON: tokenRulesJSON, VideoFormulaTokens: videoFormulaTokens,
			PriceSelectorJSON: tier.SelectorJSON, CurrencyRateMicrocredits: pricing.RateMicrocredits,
		}, nil
	default:
		// fixed_request / per_second
		amount, err = creditAmount(unit, qty, multiplier)
	}
	if err != nil {
		return nil, err
	}
	reserved := amount
	chargeLimit := amount
	if billingMode == model.BillingModeToken && capability == "video" {
		reserved = applyVideoTokenHoldBuffer(amount)
	}
	tokenRulesJSON := ""
	if billingMode == model.BillingModeToken {
		rules, ruleErr := tokenPriceRuleSnapshot(pricing, capability, tier, at)
		if ruleErr != nil {
			return nil, ruleErr
		}
		tokenRulesJSON, _ = model.EncodeBillingTokenPriceRules(rules)
	}
	return &QuotedPrice{
		ModelKey: modelKey, BillingMode: billingMode, PriceCurrency: currency,
		UnitPriceMicrocredits: unit, MultiplierBPS: multiplier, Quantity: qty,
		AmountMicrocredits: chargeLimit, ReservedHoldMicrocredits: reserved, ChargeLimitMicrocredits: chargeLimit,
		Credits: model.MicroToCredits(chargeLimit), Capability: capability,
		TierID: tier.ID, ChannelID: channelID, PriceVersion: priceVersion, GroupCode: pricing.GroupCode,
		ImagePricing: imagePricing, CostPricing: pricedTier.CostPricing, CostBillingMode: billingMode,
		ImageInputImages: imageInputs, ImageMaxOutputImages: imageMaxOutputs, VideoFormulaTokens: videoFormulaTokens,
		TokenPriceRulesJSON: tokenRulesJSON,
		PriceSelectorJSON: tier.SelectorJSON, CurrencyRateMicrocredits: pricing.RateMicrocredits,
	}, nil
}

func channelModelImageMaxOutputs(capability string, cm *model.ChannelModel) int {
	if cm == nil {
		return 0
	}
	capName := strings.TrimSpace(cm.Capability)
	if capName == "" {
		capName = strings.TrimSpace(capability)
	}
	profile, err := generation.ResolveModelCapabilityConfigForProtocol(cm.Protocol, capName, cm.CapabilityConfig, cm.ModelKey)
	if err != nil || profile == nil {
		return 0
	}
	return generation.ImageMaxOutputs(profile)
}

func channelModelTiersToModelTiers(cmTiers []model.ChannelModelPriceTier) []model.ModelPriceTier {
	tiers := make([]model.ModelPriceTier, 0, len(cmTiers))
	for _, tier := range cmTiers {
		tiers = append(tiers, model.ModelPriceTier{
			ID: tier.ID, Name: tier.Name, SelectorJSON: tier.SelectorJSON, BillingMode: tier.BillingMode,
			UnitPriceMicrocredits: tier.UnitPriceMicrocredits, InputTokenPriceMicrocredits: tier.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits: tier.OutputTokenPriceMicrocredits, CachedTokenPriceMicrocredits: tier.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits: tier.CacheWriteTokenPriceMicrocredits,
			ReferenceVideoUnitPriceMicrocredits: tier.ReferenceVideoUnitPriceMicrocredits,
			ReferenceVideoOutputTokenPriceMicrocredits: tier.ReferenceVideoOutputTokenPriceMicrocredits,
			TokenPriceRulesEnabled: tier.TokenPriceRulesEnabled, TokenPriceRules: tier.TokenPriceRules,
			ImagePricing: tier.ImagePricing, CostPricing: tier.CostPricing,
			PriceConfigured: tier.PriceConfigured, Enabled: tier.Enabled, SortOrder: tier.SortOrder,
		})
	}
	return tiers
}

