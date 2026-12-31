package application

import (
	"encoding/json"
	"strings"
	"time"

	channelsmod "mfncanvas/internal/modules/channels"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
)

// ModelCatalogForUser 返回当前登录用户可见的系统渠道模型目录（含按分组换算后的价格档、24h 可用率点条与自定义一级分组序）。
func (svc Service) ModelCatalogForUser(actor Actor, intent *channelssvc.ModelCatalogIntent) (*channelssvc.ModelCatalogResponse, error) {
	store := svc.store
	access, err := svc.userGroupAccess(actor.ID)
	if err != nil {
		return nil, kernel.BadRequest("用户不存在")
	}
	if access.UserID == "" {
		access.UserID = actor.ID
	}
	isAdmin := actor.IsAdmin() || access.IsAdmin
	channels, err := channelssvc.LoadSystemChannels(store)
	if err != nil {
		return nil, err
	}
	response := &channelssvc.ModelCatalogResponse{
		Source: channelssvc.ModelCatalogSourceSystem, Models: []any{}, Channels: []channelssvc.PublicChannelCatalog{},
	}
	wantCapability := ""
	if intent != nil {
		wantCapability = strings.ToLower(strings.TrimSpace(intent.Capability))
	}
	for _, channel := range channels {
		if !channel.Enabled {
			continue
		}
		if !isAdmin && !access.AllChannels && !access.AllowedChannels[channel.ID] {
			continue
		}
		rows, err := channelsrepository.NewStore(store).ListChannelModelsByChannelID(channel.ID)
		if err != nil {
			return nil, err
		}
		publicModels := make([]channelssvc.PublicChannelModel, 0, len(rows))
		for _, row := range rows {
			if !row.Enabled {
				continue
			}
			if wantCapability != "" && strings.ToLower(strings.TrimSpace(row.Capability)) != wantCapability {
				continue
			}
			if err := channelsrepository.NewStore(store).AttachChannelModelPriceTiers(&row); err != nil {
				return nil, err
			}
			item, err := svc.sanitizePublicChannelModel(access.UserID, &row)
			if err != nil {
				continue
			}
			if !item.Available {
				continue
			}
			publicModels = append(publicModels, item)
		}
		if len(publicModels) == 0 {
			continue
		}
		response.Channels = append(response.Channels, channelssvc.PublicChannelCatalog{
			ID: channel.ID, Name: "", DisplayName: "", SortOrder: channel.SortOrder, Models: publicModels,
		})
	}
	if groupOrder, orderErr := readModelGroupOrderConfig(store, false); orderErr == nil && len(groupOrder.DisplayGroupOrder) > 0 {
		response.DisplayGroupOrder = groupOrder.DisplayGroupOrder
	}
	svc.attachPublicCatalogAvailability(response.Channels, channels)
	return response, nil
}

