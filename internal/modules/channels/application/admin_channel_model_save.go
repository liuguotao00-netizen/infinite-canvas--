package application

import (
	"encoding/json"
	"errors"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	pricevalue "mfncanvas/internal/shared/pricing"
)

// applyAdminChannelModelSave 校验并保存单个渠道模型（含能力合同、协议发行版与价档）。
func (svc Service) applyAdminChannelModelSave(store *gorm.DB, existing *channelsdto.ChannelModel, channel channelsdto.ModelChannel, input channelssvc.AdminChannelModelSaveInput) (channelsdto.ChannelModel, error) {
	var row channelsdto.ChannelModel
	if existing != nil {
		row = *existing
	} else {
		modelKey := strings.TrimSpace(input.ModelKey)
		if modelKey == "" {
			return channelsdto.ChannelModel{}, kernel.BadRequest("请填写模型键")
		}
		row = channelsdto.ChannelModel{
			ChannelID: strings.TrimSpace(channel.ID),
			ModelKey:  modelKey,
		}
	}

	capability := strings.ToLower(strings.TrimSpace(input.Capability))
	if capability == "" {
		return channelsdto.ChannelModel{}, kernel.BadRequest("请选择模型能力")
	}
	protocolID, err := svc.CanonicalizeChannelModelProtocolForSave(input.Protocol, capability)
	if err != nil {
		return channelsdto.ChannelModel{}, err
	}
	if strings.TrimSpace(protocolID) == "" {
		return channelsdto.ChannelModel{}, kernel.BadRequest("请选择有效的模型请求协议")
	}

	providerModelKey := strings.TrimPrefix(strings.TrimSpace(input.ProviderModelKey), "models/")
	if providerModelKey == "" {
		providerModelKey = strings.TrimSpace(row.ModelKey)
	}

	var prepared json.RawMessage
	modelName := channelssvc.AdminFirstNonEmpty(providerModelKey, row.ModelKey)
	if channelsdto.IsWorkflowProviderProtocol(protocolID) {
		prepared, err = channelssvc.PrepareWorkflowCapabilityConfigForSave(modelName, input.CapabilityConfig)
		if err != nil {
			var bad *kernel.AppError
			if errors.As(err, &bad) && bad != nil {
				return channelsdto.ChannelModel{}, bad
			}
			return channelsdto.ChannelModel{}, kernel.BadRequest(err.Error())
		}
	} else if capability == "audio" {
		prepared = nil
	} else {
		if len(strings.TrimSpace(string(input.CapabilityConfig))) == 0 {
			return channelsdto.ChannelModel{}, kernel.BadRequest("请配置能力合同")
		}
		prepared, err = svc.prepareCapabilityConfigForSave(capability, protocolID, row.ModelKey, input.CapabilityConfig)
		if err != nil {
			return channelsdto.ChannelModel{}, kernel.BadRequest("capabilityConfig 无法解析")
		}
		prepared, err = svc.normalizeCapabilityConfigForSave(capability, protocolID, modelName, prepared)
		if err != nil {
			var bad *kernel.AppError
			if errors.As(err, &bad) && bad != nil {
				return channelsdto.ChannelModel{}, bad
			}
			return channelsdto.ChannelModel{}, kernel.BadRequest(err.Error())
		}
		var probe any
		if err := json.Unmarshal(prepared, &probe); err != nil {
			return channelsdto.ChannelModel{}, kernel.BadRequest("capabilityConfig 须为 JSON 对象")
		}
		if probe == nil || (func() bool { _, ok := probe.(map[string]any); return !ok })() {
			return channelsdto.ChannelModel{}, kernel.BadRequest("capabilityConfig 须为 JSON 对象")
		}
	}

	channelssvc.CascadeProviderModelKeyOnTiers(existing, &input)

	selectors := make([]map[string]any, 0, len(input.PriceTiers))
	for _, tier := range input.PriceTiers {
		selectorJSON := ""
		if len(tier.Selector) > 0 {
			encoded, err := json.Marshal(tier.Selector)
			if err != nil {
				return channelsdto.ChannelModel{}, kernel.BadRequest("价格档选择器无法序列化")
			}
			selectorJSON = string(encoded)
		}
		_, parsed, err := normalizePriceTierSelectorJSON(capability, prepared, selectorJSON)
		if err != nil {
			return channelsdto.ChannelModel{}, err
		}
		selectors = append(selectors, parsed)
	}
	if err := channelssvc.ValidatePriceTierSelectorOverlap(selectors); err != nil {
		return channelsdto.ChannelModel{}, err
	}

	refVideoBilling := capability == "video" && input.ReferenceVideoBilling
	row.ReferenceVideoBilling = refVideoBilling
	if capability != "video" {
		row.ReferenceVideoBilling = false
	}

	priceConfigured := false
	costConfigured := false
	seenSelectorKeys := make(map[string]bool, len(input.PriceTiers))
	row.PriceTiers = make([]channelsdto.ChannelModelPriceTier, 0, len(input.PriceTiers))
	for i, tier := range input.PriceTiers {
		billingMode := channelssvc.AdminFirstNonEmpty(tier.BillingMode, strings.TrimSpace(input.BillingMode))
		if err := validateAdminChannelModelTierPricing(capability, protocolID, billingMode, tier); err != nil {
			return channelsdto.ChannelModel{}, err
		}
		item := channelsdto.ChannelModelPriceTier{
			ID: strings.TrimSpace(tier.ID), Name: tier.Name,
			Resolution: "*", VideoSeconds: 0,
			ProviderModelKey:                           strings.TrimPrefix(strings.TrimSpace(tier.ProviderModelKey), "models/"),
			BillingMode:                                billingMode,
			UnitPriceMicrocredits:                      tier.UnitPriceMicrocredits,
			InputTokenPriceMicrocredits:                tier.InputTokenPriceMicrocredits,
			OutputTokenPriceMicrocredits:               tier.OutputTokenPriceMicrocredits,
			CachedTokenPriceMicrocredits:               tier.CachedTokenPriceMicrocredits,
			CacheWriteTokenPriceMicrocredits:           tier.CacheWriteTokenPriceMicrocredits,
			ReferenceVideoUnitPriceMicrocredits:        tier.ReferenceVideoUnitPriceMicrocredits,
			ReferenceVideoOutputTokenPriceMicrocredits: tier.ReferenceVideoOutputTokenPriceMicrocredits,
			TokenPriceRulesEnabled:                     tier.TokenPriceRulesEnabled,
			TokenPriceRules:                            tier.TokenPriceRules,
			ImagePricing:                               tier.ImagePricing,
			Enabled:                                    tier.Enabled,
			PriceConfigured:                            tier.PriceConfigured,
			SortOrder:                                  i,
		}
		if capability != "video" {
			item.ReferenceVideoUnitPriceMicrocredits = 0
			item.ReferenceVideoOutputTokenPriceMicrocredits = 0
		}
		item.CostPricing = pricevalue.CreditCostPricing{}
		if tier.CostPricing != nil && tier.CostPricing.Configured {
			item.CostPricing = *tier.CostPricing
			if capability != "video" {
				item.CostPricing.ReferenceVideoUnitPriceMicrocredits = 0
				item.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits = 0
			}
		}
		if err := channelssvc.ApplyCanonicalPriceTierSelector(&item, selectors[i]); err != nil {
			return channelsdto.ChannelModel{}, err
		}
		if seenSelectorKeys[item.SelectorKey] {
			return channelsdto.ChannelModel{}, kernel.BadRequest("同一个操作和规格组合只能配置一个价格档")
		}
		seenSelectorKeys[item.SelectorKey] = true
		if item.Enabled && item.PriceConfigured {
			priceConfigured = true
		}
		if item.Enabled && channelssvc.CostPricingReady(capability, item.BillingMode, item.CostPricing) {
			costConfigured = true
		}
		row.PriceTiers = append(row.PriceTiers, item)
	}
	if err := validateReferenceVideoTierPrices(refVideoBilling, row.PriceTiers); err != nil {
		return channelsdto.ChannelModel{}, err
	}
	if input.Enabled && !priceConfigured && !costConfigured {
		return channelsdto.ChannelModel{}, kernel.BadRequest("启用前请先配置至少一个有效价档或成本价档")
	}

	row.DisplayName = channelssvc.AdminChannelModelDisplayName(input.DisplayName)
	row.Description = strings.TrimSpace(input.Description)
	if len([]rune(row.Description)) > 500 {
		return channelsdto.ChannelModel{}, kernel.BadRequest("模型描述不能超过 500 字")
	}
	row.ProviderModelKey = providerModelKey
	channelLabel := strings.TrimSpace(input.ChannelLabel)
	if channelLabel == providerModelKey {
		channelLabel = ""
	}
	if len([]rune(channelLabel)) > 80 {
		return channelsdto.ChannelModel{}, kernel.BadRequest("渠道展示名不能超过 80 字")
	}
	row.ChannelLabel = channelLabel
	row.Icon = strings.TrimSpace(input.Icon)
	row.SortOrder = input.SortOrder

	tags, err := channelssvc.NormalizeChannelModelTags(input.Tags)
	if err != nil {
		return channelsdto.ChannelModel{}, err
	}
	row.Tags = tags
	row.Capability = capability
	row.Protocol = protocolID

	registry, err := svc.protocolRegistry()
	if err != nil {
		return channelsdto.ChannelModel{}, err
	}
	selectedRelease, err := channelssvc.SelectEditedModelRelease(registry, &row, protocolID, strings.TrimSpace(input.ProtocolRelease))
	if err != nil {
		return channelsdto.ChannelModel{}, err
	}
	row.ProtocolRelease = selectedRelease.SHA256
	row.Enabled = input.Enabled
	priceCurrency, currencyErr := svc.normalizePriceCurrency(input.PriceCurrency)
	if currencyErr != nil {
		return channelsdto.ChannelModel{}, kernel.BadRequest(currencyErr.Error())
	}
	row.PriceCurrency = priceCurrency
	row.BillingMode = strings.TrimSpace(input.BillingMode)
	if channelsdto.IsWorkflowProviderProtocol(protocolID) {
		row.CapabilityConfig = prepared
	} else if capability == "audio" {
		row.CapabilityConfig = nil
		row.CapabilityConfigJSON = ""
		row.CapabilityVersion = 0
	} else {
		row.CapabilityConfig = prepared
	}
	if err := channelsrepository.NewStore(store).SaveChannelModelWithPriceTiers(&row); err != nil {
		return channelsdto.ChannelModel{}, err
	}
	_ = channelssvc.RefreshChannelModelsCache(store, row.ChannelID)
	return row, nil
}

