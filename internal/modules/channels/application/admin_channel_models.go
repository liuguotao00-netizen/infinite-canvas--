package application

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
	"mfncanvas/internal/shared/protocol"
)

const (
	billingModePerSecond    = "per_second"
	billingModeToken        = "token"
	billingModeFixedRequest = "fixed_request"
)

// AdminAllChannelModels 返回跨渠道模型视图（GET /admin/channels/models；真相源 channel_models 表）。
func (svc Service) AdminAllChannelModels(actor Actor, query channelssvc.AdminChannelModelsListQuery) ([]channelssvc.AdminChannelModelListItem, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channels, err := channelssvc.LoadSystemChannels(store)
	if err != nil {
		return nil, err
	}
	channelByID := map[string]channelsdto.ModelChannel{}
	for _, ch := range channels {
		channelByID[ch.ID] = ch
	}
	rows, err := channelsrepository.NewStore(store).ListChannelModels(channelsrepository.ChannelModelListFilter{
		ChannelID:  strings.TrimSpace(query.ChannelID),
		Capability: strings.TrimSpace(query.Capability),
		Enabled:    query.Enabled,
	})
	if err != nil {
		return nil, err
	}
	unconfiguredIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if !row.PriceConfigured && strings.TrimSpace(row.ID) != "" {
			unconfiguredIDs = append(unconfiguredIDs, row.ID)
		}
	}
	tierConfiguredIDs, err := channelsrepository.NewStore(store).ListPriceConfiguredChannelModelIDs(unconfiguredIDs)
	if err != nil {
		return nil, err
	}
	keyword := strings.ToLower(strings.TrimSpace(query.Keyword))
	out := make([]channelssvc.AdminChannelModelListItem, 0, len(rows))
	for _, row := range rows {
		ch := channelByID[row.ChannelID]
		channelName := ch.Name
		if keyword != "" {
			haystack := strings.ToLower(strings.TrimSpace(row.ModelKey + " " + channelssvc.AdminChannelModelDisplayName(row.DisplayName) + " " + channelName))
			if !strings.Contains(haystack, keyword) {
				continue
			}
		}
		out = append(out, channelssvc.AdminChannelModelListItem{
			ID:                row.ID,
			ChannelID:         row.ChannelID,
			ModelKey:          row.ModelKey,
			DisplayName:       channelssvc.AdminChannelModelDisplayName(row.DisplayName),
			Capability:        row.Capability,
			Protocol:          row.Protocol,
			ProtocolRelease:   row.ProtocolRelease,
			Enabled:           row.Enabled,
			PriceVersion:      int(row.PriceVersion),
			CapabilityVersion: int(row.CapabilityVersion),
			UpdatedAt:         row.UpdatedAt.UTC().Format(time.RFC3339Nano),
			ChannelName:       channelName,
			ChannelEnabled:    ch.Enabled,
			ProviderModelKey:  channelssvc.AdminFirstNonEmpty(row.ProviderModelKey, row.ModelKey),
			PricingEnabled:    row.PriceConfigured || tierConfiguredIDs[row.ID],
			Icon:              strings.TrimSpace(row.Icon),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ChannelName != out[j].ChannelName {
			return out[i].ChannelName < out[j].ChannelName
		}
		return out[i].ModelKey < out[j].ModelKey
	})
	return out, nil
}

