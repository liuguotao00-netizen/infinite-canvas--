package service

import (
	"strings"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
)

const unifiedPriceCurrency = billingdto.PriceCurrencyCredits

// quoteUnified 按逻辑模型统一售价规则计算用户售价，并按实际线路成本价档固化供应商成本快照。
// 用户售价与供应商成本完全分离：线路的销售价档不参与用户计价，但实际线路必须配置匹配规格的成本价档。
// 统一价线路允许只配置成本档、没有渠道销售价；用户计费数量与成本数量分别由 billingrules 唯一规则推导。
func (svc Pricing) quoteUnified(db *gorm.DB, req QuoteRequest) (*QuotedPrice, error) {
	if db == nil {
		db = svc.store
	}
	if svc.deps.LogicalCatalog == nil {
		return nil, ErrPricingCatalogUnavailable
	}
	logicalModelID := strings.TrimSpace(req.LogicalModelID)
	if logicalModelID == "" {
		return nil, ErrModelPriceNotConfigured
	}
	logical, err := svc.deps.LogicalCatalog.LoadLogicalModelPricing(db, logicalModelID)
	if err != nil {
		return nil, err
	}
	if logical == nil || strings.TrimSpace(logical.PricePolicy) != "unified" {
		return nil, ErrModelPriceNotConfigured
	}
	channelID := strings.TrimSpace(req.ChannelID)
	modelKey := strings.TrimSpace(req.ModelKey)
	if channelID == "" || modelKey == "" {
		return nil, ErrModelPriceNotConfigured
	}
	if svc.deps.Catalog == nil {
		return nil, ErrPricingCatalogUnavailable
	}
	source, err := svc.deps.Catalog.LoadChannelPricing(db, channelID, modelKey)
	if err != nil {
		return nil, err
	}
	if source == nil {
		return nil, ErrModelPriceNotConfigured
	}
	costTier, err := unifiedCostTier(source, req.PriceTierID)
	if err != nil {
		return nil, err
	}
	billingMode := strings.TrimSpace(logical.BillingMode)
	if billingMode == "" {
		return nil, ErrModelPriceNotConfigured
	}
	capability := strings.TrimSpace(source.Capability)
	costMode := strings.TrimSpace(costTier.BillingMode)
	if costMode == "" {
		costMode = strings.TrimSpace(source.BillingMode)
	}
	if costMode == "" {
		costMode = billingMode
	}
	resolved, err := resolveQuotedCharge(req, capability, billingMode, logical.ReferenceVideoBilling, costMode, source.ReferenceVideoBilling, logical.Code)
	if err != nil {
		return nil, err
	}
	refBilled := resolved.Charge.ReferenceVideoBilled
	logicalTier := &billingdto.ModelPriceTier{
		ID: logical.ID, BillingMode: billingMode,
		UnitPriceMicrocredits:                      logical.UnitPriceMicrocredits,
		InputTokenPriceMicrocredits:                logical.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:               logical.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits:               logical.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits:           logical.CacheWriteTokenPriceMicrocredits,
		ReferenceVideoUnitPriceMicrocredits:        logical.ReferenceVideoUnitPriceMicrocredits,
		ReferenceVideoOutputTokenPriceMicrocredits: logical.ReferenceVideoOutputTokenPriceMicrocredits,
		ImagePricing:                               logical.ImagePricing,
		CostPricing:                                costTier.CostPricing,
		PriceConfigured:                            true, Enabled: true,
	}
	pricedTier := logicalTier
	if refBilled {
		if err := validateUnifiedReferenceVideoPrice(logicalTier, billingMode); err != nil {
			return nil, err
		}
		pricedTier = applyReferenceVideoModelTierPrices(logicalTier, billingMode)
	}
	pricing, err := svc.loadGroupPricingAt(db, req.UserID, unifiedPriceCurrency, logical.Code, svc.quoteTime(req.At))
	if err != nil {
		return nil, err
	}
	multiplier := pricing.MultiplierBPS
	unit, err := pricing.ConvertPrice(pricedTier.UnitPriceMicrocredits)
	if err != nil {
		return nil, err
	}
	costPricing, costMode, err := unifiedCostSnapshot(costTier, costMode, resolved.CostReferenceVideoBilled)
	if err != nil {
		return nil, err
	}
	charge := resolved.Charge
	if billingMode == billingdto.BillingModeImageUsage {
		capQuoteImageOutputs(&charge, source.ImageMaxOutputs)
	}
	costResolved := resolved
	costResolved.Charge = charge
	costResult, err := buildQuotedCost(capability, costMode, costPricing, costResolved)
	if err != nil {
		return nil, err
	}
	qty := charge.Quantity
	var amount, reserved int64
	var imagePricing *pricevalue.ImagePricing
	videoFormulaTokens, videoReservedTokens := charge.VideoFormulaTokens, charge.VideoReservedTokens
	var imageInputs, imageMaxOutputs int64
	var baseInputPrice, baseOutputPrice, baseCachedPrice, baseCacheWritePrice int64
	var tokenRulesJSON string
	priceSelectorJSON := "{}"
	switch billingMode {
	case billingdto.BillingModeImageUsage:
		if logicalTier.ImagePricing == nil {
			return nil, ErrModelPriceNotConfigured
		}
		mappedPure, mapErr := billingrules.MapPrices(ToBillingImagePricing(logicalTier.ImagePricing), pricing.ConvertPrice)
		if mapErr != nil {
			return nil, mapErr
		}
		mapped := FromBillingImagePricing(mappedPure)
		imagePricing = mapped
		inputs := max(int64(0), charge.ImageInputs)
		outputs := charge.ImageOutputs
		if outputs <= 0 {
			outputs = qty
		}
		if outputs <= 0 {
			outputs = 1
		}
		if maxOut := source.ImageMaxOutputs; maxOut > 0 && outputs > maxOut {
			outputs = maxOut
		}
		amount, err = billingrules.Reserve(mappedPure, inputs, outputs, multiplier)
		if err != nil {
			return nil, err
		}
		reserved = amount
		imageInputs, imageMaxOutputs = inputs, outputs
		qty = outputs
	case billingdto.BillingModeToken:
		basePrices, convErr := ConvertTierTokenPrices(pricing, TierBaseTokenPrices(pricedTier, unit))
		if convErr != nil {
			return nil, convErr
		}
		if strings.EqualFold(capability, "video") {
			// 视频 Token 计费仅按输出 Token 计价：必须配置正数输出单价且具备有效公式 Token。
			if basePrices.Output <= 0 || videoFormulaTokens <= 0 || videoReservedTokens <= 0 {
				return nil, ErrModelPriceNotConfigured
			}
		} else if basePrices.Output <= 0 && basePrices.Input <= 0 {
			return nil, ErrModelPriceNotConfigured
		}
		baseInputPrice, baseOutputPrice, baseCachedPrice, baseCacheWritePrice = basePrices.Input, basePrices.Output, basePrices.Cached, basePrices.CacheWrite
		tokenRulesJSON = ""
		estimateInput := resolved.EstimatedInputTokens
		if strings.EqualFold(capability, "video") {
			amount, err = TokenEstimateAmount(capability, basePrices, 0, videoFormulaTokens, multiplier)
		} else {
			outputEst := charge.Quantity
			if outputEst <= 0 {
				outputEst = 1
			}
			amount, err = TokenEstimateAmount(capability, basePrices, estimateInput, outputEst, multiplier)
		}
		if err != nil {
			return nil, err
		}
		reserved = amount
		if strings.EqualFold(capability, "video") {
			hold, holdErr := TokenEstimateAmount(capability, basePrices, 0, videoReservedTokens, multiplier)
			if holdErr != nil {
				return nil, holdErr
			}
			reserved = hold
		}
	default:
		if billingMode == billingdto.BillingModeFixedRequest || billingMode == billingdto.BillingModePerSecond {
			if unit <= 0 {
				return nil, ErrModelPriceNotConfigured
			}
		}
		amount, err = billingrules.CreditAmount(unit, qty, multiplier)
		if err != nil {
			return nil, err
		}
		reserved = amount
	}
	if err != nil {
		return nil, err
	}
	if amount <= 0 || reserved <= 0 {
		return nil, ErrModelPriceNotConfigured
	}
	return &QuotedPrice{
		ModelKey: modelKey, BillingMode: billingMode, PriceCurrency: unifiedPriceCurrency,
		UnitPriceMicrocredits: unit, MultiplierBPS: multiplier, Quantity: qty, BusinessQuantity: charge.BusinessQuantity,
		AmountMicrocredits: amount, ReservedHoldMicrocredits: reserved, ChargeLimitMicrocredits: amount,
		AuthorizedHoldLimitMicrocredits: max(reserved, amount),
		Credits:                         billingdto.MicroToCredits(amount), Capability: capability,
		TierID: logical.ID, ChannelID: strings.TrimSpace(source.ChannelID), PriceVersion: logical.RevisionVersion, GroupCode: pricing.GroupCode,
		ImagePricing: imagePricing, CostPricing: costPricing, CostBillingMode: costMode,
		CostQuantity: costResult.Quantity, CostAmountMicrocredits: costResult.AmountMicrocredits,
		InputTokenPriceMicrocredits: baseInputPrice, OutputTokenPriceMicrocredits: baseOutputPrice,
		CachedTokenPriceMicrocredits: baseCachedPrice, CacheWriteTokenPriceMicrocredits: baseCacheWritePrice,
		TokenPriceRulesJSON: tokenRulesJSON, VideoFormulaTokens: videoFormulaTokens, VideoReservedTokens: videoReservedTokens,
		ReferenceVideoBilled: refBilled, ReferenceVideoSeconds: req.ReferenceVideoSeconds, PriceSelectorJSON: priceSelectorJSON,
		ImageInputImages: imageInputs, ImageMaxOutputImages: imageMaxOutputs,
		CurrencyRateMicrocredits: pricing.RateMicrocredits, PricePolicy: "unified",
	}, nil
}

