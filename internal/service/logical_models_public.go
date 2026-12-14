package service

import (
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// ModelRequestIntent 创作端报价与可用模型过滤。与影策同形：能力、操作、参考素材数量和选项。
type ModelRequestIntent struct {
	Capability string         `json:"capability"`
	Operation  string         `json:"operation,omitempty"`
	Inputs     map[string]int `json:"inputs,omitempty"`
	Options    map[string]any `json:"options,omitempty"`
	// ReferenceVideoDurationsMs 仅用于报价：按顺序给出参考视频时长，长度须等于 inputs.video。
	// 真实任务不读取它，按秒计费的参考视频时长始终由后端实测。
	ReferenceVideoDurationsMs []int64 `json:"referenceVideoDurationsMs,omitempty"`
}

// PublicLogicalModelPriceTier 创作端可见价档，不含渠道或上游模型标识。
type PublicLogicalModelPriceTier struct {
	ID                                         string              `json:"id"`
	Selector                                   map[string]string   `json:"selector,omitempty"`
	Resolution                                 string              `json:"resolution,omitempty"`
	BillingMode                                string              `json:"billingMode"`
	PriceCurrency                              string              `json:"priceCurrency"`
	UnitPriceMicrocredits                      int64               `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64               `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64               `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64               `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64               `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64               `json:"referenceVideoUnitPriceMicrocredits,omitempty"`
	ReferenceVideoOutputTokenPriceMicrocredits int64               `json:"referenceVideoOutputTokenPriceMicrocredits,omitempty"`
	ImagePricing                               *model.ImagePricing `json:"imagePricing,omitempty"`
}

// PublicLogicalModel 前台逻辑模型目录投影。
type PublicLogicalModel struct {
	ID                    string                        `json:"id"`
	ModelKey              string                        `json:"modelKey"`
	DisplayName           string                        `json:"displayName"`
	Description           string                        `json:"description,omitempty"`
	Icon                  string                        `json:"icon,omitempty"`
	Capability            string                        `json:"capability"`
	SortOrder             int                           `json:"sortOrder"`
	PricePolicy           string                        `json:"pricePolicy"`
	BillingMode           string                        `json:"billingMode"`
	Protocol              string                        `json:"protocol,omitempty"`
	CapabilitySpec        CapabilitySpec                `json:"capabilitySpec"`
	CapabilityProfiles    []CapabilitySpec              `json:"capabilityProfiles"`
	CapabilityConfig      map[string]any                `json:"capabilityConfig,omitempty"`
	DefaultOptions        map[string]any                `json:"defaultOptions,omitempty"`
	PricingMode           string                        `json:"pricingMode"`
	DisplayPrice          *int64                        `json:"displayPrice,omitempty"`
	PriceLabel            string                        `json:"priceLabel"`
	PriceTiers            []PublicLogicalModelPriceTier `json:"priceTiers"`
	Available             bool                          `json:"available"`
	ReferenceVideoBilling bool                          `json:"referenceVideoBilling"`
}

// ImageQuote 图片用量计费的预估构成。
type ImageQuote struct {
	InputImages     int64 `json:"inputImages"`
	MaxOutputImages int64 `json:"maxOutputImages"`
}

// VideoTokenEstimate 视频 Token 预估构成。
type VideoTokenEstimate struct {
	FormulaTokens              int64   `json:"formulaTokens"`
	ReservedTokens             int64   `json:"reservedTokens"`
	OutputSeconds              int64   `json:"outputSeconds"`
	ReferenceSeconds           float64 `json:"referenceSeconds"`
	ReferenceDurationEstimated bool    `json:"referenceDurationEstimated"`
}

// QuoteReferenceVideo 挂参考视频时的报价构成。
type QuoteReferenceVideo struct {
	Count            int     `json:"count"`
	Billed           bool    `json:"billed"`
	GeneratedSeconds int64   `json:"generatedSeconds"`
	ReferenceSeconds float64 `json:"referenceSeconds"`
	BilledSeconds    int64   `json:"billedSeconds"`
	Estimated        bool    `json:"estimated"`
}

// LogicalModelQuote 当前参数命中的报价。Token 与图片用量在真实 usage 返回前为预估。
type LogicalModelQuote struct {
	ImageUsage         *ImageQuote           `json:"imageUsage,omitempty"`
	LogicalModelID     string                `json:"logicalModelId"`
	BillingMode        string                `json:"billingMode"`
	Quantity           int64                 `json:"quantity"`
	AmountMicrocredits int64                 `json:"amountMicrocredits"`
	Credits            float64               `json:"credits"`
	Estimated          bool                  `json:"estimated"`
	VideoTokenEstimate *VideoTokenEstimate   `json:"videoTokenEstimate,omitempty"`
	ReferenceVideo     *QuoteReferenceVideo  `json:"referenceVideo,omitempty"`
}

// ChannelModelQuoteRequest 系统渠道直连报价：渠道、模型键和创作意图。
type ChannelModelQuoteRequest struct {
	ChannelID string             `json:"channelId"`
	ModelKey  string             `json:"modelKey"`
	Intent    ModelRequestIntent `json:"intent"`
}

const maxQuoteReferenceVideoMillis int64 = 3_600_000

// PublicLogicalModelsForUser 返回当前用户分组可见的启用前台模型。
// intent 非空时按 MatchCapability 过滤并计算 available。
func PublicLogicalModelsForUser(actor model.AuthUser, intent *ModelRequestIntent) ([]PublicLogicalModel, error) {
	if strings.TrimSpace(actor.ID) == "" {
		return nil, BadAuthRequest("未登录")
	}
	if intent != nil {
		capability := normalizeCapability(intent.Capability)
		if intent.Capability != "" && capability == "" {
			return nil, BadAuthRequest("模型能力请求格式错误")
		}
		intent.Capability = capability
	}
	user, ok, err := repository.GetUserByID(actor.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, BadAuthRequest("用户不存在")
	}
	snapshot, err := routeCatalogSnapshotCurrent()
	if err != nil {
		return nil, err
	}
	isAdmin := actor.Role == model.UserRoleAdmin
	result := make([]PublicLogicalModel, 0, len(snapshot.Ordered))
	for _, id := range snapshot.Ordered {
		cached, ok := snapshot.Models[id]
		if !ok {
			continue
		}
		if intent != nil && intent.Capability != "" && normalizeCapability(cached.Model.Capability) != intent.Capability {
			continue
		}
		visibleRoutes := make([]cachedLogicalRoute, 0, len(cached.Routes))
		for _, route := range cached.Routes {
			if err := RequireUserChannelAccess(user, route.ChannelModel.ChannelID, isAdmin); err != nil {
				if channelAccessDenied(err) {
					continue
				}
				return nil, err
			}
			visibleRoutes = append(visibleRoutes, route)
		}
		if len(visibleRoutes) == 0 && len(cached.Routes) > 0 {
			continue
		}
		cached.Routes = visibleRoutes
		available := len(enabledLogicalRouteSpecs(cached.Routes)) > 0
		if intent != nil {
			resolved := *intent
			resolved.Options = mergeIntentDefaults(intent.Options, cached.Defaults)
			if !MatchCapability(cached.ProductSpec, resolved).Matched {
				continue
			}
			available = false
			pricePolicy := model.NormalizePricePolicy(cached.Model.PricePolicy)
			for _, route := range cached.Routes {
				if !route.Route.Enabled || route.Route.Weight <= 0 {
					continue
				}
				if !MatchCapability(route.CapabilitySpec, resolved).Matched {
					continue
				}
				if pricePolicy == model.PricePolicyChannel && !channelModelHasCompatiblePriceTier(route.ChannelModel, resolved, route.CapabilitySpec) {
					continue
				}
				available = true
				break
			}
		}
		result = append(result, projectPublicLogicalModelFromCache(cached, available))
	}
	return result, nil
}

func projectPublicLogicalModelFromCache(cached cachedLogicalModel, available bool) PublicLogicalModel {
	item := cached.Model
	productSpec := capabilitySpecWithRoutePresets(cached.ProductSpec, enabledLogicalRouteSpecs(cached.Routes))
	profiles := make([]CapabilitySpec, 0, len(cached.Routes))
	seen := map[string]bool{}
	for _, route := range cached.Routes {
		if !route.Route.Enabled || route.Route.Weight <= 0 {
			continue
		}
		raw, _ := json.Marshal(route.CapabilitySpec)
		key := string(raw)
		if seen[key] {
			continue
		}
		seen[key] = true
		profiles = append(profiles, route.CapabilitySpec)
	}
	public := PublicLogicalModel{
		ID:                 item.ID,
		ModelKey:           item.ModelKey,
		DisplayName:        adminFirstNonEmpty(item.DisplayName, item.ModelKey),
		Description:        strings.TrimSpace(item.Remark),
		Icon:               strings.TrimSpace(item.Icon),
		Capability:         strings.ToLower(strings.TrimSpace(item.Capability)),
		SortOrder:          item.SortOrder,
		PricePolicy:        model.NormalizePricePolicy(item.PricePolicy),
		BillingMode:        item.BillingMode,
		CapabilitySpec:     productSpec,
		CapabilityProfiles: profiles,
		DefaultOptions:     cached.Defaults,
		PriceTiers:         []PublicLogicalModelPriceTier{},
		PricingMode:        "provider",
		PriceLabel:         "未配置",
		Available:          available,
	}
	if model.NormalizePricePolicy(item.PricePolicy) == model.PricePolicyChannel {
		seenTier := map[string]bool{}
		for _, route := range cached.Routes {
			if !route.Route.Enabled || route.Route.Weight <= 0 {
				continue
			}
			if route.ChannelModel.ReferenceVideoBilling {
				public.ReferenceVideoBilling = true
			}
			if public.Protocol == "" {
				public.Protocol = route.ChannelModel.Protocol
			}
			for _, tier := range route.ChannelModel.PriceTiers {
				if !tier.Enabled || !tier.PriceConfigured {
					continue
				}
				selector := model.DecodeSKUSelector(tier.SelectorJSON)
				key := logicalTierKey(tier.BillingMode, selector, tier.UnitPriceMicrocredits, tier.InputTokenPriceMicrocredits, tier.OutputTokenPriceMicrocredits)
				if seenTier[key] {
					continue
				}
				seenTier[key] = true
				public.PriceTiers = append(public.PriceTiers, PublicLogicalModelPriceTier{
					ID:                                  tier.ID,
					Selector:                            selector,
					Resolution:                          selector["resolution"],
					BillingMode:                         tier.BillingMode,
					PriceCurrency:                       route.ChannelModel.PriceCurrency,
					UnitPriceMicrocredits:               tier.UnitPriceMicrocredits,
					InputTokenPriceMicrocredits:         tier.InputTokenPriceMicrocredits,
					OutputTokenPriceMicrocredits:        tier.OutputTokenPriceMicrocredits,
					CachedTokenPriceMicrocredits:        tier.CachedTokenPriceMicrocredits,
					CacheWriteTokenPriceMicrocredits:    tier.CacheWriteTokenPriceMicrocredits,
					ReferenceVideoUnitPriceMicrocredits: tier.ReferenceVideoUnitPriceMicrocredits,
					ReferenceVideoOutputTokenPriceMicrocredits: tier.ReferenceVideoOutputTokenPriceMicrocredits,
					ImagePricing: tier.ImagePricing,
				})
			}
		}
	}
	if len(public.PriceTiers) > 0 {
		public.PricingMode = "credits"
		value := public.PriceTiers[0].UnitPriceMicrocredits
		public.DisplayPrice = &value
		public.PriceLabel = "积分"
	}
	if model.NormalizePricePolicy(item.PricePolicy) == model.PricePolicyChannel {
		public.Available = available && len(public.PriceTiers) > 0
	}
	return public
}

// QuoteLogicalModel 按供应图选一条当前用户可用线路并报价，不预留积分。
func QuoteLogicalModel(userID, logicalModelID string, intent ModelRequestIntent) (*LogicalModelQuote, error) {
	if err := validateQuoteIntent(intent); err != nil {
		return nil, err
	}
	user, actor, err := quoteActor(userID)
	if err != nil {
		return nil, err
	}
	logical, err := repository.GetLogicalModelByID(strings.TrimSpace(logicalModelID))
	if err != nil {
		return nil, err
	}
	if logical == nil || !logical.Enabled || strings.TrimSpace(logical.ModelKey) == "" {
		return nil, BadAuthRequest("指定的逻辑模型不可用")
	}
	if !strings.EqualFold(logical.Capability, intent.Capability) && !strings.EqualFold(logical.Capability, "workflow") {
		return nil, BadAuthRequest("模型能力与报价请求不匹配")
	}
	routedModel, err := ResolveLogicalModel(user, actor.Role == model.UserRoleAdmin, logical.ID, intent)
	if err != nil {
		return nil, err
	}
	resolvedIntent := intent
	resolvedIntent.Options = mergeIntentDefaults(intent.Options, routedModel.Defaults)
	req := quoteRequestFromIntent(userID, resolvedIntent)
	if model.NormalizePricePolicy(logical.PricePolicy) == model.PricePolicyUnified {
		req.ModelKey = logical.ModelKey
		req.ChannelID = ""
	} else {
		req.ModelKey = routedModel.ChannelModel.ModelKey
		req.ChannelID = routedModel.ChannelModel.ChannelID
	}
	if routedModel.PriceTier != nil {
		req.PriceTierID = routedModel.PriceTier.ID
		req.Resolution = strings.TrimSpace(model.DecodeSKUSelector(routedModel.PriceTier.SelectorJSON)["resolution"])
	}
	if err := requireVideoQuoteQuantity(resolvedIntent, req); err != nil {
		return nil, err
	}
	quoted, err := QuoteModelPrice(req)
	if err != nil {
		if IsBillingPriceError(err) {
			return nil, ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
		}
		return nil, err
	}
	return logicalQuoteFromPrice(logical.ID, quoted, resolvedIntent), nil
}

// QuoteChannelModel 用与任务相同的价档选择给系统渠道模型报价，不预留积分。
func QuoteChannelModel(userID string, req ChannelModelQuoteRequest) (*LogicalModelQuote, error) {
	req.ChannelID = strings.TrimSpace(req.ChannelID)
	req.ModelKey = strings.TrimSpace(req.ModelKey)
	if req.ChannelID == "" || req.ModelKey == "" {
		return nil, BadAuthRequest("报价必须指定系统渠道和模型")
	}
	if err := validateQuoteIntent(req.Intent); err != nil {
		return nil, err
	}
	_, actor, err := quoteActor(userID)
	if err != nil {
		return nil, err
	}
	if err := RequireAuthUserChannelAccess(actor, req.ChannelID); err != nil {
		return nil, err
	}
	row, found, err := repository.GetChannelModel(req.ChannelID, req.ModelKey)
	if err != nil {
		return nil, err
	}
	if !found || !row.Enabled {
		return nil, BadAuthRequest("指定的模型不存在")
	}
	if !routeMatchesCapability(row.Capability, req.Intent.Capability) {
		return nil, BadAuthRequest("模型能力与报价请求不匹配")
	}
	input := quoteInput(req.Intent, req.ModelKey)
	config, _ := input["config"].(map[string]any)
	config["channelId"] = req.ChannelID
	input, err = resolveSystemChannelModelSelection(actor, input, "canvas_"+req.Intent.Capability, req.Intent.Operation)
	if err != nil {
		return nil, err
	}
	config, _ = input["config"].(map[string]any)
	admittedIntent := ModelRequestIntentFromTaskInput(input, "canvas_"+req.Intent.Capability, req.Intent.Operation)
	if admittedIntent.Capability == "" {
		admittedIntent.Capability = req.Intent.Capability
	}
	admittedIntent.Inputs = req.Intent.Inputs
	admittedIntent.ReferenceVideoDurationsMs = req.Intent.ReferenceVideoDurationsMs
	quoteReq := quoteRequestFromIntent(userID, admittedIntent)
	quoteReq.ModelKey = row.ModelKey
	quoteReq.ChannelID = row.ChannelID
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
	return logicalQuoteFromPrice("", quoted, admittedIntent), nil
}

func quoteActor(userID string) (model.User, model.AuthUser, error) {
	user, ok, err := repository.GetUserByID(strings.TrimSpace(userID))
	if err != nil {
		return model.User{}, model.AuthUser{}, err
	}
	if !ok {
		return model.User{}, model.AuthUser{}, BadAuthRequest("用户不存在")
	}
	return user, model.PublicUser(user), nil
}

func validateQuoteIntent(intent ModelRequestIntent) error {
	switch strings.ToLower(strings.TrimSpace(intent.Capability)) {
	case "text", "image", "video", "audio":
	default:
		return BadAuthRequest("报价请求缺少有效的模型能力类型")
	}
	for _, count := range intent.Inputs {
		if count < 0 || count > 128 {
			return BadAuthRequest("报价参考素材数量必须为 0 到 128 的整数")
		}
	}
	if durations := intent.ReferenceVideoDurationsMs; len(durations) > 0 {
		videoCount := 0
		if intent.Inputs != nil {
			videoCount = intent.Inputs["video"]
		}
		if len(durations) != videoCount {
			return BadAuthRequest("参考视频时长数量必须与参考视频数量一致")
		}
		for _, duration := range durations {
			if duration <= 0 || duration > maxQuoteReferenceVideoMillis {
				return BadAuthRequest("参考视频时长必须为 1 毫秒到 1 小时之间的整数")
			}
		}
	}
	return nil
}

func requireVideoQuoteQuantity(intent ModelRequestIntent, req QuoteRequest) error {
	if strings.EqualFold(intent.Capability, "video") && req.Quantity <= 0 {
		return BadAuthRequest("缺少视频时长（seconds）")
	}
	return nil
}

func quoteRequestFromIntent(userID string, intent ModelRequestIntent) QuoteRequest {
	input := map[string]any{}
	for key, value := range intent.Options {
		input[key] = value
	}
	capability := strings.ToLower(strings.TrimSpace(intent.Capability))
	ctx := BuildBillingQuoteContext(capability, input)
	if intent.Options != nil {
		if text := strings.TrimSpace(stringifyCatalogValue(intent.Options["estimatedInputTokens"])); text != "" {
			ctx["estimatedInputTokens"] = text
		}
	}
	qty := RequestedBillingQuantity(capability, input, ctx)
	imageInputs := int64(0)
	refCount := int64(0)
	if intent.Inputs != nil {
		imageInputs = int64(intent.Inputs["image"])
		refCount = int64(intent.Inputs["video"])
	}
	imageOutputs := int64(0)
	if capability == "image" {
		imageOutputs = qty
		if imageOutputs <= 0 {
			imageOutputs = 1
		}
	}
	return QuoteRequest{
		UserID:                userID,
		Quantity:              qty,
		Resolution:            billingResolutionLabel(capability, ctx),
		Context:               ctx,
		ImageInputs:           imageInputs,
		ImageOutputs:          imageOutputs,
		ReferenceVideoCount:   refCount,
		ReferenceVideoSeconds: referenceVideoSecondsFromIntent(intent),
	}
}

func referenceVideoSecondsFromIntent(intent ModelRequestIntent) int64 {
	if len(intent.ReferenceVideoDurationsMs) > 0 {
		var total int64
		for _, ms := range intent.ReferenceVideoDurationsMs {
			if ms > 0 {
				total += (ms + 999) / 1000
			}
		}
		return total
	}
	if intent.Options == nil {
		return 0
	}
	return parsePositiveInt64(intent.Options["referenceVideoSeconds"])
}

func logicalQuoteFromPrice(logicalModelID string, quoted *QuotedPrice, intent ModelRequestIntent) *LogicalModelQuote {
	if quoted == nil {
		return &LogicalModelQuote{LogicalModelID: logicalModelID}
	}
	quote := &LogicalModelQuote{
		LogicalModelID:     logicalModelID,
		BillingMode:        quoted.BillingMode,
		Quantity:           quoted.Quantity,
		AmountMicrocredits: quoted.AmountMicrocredits,
		Credits:            model.MicroToCredits(quoted.AmountMicrocredits),
		Estimated:          quoted.BillingMode == model.BillingModeToken || quoted.BillingMode == model.BillingModeImageUsage,
	}
	if quoted.BillingMode == model.BillingModeImageUsage {
		quote.ImageUsage = &ImageQuote{InputImages: quoted.ImageInputImages, MaxOutputImages: quoted.ImageMaxOutputImages}
	}
	if strings.EqualFold(intent.Capability, "video") && quoted.BillingMode == model.BillingModeToken {
		quote.VideoTokenEstimate = &VideoTokenEstimate{
			FormulaTokens:  quoted.VideoFormulaTokens,
			ReservedTokens: quoted.ReservedHoldMicrocredits,
			OutputSeconds:  quoted.Quantity,
		}
		quote.Estimated = true
	}
	if ref := quoteReferenceVideoFromIntent(quoted, intent); ref != nil {
		quote.ReferenceVideo = ref
		if ref.Estimated {
			quote.Estimated = true
		}
	}
	return quote
}

func quoteReferenceVideoFromIntent(quoted *QuotedPrice, intent ModelRequestIntent) *QuoteReferenceVideo {
	if quoted == nil || !strings.EqualFold(intent.Capability, "video") {
		return nil
	}
	count := 0
	if intent.Inputs != nil {
		count = intent.Inputs["video"]
	}
	if count <= 0 {
		return nil
	}
	if quoted.BillingMode != model.BillingModePerSecond && quoted.BillingMode != model.BillingModeToken {
		return nil
	}
	refSeconds := float64(referenceVideoSecondsFromIntent(intent))
	estimated := len(intent.ReferenceVideoDurationsMs) == 0 && refSeconds <= 0
	if estimated {
		refSeconds = 15 * float64(count)
	}
	billedSeconds := int64(refSeconds)
	if billedSeconds < 0 {
		billedSeconds = 0
	}
	generated := quoted.Quantity
	if quoted.BillingMode == model.BillingModePerSecond && billedSeconds > 0 && generated > billedSeconds {
		generated -= billedSeconds
	}
	return &QuoteReferenceVideo{
		Count: count, Billed: billedSeconds > 0, GeneratedSeconds: generated,
		ReferenceSeconds: refSeconds, BilledSeconds: billedSeconds, Estimated: estimated,
	}
}

func projectUnifiedPriceTiers(userID string, item model.LogicalModel) ([]PublicLogicalModelPriceTier, error) {
	currency := adminFirstNonEmpty(item.PriceCurrency, model.PriceCurrencyCredits)
	tiers := make([]PublicLogicalModelPriceTier, 0, len(item.PriceTiers))
	for _, tier := range item.PriceTiers {
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		if tier.UnitPriceMicrocredits < 0 || tier.InputTokenPriceMicrocredits < 0 || tier.OutputTokenPriceMicrocredits < 0 {
			continue
		}
		selector := decodeCatalogSelector(tier.SelectorJSON)
		resolution := ""
		if selector != nil {
			resolution = selector["resolution"]
		}
		tiers = append(tiers, PublicLogicalModelPriceTier{
			ID: tier.ID, Selector: selector, Resolution: resolution,
			BillingMode: adminFirstNonEmpty(tier.BillingMode, item.BillingMode), PriceCurrency: model.PriceCurrencyCredits,
			UnitPriceMicrocredits:                      effectiveCatalogUnit(userID, currency, item.ModelKey, tier.UnitPriceMicrocredits),
			InputTokenPriceMicrocredits:                effectiveCatalogUnit(userID, currency, item.ModelKey, tier.InputTokenPriceMicrocredits),
			OutputTokenPriceMicrocredits:               effectiveCatalogUnit(userID, currency, item.ModelKey, tier.OutputTokenPriceMicrocredits),
			CachedTokenPriceMicrocredits:               effectiveCatalogUnit(userID, currency, item.ModelKey, tier.CachedTokenPriceMicrocredits),
			CacheWriteTokenPriceMicrocredits:           effectiveCatalogUnit(userID, currency, item.ModelKey, tier.CacheWriteTokenPriceMicrocredits),
			ReferenceVideoUnitPriceMicrocredits:        effectiveCatalogUnit(userID, currency, item.ModelKey, tier.ReferenceVideoUnitPriceMicrocredits),
			ReferenceVideoOutputTokenPriceMicrocredits: effectiveCatalogUnit(userID, currency, item.ModelKey, tier.ReferenceVideoOutputTokenPriceMicrocredits),
			ImagePricing:                               tier.ImagePricing,
		})
	}
	return tiers, nil
}

func effectiveCatalogUnit(userID, currency, modelKey string, raw int64) int64 {
	if raw <= 0 {
		return raw
	}
	pricing, err := loadGroupPricing(userID, currency, modelKey)
	if err != nil {
		return raw
	}
	policy, policyErr := repository.GetCreditPolicy()
	policyBPS := int64(10_000)
	if policyErr == nil {
		policyBPS = policy.DefaultMultiplierBPS
		if v := policy.ModelMultiplierBPS[modelKey]; v > 0 {
			policyBPS = v
		}
	}
	multiplier := combineMultiplierBPS(policyBPS, pricing.MultiplierBPS, 10_000)
	converted, err := pricing.convertPrice(raw)
	if err != nil {
		return raw
	}
	amount, err := creditAmount(converted, 1, multiplier)
	if err != nil {
		return converted
	}
	return amount
}

func publicTierFromCatalog(tier PublicCatalogPriceTier) PublicLogicalModelPriceTier {
	resolution := ""
	if tier.Selector != nil {
		resolution = tier.Selector["resolution"]
	}
	return PublicLogicalModelPriceTier{
		ID: tier.ID, Selector: tier.Selector, Resolution: resolution, BillingMode: tier.BillingMode, PriceCurrency: tier.PriceCurrency,
		UnitPriceMicrocredits:                      tier.UnitPriceMicrocredits,
		InputTokenPriceMicrocredits:                tier.InputTokenPriceMicrocredits,
		OutputTokenPriceMicrocredits:               tier.OutputTokenPriceMicrocredits,
		CachedTokenPriceMicrocredits:               tier.CachedTokenPriceMicrocredits,
		CacheWriteTokenPriceMicrocredits:           tier.CacheWriteTokenPriceMicrocredits,
		ReferenceVideoUnitPriceMicrocredits:        tier.ReferenceVideoUnitPriceMicrocredits,
		ReferenceVideoOutputTokenPriceMicrocredits: tier.ReferenceVideoOutputTokenPriceMicrocredits,
		ImagePricing:                               tier.ImagePricing,
	}
}

func logicalTierKey(billingMode string, selector map[string]string, unit, inputPrice, outputPrice int64) string {
	raw, _ := json.Marshal(selector)
	return billingMode + ":" + string(raw) + ":" + stringifyCatalogValue(unit) + ":" + stringifyCatalogValue(inputPrice) + ":" + stringifyCatalogValue(outputPrice)
}

func pickAccessibleRoute(user model.User, isAdmin bool, graph *model.LogicalModelGraph, capability string) (RoutedChannelSelection, error) {
	if graph == nil || strings.TrimSpace(graph.Revision.ID) == "" || len(graph.Routes) == 0 {
		return RoutedChannelSelection{}, errors.New("没有可用供应线路")
	}
	eligible := make([]RoutedChannelSelection, 0, len(graph.Routes))
	maxPriority := -1 << 30
	for _, route := range graph.Routes {
		if !route.Enabled || route.Weight <= 0 {
			continue
		}
		cm, ok := graph.ChannelModels[route.ChannelModelID]
		if !ok || !cm.Enabled || !routeMatchesCapability(cm.Capability, capability) {
			continue
		}
		channel, found, err := repository.GetModelChannel(cm.ChannelID)
		if err != nil {
			return RoutedChannelSelection{}, err
		}
		if !found || !channel.Enabled {
			continue
		}
		if err := RequireUserChannelAccess(user, channel.ID, isAdmin); err != nil {
			if channelAccessDenied(err) {
				continue
			}
			return RoutedChannelSelection{}, err
		}
		if route.Priority > maxPriority {
			maxPriority = route.Priority
		}
		eligible = append(eligible, RoutedChannelSelection{
			LogicalModel: graph.Model, Revision: graph.Revision, Route: route, ChannelModel: cm, Channel: channel,
		})
	}
	if len(eligible) == 0 {
		return RoutedChannelSelection{}, errors.New("没有可用供应线路")
	}
	pool := make([]RoutedChannelSelection, 0, len(eligible))
	for _, item := range eligible {
		if item.Route.Priority == maxPriority {
			pool = append(pool, item)
		}
	}
	if len(pool) == 0 {
		pool = eligible
	}
	return weightedRoutePick(pool)
}

func routeMatchesCapability(modelCapability, want string) bool {
	got := strings.ToLower(strings.TrimSpace(modelCapability))
	want = strings.ToLower(strings.TrimSpace(want))
	return want == "" || got == "" || got == "workflow" || got == want
}

func channelAccessDenied(err error) bool {
	var denied storageCapacityError
	return errors.As(err, &denied) && denied.Code() == "channel_not_allowed"
}
