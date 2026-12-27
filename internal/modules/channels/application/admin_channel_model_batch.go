package application

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
)

// BatchUpdateAdminAllChannelModels 跨渠道批量改协议 / 能力合同 / 价档 / 元信息。
func (svc Service) BatchUpdateAdminAllChannelModels(actor Actor, updates []channelssvc.BatchChannelModelUpdate) (int, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return 0, err
	}
	if len(updates) == 0 || len(updates) > 100 {
		return 0, kernel.BadRequest("单次请选择 1 到 100 个渠道模型")
	}
	seen := map[string]bool{}
	for _, update := range updates {
		id := strings.TrimSpace(update.ModelID)
		if id == "" || update.PriceVersion < 0 || update.CapabilityVersion < 0 {
			return 0, kernel.BadRequest("模型标识或版本无效")
		}
		if seen[id] {
			return 0, kernel.BadRequest("不能重复选择同一个模型")
		}
		seen[id] = true
		if !update.Changes.HasFields() {
			return 0, kernel.BadRequest("请选择需要批量修改的项目")
		}
		if _, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(update.UpdatedAt)); err != nil {
			return 0, kernel.BadRequest("模型版本已过期，请刷新后重试")
		}
	}

	changed := 0
	ids := make([]string, 0, len(updates))
	for _, update := range updates {
		ids = append(ids, strings.TrimSpace(update.ModelID))
	}
	// 整批在单个事务内完成：任一模型失败则全部回滚，不再出现部分生效。
	err := svc.mutateCatalog(actor, "channel_model.batch_update", "channel_model", "", "批量更新渠道模型", map[string]any{"modelIds": ids}, func(tx *gorm.DB) error {
		touchedChannels := map[string]bool{}
		for _, update := range updates {
			count, channelID, err := svc.applyBatchChannelModelUpdate(tx, actor, update)
			if err != nil {
				return err
			}
			changed += count
			if channelID != "" {
				touchedChannels[channelID] = true
			}
		}
		for channelID := range touchedChannels {
			if err := channelssvc.RefreshChannelModelsCache(tx, channelID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return changed, nil
}

func (svc Service) applyBatchChannelModelUpdate(store *gorm.DB, actor Actor, update channelssvc.BatchChannelModelUpdate) (int, string, error) {
	expected, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(update.UpdatedAt))
	if err != nil {
		return 0, "", kernel.BadRequest("模型版本已过期，请刷新后重试")
	}
	current, found, err := channelsrepository.NewStore(store).GetChannelModelByID(strings.TrimSpace(update.ModelID))
	if err != nil {
		return 0, "", err
	}
	if !found {
		return 0, "", kernel.BadRequest("渠道模型不存在")
	}
	if int(current.PriceVersion) != update.PriceVersion || int(current.CapabilityVersion) != update.CapabilityVersion {
		return 0, "", kernel.BadRequest(fmt.Sprintf("模型 %s 已被其他操作更新，请刷新后重试", current.ModelKey))
	}
	if !current.UpdatedAt.Equal(expected) {
		return 0, "", kernel.BadRequest(fmt.Sprintf("模型 %s 已被其他操作更新，请刷新后重试", current.ModelKey))
	}

	// 兼容协议绑定弹窗：仅改协议时走轻量路径，避免重写价档。
	if update.Changes.ProtocolOnly() {
		ok, err := svc.applyBatchProtocolOnly(store, actor, &current, update.Changes, expected)
		if err != nil {
			return 0, "", err
		}
		if !ok {
			return 0, "", kernel.BadRequest(fmt.Sprintf("模型 %s 已被其他操作更新，请刷新后重试", current.ModelKey))
		}
		return 1, current.ChannelID, nil
	}

	if err := channelsrepository.NewStore(store).AttachChannelModelPriceTiers(&current); err != nil {
		return 0, "", err
	}
	if strings.TrimSpace(current.CapabilityConfigJSON) != "" {
		current.CapabilityConfig = json.RawMessage(current.CapabilityConfigJSON)
	}

	previousProtocol := strings.TrimSpace(current.Protocol)
	if err := svc.prepareBatchModelUpdate(&current, update.Changes); err != nil {
		return 0, "", kernel.BadRequest(fmt.Sprintf("模型 %s：%s", current.ModelKey, err.Error()))
	}
	if update.Changes.Enabled != nil && *update.Changes.Enabled {
		if err := assertChannelModelReadyToEnable(store, current); err != nil {
			return 0, "", err
		}
	}
	if err := channelsrepository.NewStore(store).SaveChannelModelWithPriceTiers(&current); err != nil {
		return 0, "", err
	}
	if update.Changes.Protocol != nil && previousProtocol != strings.TrimSpace(current.Protocol) {
		if err := channelsrepository.NewStore(store).RecordChannelProtocolSelection(current.ChannelID, actor.ID, &current); err != nil {
			return 0, "", err
		}
	}
	return 1, current.ChannelID, nil
}

func (svc Service) applyBatchProtocolOnly(store *gorm.DB, actor Actor, current *channelsdto.ChannelModel, changes channelssvc.BatchChannelModelChanges, expected time.Time) (bool, error) {
	nextProto := current.Protocol
	var err error
	if changes.Protocol != nil {
		proto := strings.TrimSpace(*changes.Protocol)
		if proto == "" {
			return false, kernel.BadRequest("协议不能为空")
		}
		nextProto, err = svc.CanonicalizeChannelModelProtocolForSave(proto, current.Capability)
		if err != nil {
			return false, err
		}
		if !channelsdto.IsWorkflowProviderProtocol(nextProto) {
			registry, registryErr := svc.protocolRegistry()
			if registryErr != nil {
				return false, registryErr
			}
			if err := validateGenerationInterface(registry, current.Capability, nextProto); err != nil {
				return false, kernel.BadRequest(err.Error())
			}
		}
	}
	nextRelease := current.ProtocolRelease
	if changes.ProtocolRelease != nil {
		nextRelease = strings.TrimSpace(*changes.ProtocolRelease)
	}
	registry, err := svc.protocolRegistry()
	if err != nil {
		return false, err
	}
	selected, err := channelssvc.SelectEditedModelRelease(registry, current, nextProto, nextRelease)
	if err != nil {
		return false, err
	}
	nextRelease = selected.SHA256
	ok, err := channelsrepository.NewStore(store).BatchUpdateChannelModelProtocol(current.ID, current.PriceVersion, current.CapabilityVersion+1, nextProto, nextRelease, expected)
	if err != nil || !ok {
		return ok, err
	}
	previousProtocol := strings.TrimSpace(current.Protocol)
	current.Protocol = nextProto
	current.ProtocolRelease = nextRelease
	if changes.Protocol != nil && previousProtocol != nextProto {
		if err := channelsrepository.NewStore(store).RecordChannelProtocolSelection(current.ChannelID, actor.ID, current); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (svc Service) prepareBatchModelUpdate(row *channelsdto.ChannelModel, changes channelssvc.BatchChannelModelChanges) error {
	if changes.DisplayName != nil {
		name := strings.TrimSpace(*changes.DisplayName)
		if name == "" {
			name = "未分类"
		}
		if len([]rune(name)) > 160 {
			return fmt.Errorf("模型展示名不能超过 160 字")
		}
		row.DisplayName = name
	}
	if changes.Description != nil {
		desc := strings.TrimSpace(*changes.Description)
		if len([]rune(desc)) > 500 {
			return fmt.Errorf("备注不能超过 500 字")
		}
		row.Description = desc
	}
	if changes.Enabled != nil {
		row.Enabled = *changes.Enabled
	}
	if !changes.RequiresModelContract() {
		if changes.PricingEnabled != nil {
			for i := range row.PriceTiers {
				row.PriceTiers[i].Enabled = false
			}
			row.PriceConfigured = false
		}
		return nil
	}

	if changes.Capability != nil {
		capability := strings.ToLower(strings.TrimSpace(*changes.Capability))
		switch capability {
		case "text", "image", "video", "audio":
		default:
			return fmt.Errorf("请选择有效的模型类型")
		}
		if strings.TrimSpace(row.Capability) != "" && row.Capability != capability {
			return fmt.Errorf("批量修改不能改变已有模型类型")
		}
		row.Capability = capability
	}
	capability := strings.ToLower(strings.TrimSpace(row.Capability))
	if capability == "" {
		return fmt.Errorf("请选择模型类型")
	}

	protocolID := row.Protocol
	if changes.Protocol != nil {
		protocolID = strings.TrimSpace(*changes.Protocol)
		if protocolID == "" {
			return fmt.Errorf("请选择有效的模型请求协议")
		}
	}
	canonical, err := svc.CanonicalizeChannelModelProtocolForSave(protocolID, capability)
	if err != nil {
		return err
	}
	protocolID = canonical
	if !channelsdto.IsWorkflowProviderProtocol(protocolID) {
		registry, registryErr := svc.protocolRegistry()
		if registryErr != nil {
			return registryErr
		}
		if err := validateGenerationInterface(registry, capability, protocolID); err != nil {
			return err
		}
	}

	releaseHint := row.ProtocolRelease
	if changes.ProtocolRelease != nil {
		releaseHint = strings.TrimSpace(*changes.ProtocolRelease)
	}
	registry, err := svc.protocolRegistry()
	if err != nil {
		return err
	}
	selected, err := channelssvc.SelectEditedModelRelease(registry, row, protocolID, releaseHint)
	if err != nil {
		return err
	}

	modelName := channelssvc.AdminFirstNonEmpty(row.ProviderModelKey, row.ModelKey)
	var prepared json.RawMessage
	if changes.CapabilityTemplate != nil {
		if len(changes.CapabilityTemplate.CapabilityConfig) == 0 {
			return fmt.Errorf("能力模板不能为空")
		}
		prepared = changes.CapabilityTemplate.CapabilityConfig
	} else if capability != "audio" && len(row.CapabilityConfig) > 0 {
		prepared = row.CapabilityConfig
	} else if capability != "audio" && strings.TrimSpace(row.CapabilityConfigJSON) != "" {
		prepared = json.RawMessage(row.CapabilityConfigJSON)
	}

	if channelsdto.IsWorkflowProviderProtocol(protocolID) {
		prepared, err = channelssvc.PrepareWorkflowCapabilityConfigForSave(modelName, prepared)
		if err != nil {
			return err
		}
	} else if capability == "audio" {
		prepared = nil
	} else if changes.CapabilityTemplate != nil || changes.Protocol != nil || changes.Capability != nil || changes.ProtocolRelease != nil {
		if len(strings.TrimSpace(string(prepared))) == 0 {
			return fmt.Errorf("请配置能力合同或选择能力模板")
		}
		prepared, err = svc.prepareCapabilityConfigForSave(capability, protocolID, row.ModelKey, prepared)
		if err != nil {
			return fmt.Errorf("capabilityConfig 无法解析")
		}
		prepared, err = svc.normalizeCapabilityConfigForSave(capability, protocolID, modelName, prepared)
		if err != nil {
			return err
		}
	}

	row.Capability = capability
	row.Protocol = protocolID
	row.ProtocolRelease = selected.SHA256
	if prepared != nil || capability == "audio" {
		row.CapabilityConfig = prepared
		row.CapabilityConfigJSON = strings.TrimSpace(string(prepared))
	}

	if template := changes.PricingTemplate; template != nil {
		if len(template.PriceTiers) == 0 || len(template.PriceTiers) > 48 {
			return fmt.Errorf("积分模板需要 1 到 48 个价格档")
		}
		currency, currencyErr := svc.normalizePriceCurrency(template.PriceCurrency)
		if currencyErr != nil {
			return fmt.Errorf("请选择有效的计价货币")
		}
		if capability != "video" && template.ReferenceVideoBilling {
			return fmt.Errorf("只有视频模型可以开启参考视频计费")
		}
		row.PriceCurrency = currency
		row.ReferenceVideoBilling = template.ReferenceVideoBilling && capability == "video"
		tiers := make([]channelsdto.ChannelModelPriceTier, 0, len(template.PriceTiers))
		selectors := make([]map[string]any, 0, len(template.PriceTiers))
		seenSelectorKeys := make(map[string]bool, len(template.PriceTiers))
		preparedConfig := row.CapabilityConfig
		for i, tier := range template.PriceTiers {
			billingMode := channelssvc.AdminFirstNonEmpty(tier.BillingMode, row.BillingMode)
			if err := validateAdminChannelModelTierPricing(capability, protocolID, billingMode, tier); err != nil {
				return fmt.Errorf("价格档 %d：%s", i+1, err.Error())
			}
			selectorJSON := ""
			if len(tier.Selector) > 0 {
				encoded, err := json.Marshal(tier.Selector)
				if err != nil {
					return fmt.Errorf("价格档 %d：选择器无法序列化", i+1)
				}
				selectorJSON = string(encoded)
			}
			_, parsed, err := normalizePriceTierSelectorJSON(capability, preparedConfig, selectorJSON)
			if err != nil {
				return fmt.Errorf("价格档 %d：%s", i+1, err.Error())
			}
			selectors = append(selectors, parsed)
			item := channelsdto.ChannelModelPriceTier{
				Name:                                       tier.Name,
				Resolution:                                 "*",
				VideoSeconds:                               0,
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
			}
			if err := channelssvc.ApplyCanonicalPriceTierSelector(&item, parsed); err != nil {
				return fmt.Errorf("价格档 %d：%s", i+1, err.Error())
			}
			if seenSelectorKeys[item.SelectorKey] {
				return fmt.Errorf("价格档 %d：同一个操作和规格组合只能配置一个价格档", i+1)
			}
			seenSelectorKeys[item.SelectorKey] = true
			tiers = append(tiers, item)
		}
		if err := channelssvc.ValidatePriceTierSelectorOverlap(selectors); err != nil {
			return err
		}
		row.PriceTiers = tiers
		if len(tiers) > 0 {
			row.BillingMode = tiers[0].BillingMode
		}
	}

	if changes.PricingEnabled != nil {
		if len(row.PriceTiers) == 0 {
			return fmt.Errorf("尚未配置价格档，不能修改可供用户使用")
		}
		for i := range row.PriceTiers {
			tier := &row.PriceTiers[i]
			if *changes.PricingEnabled {
				if !tier.PriceConfigured && tier.UnitPriceMicrocredits == 0 &&
					tier.InputTokenPriceMicrocredits == 0 && tier.OutputTokenPriceMicrocredits == 0 &&
					tier.ImagePricing == nil {
					return fmt.Errorf("价格档 %d 金额尚未配置完整，不能开启可供用户使用", i+1)
				}
				tier.Enabled = true
				tier.PriceConfigured = true
			} else {
				tier.Enabled = false
			}
		}
	}

	if err := validateReferenceVideoTierPrices(row.ReferenceVideoBilling, row.PriceTiers); err != nil {
		return err
	}
	priceConfigured := false
	costConfigured := false
	for _, tier := range row.PriceTiers {
		if tier.Enabled && tier.PriceConfigured {
			priceConfigured = true
		}
		if tier.Enabled && channelssvc.CostPricingReady(row.Capability, tier.BillingMode, tier.CostPricing) {
			costConfigured = true
		}
	}
	row.PriceConfigured = priceConfigured
	if row.Enabled && !priceConfigured && !costConfigured {
		return fmt.Errorf("启用前请先配置至少一个有效价档或成本价档")
	}
	return nil
}