func unifiedCostTier(source *pricevalue.ChannelPricing, priceTierID string) (*pricevalue.ChannelPriceTier, error) {
	tierID := strings.TrimSpace(priceTierID)
	if tierID == "" {
		return nil, ErrModelPriceNotConfigured
	}
	for i := range source.Tiers {
		tier := &source.Tiers[i]
		if tier.ID == tierID && tier.Enabled && tier.CostPricing.Configured {
			return tier, nil
		}
	}
	return nil, ErrModelPriceNotConfigured
}

func validateUnifiedReferenceVideoPrice(tier *billingdto.ModelPriceTier, billingMode string) error {
	if billingMode == billingdto.BillingModePerSecond && tier.UnitPriceMicrocredits > 0 && tier.ReferenceVideoUnitPriceMicrocredits <= 0 {
		return ErrModelPriceNotConfigured
	}
	if billingMode == billingdto.BillingModeToken && tier.OutputTokenPriceMicrocredits > 0 && tier.ReferenceVideoOutputTokenPriceMicrocredits <= 0 {
		return ErrModelPriceNotConfigured
	}
	return nil
}

func unifiedCostSnapshot(tier *pricevalue.ChannelPriceTier, costMode string, costRefBilled bool) (pricevalue.CreditCostPricing, string, error) {
	cost := tier.CostPricing
	if !cost.Configured {
		return pricevalue.CreditCostPricing{}, "", ErrModelPriceNotConfigured
	}
	mode := strings.TrimSpace(costMode)
	if mode == "" {
		mode = strings.TrimSpace(tier.BillingMode)
	}
	if costRefBilled {
		// 保持普通成本单价与参考成本单价并存，供应商成本按生成/参考秒数分别重算。
		if mode == billingdto.BillingModePerSecond {
			if cost.UnitPriceMicrocredits > 0 && cost.ReferenceVideoUnitPriceMicrocredits <= 0 {
				return pricevalue.CreditCostPricing{}, "", ErrModelPriceNotConfigured
			}
		}
		if mode == billingdto.BillingModeToken {
			if cost.OutputTokenPriceMicrocredits > 0 && cost.ReferenceVideoOutputTokenPriceMicrocredits <= 0 {
				return pricevalue.CreditCostPricing{}, "", ErrModelPriceNotConfigured
			}
		}
	} else {
		// 本次订单成本侧未启用参考视频计费时清零快照上的参考单价，避免后续结算/核对误按参考视频重算。
		cost.ReferenceVideoUnitPriceMicrocredits = 0
		cost.ReferenceVideoOutputTokenPriceMicrocredits = 0
	}
	return cost, mode, nil
}
