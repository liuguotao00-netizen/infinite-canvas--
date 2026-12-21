package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"

	gorm "gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"

	"encoding/json"
	channelsrepository "mfncanvas/internal/modules/channels/repository"

	pricevalue "mfncanvas/internal/shared/pricing"

	"strings"
)

func AdminChannelModelDisplayName(value string) string {
	if strings.TrimSpace(value) == "" {
		return "未分类"
	}
	return strings.TrimSpace(value)
}

// AdminChannelModelListItem 跨渠道模型视图（GET /admin/channels/models；真相源 channel_models 表）。
type AdminChannelModelListItem struct {
	ID                string `json:"id"`
	ChannelID         string `json:"channelId"`
	ModelKey          string `json:"modelKey"`
	DisplayName       string `json:"displayName"`
	Capability        string `json:"capability"`
	Protocol          string `json:"protocol"`
	ProtocolRelease   string `json:"protocolRelease,omitempty"`
	Enabled           bool   `json:"enabled"`
	PriceVersion      int    `json:"priceVersion"`
	CapabilityVersion int    `json:"capabilityVersion"`
	UpdatedAt         string `json:"updatedAt"`
	ChannelName       string `json:"channelName"`
	ChannelEnabled    bool   `json:"channelEnabled"`
	ProviderModelKey  string `json:"providerModelKey,omitempty"`
	PricingEnabled    bool   `json:"pricingEnabled"`
	Icon              string `json:"icon,omitempty"`
}

type BatchChannelModelChanges struct {
	Capability         *string                       `json:"capability,omitempty"`
	Protocol           *string                       `json:"protocol,omitempty"`
	ProtocolRelease    *string                       `json:"protocolRelease,omitempty"`
	DisplayName        *string                       `json:"displayName,omitempty"`
	Description        *string                       `json:"description,omitempty"`
	Enabled            *bool                         `json:"enabled,omitempty"`
	PricingEnabled     *bool                         `json:"pricingEnabled,omitempty"`
	CapabilityTemplate *BatchModelCapabilityTemplate `json:"capabilityTemplate,omitempty"`
	PricingTemplate    *BatchModelPricingTemplate    `json:"pricingTemplate,omitempty"`
}

type BatchChannelModelUpdate struct {
	ModelID           string                   `json:"modelId"`
	PriceVersion      int                      `json:"priceVersion"`
	CapabilityVersion int                      `json:"capabilityVersion"`
	UpdatedAt         string                   `json:"updatedAt"`
	Changes           BatchChannelModelChanges `json:"changes"`
}

// AdminChannelModelsListQuery GET /admin/channels/models 查询参数。
type AdminChannelModelsListQuery struct {
	ChannelID  string
	Capability string
	Keyword    string
	Enabled    *bool
}

// adminChannelModelPriceTier 管理员接口显式投影成本字段（模型层 CostPricing 不对外序列化）。
type adminChannelModelPriceTier struct {
	channelsdto.ChannelModelPriceTier
	CostPricing pricevalue.CreditCostPricing `json:"costPricing,omitempty"`
}

func AdminMapPriceTiers(tiers []channelsdto.ChannelModelPriceTier) []adminChannelModelPriceTier {
	out := make([]adminChannelModelPriceTier, 0, len(tiers))
	for i := range tiers {
		channelsdto.HydrateChannelModelPriceTier(&tiers[i])
		out = append(out, adminChannelModelPriceTier{
			ChannelModelPriceTier: tiers[i],
			CostPricing:           tiers[i].CostPricing,
		})
	}
	return out
}

func ApplyCanonicalPriceTierSelector(item *channelsdto.ChannelModelPriceTier, selector map[string]any) error {
	if item == nil {
		return settingssvc.BadRequest("价格档无效")
	}
	canonical, key, err := pricevalue.CanonicalSKUSelector(selectorStringMapFromAny(selector))
	if err != nil {
		return settingssvc.BadRequest("价格档选择器无法规范化")
	}
	item.Selector = canonical
	item.SelectorKey = key
	item.SelectorJSON = key
	return nil
}

type AdminChannelModelPriceTierInput struct {
	ID                                         string                        `json:"id"`
	Name                                       string                        `json:"name"`
	Selector                                   map[string]string             `json:"selector"`
	ProviderModelKey                           string                        `json:"providerModelKey,omitempty"`
	BillingMode                                string                        `json:"billingMode"`
	UnitPriceMicrocredits                      int64                         `json:"unitPriceMicrocredits"`
	InputTokenPriceMicrocredits                int64                         `json:"inputTokenPriceMicrocredits"`
	OutputTokenPriceMicrocredits               int64                         `json:"outputTokenPriceMicrocredits"`
	CachedTokenPriceMicrocredits               int64                         `json:"cachedTokenPriceMicrocredits"`
	CacheWriteTokenPriceMicrocredits           int64                         `json:"cacheWriteTokenPriceMicrocredits"`
	ReferenceVideoUnitPriceMicrocredits        int64                         `json:"referenceVideoUnitPriceMicrocredits"`
	ReferenceVideoOutputTokenPriceMicrocredits int64                         `json:"referenceVideoOutputTokenPriceMicrocredits"`
	TokenPriceRulesEnabled                     bool                          `json:"tokenPriceRulesEnabled"`
	TokenPriceRules                            []pricevalue.TokenPriceRule   `json:"tokenPriceRules"`
	ImagePricing                               *pricevalue.ImagePricing      `json:"imagePricing,omitempty"`
	CostPricing                                *pricevalue.CreditCostPricing `json:"costPricing,omitempty"`
	Enabled                                    bool                          `json:"enabled"`
	PriceConfigured                            bool                          `json:"priceConfigured"`
	SortOrder                                  int                           `json:"sortOrder"`
}

