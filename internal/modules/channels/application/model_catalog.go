package application

import (
	"encoding/json"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/shared/protocol"
)

// ModelCatalogForUser 返回当前登录用户可见的系统渠道模型目录（含按分组换算后的价格档）。
func (svc Service) ModelCatalogForUser(actor Actor, intent *channelssvc.ModelCatalogIntent) (*channelssvc.ModelCatalogResponse, error) {
	store := svc.store
	access, err := svc.userGroupAccess(actor.ID)
	if err != nil {
		return nil, settingsservice.BadRequest("用户不存在")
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
	return response, nil
}

func (svc Service) sanitizePublicChannelModel(userID string, cm *channelsdto.ChannelModel) (channelssvc.PublicChannelModel, error) {
	if cm == nil {
		return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("渠道模型为空")
	}
	capability := strings.ToLower(strings.TrimSpace(cm.Capability))
	channelProtocol := strings.TrimSpace(cm.Protocol)
	if capability == "" || channelProtocol == "" {
		return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("模型未配置能力或协议")
	}

	var capabilityConfig map[string]any
	if channelsdto.IsWorkflowProviderProtocol(channelProtocol) {
		raw := strings.TrimSpace(cm.CapabilityConfigJSON)
		if raw == "" {
			return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("工作流合同缺失")
		}
		profile, err := channelssvc.DecodeModelCapabilityConfig([]byte(raw))
		if err != nil || profile == nil || profile.Workflow == nil {
			return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("工作流合同无效")
		}
		kind := strings.ToLower(strings.TrimSpace(profile.Workflow.Kind))
		if kind != "workflow" && kind != "app" {
			return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("工作流类型无效")
		}
		if err := json.Unmarshal([]byte(raw), &capabilityConfig); err != nil {
			return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("工作流合同无效")
		}
	} else if capability != "audio" {
		raw := strings.TrimSpace(cm.CapabilityConfigJSON)
		if raw == "" {
			return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("能力合同缺失")
		}
		profile, err := channelssvc.DecodeModelCapabilityConfig([]byte(raw))
		if err != nil || profile == nil {
			return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("能力合同无效")
		}
		switch capability {
		case "text":
			if profile.Text == nil {
				return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("文本能力合同缺失")
			}
		case "image":
			if profile.Image == nil {
				return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("图片能力合同缺失")
			}
		case "video":
			if profile.Video == nil {
				return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("视频能力合同缺失")
			}
		default:
			return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("不支持的渠道模型能力：" + capability)
		}
		if err := json.Unmarshal([]byte(raw), &capabilityConfig); err != nil {
			return channelssvc.PublicChannelModel{}, settingsservice.BadRequest("能力合同无效")
		}
	}

	var imagePriceParameters []protocol.ImageParameter
	if capability == "image" {
		if raw := strings.TrimSpace(cm.CapabilityConfigJSON); raw != "" {
			if profile, err := channelssvc.DecodeModelCapabilityConfig([]byte(raw)); err == nil && profile != nil && profile.Image != nil && profile.Image.Parameters != nil {
				imagePriceParameters = channelssvc.GenerationImageParametersToProtocol(profile.Image.Parameters)
			}
		}
	}

	currency := channelssvc.AdminFirstNonEmpty(cm.PriceCurrency, "credits")
	referenceVideoBilling := capability == "video" && cm.ReferenceVideoBilling
	pricing, pricingErr := svc.groupPricing(userID, currency, cm.ModelKey)
	policyBPS := svc.creditPolicyMultiplier(cm.ModelKey)
	multiplier := int64(10_000)
	if pricingErr == nil {
		multiplier = svc.combineMultipliers(policyBPS, pricing.MultiplierBPS)
	}
	effective := func(raw int64) int64 {
		if pricingErr != nil || raw <= 0 {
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
		selector := svc.publicCatalogTierSelector(tier)
		if imagePriceParameters != nil {
			if channelssvc.ValidateImageParameterPriceSelector(imagePriceParameters, selector) != nil {
				continue
			}
		}
		publicTier := channelssvc.PublicCatalogPriceTier{
			ID: tier.ID, Selector: selector, BillingMode: channelssvc.AdminFirstNonEmpty(tier.BillingMode, cm.BillingMode),
			PriceCurrency: "credits", UnitPriceMicrocredits: effective(tier.UnitPriceMicrocredits),
			InputTokenPriceMicrocredits: effective(tier.InputTokenPriceMicrocredits), OutputTokenPriceMicrocredits: effective(tier.OutputTokenPriceMicrocredits),
			CachedTokenPriceMicrocredits: effective(tier.CachedTokenPriceMicrocredits), CacheWriteTokenPriceMicrocredits: effective(tier.CacheWriteTokenPriceMicrocredits),
			ImagePricing: tier.ImagePricing,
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
	return channelssvc.PublicChannelModel{
		ID: cm.ID, ModelKey: cm.ModelKey,
		ChannelLabel: channelssvc.AdminFirstNonEmpty(cm.ChannelLabel, cm.ModelKey),
		Tags:         cm.Tags, Description: cm.Description,
		DisplayName: channelssvc.AdminFirstNonEmpty(cm.DisplayName, cm.ModelKey), SortOrder: cm.SortOrder, Icon: cm.Icon,
		Capability: capability, Protocol: channelProtocol, CapabilityConfig: capabilityConfig,
		DefaultOptions: channelssvc.CatalogDefaultOptions(capability, capabilityConfig),
		PriceTiers:     publicTiers, PricingMode: pricingMode, DisplayPrice: displayPrice, PriceLabel: priceLabel,
		Available: len(publicTiers) > 0, ReferenceVideoBilling: referenceVideoBilling,
	}, nil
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
			text = svc.normalizeResolution(text)
		}
		out[key] = text
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
