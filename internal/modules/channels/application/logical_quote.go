package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"strings"

	"gorm.io/gorm"

	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
)

func (svc Service) admitSystemChannelModelSelection(store *gorm.DB, userID string, input map[string]any, taskType, operation string) (map[string]any, error) {
	if svc.deps.ResolveUserGroupAccess != nil {
		if _, err := svc.userGroupAccess(userID); err != nil {
			return input, err
		}
	}
	return svc.ResolveSystemChannelModelSelection(store, svc.IsDeclarativeProtocol, Actor{ID: userID}, input, taskType, operation)
}

// QuoteChannelModel 用与任务相同的价档选择给系统渠道模型报价，不预留积分。
func (svc Service) QuoteChannelModel(userID string, req channelssvc.ChannelModelQuoteRequest) (*channelssvc.ModelQuote, error) {
	store := svc.store
	req.ChannelID = strings.TrimSpace(req.ChannelID)
	req.ModelKey = strings.TrimSpace(req.ModelKey)
	if req.ChannelID == "" || req.ModelKey == "" {
		return nil, settingsservice.BadRequest("报价必须指定系统渠道和模型")
	}
	if err := channelssvc.ValidateQuoteIntent(req.Intent); err != nil {
		return nil, err
	}
	if svc.deps.RequireChannelAccess == nil {
		return nil, errors.New("渠道访问校验能力未配置")
	}
	if err := svc.deps.RequireChannelAccess(store, userID, req.ChannelID); err != nil {
		return nil, err
	}
	row, found, err := channelsrepository.NewStore(svc.store).GetChannelModel(req.ChannelID, req.ModelKey)
	if err != nil {
		return nil, err
	}
	if !found || !row.Enabled {
		return nil, settingsservice.BadRequest("指定的模型不存在")
	}
	if !channelssvc.RouteMatchesCapability(row.Capability, req.Intent.Capability) {
		return nil, settingsservice.BadRequest("模型能力与报价请求不匹配")
	}
	input := quoteInput(req.Intent, req.ModelKey)
	config, _ := input["config"].(map[string]any)
	if config == nil {
		config = map[string]any{}
		input["config"] = config
	}
	config["channelId"] = req.ChannelID
	taskType := "canvas_" + strings.ToLower(strings.TrimSpace(req.Intent.Capability))
	input, err = svc.admitSystemChannelModelSelection(store, userID, input, taskType, req.Intent.Operation)
	if err != nil {
		return nil, err
	}
	input["mode"] = strings.ToLower(strings.TrimSpace(req.Intent.Capability))
	if operation := strings.TrimSpace(req.Intent.Operation); operation != "" {
		input["operation"] = operation
	}
	if err := svc.ValidateTaskCapability(store, input); err != nil {
		return nil, err
	}
	admittedConfig, _ := input["config"].(map[string]any)
	admittedIntent := channelssvc.ModelRequestIntentFromTaskInput(input, taskType, req.Intent.Operation)
	if admittedIntent.Capability == "" {
		admittedIntent.Capability = req.Intent.Capability
	}
	admittedIntent.Inputs = req.Intent.Inputs
	admittedIntent.ReferenceVideoDurationsMs = req.Intent.ReferenceVideoDurationsMs
	quoteReq := quotePriceRequestFromConfig(userID, admittedIntent, admittedConfig)
	quoteReq.ChannelID = row.ChannelID
	quoteReq.ModelKey = row.ModelKey
	quoteReq.PriceTierID = taskConfigString(admittedConfig, "priceTierId")
	if err := requireVideoQuoteQuantity(admittedIntent, quoteReq); err != nil {
		return nil, err
	}
	quoted, err := svc.QuoteChannelPrice(store, quoteReq)
	if err != nil {
		return nil, err
	}
	return quoted, nil
}