// AdminGetChannelModel 返回单个渠道模型完整管理视图。
func (svc Service) AdminGetChannelModel(actor Actor, id string) (channelssvc.AdminChannelModelDetail, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	row, found, err := channelsrepository.NewStore(store).GetChannelModelByID(strings.TrimSpace(id))
	if err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	if !found {
		return channelssvc.AdminChannelModelDetail{}, kernel.BadRequest("渠道模型不存在")
	}
	if err := channelsrepository.NewStore(store).AttachChannelModelPriceTiers(&row); err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	channels, _ := channelssvc.LoadSystemChannels(store)
	channelName := ""
	channelEnabled := false
	for _, ch := range channels {
		if ch.ID == row.ChannelID {
			channelName = ch.Name
			channelEnabled = ch.Enabled
			break
		}
	}
	return channelssvc.AdminChannelModelDetail{
		ID: row.ID, ChannelID: row.ChannelID, ModelKey: row.ModelKey,
		DisplayName: channelssvc.AdminChannelModelDisplayName(row.DisplayName), Description: row.Description,
		Capability: row.Capability, Protocol: row.Protocol, ProtocolRelease: row.ProtocolRelease,
		Enabled: row.Enabled, ChannelEnabled: channelEnabled,
		PriceConfigured: row.PriceConfigured, PriceCurrency: channelssvc.AdminFirstNonEmpty(row.PriceCurrency, "credits"),
		BillingMode: row.BillingMode, PriceVersion: row.PriceVersion, CapabilityVersion: row.CapabilityVersion,
		ProviderModelKey: channelssvc.AdminFirstNonEmpty(row.ProviderModelKey, row.ModelKey),
		ChannelLabel:     row.ChannelLabel, Icon: row.Icon, SortOrder: row.SortOrder, Tags: row.Tags,
		ReferenceVideoBilling: row.ReferenceVideoBilling,
		ChannelName:           channelName, CapabilityConfig: row.CapabilityConfig, PriceTiers: channelssvc.AdminMapPriceTiers(row.PriceTiers),
	}, nil
}

// AdminSetChannelModelEnabled 启用/停用渠道模型；启用前校验协议、价档与能力合同完整性。
func (svc Service) AdminSetChannelModelEnabled(actor Actor, id string, enabled bool) (channelssvc.AdminChannelModelDetail, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	row, found, err := channelsrepository.NewStore(store).GetChannelModelByID(strings.TrimSpace(id))
	if err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	if !found {
		return channelssvc.AdminChannelModelDetail{}, kernel.BadRequest("渠道模型不存在")
	}
	if enabled {
		if err := assertChannelModelReadyToEnable(store, row); err != nil {
			return channelssvc.AdminChannelModelDetail{}, err
		}
	}
	err = svc.mutateCatalog(actor, "channel_model.set_enabled", "channel_model", row.ID, "启用/停用渠道模型", map[string]any{"channelId": row.ChannelID, "enabled": enabled}, func(tx *gorm.DB) error {
		updated, ok, err := channelsrepository.NewStore(tx).SetChannelModelEnabled(id, enabled)
		if err != nil {
			return err
		}
		if !ok {
			return kernel.BadRequest("渠道模型不存在")
		}
		row = updated
		return channelssvc.RefreshChannelModelsCache(tx, row.ChannelID)
	})
	if err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	return svc.AdminGetChannelModel(actor, row.ID)
}

func assertChannelModelReadyToEnable(store *gorm.DB, row channelsdto.ChannelModel) error {
	if strings.TrimSpace(row.Protocol) == "" || strings.TrimSpace(row.Capability) == "" {
		return kernel.BadRequest("模型尚未配置能力与请求协议，请先编辑模型")
	}
	ready := row.PriceConfigured
	if !ready {
		if err := channelsrepository.NewStore(store).AttachChannelModelPriceTiers(&row); err != nil {
			return err
		}
		for _, tier := range row.PriceTiers {
			if !tier.Enabled {
				continue
			}
			if tier.PriceConfigured || channelssvc.CostPricingReady(row.Capability, tier.BillingMode, tier.CostPricing) {
				ready = true
				break
			}
		}
	}
	if !ready {
		return kernel.BadRequest("启用前请先配置至少一个有效价档或成本价档")
	}
	capability := strings.ToLower(strings.TrimSpace(row.Capability))
	if channelsdto.IsWorkflowProviderProtocol(row.Protocol) {
		if strings.TrimSpace(row.CapabilityConfigJSON) == "" {
			return kernel.BadRequest("启用前请先配置工作流合同")
		}
	} else if capability != "audio" && strings.TrimSpace(row.CapabilityConfigJSON) == "" {
		return kernel.BadRequest("启用前请先配置能力合同")
	}
	return nil
}