type AdminChannelModelDetail struct {
	ID                    string                        `json:"id"`
	ChannelID             string                        `json:"channelId"`
	ModelKey              string                        `json:"modelKey"`
	DisplayName           string                        `json:"displayName"`
	Description           string                        `json:"description,omitempty"`
	Capability            string                        `json:"capability"`
	Protocol              string                        `json:"protocol"`
	ProtocolRelease       string                        `json:"protocolRelease,omitempty"`
	Enabled               bool                          `json:"enabled"`
	ChannelEnabled        bool                          `json:"channelEnabled"`
	PriceConfigured       bool                          `json:"priceConfigured"`
	PriceCurrency         string                        `json:"priceCurrency"`
	BillingMode           string                        `json:"billingMode"`
	PriceVersion          int64                         `json:"priceVersion"`
	CapabilityVersion     int64                         `json:"capabilityVersion"`
	ProviderModelKey      string                        `json:"providerModelKey,omitempty"`
	ChannelLabel          string                        `json:"channelLabel,omitempty"`
	Icon                  string                        `json:"icon,omitempty"`
	SortOrder             int                           `json:"sortOrder"`
	Tags                  []channelsdto.ChannelModelTag `json:"tags"`
	ReferenceVideoBilling bool                          `json:"referenceVideoBilling"`
	ChannelName           string                        `json:"channelName,omitempty"`
	CapabilityConfig      json.RawMessage               `json:"capabilityConfig,omitempty"`
	PriceTiers            []adminChannelModelPriceTier  `json:"priceTiers"`
}

type AdminChannelModelSaveInput struct {
	ModelKey              string                            `json:"modelKey,omitempty"`
	DisplayName           string                            `json:"displayName"`
	Description           string                            `json:"description"`
	ProviderModelKey      string                            `json:"providerModelKey"`
	ChannelLabel          string                            `json:"channelLabel"`
	Icon                  string                            `json:"icon"`
	SortOrder             int                               `json:"sortOrder"`
	Tags                  []channelsdto.ChannelModelTag     `json:"tags"`
	Capability            string                            `json:"capability"`
	Protocol              string                            `json:"protocol"`
	ProtocolRelease       string                            `json:"protocolRelease"`
	Enabled               bool                              `json:"enabled"`
	ReferenceVideoBilling bool                              `json:"referenceVideoBilling"`
	PriceCurrency         string                            `json:"priceCurrency"`
	BillingMode           string                            `json:"billingMode"`
	CapabilityConfig      json.RawMessage                   `json:"capabilityConfig"`
	PriceTiers            []AdminChannelModelPriceTierInput `json:"priceTiers"`
}

func PrepareWorkflowCapabilityConfigForSave(modelName string, raw json.RawMessage) (json.RawMessage, error) {
	if strings.TrimSpace(modelName) == "" {
		return nil, settingssvc.BadRequest("请填写工作流标识")
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil, settingssvc.BadRequest("请配置工作流合同")
	}
	profile, err := DecodeModelCapabilityConfig(raw)
	if err != nil || profile == nil || profile.Workflow == nil {
		return nil, settingssvc.BadRequest("请配置工作流合同")
	}
	kind := strings.ToLower(strings.TrimSpace(profile.Workflow.Kind))
	if kind != "workflow" && kind != "app" {
		return nil, settingssvc.BadRequest("工作流类型须为 workflow 或 app")
	}
	profile.Workflow.Kind = kind
	if profile.Version <= 0 {
		profile.Version = 1
	}
	var probe any
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, settingssvc.BadRequest("capabilityConfig 须为 JSON 对象")
	}
	if probe == nil || (func() bool { _, ok := probe.(map[string]any); return !ok })() {
		return nil, settingssvc.BadRequest("capabilityConfig 须为 JSON 对象")
	}
	out, err := json.Marshal(profile)
	if err != nil {
		return nil, settingssvc.BadRequest("capabilityConfig 无法解析")
	}
	return out, nil
}

func AdminFirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func SupportsTokenBilling(capability, protocol string) bool {
	capability = strings.ToLower(strings.TrimSpace(capability))
	protocol = strings.TrimSpace(protocol)
	if capability == "text" || capability == "video" {
		return true
	}
	if capability == "audio" {
		return protocol == string(channelsdto.ChannelInterfaceEvoLinkQwenAudioTTS)
	}
	return false
}

func ChannelModelPricingEnabled(store *gorm.DB, row channelsdto.ChannelModel) bool {
	ok, err := channelsrepository.NewStore(store).ChannelPriceConfigured(row.ChannelID, row.ModelKey)
	if err != nil {
		return row.PriceConfigured
	}
	return ok
}