// attachPublicCatalogAvailability 从 Health 实例 30s TTL 缓存附加 24h 可用率与近 10 次点条；
// 日志不可用时降级跳过，不阻断主目录返回。
func (svc Service) attachPublicCatalogAvailability(catalogChannels []channelssvc.PublicChannelCatalog, allSystemChannels []channelsdto.ModelChannel) {
	if len(catalogChannels) == 0 || svc.deps.Health == nil || svc.deps.ModelHealthAggregates == nil {
		return
	}
	now := time.Now().UTC()
	snapshot, err := svc.deps.Health.PublicReportFromAggregates(now, func(from, to time.Time) ([]channelsmod.HealthAggregate, []channelsmod.DailyAggregate, error) {
		channelIDs := make([]string, 0, len(allSystemChannels))
		for _, ch := range allSystemChannels {
			if ch.Enabled && strings.TrimSpace(ch.ID) != "" {
				channelIDs = append(channelIDs, ch.ID)
			}
		}
		if len(channelIDs) == 0 {
			return nil, nil, nil
		}
		aggs, aggErr := svc.deps.ModelHealthAggregates(from, to, channelIDs)
		if aggErr != nil {
			return nil, nil, aggErr
		}
		var dailies []channelsmod.DailyAggregate
		if svc.deps.ModelHealthDailyAggregates != nil {
			dailies, aggErr = svc.deps.ModelHealthDailyAggregates(from, to, channelIDs)
			if aggErr != nil {
				return nil, nil, aggErr
			}
		}
		return aggs, dailies, nil
	})
	if err != nil || snapshot == nil {
		return
	}
	for chIdx := range catalogChannels {
		channelID := catalogChannels[chIdx].ID
		for modelIdx := range catalogChannels[chIdx].Models {
			modelKey := catalogChannels[chIdx].Models[modelIdx].ModelKey
			entry := snapshot.Lookup(channelID, modelKey, now)
			trend := make([]channelssvc.PublicModelAvailabilityDay, 0, len(entry.Trend7d))
			for _, day := range entry.Trend7d {
				trend = append(trend, channelssvc.PublicModelAvailabilityDay{
					Day:         day.Day,
					Rate:        day.Rate,
					SampleCount: day.SampleCount,
					DataState:   day.DataState,
				})
			}
			recent := make([]bool, len(entry.RecentResults))
			copy(recent, entry.RecentResults)
			catalogChannels[chIdx].Models[modelIdx].Availability = &channelssvc.PublicModelAvailability{
				Rate24h:        entry.Rate24h,
				SampleCount24h: entry.SampleCount24h,
				Trend7d:        trend,
				RecentResults:  recent,
				DataState:      entry.DataState,
				ComputedAt:     entry.ComputedAt,
				DataThrough:    entry.DataThrough,
			}
		}
	}
}