func validateAdminChannelModelTierPricing(capability, protocolID, billingMode string, tier channelssvc.AdminChannelModelPriceTierInput) error {
	capability = strings.ToLower(strings.TrimSpace(capability))
	billingMode = strings.TrimSpace(billingMode)
	if billingMode == billingModePerSecond && capability != "video" && capability != "audio" {
		return kernel.BadRequest("只有视频或音频模型可以按秒计费")
	}
	if billingMode == billingModeToken && !channelssvc.SupportsTokenBilling(capability, protocolID) {
		return kernel.BadRequest("Token 计费仅支持文本、视频和 EvoLink Qwen TTS 音频模型")
	}
	if tier.UnitPriceMicrocredits < 0 || tier.InputTokenPriceMicrocredits < 0 || tier.OutputTokenPriceMicrocredits < 0 ||
		tier.CachedTokenPriceMicrocredits < 0 || tier.CacheWriteTokenPriceMicrocredits < 0 ||
		tier.ReferenceVideoUnitPriceMicrocredits < 0 || tier.ReferenceVideoOutputTokenPriceMicrocredits < 0 {
		return kernel.BadRequest("模型积分价格不能小于 0")
	}
	for _, price := range []int64{
		tier.UnitPriceMicrocredits, tier.InputTokenPriceMicrocredits, tier.OutputTokenPriceMicrocredits,
		tier.CachedTokenPriceMicrocredits, tier.CacheWriteTokenPriceMicrocredits,
		tier.ReferenceVideoUnitPriceMicrocredits, tier.ReferenceVideoOutputTokenPriceMicrocredits,
	} {
		if price > pricevalue.MaxUnitPriceMicrocredits {
			return kernel.BadRequest("模型积分单价超出允许上限")
		}
	}
	if billingMode == billingModeToken && capability == "video" {
		if tier.InputTokenPriceMicrocredits != 0 || tier.CachedTokenPriceMicrocredits != 0 || tier.CacheWriteTokenPriceMicrocredits != 0 {
			return kernel.BadRequest("视频 Token 计费仅配置输出/生成 Token 单价，输入与缓存单价必须为 0")
		}
	}
	if capability != "video" && (tier.ReferenceVideoUnitPriceMicrocredits != 0 || tier.ReferenceVideoOutputTokenPriceMicrocredits != 0) {
		return kernel.BadRequest("只有视频模型可以配置带参考视频的价格")
	}
	if tier.CostPricing != nil && capability != "video" &&
		(tier.CostPricing.ReferenceVideoUnitPriceMicrocredits != 0 || tier.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits != 0) {
		return kernel.BadRequest("只有视频模型可以配置带参考视频的成本价")
	}
	if tier.CostPricing != nil && tier.CostPricing.Configured {
		if err := channelssvc.ValidateCostPricing(capability, billingMode, *tier.CostPricing, false); err != nil {
			return kernel.BadRequest(err.Error())
		}
	}
	if tier.TokenPriceRulesEnabled || len(tier.TokenPriceRules) > 0 {
		if capability != "text" || billingMode != billingModeToken {
			return kernel.BadRequest("分时 Token 规则仅适用于文本模型的 Token 计费档")
		}
		if err := pricevalue.ValidateTokenPriceRules(tier.TokenPriceRules); err != nil {
			return kernel.BadRequest(err.Error())
		}
	}
	return nil
}

func validateReferenceVideoTierPrices(enabled bool, tiers []channelsdto.ChannelModelPriceTier) error {
	if !enabled {
		return nil
	}
	for _, tier := range tiers {
		if !tier.Enabled || !tier.PriceConfigured {
			continue
		}
		if tier.BillingMode == billingModePerSecond && tier.UnitPriceMicrocredits > 0 && tier.ReferenceVideoUnitPriceMicrocredits == 0 {
			return kernel.BadRequest("已开启参考视频计费，请为按秒价格档配置带参考视频的每秒价格")
		}
		if tier.BillingMode == billingModeToken && tier.OutputTokenPriceMicrocredits > 0 && tier.ReferenceVideoOutputTokenPriceMicrocredits == 0 {
			return kernel.BadRequest("已开启参考视频计费，请为 Token 价格档配置带参考视频的 Token 价格")
		}
		cost := tier.CostPricing
		if !cost.Configured {
			continue
		}
		if tier.BillingMode == billingModePerSecond && cost.UnitPriceMicrocredits > 0 && cost.ReferenceVideoUnitPriceMicrocredits == 0 {
			return kernel.BadRequest("已开启参考视频计费，请为按秒价格档配置带参考视频的每秒成本价")
		}
		if tier.BillingMode == billingModeToken && cost.OutputTokenPriceMicrocredits > 0 && cost.ReferenceVideoOutputTokenPriceMicrocredits == 0 {
			return kernel.BadRequest("已开启参考视频计费，请为 Token 价格档配置带参考视频的 Token 成本价")
		}
	}
	return nil
}

