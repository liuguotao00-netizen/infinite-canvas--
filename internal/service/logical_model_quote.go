package service

import (
	"strings"

	"mfncanvas/internal/imagebilling"
	"mfncanvas/internal/model"
)

// QuoteLogicalModel 将逻辑模型解析为供应线路后，用与任务一致的价档/统一定价规则报价。
func QuoteLogicalModel(userID string, logicalModelID string, intent ModelRequestIntent) (*ModelQuote, error) {
	if err := validateQuoteIntent(intent); err != nil {
		return nil, err
	}
	access, err := logicalGroupAccessByID(userID)
	if err != nil {
		return nil, err
	}
	routed, err := ResolveLogicalModel(access, logicalModelID, intent)
	if err != nil {
		return nil, err
	}
	_, actor, err := quoteActor(userID)
	if err != nil {
		return nil, err
	}
	seed := map[string]any{}
	for key, value := range routed.Intent.Options {
		seed[key] = value
	}
	input := map[string]any{"config": seed}
	if capability := strings.ToLower(strings.TrimSpace(routed.Intent.Capability)); capability != "" {
		input["mode"] = capability
	}
	if operation := strings.TrimSpace(routed.Intent.Operation); operation != "" {
		input["operation"] = operation
	}
	input = applyRoutedProviderSelection(input, routed)
	taskType := "canvas_" + strings.ToLower(strings.TrimSpace(routed.Intent.Capability))
	input, err = resolveSystemChannelModelSelection(actor, input, taskType, routed.Intent.Operation)
	if err != nil {
		return nil, err
	}
	if err := ValidateTaskCapability(input); err != nil {
		return nil, err
	}
	config, _ := input["config"].(map[string]any)
	if routed.LogicalModel.PricePolicy == "channel" {
		admittedIntent := ModelRequestIntentFromTaskInput(input, taskType, routed.Intent.Operation)
		quoteReq := quoteRequestFromAdmittedConfig(userID, admittedIntent, config)
		quoteReq.ModelKey = routed.ChannelModel.ModelKey
		quoteReq.ChannelID = routed.ChannelModel.ChannelID
		quoteReq.PriceTierID = taskConfigString(config, "priceTierId")
		if err := requireVideoQuoteQuantity(admittedIntent, quoteReq); err != nil {
			return nil, err
		}
		quoted, err := QuoteModelPrice(quoteReq)
		if err != nil {
			if IsBillingPriceError(err) {
				return nil, ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
			}
			return nil, err
		}
		return modelQuoteFromPrice(quoted, admittedIntent), nil
	}

	if routed.LogicalModel.PricePolicy != "unified" {
		return nil, BadAuthRequest("当前模型价格策略无效")
	}
	capability := normalizeCapability(routed.Intent.Capability)
	resolvedIntent := routed.Intent
	resolvedIntent.Options = mergeIntentDefaults(intent.Options, routed.Defaults)
	billInput := generationInputForBilling(map[string]any{"config": config})
	ctx := BuildBillingQuoteContext(billInput)
	qty := RequestedBillingQuantity(capability, billInput, ctx)
	pricing, err := access.pricing(model.PriceCurrencyCredits, routed.LogicalModel.Code)
	if err != nil {
		return nil, err
	}
	groupBPS := pricing.MultiplierBPS
	var amount int64
	switch routed.LogicalModel.BillingMode {
	case imagebilling.Mode:
		imageInputs := int64(0)
		imageOutputs := qty
		if imageOutputs <= 0 {
			imageOutputs = 1
		}
		if resolvedIntent.Inputs != nil {
			imageInputs = int64(resolvedIntent.Inputs["image"])
		}
		amount, err = imagebilling.Reserve(routed.LogicalModel.ImagePricing, imageInputs, imageOutputs, groupBPS)
		qty = imageOutputs
	case model.BillingModeFixedRequest:
		qty = 1
		amount, err = creditAmount(routed.LogicalModel.UnitPriceMicrocredits, 1, groupBPS)
	case model.BillingModePerSecond:
		if qty <= 0 {
			return nil, BadAuthRequest("当前模型按时长计费，但请求未提供有效时长")
		}
		amount, err = creditAmount(routed.LogicalModel.UnitPriceMicrocredits, qty, groupBPS)
	case model.BillingModeToken:
		if !supportsTokenBilling(capability, routed.ChannelModel.Protocol) {
			return nil, BadAuthRequest("当前供应线路不支持 Token 计费")
		}
		prices := tierCreditPrices{
			Input:  routed.LogicalModel.InputPriceMicrocredits,
			Output: routed.LogicalModel.OutputPriceMicrocredits,
			Cached: routed.LogicalModel.CachedPriceMicrocredits,
		}
		amount, err = tokenEstimateAmount(capability, prices, 0, qty*1000, groupBPS)
	default:
		return nil, BadAuthRequest("当前模型计费方式暂不支持")
	}
	if err != nil {
		return nil, err
	}
	quote := &ModelQuote{
		BillingMode:        routed.LogicalModel.BillingMode,
		Quantity:           qty,
		AmountMicrocredits: amount,
		Credits:            model.MicroToCredits(amount),
		Estimated:          routed.LogicalModel.BillingMode == model.BillingModeToken || routed.LogicalModel.BillingMode == imagebilling.Mode,
	}
	if routed.LogicalModel.BillingMode == imagebilling.Mode {
		imageInputs := int64(0)
		if resolvedIntent.Inputs != nil {
			imageInputs = int64(resolvedIntent.Inputs["image"])
		}
		quote.ImageUsage = &ImageQuote{InputImages: imageInputs, MaxOutputImages: qty}
	}
	return quote, nil
}