func adminSystemChannel(store *gorm.DB, channelID string) (channelsdto.ModelChannel, error) {
	channelID = strings.TrimSpace(channelID)
	ch, ok, err := channelsrepository.NewStore(store).GetModelChannelMeta(channelID)
	if err != nil {
		return channelsdto.ModelChannel{}, err
	}
	if !ok {
		return channelsdto.ModelChannel{}, kernel.BadRequest("系统渠道不存在或已删除")
	}
	return channelssvc.NormalizeModelChannel(ch), nil
}

// AdminCreateChannelModel 在系统渠道下创建渠道模型。
func (svc Service) AdminCreateChannelModel(actor Actor, channelID string, input channelssvc.AdminChannelModelSaveInput) (channelssvc.AdminChannelModelDetail, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	channel, err := adminSystemChannel(store, channelID)
	if err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	modelKey := strings.TrimSpace(input.ModelKey)
	if modelKey == "" {
		return channelssvc.AdminChannelModelDetail{}, kernel.BadRequest("请填写模型键")
	}
	if conflict, found, err := channelsrepository.NewStore(store).GetChannelModel(channel.ID, modelKey); err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	} else if found && strings.TrimSpace(conflict.ID) != "" {
		return channelssvc.AdminChannelModelDetail{}, kernel.BadRequest("该渠道已存在模型 " + modelKey + "，请直接编辑已有模型")
	}
	var row channelsdto.ChannelModel
	err = svc.mutateCatalog(actor, "channel_model.create", "channel_model", channel.ID+"/"+modelKey, "创建渠道模型", map[string]any{"channelId": channel.ID, "modelKey": modelKey}, func(tx *gorm.DB) (err error) {
		row, err = svc.applyAdminChannelModelSave(tx, nil, channel, input)
		return err
	})
	if err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	return svc.AdminGetChannelModel(actor, row.ID)
}

