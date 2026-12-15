package service

import (
	"encoding/json"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/repository"
)

const ModelCatalogSourceSystem = "system"

type ModelCatalogResponse struct {
	Source   string                 `json:"source"`
	Models   []any                  `json:"models"`
	Channels []PublicChannelCatalog `json:"channels"`
}

type PublicChannelCatalog struct {
	ID          string               `json:"id"`
	Name        string               `json:"name"`
	DisplayName string               `json:"displayName"`
	SortOrder   int                  `json:"sortOrder"`
	Models      []PublicChannelModel `json:"models"`
}

type PublicChannelModel struct {
	ID                    string                   `json:"id"`
	ModelKey              string                   `json:"modelKey"`
	ChannelLabel          string                   `json:"channelLabel"`
	Tags                  []model.ChannelModelTag  `json:"tags"`
	Description           string                   `json:"description"`
	DisplayName           string                   `json:"displayName"`
	SortOrder             int                      `json:"sortOrder"`
	Icon                  string                   `json:"icon"`
	Capability            string                   `json:"capability"`
	Protocol              string                   `json:"protocol"`
	CapabilityConfig      map[string]any           `json:"capabilityConfig,omitempty"`
	DefaultOptions        map[string]string        `json:"defaultOptions,omitempty"`
	PriceTiers            []PublicCatalogPriceTier `json:"priceTiers"`
	PricingMode           string                   `json:"pricingMode"`
	DisplayPrice          *int64                   `json:"displayPrice,omitempty"`
	PriceLabel            string                   `json:"priceLabel"`
	Available             bool                     `json:"available"`
	ReferenceVideoBilling bool                     `json:"referenceVideoBilling"`
}

type PublicCatalogPriceTier struct {
	ID                                         string              `json:"id"`
	Selector                                   map[string]string   `json:"selector,omitempty"`
	BillingMode                                string              `json:"billingMode"`
	PriceCurrency                              string              `json:"priceCurrency"`
	UnitPriceMicrocredits                      int64               `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64               `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64               `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64               `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64               `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64               `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64               `json:"referenceVideoOutputTokenPriceMicrocredits"`
	ImagePricing                               *model.ImagePricing `json:"imagePricing,omitempty"`
}

type ModelCatalogIntent struct {
	Capability string `json:"capability"`
}