func (svc Service) sanitizePublicChannelModel(userID string, cm *channelsdto.ChannelModel) (channelssvc.PublicChannelModel, error) {
	if cm == nil {
		return channelssvc.PublicChannelModel{}, kernel.BadRequest("渠道模型为空")
	}
	capability := strings.ToLower(strings.TrimSpace(cm.Capability))
	channelProtocol := strings.TrimSpace(cm.Protocol)
	if capability == "" || channelProtocol == "" {
		return channelssvc.PublicChannelModel{}, kernel.BadRequest("模型未配置能力或协议")
	}

	var capabilityConfig map[string]any
	var parsedProfile *channelssvc.ModelCapabilityConfig
	if channelsdto.IsWorkflowProviderProtocol(channelProtocol) {
		raw := strings.TrimSpace(cm.CapabilityConfigJSON)
		if raw == "" {
			return channelssvc.PublicChannelModel{}, kernel.BadRequest("工作流合同缺失")
		}
		profile, err := channelssvc.DecodeModelCapabilityConfig([]byte(raw))
		if err != nil || profile == nil || profile.Workflow == nil {
			return channelssvc.PublicChannelModel{}, kernel.BadRequest("工作流合同无效")
		}
		parsedProfile = profile
		kind := strings.ToLower(strings.TrimSpace(profile.Workflow.Kind))
		if kind != "workflow" && kind != "app" {
			return channelssvc.PublicChannelModel{}, kernel.BadRequest("工作流类型无效")
		}
		if err := json.Unmarshal([]byte(raw), &capabilityConfig); err != nil {
			return channelssvc.PublicChannelModel{}, kernel.BadRequest("工作流合同无效")
		}
	} else if capability != "audio" {
		raw := strings.TrimSpace(cm.CapabilityConfigJSON)
		if raw == "" {
			return channelssvc.PublicChannelModel{}, kernel.BadRequest("能力合同缺失")
		}
		profile, err := channelssvc.DecodeModelCapabilityConfig([]byte(raw))
		if err != nil || profile == nil {
			return channelssvc.PublicChannelModel{}, kernel.BadRequest("能力合同无效")
		}
		parsedProfile = profile
		switch capability {
		case "text":
			if profile.Text == nil {
				return channelssvc.PublicChannelModel{}, kernel.BadRequest("文本能力合同缺失")
			}
		case "image":
			if profile.Image == nil {
				return channelssvc.PublicChannelModel{}, kernel.BadRequest("图片能力合同缺失")
			}
		case "video":
			if profile.Video == nil {
				return channelssvc.PublicChannelModel{}, kernel.BadRequest("视频能力合同缺失")
			}
		default:
			return channelssvc.PublicChannelModel{}, kernel.BadRequest("不支持的渠道模型能力：" + capability)
		}
		if err := json.Unmarshal([]byte(raw), &capabilityConfig); err != nil {
			return channelssvc.PublicChannelModel{}, kernel.BadRequest("能力合同无效")
		}
	}

	var imagePriceParameters []protocol.ImageParameter
	if capability == "image" && parsedProfile != nil && parsedProfile.Image != nil && parsedProfile.Image.Parameters != nil {
		imagePriceParameters = channelssvc.GenerationImageParametersToProtocol(parsedProfile.Image.Parameters)
	}

	currency := channelssvc.AdminFirstNonEmpty(cm.PriceCurrency, "credits")
	referenceVideoBilling := capability == "video" && cm.ReferenceVideoBilling
	pricing, pricingErr := svc.groupPricing(userID, currency, cm.ModelKey)
	if pricingErr != nil {
		// 非 credits 币种缺少用户组汇率等计费配置时，该模型未配置完整，对用户侧不可见。
		return channelssvc.PublicChannelModel{}, pricingErr
	}
	policyBPS := svc.creditPolicyMultiplier(cm.ModelKey)
	multiplier := svc.combineMultipliers(policyBPS, pricing.MultiplierBPS)
	effective := func(raw int64) int64 {
		if raw <= 0 {
			return raw
		}
		converted, err := svc.convertPrice(pricing.RateMicrocredits, raw)
		if err != nil {
			return raw
		}
		amount, err := svc.creditAmount(converted, 1, multiplier)
		if err != nil {
			return converted
		}
		return amount
	}
	publicTiers := make([]channelssvc.PublicCatalogPriceTier, 0, len(cm.PriceTiers))
	for i := range cm.PriceTiers {
		tier := cm.PriceTiers[i]
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		if tier.UnitPriceMicrocredits < 0 || tier.InputTokenPriceMicrocredits < 0 || tier.OutputTokenPriceMicrocredits < 0 {
			continue
		}
		channelsdto.HydrateChannelModelPriceTier(&tier)
		tierBillingMode := channelssvc.AdminFirstNonEmpty(tier.BillingMode, cm.BillingMode)
		if !publicCatalogTierPriceComplete(capability, tierBillingMode, tier) {
			continue
		}
		if tier.CostPricing.Configured && !channelssvc.CostPricingReady(capability, tierBillingMode, tier.CostPricing) {
			// 显式开启成本价但成本单价未填完整时视为配置不完整，对用户侧不可见。
			continue
		}
		selector := svc.publicCatalogTierSelector(tier)
		if imagePriceParameters != nil {
			if channelssvc.ValidateImageParameterPriceSelector(imagePriceParameters, selector) != nil {
				continue
			}
		}
		publicTier := channelssvc.PublicCatalogPriceTier{
			ID: tier.ID, Selector: selector, BillingMode: tierBillingMode,
			PriceCurrency: "credits", UnitPriceMicrocredits: effective(tier.UnitPriceMicrocredits),
			InputTokenPriceMicrocredits: effective(tier.InputTokenPriceMicrocredits), OutputTokenPriceMicrocredits: effective(tier.OutputTokenPriceMicrocredits),
			CachedTokenPriceMicrocredits: effective(tier.CachedTokenPriceMicrocredits), CacheWriteTokenPriceMicrocredits: effective(tier.CacheWriteTokenPriceMicrocredits),
			TokenPriceRules: effectivePublicTokenPriceRules(capability, tierBillingMode, tier, effective),
			ImagePricing:    effectivePublicImagePricing(tier.ImagePricing, effective),
		}
		if referenceVideoBilling {
			publicTier.ReferenceVideoUnitPriceMicrocredits = effective(tier.ReferenceVideoUnitPriceMicrocredits)
			publicTier.ReferenceVideoOutputTokenPriceMicrocredits = effective(tier.ReferenceVideoOutputTokenPriceMicrocredits)
		}
		publicTiers = append(publicTiers, publicTier)
	}
	pricingMode := "provider"
	priceLabel := "未配置"
	var displayPrice *int64
	if len(publicTiers) > 0 {
		pricingMode = "credits"
		value := publicTiers[0].UnitPriceMicrocredits
		displayPrice = &value
		priceLabel = "积分"
	}
	// 前台模型目录脱敏：克隆 Workflow 并剥离底层 ComfyUI 节点图拓扑（workflowJson / workflowGraph），
	// 仅保留 kind 与 enabled != false 的表单字段契约，防止拓扑泄露并节省目录传输带宽。
	if parsedProfile != nil && parsedProfile.Workflow != nil {
		sanitizedWorkflow := cloneSanitizedPublicWorkflow(parsedProfile.Workflow)
		clonedProfile := *parsedProfile
		clonedProfile.Workflow = sanitizedWorkflow
		parsedProfile = &clonedProfile
		capabilityConfig = applySanitizedPublicWorkflowToConfigMap(capabilityConfig, sanitizedWorkflow)
	} else if capabilityConfig != nil {
		if rawWf, ok := capabilityConfig["workflow"].(map[string]any); ok && rawWf != nil {
			delete(rawWf, "workflowJson")
			delete(rawWf, "workflowGraph")
		}
	}
	return channelssvc.PublicChannelModel{
		ID: cm.ID, ModelKey: cm.ModelKey,
		ChannelLabel: channelssvc.AdminFirstNonEmpty(cm.ChannelLabel, cm.ModelKey),
		Tags:         cm.Tags, Description: cm.Description,
		DisplayName: channelssvc.AdminFirstNonEmpty(cm.DisplayName, cm.ModelKey), SortOrder: cm.SortOrder, Icon: cm.Icon,
		Capability: capability, Protocol: channelProtocol, CapabilityConfig: capabilityConfig,
		ParsedCapability: parsedProfile,
		DefaultOptions:   channelssvc.CatalogDefaultOptions(capability, capabilityConfig),
		PriceTiers:       publicTiers, PricingMode: pricingMode, DisplayPrice: displayPrice, PriceLabel: priceLabel,
		Available: len(publicTiers) > 0, ReferenceVideoBilling: referenceVideoBilling,
	}, nil
}