// normalizePriceTierSelectorJSON 保存前规范化选择器：只保留规范键，分辨率 canon，非法对象直接拒绝。
func normalizePriceTierSelectorJSON(capability string, raw json.RawMessage, selectorJSON string) (string, map[string]any, error) {
	text := strings.TrimSpace(selectorJSON)
	if text == "" || text == "{}" {
		return "", map[string]any{}, nil
	}
	var selector map[string]any
	if err := json.Unmarshal([]byte(text), &selector); err != nil {
		return "", nil, kernel.BadRequest("价格档选择器 JSON 无法解析")
	}
	if selector == nil {
		return "", nil, kernel.BadRequest("价格档选择器须为 JSON 对象")
	}
	normalized := map[string]any{}
	for key, value := range selector {
		key = strings.TrimSpace(key)
		valueText := strings.TrimSpace(fmt.Sprint(value))
		if key == "" || valueText == "" || valueText == "*" || valueText == "<nil>" {
			continue
		}
		if key == "vquality" {
			if canonical := billingrules.NormalizeBillingResolution(valueText); canonical != "" {
				valueText = canonical
			} else {
				valueText = strings.ToLower(strings.TrimSpace(valueText))
			}
		}
		normalized[key] = valueText
	}
	if err := validatePriceTierSelector(capability, raw, normalized); err != nil {
		return "", nil, err
	}
	if len(normalized) == 0 {
		return "", map[string]any{}, nil
	}
	out, err := json.Marshal(normalized)
	if err != nil {
		return "", nil, kernel.BadRequest("价格档选择器无法序列化")
	}
	return string(out), normalized, nil
}