func ModelCatalogForUser(actor model.AuthUser, intent *ModelCatalogIntent) (*ModelCatalogResponse, error) {
	user, ok, err := repository.GetUserByID(actor.ID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, BadAuthRequest("用户不存在")
	}
	isAdmin := actor.Role == model.UserRoleAdmin
	channels, err := LoadSystemChannels()
	if err != nil {
		return nil, err
	}
	response := &ModelCatalogResponse{
		Source: ModelCatalogSourceSystem, Models: []any{}, Channels: []PublicChannelCatalog{},
	}
	wantCapability := ""
	if intent != nil {
		wantCapability = strings.ToLower(strings.TrimSpace(intent.Capability))
	}
	for _, channel := range channels {
		if !channel.Enabled {
			continue
		}
		if err := RequireUserChannelAccess(user, channel.ID, isAdmin); err != nil {
			continue
		}
		rows, err := repository.ListChannelModelsByChannelID(channel.ID)
		if err != nil {
			return nil, err
		}
		publicModels := make([]PublicChannelModel, 0, len(rows))
		for _, row := range rows {
			if !row.Enabled {
				continue
			}
			if wantCapability != "" && strings.ToLower(strings.TrimSpace(row.Capability)) != wantCapability {
				continue
			}
			if err := repository.AttachChannelModelPriceTiers(&row); err != nil {
				return nil, err
			}
			item, err := sanitizePublicChannelModel(user.ID, &row)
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
		response.Channels = append(response.Channels, PublicChannelCatalog{
			ID: channel.ID, Name: "", DisplayName: "", SortOrder: channel.SortOrder, Models: publicModels,
		})
	}
	return response, nil
}

func sanitizePublicChannelModel(userID string, cm *model.ChannelModel) (PublicChannelModel, error) {
	if cm == nil {
		return PublicChannelModel{}, BadAuthRequest("渠道模型为空")
	}
	capability := strings.ToLower(strings.TrimSpace(cm.Capability))
	channelProtocol := strings.TrimSpace(cm.Protocol)
	if capability == "" || channelProtocol == "" {
		return PublicChannelModel{}, BadAuthRequest("模型未配置能力或协议")
	}

	var capabilityConfig map[string]any
	if IsWorkflowProviderProtocol(channelProtocol) {
		raw := strings.TrimSpace(cm.CapabilityConfigJSON)
		if raw == "" {
			return PublicChannelModel{}, BadAuthRequest("工作流合同缺失")
		}
		profile, err := generation.DecodeModelCapabilityConfig([]byte(raw))
		if err != nil || profile == nil || profile.Workflow == nil {
			return PublicChannelModel{}, BadAuthRequest("工作流合同无效")
		}
		kind := strings.ToLower(strings.TrimSpace(profile.Workflow.Kind))
		if kind != "workflow" && kind != "app" {
			return PublicChannelModel{}, BadAuthRequest("工作流类型无效")
		}
		if err := json.Unmarshal([]byte(raw), &capabilityConfig); err != nil {
			return PublicChannelModel{}, BadAuthRequest("工作流合同无效")
		}
	} else if capability != "audio" {
		raw := strings.TrimSpace(cm.CapabilityConfigJSON)
		if raw == "" {
			return PublicChannelModel{}, BadAuthRequest("能力合同缺失")
		}
		profile, err := generation.DecodeModelCapabilityConfig([]byte(raw))
		if err != nil || profile == nil {
			return PublicChannelModel{}, BadAuthRequest("能力合同无效")
		}
		switch capability {
		case "text":
			if profile.Text == nil {
				return PublicChannelModel{}, BadAuthRequest("文本能力合同缺失")
			}
		case "image":
			if profile.Image == nil {
				return PublicChannelModel{}, BadAuthRequest("图片能力合同缺失")
			}
		case "video":
			if profile.Video == nil {
				return PublicChannelModel{}, BadAuthRequest("视频能力合同缺失")
			}
		default:
			return PublicChannelModel{}, BadAuthRequest("不支持的渠道模型能力：" + capability)
		}
		if err := json.Unmarshal([]byte(raw), &capabilityConfig); err != nil {
			return PublicChannelModel{}, BadAuthRequest("能力合同无效")
		}
	}

	var imagePriceParameters []protocol.ImageParameter
	if capability == "image" {
		if raw := strings.TrimSpace(cm.CapabilityConfigJSON); raw != "" {
			if profile, err := generation.DecodeModelCapabilityConfig([]byte(raw)); err == nil && profile != nil && profile.Image != nil && profile.Image.Parameters != nil {
				imagePriceParameters = generationImageParametersToProtocol(profile.Image.Parameters)
			}
		}
	}

	currency := adminFirstNonEmpty(cm.PriceCurrency, "credits")
	referenceVideoBilling := capability == "video" && cm.ReferenceVideoBilling
	pricing, pricingErr := loadGroupPricing(userID, currency, cm.ModelKey)
	policy, policyErr := repository.GetCreditPolicy()
	policyBPS := int64(10_000)
	if policyErr == nil {
		policyBPS = policy.DefaultMultiplierBPS
		if v := policy.ModelMultiplierBPS[cm.ModelKey]; v > 0 {
			policyBPS = v
		}
	}
	multiplier := int64(10_000)
	if pricingErr == nil {
		multiplier = combineMultiplierBPS(policyBPS, pricing.MultiplierBPS, 10_000)
	}
	effective := func(raw int64) int64 {
		if pricingErr != nil || raw <= 0 {
			return raw
		}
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
	publicTiers := make([]PublicCatalogPriceTier, 0, len(cm.PriceTiers))
	for i := range cm.PriceTiers {
		tier := cm.PriceTiers[i]
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		if tier.UnitPriceMicrocredits < 0 || tier.InputTokenPriceMicrocredits < 0 || tier.OutputTokenPriceMicrocredits < 0 {
			continue
		}
		model.HydrateChannelModelPriceTier(&tier)
		selector := publicCatalogTierSelector(tier)
		if imagePriceParameters != nil {
			if validateImageParameterPriceSelector(imagePriceParameters, selector) != nil {
				continue
			}
		}
		publicTier := PublicCatalogPriceTier{
			ID: tier.ID, Selector: selector, BillingMode: adminFirstNonEmpty(tier.BillingMode, cm.BillingMode),
			PriceCurrency: model.PriceCurrencyCredits, UnitPriceMicrocredits: effective(tier.UnitPriceMicrocredits),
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
	return PublicChannelModel{
		ID: cm.ID, ModelKey: cm.ModelKey,
		ChannelLabel: adminFirstNonEmpty(cm.ChannelLabel, cm.ModelKey),
		Tags:         cm.Tags, Description: cm.Description,
		DisplayName: adminFirstNonEmpty(cm.DisplayName, cm.ModelKey), SortOrder: cm.SortOrder, Icon: cm.Icon,
		Capability: capability, Protocol: channelProtocol, CapabilityConfig: capabilityConfig,
		DefaultOptions: catalogDefaultOptions(capability, capabilityConfig),
		PriceTiers:     publicTiers, PricingMode: pricingMode, DisplayPrice: displayPrice, PriceLabel: priceLabel,
		Available: len(publicTiers) > 0, ReferenceVideoBilling: referenceVideoBilling,
	}, nil
}

func catalogDefaultOptions(capability string, capabilityConfig map[string]any) map[string]string {
	if capabilityConfig == nil {
		return nil
	}
	out := map[string]string{}
	put := func(key string, value any) {
		text := strings.TrimSpace(stringifyCatalogValue(value))
		if text != "" {
			out[key] = text
		}
	}
	switch capability {
	case "video":
		video, _ := capabilityConfig["video"].(map[string]any)
		if video == nil {
			return nil
		}
		put("size", video["defaultRatio"])
		put("vquality", video["defaultResolution"])
		put("operation", video["defaultOperation"])
		if duration, ok := video["duration"].(map[string]any); ok {
			put("videoSeconds", duration["default"])
		}
		if audio, ok := video["generateAudio"].(map[string]any); ok {
			if supported, _ := audio["supported"].(bool); supported {
				if def, ok := audio["default"].(bool); ok {
					if def {
						out["videoGenerateAudio"] = "true"
					} else {
						out["videoGenerateAudio"] = "false"
					}
				}
			}
		}
	case "image":
		image, _ := capabilityConfig["image"].(map[string]any)
		if image == nil {
			return nil
		}
		if size, ok := image["size"].(map[string]any); ok {
			put("size", size["default"])
		}
		if quality, ok := image["quality"].(map[string]any); ok {
			put("quality", quality["default"])
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func publicCatalogTierSelector(tier model.ChannelModelPriceTier) map[string]string {
	selector := model.ChannelModelPriceTierSelector(tier)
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
			text = normalizeBillingResolution(text)
		}
		out[key] = text
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func stringifyCatalogValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strings.TrimRight(strings.TrimRight(jsonNumber(typed), "0"), ".")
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

func jsonNumber(value float64) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