// effectivePublicImagePricing 深拷贝图片用量计价配置并将每个单价项统一应用用户分组汇率与倍率换算。
func effectivePublicImagePricing(src *pricevalue.ImagePricing, effective func(int64) int64) *pricevalue.ImagePricing {
	if src == nil {
		return nil
	}
	outTiers := make([]pricevalue.ImagePriceTier, len(src.OutputTiers))
	for i, tier := range src.OutputTiers {
		outTiers[i] = pricevalue.ImagePriceTier{
			MaxPixels:             tier.MaxPixels,
			UnitPriceMicrocredits: effective(tier.UnitPriceMicrocredits),
		}
	}
	return &pricevalue.ImagePricing{
		InputPriceMicrocredits: effective(src.InputPriceMicrocredits),
		FreeInputImages:        src.FreeInputImages,
		OutputTiers:            outTiers,
	}
}

// effectivePublicTokenPriceRules 返回当前启用且按用户分组换算后的分时/阶梯 Token 计价规则副本。
func effectivePublicTokenPriceRules(capability, billingMode string, tier channelsdto.ChannelModelPriceTier, effective func(int64) int64) []pricevalue.TokenPriceRule {
	if !strings.EqualFold(strings.TrimSpace(capability), "text") || !strings.EqualFold(strings.TrimSpace(billingMode), "token") || !tier.TokenPriceRulesEnabled {
		return nil
	}
	rules := make([]pricevalue.TokenPriceRule, 0, len(tier.TokenPriceRules))
	for _, rule := range tier.TokenPriceRules {
		if !rule.Enabled {
			continue
		}
		copied := rule
		copied.Weekdays = append([]int(nil), rule.Weekdays...)
		copied.InputTokenPriceMicrocredits = effective(rule.InputTokenPriceMicrocredits)
		copied.OutputTokenPriceMicrocredits = effective(rule.OutputTokenPriceMicrocredits)
		copied.CachedTokenPriceMicrocredits = effective(rule.CachedTokenPriceMicrocredits)
		copied.CacheWriteTokenPriceMicrocredits = effective(rule.CacheWriteTokenPriceMicrocredits)
		rules = append(rules, copied)
	}
	if len(rules) == 0 {
		return nil
	}
	return rules
}