func validatePriceTierSelector(capability string, raw json.RawMessage, selector map[string]any) error {
	if len(selector) == 0 {
		return nil
	}
	profile, err := channelssvc.DecodeModelCapabilityConfig(raw)
	if err != nil || profile == nil {
		return kernel.BadRequest("价格档选择器依赖的能力合同无效")
	}
	specific := func(value any) (string, bool) {
		text := strings.TrimSpace(fmt.Sprint(value))
		if text == "" || text == "*" || text == "<nil>" {
			return "", false
		}
		return text, true
	}
	switch capability {
	case "video":
		if profile.Video == nil {
			return kernel.BadRequest("视频价格档选择器缺少视频能力合同")
		}
		for key := range selector {
			if !channelssvc.IsVideoPriceSelectorKey(key) {
				return kernel.BadRequest("价格档条件键 " + key + " 不受支持（视频仅允许 vquality/size/operation/videoGenerateAudio/videoSeconds/imageCount/fpsBand）")
			}
		}
		if text, ok := specific(selector["vquality"]); ok {
			if canonical := billingrules.NormalizeBillingResolution(text); canonical != "" {
				text = canonical
			} else {
				text = strings.ToLower(strings.TrimSpace(text))
			}
			selector["vquality"] = text
			if len(profile.Video.Resolutions) > 0 && channelssvc.MatchVideoResolution(profile.Video, text) == "" {
				return kernel.BadRequest("价格档分辨率 " + text + " 不在当前视频能力的分辨率列表中")
			}
		}
		if text, ok := specific(selector["fpsBand"]); ok && text != "le30" && text != "le60" && text != "le120" {
			return kernel.BadRequest("价格档 fpsBand 仅支持 le30/le60/le120")
		}
		operation, hasOperation := specific(selector["operation"])
		if hasOperation && len(profile.Video.Operations) > 0 && !channelssvc.ContainsString(profile.Video.Operations, operation) {
			return kernel.BadRequest("价格档生成方式 " + operation + " 不在当前视频能力中")
		}
		if text, ok := specific(selector["size"]); ok {
			ratios := profile.Video.Ratios
			if hasOperation && profile.Video.ModeLimits != nil {
				if mode, ok := profile.Video.ModeLimits[operation]; ok && len(mode.Ratios) > 0 {
					ratios = mode.Ratios
				}
			}
			if len(ratios) > 0 && !channelssvc.ContainsString(ratios, text) {
				return kernel.BadRequest("价格档画幅 " + text + " 不在当前视频能力中")
			}
		}
		if text, ok := specific(selector["videoGenerateAudio"]); ok && text != "true" && text != "false" {
			return kernel.BadRequest("价格档 videoGenerateAudio 仅支持 true/false")
		}
	case "image":
		if profile.Image == nil {
			return kernel.BadRequest("图片价格档选择器缺少图片能力合同")
		}
		if len(profile.Image.Parameters) > 0 {
			byName := map[string]channelssvc.ImageProtocolParameter{}
			for _, param := range profile.Image.Parameters {
				if param.Enabled != nil && !*param.Enabled {
					continue
				}
				if strings.TrimSpace(param.Name) != "" {
					byName[param.Name] = param
				}
			}
			for key, value := range selector {
				text, ok := specific(value)
				if !ok {
					continue
				}
				if key == "operation" {
					if text != "text_to_image" && text != "image_to_image" {
						return kernel.BadRequest("图片价格档 operation 仅支持 text_to_image 或 image_to_image")
					}
					continue
				}
				param, allowed := byName[key]
				if !allowed || !param.Pricing {
					return kernel.BadRequest("价格档条件 " + key + " 不受当前图片参数支持")
				}
				wire := protocol.ImageParameter{Type: param.Type, Values: param.Values, Min: param.Min, Max: param.Max, Step: param.Step, MaxLength: param.MaxLength}
				if wire.Type == "" {
					wire.Type = "string"
				}
				if !wire.Accepts(channelssvc.PriceSelectorTypedValue(wire.Type, text, value)) {
					return kernel.BadRequest("价格档条件 " + key + "=" + text + " 不受当前参数取值支持")
				}
			}
			return nil
		}
		for key := range selector {
			if !channelssvc.IsImageLeafPriceSelectorKey(key) {
				return kernel.BadRequest("价格档条件键 " + key + " 不受支持（图片仅允许 size/quality/imageResolution/operation）")
			}
		}
		if text, ok := specific(selector["operation"]); ok && text != "text_to_image" && text != "image_to_image" {
			return kernel.BadRequest("图片价格档 operation 仅支持 text_to_image 或 image_to_image")
		}
		if text, ok := specific(selector["size"]); ok && len(profile.Image.Size.Values) > 0 && !profile.Image.Size.AllowCustom && !channelssvc.ContainsString(profile.Image.Size.Values, text) {
			return kernel.BadRequest("价格档尺寸 " + text + " 不在当前图片能力中")
		}
		if text, ok := specific(selector["quality"]); ok && profile.Image.Quality.Supported && len(profile.Image.Quality.Values) > 0 && !channelssvc.ContainsString(profile.Image.Quality.Values, text) {
			return kernel.BadRequest("价格档质量 " + text + " 不在当前图片能力中")
		}
		if text, ok := specific(selector["imageResolution"]); ok && profile.Image.Resolution.Supported && len(profile.Image.Resolution.Values) > 0 && !channelssvc.ContainsString(profile.Image.Resolution.Values, text) {
			return kernel.BadRequest("价格档分辨率 " + text + " 不在当前图片能力中")
		}
	case "audio":
		// 音频模型支持按 operation 细分定价（默认通用 / text_to_speech / voice_design / voice_clone）。
		for key := range selector {
			if key != "operation" {
				return kernel.BadRequest("价格档条件键 " + key + " 不受支持（音频仅允许 operation）")
			}
		}
		if text, ok := specific(selector["operation"]); ok {
			switch text {
			case "text_to_speech", "voice_design", "voice_clone":
			default:
				return kernel.BadRequest("音频价格档 operation 仅支持 text_to_speech、voice_design 或 voice_clone")
			}
		}
	case "text":
		for key := range selector {
			return kernel.BadRequest("价格档条件键 " + key + " 不受支持（" + capability + " 价档不使用选择器条件）")
		}
	}
	return nil
}
