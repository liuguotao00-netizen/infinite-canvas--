package service

import (
	"fmt"
	"strconv"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// ChannelSelectionDecision 是系统渠道/逻辑模型选模后的类型化决策，供生成与工作流复用价档、协议与渠道路由。
type ChannelSelectionDecision struct {
	Input             map[string]any
	ChannelID         string
	ModelKey          string
	PriceTierID       string
	Protocol          string
	ProtocolRelease   string
	ProviderModelKey  string
	PriceVersion      int64
	CapabilityVersion int64
	Routed            *RoutedModel
}

// ChannelSelectionDecisionFromInput 从准入后的任务输入提取类型化选模决策，不丢 priceTierId / 协议 / 逻辑模型路由。
func ChannelSelectionDecisionFromInput(input map[string]any, routed *RoutedModel) ChannelSelectionDecision {
	decision := ChannelSelectionDecision{Input: input, Routed: routed}
	config, _ := input["config"].(map[string]any)
	decision.ChannelID = selectionConfigString(config, "channelId")
	decision.ModelKey = strings.TrimPrefix(selectionConfigString(config, "model"), "models/")
	decision.PriceTierID = selectionConfigString(config, "priceTierId")
	decision.Protocol = selectionConfigString(config, "interfaceType")
	decision.ProtocolRelease = selectionConfigString(config, "protocolRelease")
	decision.ProviderModelKey = selectionConfigString(config, "providerModelKey")
	decision.PriceVersion = selectionConfigInt64(config, "priceRevision")
	decision.CapabilityVersion = selectionConfigInt64(config, "profileRevision")
	if routed != nil {
		if decision.ChannelID == "" {
			decision.ChannelID = strings.TrimSpace(routed.ChannelModel.ChannelID)
		}
		if decision.ModelKey == "" {
			decision.ModelKey = strings.TrimSpace(routed.ChannelModel.ModelKey)
		}
		if decision.Protocol == "" {
			decision.Protocol = strings.TrimSpace(routed.ChannelModel.Protocol)
		}
		if decision.ProtocolRelease == "" {
			decision.ProtocolRelease = strings.TrimSpace(routed.ChannelModel.ProtocolRelease)
		}
		if routed.PriceTier != nil && decision.PriceTierID == "" {
			decision.PriceTierID = strings.TrimSpace(routed.PriceTier.ID)
		}
	}
	return decision
}

func selectionConfigString(config map[string]any, key string) string {
	if config == nil {
		return ""
	}
	raw, ok := config[key]
	if !ok || raw == nil {
		return ""
	}
	if text, ok := raw.(string); ok {
		return strings.TrimSpace(text)
	}
	text := strings.TrimSpace(fmt.Sprint(raw))
	if text == "<nil>" {
		return ""
	}
	return text
}

func selectionConfigInt64(config map[string]any, key string) int64 {
	text := selectionConfigString(config, key)
	if text == "" {
		return 0
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// ReferenceMediaTransportFromConfig 把渠道存储的媒体传输配置投影为公开决策类型。
func ReferenceMediaTransportFromConfig(raw *mediaconfig.ReferenceMediaTransport) *ReferenceMediaTransport {
	if raw == nil {
		return nil
	}
	return &ReferenceMediaTransport{Image: raw.Image, Audio: raw.Audio, Video: raw.Video}
}

// ChannelRuntimeMediaTransport 读取渠道级参考素材发送方式并返回公开决策类型。
func ChannelRuntimeMediaTransport(store *gorm.DB, channelID string) (*ReferenceMediaTransport, error) {
	raw, err := ChannelMediaTransport(store, channelID)
	if err != nil {
		return nil, err
	}
	return ReferenceMediaTransportFromConfig(raw), nil
}

// LoadChannelModelForGeneration 按 ID 优先、否则按渠道+模型键查找渠道模型，供生成装配复用。
func LoadChannelModelForGeneration(store *gorm.DB, id, channelID, modelKey string) (channelsdto.ChannelModel, bool, error) {
	if strings.TrimSpace(id) != "" {
		loaded, found, err := GetChannelModelByID(store, id)
		if err != nil || found {
			return loaded, found, err
		}
	}
	if strings.TrimSpace(channelID) != "" && strings.TrimSpace(modelKey) != "" {
		return GetChannelModel(store, channelID, modelKey)
	}
	return channelsdto.ChannelModel{}, false, nil
}

// LoadChannelModelPricingSnapshot 读取启用中的渠道模型价档与图片输出上限，供计费目录装配。
func LoadChannelModelPricingSnapshot(store *gorm.DB, channelID, modelKey string) (*pricevalue.ChannelPricing, error) {
	channelID = strings.TrimSpace(channelID)
	modelKey = strings.TrimSpace(modelKey)
	if channelID == "" || modelKey == "" {
		return nil, nil
	}
	row, found, err := GetChannelModel(store, channelID, modelKey)
	if err != nil {
		return nil, err
	}
	if !found || !row.Enabled {
		return nil, nil
	}
	if err := AttachChannelModelPriceTiers(store, &row); err != nil {
		return nil, err
	}
	tiers := make([]pricevalue.ChannelPriceTier, 0, len(row.PriceTiers))
	for i := range row.PriceTiers {
		tier := row.PriceTiers[i]
		channelsdto.HydrateChannelModelPriceTier(&tier)
		tiers = append(tiers, pricevalue.ChannelPriceTier{
			ID: tier.ID, Name: tier.Name, SelectorKey: tier.SelectorKey,
			Selector: channelsdto.ChannelModelPriceTierSelector(tier), BillingMode: tier.BillingMode,
			UnitPriceMicrocredits:                      tier.UnitPriceMicrocredits,
			InputTokenPriceMicrocredits:                tier.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits:               tier.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits:               tier.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits:           tier.CacheWriteTokenPriceMicrocredits,
			ReferenceVideoUnitPriceMicrocredits:        tier.ReferenceVideoUnitPriceMicrocredits,
			ReferenceVideoOutputTokenPriceMicrocredits: tier.ReferenceVideoOutputTokenPriceMicrocredits,
			TokenPriceRulesEnabled:                     tier.TokenPriceRulesEnabled, TokenPriceRules: tier.TokenPriceRules,
			ImagePricing: tier.ImagePricing, CostPricing: tier.CostPricing,
			PriceConfigured: tier.PriceConfigured, Enabled: tier.Enabled, SortOrder: tier.SortOrder,
		})
	}
	maxOutputs := int64(0)
	identity := strings.TrimSpace(row.ProviderModelKey)
	if identity == "" {
		identity = strings.TrimSpace(row.ModelKey)
	}
	capabilityJSON := row.CapabilityConfigJSON
	if strings.TrimSpace(capabilityJSON) == "" && len(row.CapabilityConfig) > 0 {
		capabilityJSON = string(row.CapabilityConfig)
	}
	if profile, resolveErr := ResolveModelCapabilityConfigForProtocol(row.Protocol, row.Capability, []byte(capabilityJSON), identity); resolveErr == nil && profile != nil {
		maxOutputs = int64(ImageMaxOutputs(profile))
	}
	rowChannelID := strings.TrimSpace(row.ChannelID)
	if rowChannelID == "" {
		rowChannelID = channelID
	}
	return &pricevalue.ChannelPricing{
		ChannelID: rowChannelID, ModelKey: modelKey, Capability: strings.TrimSpace(row.Capability),
		BillingMode: row.BillingMode, PriceCurrency: row.PriceCurrency, PriceVersion: row.PriceVersion,
		ReferenceVideoBilling: row.ReferenceVideoBilling, ImageMaxOutputs: maxOutputs, Tiers: tiers,
	}, nil
}