// AdminPatchChannelModel 更新渠道模型；必须校验模型归属当前渠道。
func (svc Service) AdminPatchChannelModel(actor Actor, channelID, modelID string, input channelssvc.AdminChannelModelSaveInput) (channelssvc.AdminChannelModelDetail, error) {
	store := svc.store
	if err := requireAdminChannelActor(actor); err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	channel, err := adminSystemChannel(store, channelID)
	if err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	row, found, err := channelsrepository.NewStore(store).GetChannelModelByID(strings.TrimSpace(modelID))
	if err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	if !found {
		return channelssvc.AdminChannelModelDetail{}, kernel.BadRequest("渠道模型不存在")
	}
	if row.ChannelID != channel.ID {
		return channelssvc.AdminChannelModelDetail{}, kernel.BadRequest("渠道模型不属于当前渠道")
	}
	existing := row
	err = svc.mutateCatalog(actor, "channel_model.update", "channel_model", existing.ID, "更新渠道模型", map[string]any{"channelId": channel.ID, "modelKey": existing.ModelKey}, func(tx *gorm.DB) (err error) {
		row, err = svc.applyAdminChannelModelSave(tx, &existing, channel, input)
		return err
	})
	if err != nil {
		return channelssvc.AdminChannelModelDetail{}, err
	}
	return svc.AdminGetChannelModel(actor, row.ID)
}