// QuoteLogicalModel 将逻辑模型解析为供应线路后，用与任务一致的价档/统一定价规则报价。
func (svc Service) QuoteLogicalModel(userID string, logicalModelID string, intent channelssvc.ModelRequestIntent) (*channelssvc.ModelQuote, error) {
	store := svc.store
	if err := channelssvc.ValidateQuoteIntent(intent); err != nil {
		return nil, err
	}
	access, err := svc.userGroupAccess(userID)
	if err != nil {
		return nil, settingsservice.BadRequest("用户不存在")
	}
	routed, err := svc.resolveLogicalModel(access, logicalModelID, intent, "")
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
	input, err = svc.admitSystemChannelModelSelection(store, userID, input, taskType, routed.Intent.Operation)
	if err != nil {
		return nil, err
	}
	if err := svc.ValidateTaskCapability(store, input); err != nil {
		return nil, err
	}
	config, _ := input["config"].(map[string]any)
	if routed.LogicalModel.PricePolicy == "channel" {
		admittedIntent := channelssvc.ModelRequestIntentFromTaskInput(input, taskType, routed.Intent.Operation)
		quoteReq := quotePriceRequestFromConfig(userID, admittedIntent, config)
		quoteReq.ChannelID = routed.ChannelModel.ChannelID
		quoteReq.ModelKey = routed.ChannelModel.ModelKey
		quoteReq.PriceTierID = taskConfigString(config, "priceTierId")
		if err := requireVideoQuoteQuantity(admittedIntent, quoteReq); err != nil {
			return nil, err
		}
		quoted, err := svc.QuoteChannelPrice(store, quoteReq)
		if err != nil {
			return nil, err
		}
		return quoted, nil
	}
	if routed.LogicalModel.PricePolicy != "unified" {
		return nil, settingsservice.BadRequest("当前模型价格策略无效")
	}
	capability := channelssvc.NormalizeCapability(routed.Intent.Capability)
	resolvedIntent := routed.Intent
	resolvedIntent.Options = channelssvc.MergeIntentDefaults(intent.Options, routed.Defaults)
	billInput := generationInputForBilling(config)
	ctx := buildBillingQuoteContext(billInput)
	qty := requestedBillingQuantity(capability, billInput, ctx)
	pricing, err := svc.groupPricing(access.UserID, "credits", routed.LogicalModel.Code)
	if err != nil {
		return nil, err
	}
	groupBPS := pricing.MultiplierBPS
	var amount int64
	switch routed.LogicalModel.BillingMode {
	case billingrules.Mode:
		imageInputs := int64(0)
		imageOutputs := qty
		if imageOutputs <= 0 {
			imageOutputs = 1
		}
		if resolvedIntent.Inputs != nil {
			imageInputs = int64(resolvedIntent.Inputs["image"])
		}
		amount, err = billingrules.Reserve(ToBillingImagePricing(routed.LogicalModel.ImagePricing), imageInputs, imageOutputs, groupBPS)
		qty = imageOutputs
	case billingModeFixedRequest:
		qty = 1
		amount, err = svc.creditAmount(routed.LogicalModel.UnitPriceMicrocredits, 1, groupBPS)
	case billingModePerSecond:
		if qty <= 0 {
			return nil, settingsservice.BadRequest("当前模型按时长计费，但请求未提供有效时长")
		}
		amount, err = svc.creditAmount(routed.LogicalModel.UnitPriceMicrocredits, qty, groupBPS)
	case billingModeToken:
		if !channelssvc.SupportsTokenBilling(capability, routed.ChannelModel.Protocol) {
			return nil, settingsservice.BadRequest("当前供应线路不支持 Token 计费")
		}
		terms := []kernel.TokenBillingTerm{{Tokens: qty * 1000, PriceMicrocredits: routed.LogicalModel.OutputPriceMicrocredits}}
		if capability != "video" {
			terms = append(terms, kernel.TokenBillingTerm{Tokens: 0, PriceMicrocredits: routed.LogicalModel.InputPriceMicrocredits})
		}
		amount, err = kernel.TokenBillingAmount(groupBPS, terms...)
	default:
		return nil, settingsservice.BadRequest("当前模型计费方式暂不支持")
	}
	if err != nil {
		return nil, err
	}
	quote := &channelssvc.ModelQuote{
		BillingMode:        routed.LogicalModel.BillingMode,
		Quantity:           qty,
		AmountMicrocredits: amount,
		Credits:            microToCredits(amount),
		Estimated:          routed.LogicalModel.BillingMode == billingModeToken || routed.LogicalModel.BillingMode == billingrules.Mode,
	}
	if routed.LogicalModel.BillingMode == billingrules.Mode {
		imageInputs := int64(0)
		if resolvedIntent.Inputs != nil {
			imageInputs = int64(resolvedIntent.Inputs["image"])
		}
		quote.ImageUsage = &channelssvc.ImageQuote{InputImages: imageInputs, MaxOutputImages: qty}
	}
	return quote, nil
}