func (svc Service) publicCatalogTierSelector(tier channelsdto.ChannelModelPriceTier) map[string]string {
	selector := channelsdto.ChannelModelPriceTierSelector(tier)
	if len(selector) == 0 {
		return nil
	}
	out := make(map[string]string, len(selector))
	for key, value := range selector {
		text := strings.TrimSpace(value)
		if text == "" || text == "*" {
			continue
		}
		if key == "vquality" {
			text = billingrules.NormalizeBillingResolution(text)
			if text == "" {
				continue
			}
		}
		out[key] = text
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// publicCatalogTierPriceComplete 校验渠道价档是否配置了当前计费模式所需的正数用户售价，
// 防止未配置完整的价档暴露在用户侧模型目录中。
func publicCatalogTierPriceComplete(capability, billingMode string, tier channelsdto.ChannelModelPriceTier) bool {
	switch strings.ToLower(strings.TrimSpace(billingMode)) {
	case "token":
		if strings.EqualFold(strings.TrimSpace(capability), "video") {
			return tier.OutputTokenPriceMicrocredits > 0
		}
		return tier.InputTokenPriceMicrocredits > 0 || tier.OutputTokenPriceMicrocredits > 0
	case "image_usage":
		if tier.ImagePricing == nil {
			return false
		}
		if tier.ImagePricing.InputPriceMicrocredits > 0 {
			return true
		}
		for _, outTier := range tier.ImagePricing.OutputTiers {
			if outTier.UnitPriceMicrocredits > 0 {
				return true
			}
		}
		return false
	default:
		return tier.UnitPriceMicrocredits > 0
	}
}

// cloneSanitizedPublicWorkflow 委托 channels/service 单一权威脱敏实现，消除重复投影逻辑。
func cloneSanitizedPublicWorkflow(src *channelssvc.WorkflowCapabilityConfig) *channelssvc.WorkflowCapabilityConfig {
	return channelssvc.CloneSanitizedPublicWorkflow(src)
}

// applySanitizedPublicWorkflowToConfigMap 将脱敏后的 Workflow 对象回写到前台返回的 capabilityConfig map 中。
func applySanitizedPublicWorkflowToConfigMap(configMap map[string]any, sanitized *channelssvc.WorkflowCapabilityConfig) map[string]any {
	if sanitized == nil {
		return configMap
	}
	if configMap == nil {
		configMap = map[string]any{}
	}
	raw, err := json.Marshal(sanitized)
	if err != nil {
		return configMap
	}
	var wfMap map[string]any
	if err := json.Unmarshal(raw, &wfMap); err != nil {
		return configMap
	}
	delete(wfMap, "workflowJson")
	delete(wfMap, "workflowGraph")
	configMap["workflow"] = wfMap
	return configMap
}
