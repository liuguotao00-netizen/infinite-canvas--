package service

import (
	"encoding/json"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func cascadeProviderModelKeyOnTiers(existing *model.ChannelModel, input *AdminChannelModelSaveInput) {
	if existing == nil {
		return
	}
	previous := strings.TrimPrefix(strings.TrimSpace(existing.ProviderModelKey), "models/")
	next := strings.TrimPrefix(strings.TrimSpace(input.ProviderModelKey), "models/")
	if previous == "" || next == "" || previous == next {
		return
	}
	for i := range input.PriceTiers {
		tierKey := strings.TrimPrefix(strings.TrimSpace(input.PriceTiers[i].ProviderModelKey), "models/")
		if tierKey == "" || tierKey == previous {
			input.PriceTiers[i].ProviderModelKey = next
		}
	}
}

func applyAdminChannelModelSave(existing *model.ChannelModel, channel model.ModelChannel, input AdminChannelModelSaveInput) (model.ChannelModel, error) {
	var row model.ChannelModel
	if existing != nil {
		row = *existing
	} else {
		modelKey := strings.TrimSpace(input.ModelKey)
		if modelKey == "" {
			return model.ChannelModel{}, BadAuthRequest("请填写模型键")
		}
		row = model.ChannelModel{
			ChannelID: strings.TrimSpace(channel.ID),
			ModelKey:  modelKey,
		}
	}

	capability := strings.ToLower(strings.TrimSpace(input.Capability))
	if capability == "" {
		return model.ChannelModel{}, BadAuthRequest("请选择模型能力")
	}
	protocol, err := CanonicalizeChannelModelProtocolForSave(input.Protocol, capability)
	if err != nil {
		return model.ChannelModel{}, err
	}
	if strings.TrimSpace(protocol) == "" {
		return model.ChannelModel{}, BadAuthRequest("请选择有效的模型请求协议")
	}

	providerModelKey := strings.TrimPrefix(strings.TrimSpace(input.ProviderModelKey), "models/")
	if providerModelKey == "" {
		providerModelKey = strings.TrimSpace(row.ModelKey)
	}

	var prepared json.RawMessage
	modelName := adminFirstNonEmpty(providerModelKey, row.ModelKey)
	if IsWorkflowProviderProtocol(protocol) {
		prepared, err = prepareWorkflowCapabilityConfigForSave(modelName, input.CapabilityConfig)
		if err != nil {
			if bad, ok := err.(*AppError); ok {
				return model.ChannelModel{}, bad
			}
			return model.ChannelModel{}, BadAuthRequest(err.Error())
		}
	} else if capability == "audio" {
		prepared = nil
	} else {
		if len(strings.TrimSpace(string(input.CapabilityConfig))) == 0 {
			return model.ChannelModel{}, BadAuthRequest("请配置能力合同")
		}
		prepared, err = generation.PrepareCapabilityConfigForSave(capability, protocol, row.ModelKey, input.CapabilityConfig)
		if err != nil {
			return model.ChannelModel{}, BadAuthRequest("capabilityConfig 无法解析")
		}
		prepared, err = normalizeCapabilityConfigForSave(capability, protocol, modelName, prepared)
		if err != nil {
			if bad, ok := err.(*AppError); ok {
				return model.ChannelModel{}, bad
			}
			return model.ChannelModel{}, BadAuthRequest(err.Error())
		}
		var probe any
		if err := json.Unmarshal(prepared, &probe); err != nil {
			return model.ChannelModel{}, BadAuthRequest("capabilityConfig 须为 JSON 对象")
		}
		if probe == nil || (func() bool { _, ok := probe.(map[string]any); return !ok })() {
			return model.ChannelModel{}, BadAuthRequest("capabilityConfig 须为 JSON 对象")
		}
	}

	cascadeProviderModelKeyOnTiers(existing, &input)

	selectors := make([]map[string]any, 0, len(input.PriceTiers))
	for _, tier := range input.PriceTiers {
		selectorJSON := ""
		if len(tier.Selector) > 0 {
			encoded, err := json.Marshal(tier.Selector)
			if err != nil {
				return model.ChannelModel{}, BadAuthRequest("价格档选择器无法序列化")
			}
			selectorJSON = string(encoded)
		}
		_, parsed, err := normalizePriceTierSelectorJSON(capability, prepared, selectorJSON)
		if err != nil {
			return model.ChannelModel{}, err
		}
		selectors = append(selectors, parsed)
	}
	if err := validatePriceTierSelectorOverlap(selectors); err != nil {
		return model.ChannelModel{}, err
	}

	refVideoBilling := capability == "video" && input.ReferenceVideoBilling
	row.ReferenceVideoBilling = refVideoBilling
	if capability != "video" {
		row.ReferenceVideoBilling = false
	}

	priceConfigured := false
	seenSelectorKeys := make(map[string]bool, len(input.PriceTiers))
	row.PriceTiers = make([]model.ChannelModelPriceTier, 0, len(input.PriceTiers))
	for i, tier := range input.PriceTiers {
		billingMode := adminFirstNonEmpty(tier.BillingMode, strings.TrimSpace(input.BillingMode))
		if err := validateAdminChannelModelTierPricing(capability, protocol, billingMode, tier); err != nil {
			return model.ChannelModel{}, err
		}
		item := model.ChannelModelPriceTier{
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
		if tier.CostPricing != nil {
			item.CostPricing = *tier.CostPricing
			if capability != "video" {
				item.CostPricing.ReferenceVideoUnitPriceMicrocredits = 0
				item.CostPricing.ReferenceVideoOutputTokenPriceMicrocredits = 0
			}
		}
		if err := applyCanonicalPriceTierSelector(&item, selectors[i]); err != nil {
			return model.ChannelModel{}, err
		}
		if seenSelectorKeys[item.SelectorKey] {
			return model.ChannelModel{}, BadAuthRequest("同一个操作和规格组合只能配置一个价格档")
		}
		seenSelectorKeys[item.SelectorKey] = true
		if item.Enabled && item.PriceConfigured {
			priceConfigured = true
		}
		row.PriceTiers = append(row.PriceTiers, item)
	}
	if err := validateReferenceVideoTierPrices(refVideoBilling, row.PriceTiers); err != nil {
		return model.ChannelModel{}, err
	}
	if input.Enabled && !priceConfigured {
		return model.ChannelModel{}, BadAuthRequest("启用前请先配置至少一个有效价档")
	}

	row.DisplayName = adminChannelModelDisplayName(input.DisplayName)
	row.Description = strings.TrimSpace(input.Description)
	if len([]rune(row.Description)) > 500 {
		return model.ChannelModel{}, BadAuthRequest("模型描述不能超过 500 字")
	}
	row.ProviderModelKey = providerModelKey
	channelLabel := strings.TrimSpace(input.ChannelLabel)
	if channelLabel == providerModelKey {
		channelLabel = ""
	}
	if len([]rune(channelLabel)) > 80 {
		return model.ChannelModel{}, BadAuthRequest("渠道展示名不能超过 80 字")
	}
	row.ChannelLabel = channelLabel
	row.Icon = strings.TrimSpace(input.Icon)
	row.SortOrder = input.SortOrder

	tags, err := normalizeChannelModelTags(input.Tags)
	if err != nil {
		return model.ChannelModel{}, err
	}
	row.Tags = tags
	row.Capability = capability
	row.Protocol = protocol

	registry, err := activeProtocolRegistry()
	if err != nil {
		return model.ChannelModel{}, err
	}
	selectedRelease, err := selectEditedModelRelease(registry, &row, protocol, strings.TrimSpace(input.ProtocolRelease))
	if err != nil {
		return model.ChannelModel{}, err
	}
	row.ProtocolRelease = selectedRelease.SHA256
	row.Enabled = input.Enabled
	row.PriceCurrency = adminFirstNonEmpty(strings.TrimSpace(input.PriceCurrency), "credits")
	row.BillingMode = strings.TrimSpace(input.BillingMode)
	if IsWorkflowProviderProtocol(protocol) {
		row.CapabilityConfig = prepared
	} else if capability == "audio" {
		row.CapabilityConfig = nil
		row.CapabilityConfigJSON = ""
		row.CapabilityVersion = 0
	} else {
		row.CapabilityConfig = prepared
	}
	if err := repository.SaveChannelModelWithPriceTiers(&row); err != nil {
		return model.ChannelModel{}, err
	}
	_ = refreshChannelModelsCache(row.ChannelID)
	return row, nil
}

func adminSystemChannel(channelID string) (model.ModelChannel, error) {
	channelID = strings.TrimSpace(channelID)
	ch, ok, err := repository.GetModelChannel(channelID)
	if err != nil {
		return model.ModelChannel{}, err
	}
	if !ok {
		return model.ModelChannel{}, BadAuthRequest("系统渠道不存在或已删除")
	}
	return normalizeModelChannel(ch), nil
}

func AdminCreateChannelModel(actor model.AuthUser, channelID string, input AdminChannelModelSaveInput) (AdminChannelModelDetail, error) {
	if actor.Role != model.UserRoleAdmin {
		return AdminChannelModelDetail{}, ForbiddenError("需要管理员权限")
	}
	channel, err := adminSystemChannel(channelID)
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	modelKey := strings.TrimSpace(input.ModelKey)
	if modelKey == "" {
		return AdminChannelModelDetail{}, BadAuthRequest("请填写模型键")
	}
	if conflict, found, err := repository.GetChannelModel(channel.ID, modelKey); err != nil {
		return AdminChannelModelDetail{}, err
	} else if found && strings.TrimSpace(conflict.ID) != "" {
		return AdminChannelModelDetail{}, BadAuthRequest("该渠道已存在模型 " + modelKey + "，请直接编辑已有模型")
	}
	row, err := applyAdminChannelModelSave(nil, channel, input)
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	return AdminGetChannelModel(actor, row.ID)
}

func AdminPatchChannelModel(actor model.AuthUser, channelID, modelID string, input AdminChannelModelSaveInput) (AdminChannelModelDetail, error) {
	if actor.Role != model.UserRoleAdmin {
		return AdminChannelModelDetail{}, ForbiddenError("需要管理员权限")
	}
	channel, err := adminSystemChannel(channelID)
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	row, found, err := repository.GetChannelModelByID(strings.TrimSpace(modelID))
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	if !found {
		return AdminChannelModelDetail{}, BadAuthRequest("渠道模型不存在")
	}
	if row.ChannelID != channel.ID {
		return AdminChannelModelDetail{}, BadAuthRequest("渠道模型不属于当前渠道")
	}
	row, err = applyAdminChannelModelSave(&row, channel, input)
	if err != nil {
		return AdminChannelModelDetail{}, err
	}
	return AdminGetChannelModel(actor, row.ID)
}