func microToCredits(micro int64) float64 {
	return float64(micro) / float64(creditsScale)
}

func requireVideoQuoteQuantity(intent channelssvc.ModelRequestIntent, req QuotePriceRequest) error {
	_ = req
	if strings.EqualFold(intent.Capability, "video") && requestedBillingQuantity("video", req.AdmittedConfig, nil) <= 0 {
		return settingsservice.BadRequest("缺少视频时长（videoSeconds）")
	}
	return nil
}

func quotePriceRequestFromConfig(userID string, intent channelssvc.ModelRequestIntent, admittedConfig map[string]any) QuotePriceRequest {
	capability := strings.ToLower(strings.TrimSpace(intent.Capability))
	billInput := generationInputForBilling(admittedConfig)
	ctx := buildBillingQuoteContext(billInput)
	if intent.Options != nil {
		if text := strings.TrimSpace(channelssvc.StringifyCatalogValue(intent.Options["estimatedInputTokens"])); text != "" {
			ctx["estimatedInputTokens"] = text
		}
	}
	_ = requestedBillingQuantity(capability, billInput, ctx)
	return QuotePriceRequest{
		UserID:         userID,
		Intent:         intent,
		AdmittedConfig: admittedConfig,
	}
}

// quoteInput 与生成任务 QuoteInput 保持一致：把意图转换为选模输入。
func quoteInput(intent channelssvc.ModelRequestIntent, modelKey string) map[string]any {
	config := make(map[string]any, len(intent.Options)+1)
	for key, value := range intent.Options {
		if channelssvc.IsCapabilityOptionFor(intent.Capability, key) {
			config[key] = channelssvc.NormalizedScalar(value)
		} else {
			config[key] = value
		}
	}
	config["model"] = modelKey
	input := map[string]any{"mode": intent.Capability, "config": config}
	for kind, key := range map[string]string{"image": "referenceImages", "video": "referenceVideos", "audio": "referenceAudios"} {
		if count := intent.Inputs[kind]; count > 0 {
			references := make([]any, count)
			if kind == "video" && len(intent.ReferenceVideoDurationsMs) == count {
				for index, duration := range intent.ReferenceVideoDurationsMs {
					references[index] = map[string]any{"durationMs": duration}
				}
			}
			input[key] = references
		}
	}
	return input
}

func applyRoutedProviderSelection(input map[string]any, routed *channelssvc.RoutedModel) map[string]any {
	if input == nil {
		input = map[string]any{}
	}
	config, _ := input["config"].(map[string]any)
	nextConfig := make(map[string]any, len(config)+8)
	for key, value := range config {
		switch key {
		case "channelId", "channelModelKey", "priceTierId", "providerModelKey", "apiFormat", "interfaceType", "baseUrl", "apiKey", "secretKey", "headers", "model", "capabilityConfig":
			continue
		default:
			nextConfig[key] = value
		}
	}
	for key, value := range routed.Defaults {
		canonical := channelssvc.CanonicalModelOptionName(routed.Intent.Capability, key)
		if !channelssvc.IsProviderCapabilityOption(canonical) {
			continue
		}
		if existing, exists := nextConfig[canonical]; !exists || existing == nil || strings.TrimSpace(fmt.Sprint(existing)) == "" {
			nextConfig[canonical] = providerConfigOptionValue(value)
		}
	}
	if options, ok := input["capabilityOptions"].(map[string]any); ok {
		for key, value := range options {
			canonical := channelssvc.CanonicalModelOptionName(routed.Intent.Capability, key)
			if channelssvc.IsProviderCapabilityOption(canonical) {
				nextConfig[canonical] = providerConfigOptionValue(value)
			}
		}
	}
	nextConfig["channelId"] = routed.ChannelModel.ChannelID
	nextConfig["model"] = routed.ChannelModel.ModelKey
	nextConfig["interfaceType"] = strings.TrimSpace(routed.ChannelModel.Protocol)
	nextConfig["protocolRelease"] = routed.ChannelModel.ProtocolRelease
	nextConfig["priceRevision"] = routed.ChannelModel.PriceVersion
	nextConfig["profileRevision"] = routed.ChannelModel.CapabilityVersion
	providerModelKey := routed.ChannelModel.ProviderModelKey
	if routed.PriceTier != nil {
		nextConfig["priceTierId"] = routed.PriceTier.ID
		providerModelKey = kernel.FirstNonBlankRaw(routed.PriceTier.ProviderModelKey, providerModelKey)
	}
	nextConfig["providerModelKey"] = kernel.FirstNonBlankRaw(providerModelKey, routed.ChannelModel.ModelKey)
	if routed.Intent.Capability == "image" && routed.CapabilitySpec.ImageParameters != nil {
		nextConfig["imageParameters"] = maps.Clone(routed.Intent.Options)
		for _, key := range []string{"size", "quality", "imageResolution", "transparentBackground", "count"} {
			delete(nextConfig, key)
			if value, exists := routed.Intent.Options[key]; exists {
				nextConfig[key] = providerConfigOptionValue(value)
			}
		}
	}
	input["config"] = nextConfig
	return input
}

func providerConfigOptionValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	default:
		return fmt.Sprint(value)
	}
}

func taskConfigString(config map[string]any, key string) string {
	if config == nil {
		return ""
	}
	raw, ok := config[key]
	if !ok || raw == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(raw))
}

func generationInputForBilling(config map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range config {
		switch key {
		case "channelId", "channelModelKey", "model", "interfaceType", "apiKey", "secretKey", "baseUrl", "headers", "apiFormat", "providerModelKey", "capabilityConfig", "priceTierId", "protocolRelease", "priceRevision", "profileRevision":
			continue
		default:
			out[key] = value
		}
	}
	return out
}

func stringifyBillingValue(value any) string {
	if value == nil {
		return ""
	}
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		raw, _ := json.Marshal(typed)
		return strings.TrimRight(strings.TrimRight(string(raw), "0"), ".")
	case bool:
		if typed {
			return "true"
		}
		return "false"
	default:
		raw, _ := json.Marshal(value)
		return string(raw)
	}
}

func parsePositiveBillingInt64(value any) int64 {
	if value == nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(stringifyBillingValue(value)), 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}

func billingQuantityFromMaps(input map[string]any, quoteContext map[string]string, key string) int64 {
	if input != nil {
		if v, ok := input[key]; ok {
			if q := parsePositiveBillingInt64(v); q > 0 {
				return q
			}
		}
	}
	if quoteContext != nil {
		if v := strings.TrimSpace(quoteContext[key]); v != "" {
			if q := parsePositiveBillingInt64(v); q > 0 {
				return q
			}
		}
	}
	return 0
}

func requestedBillingQuantity(capability string, input map[string]any, quoteContext map[string]string) int64 {
	capability = strings.ToLower(strings.TrimSpace(capability))
	switch capability {
	case "audio":
		if q := billingQuantityFromMaps(input, quoteContext, "audioSeconds"); q > 0 {
			return q
		}
		return 1
	case "video":
		if q := billingQuantityFromMaps(input, quoteContext, "videoSeconds"); q > 0 {
			return q
		}
		return 0
	default:
		if q := billingQuantityFromMaps(input, quoteContext, "count"); q > 0 {
			return q
		}
		return 1
	}
}

func buildBillingQuoteContext(input map[string]any) map[string]string {
	out := map[string]string{}
	if input == nil {
		return out
	}
	put := func(key, value string) {
		value = strings.TrimSpace(value)
		if value == "" {
			return
		}
		out[key] = value
	}
	read := func(key string) string {
		if value, ok := input[key]; ok {
			return strings.TrimSpace(stringifyBillingValue(value))
		}
		return ""
	}
	put("size", read("size"))
	put("quality", read("quality"))
	put("imageResolution", read("imageResolution"))
	put("videoSeconds", read("videoSeconds"))
	put("audioSeconds", read("audioSeconds"))
	put("videoGenerateAudio", read("videoGenerateAudio"))
	put("operation", read("operation"))
	if vquality := read("vquality"); vquality != "" {
		put("vquality", defaultNormalizeResolution(vquality))
	}
	if nested, ok := input["imageParameters"].(map[string]any); ok {
		for key, value := range nested {
			text := strings.TrimSpace(stringifyBillingValue(value))
			if text != "" {
				put(key, text)
			}
		}
	}
	return out
}
