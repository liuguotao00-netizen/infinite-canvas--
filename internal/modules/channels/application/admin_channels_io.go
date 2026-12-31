package application

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
)

// AdminDuplicateChannel 深拷贝系统渠道及旗下所有渠道模型与价档配置：
//   - 分配新 UUID，名称追加“ - 副本”；
//   - 按安全实践不复制敏感密钥（apiKey/uploadApiKey 置空）并默认停用副本，等待管理员填写密钥后再启用；
//   - 完整复制 channel_models 与 price_tiers（含定价与能力合同）。
func (svc Service) AdminDuplicateChannel(actor Actor, id string) (channelssvc.AdminChannelView, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return channelssvc.AdminChannelView{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return channelssvc.AdminChannelView{}, kernel.BadRequest("渠道 ID 不能为空")
	}
	newID := uuid.NewString()
	var duplicated channelsdto.ModelChannel
	err := svc.mutateCatalog(actor, "channel.duplicate", "model_channel", newID, "克隆系统渠道", map[string]any{
		"sourceChannelId": id,
		"targetChannelId": newID,
	}, func(tx *gorm.DB) error {
		repo := channelsrepository.NewStore(tx)
		source, found, err := repo.GetModelChannelMeta(id)
		if err != nil {
			return err
		}
		if !found {
			return kernel.NotFound("系统渠道不存在或已删除")
		}
		source = channelssvc.NormalizeModelChannel(source)
		sourceModels, err := repo.ListChannelModelsByChannelID(source.ID)
		if err != nil {
			return err
		}
		for i := range sourceModels {
			if err := repo.AttachChannelModelPriceTiers(&sourceModels[i]); err != nil {
				return err
			}
		}
		sortOrder, err := repo.NextChannelSortOrder()
		if err != nil {
			return err
		}
		cloned := source
		cloned.ID = newID
		cloned.Name = channelssvc.DuplicateChannelName(source.Name)
		// 不复制敏感密钥，且默认停用副本避免无密钥被路由调度。
		cloned.APIKey = ""
		cloned.Keys = nil
		cloned.UploadAPIKey = ""
		cloned.Enabled = false
		cloned.SortOrder = sortOrder
		saved, err := repo.DuplicateModelChannelWithModels(cloned, sourceModels)
		if err != nil {
			return err
		}
		if err := channelssvc.RefreshChannelModelsCache(tx, saved.ID); err != nil {
			return err
		}
		refreshed, foundRefreshed, err := repo.GetModelChannelMeta(saved.ID)
		if err != nil {
			return err
		}
		if foundRefreshed {
			saved = refreshed
		}
		rows := []channelsdto.ModelChannel{saved}
		if err := channelssvc.AttachChannelModelInventoryStats(tx, rows); err != nil {
			return err
		}
		duplicated = rows[0]
		return nil
	})
	if err != nil {
		return channelssvc.AdminChannelView{}, err
	}
	return channelssvc.ToAdminChannelView(duplicated), nil
}

// AdminExportChannels 无密钥导出指定（或全部）系统渠道及其模型、能力合同与价档配置。
func (svc Service) AdminExportChannels(actor Actor, ids []string) (*channelssvc.AdminChannelExportPayload, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channels, err := channelssvc.LoadSystemChannels(svc.store)
	if err != nil {
		return nil, err
	}
	wanted := make(map[string]bool, len(ids))
	for _, raw := range ids {
		if id := strings.TrimSpace(raw); id != "" {
			wanted[id] = true
		}
	}
	repo := channelsrepository.NewStore(svc.store)
	payload := &channelssvc.AdminChannelExportPayload{
		Format:     channelssvc.AdminChannelExportFormat,
		Version:    channelssvc.AdminChannelExportVersion,
		ExportedAt: time.Now().UTC(),
		Channels:   make([]channelssvc.AdminChannelExportItem, 0, len(channels)),
	}
	for _, ch := range channels {
		if len(wanted) > 0 && !wanted[ch.ID] {
			continue
		}
		models, err := repo.ListChannelModelsByChannelID(ch.ID)
		if err != nil {
			return nil, err
		}
		exportedModels := make([]channelssvc.AdminChannelModelSaveInput, 0, len(models))
		for i := range models {
			if err := repo.AttachChannelModelPriceTiers(&models[i]); err != nil {
				return nil, err
			}
			exportedModels = append(exportedModels, exportChannelModelInput(models[i]))
		}
		payload.Channels = append(payload.Channels, channelssvc.AdminChannelExportItem{
			Name:           ch.Name,
			APIFormat:      ch.APIFormat,
			BaseURL:        ch.BaseURL,
			Timeout:        ch.Timeout,
			Enabled:        ch.Enabled,
			Remark:         ch.Remark,
			BridgeID:       ch.BridgeID,
			MediaTransport: ch.MediaTransport,
			SortOrder:      ch.SortOrder,
			Models:         exportedModels,
		})
	}
	return payload, nil
}

func exportChannelModelInput(item channelsdto.ChannelModel) channelssvc.AdminChannelModelSaveInput {
	tiers := make([]channelssvc.AdminChannelModelPriceTierInput, 0, len(item.PriceTiers))
	for i := range item.PriceTiers {
		tier := item.PriceTiers[i]
		channelsdto.HydrateChannelModelPriceTier(&tier)
		cost := tier.CostPricing
		tiers = append(tiers, channelssvc.AdminChannelModelPriceTierInput{
			Name:                                       tier.Name,
			Selector:                                   channelsdto.ChannelModelPriceTierSelector(tier),
			ProviderModelKey:                           tier.ProviderModelKey,
			BillingMode:                                tier.BillingMode,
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
			CostPricing:                                &cost,
			Enabled:                                    tier.Enabled,
			PriceConfigured:                            tier.PriceConfigured,
			SortOrder:                                  tier.SortOrder,
		})
	}
	var capabilityConfig json.RawMessage
	if raw := strings.TrimSpace(item.CapabilityConfigJSON); raw != "" {
		capabilityConfig = json.RawMessage(raw)
	}
	return channelssvc.AdminChannelModelSaveInput{
		ModelKey:              item.ModelKey,
		DisplayName:           item.DisplayName,
		Description:           item.Description,
		ProviderModelKey:      item.ProviderModelKey,
		ChannelLabel:          item.ChannelLabel,
		Icon:                  item.Icon,
		SortOrder:             item.SortOrder,
		Tags:                  item.Tags,
		Capability:            item.Capability,
		Protocol:              item.Protocol,
		ProtocolRelease:       item.ProtocolRelease,
		Enabled:               item.Enabled,
		ReferenceVideoBilling: item.ReferenceVideoBilling,
		PriceCurrency:         channelssvc.AdminFirstNonEmpty(item.PriceCurrency, "credits"),
		BillingMode:           item.BillingMode,
		CapabilityConfig:      capabilityConfig,
		PriceTiers:            tiers,
	}
}

// AdminImportChannels 安全增量导入无密钥渠道配置：
//   - 绝不删除/清空导入包中未提及的既有渠道；
//   - 按名称匹配已有渠道时：保留目标环境原有密钥与启停状态（若地址变更且目标环境有旧密钥，拒绝覆盖以防密钥外泄）；
//   - 新渠道默认停用（enabled=false）等待管理员补齐 API Key；
//   - 旗下模型按 modelKey 增量新建或更新并走与手动保存一致的校验逻辑，单项失败记录到 Errors 而不影响其余项。
func (svc Service) AdminImportChannels(actor Actor, payload channelssvc.AdminChannelExportPayload) (*channelssvc.AdminChannelImportResult, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	if strings.TrimSpace(payload.Format) != channelssvc.AdminChannelExportFormat {
		return nil, kernel.BadRequest("不是有效的系统渠道导出文件")
	}
	if payload.Version != channelssvc.AdminChannelExportVersion {
		return nil, kernel.BadRequest(fmt.Sprintf("不支持的渠道导出文件版本：%d", payload.Version))
	}
	if len(payload.Channels) == 0 {
		return nil, kernel.BadRequest("导入文件中没有渠道配置")
	}
	if len(payload.Channels) > maxImportedChannels {
		return nil, kernel.BadRequest(fmt.Sprintf("单次最多导入 %d 个渠道", maxImportedChannels))
	}
	seenNames := make(map[string]bool, len(payload.Channels))
	for _, ch := range payload.Channels {
		name := strings.TrimSpace(ch.Name)
		if name == "" {
			return nil, kernel.BadRequest("导入文件中存在未命名的渠道")
		}
		if seenNames[name] {
			return nil, kernel.BadRequest("导入文件中渠道名称重复：" + name)
		}
		seenNames[name] = true
		if len(ch.Models) > maxImportedChannelModels {
			return nil, kernel.BadRequest(fmt.Sprintf("渠道 %s 的模型数量超过 %d 个上限", name, maxImportedChannelModels))
		}
	}

	existing, err := channelssvc.LoadSystemChannels(svc.store)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]channelsdto.ModelChannel, len(existing))
	for _, ch := range existing {
		if _, dup := byName[ch.Name]; !dup {
			byName[ch.Name] = ch
		}
	}

	result := &channelssvc.AdminChannelImportResult{
		CreatedChannels: []string{},
		UpdatedChannels: []string{},
		Warnings:        []string{},
		Errors:          []string{},
	}
	// 整批导入期间抑制单条 InvalidateCatalog，仅在末尾统一失效一次以消除高频缓存广播风暴。
	batchSvc := svc
	batchSvc.suppressCatalogInvalidate = true
	repo := channelsrepository.NewStore(svc.store)
	for _, item := range payload.Channels {
		name := strings.TrimSpace(item.Name)
		var channelID string
		if current, exists := byName[name]; exists {
			timeout := item.Timeout
			if timeout <= 0 {
				timeout = current.Timeout
			}
			apiFormat := item.APIFormat
			baseURL := item.BaseURL
			bridgeID := item.BridgeID
			sortOrder := item.SortOrder
			updateInput := channelssvc.AdminChannelUpdateInput{
				ExpectedUpdatedAt: current.UpdatedAt,
				APIFormat:         &apiFormat,
				BaseURL:           &baseURL,
				Timeout:           &timeout,
				MediaTransport:    item.MediaTransport,
				SortOrder:         &sortOrder,
			}
			if strings.TrimSpace(item.Remark) != "" {
				remark := item.Remark
				updateInput.Remark = &remark
			}
			if strings.TrimSpace(bridgeID) != "" {
				updateInput.BridgeID = &bridgeID
			}
			updated, updateErr := batchSvc.AdminUpdateChannel(actor, current.ID, updateInput)
			if updateErr != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("渠道 %s：%s", name, updateErr.Error()))
				continue
			}
			channelID = updated.ID
			result.UpdatedChannels = append(result.UpdatedChannels, name)
		} else {
			disabled := false
			sortOrder := item.SortOrder
			created, createErr := batchSvc.AdminCreateChannel(actor, channelssvc.AdminChannelCreateInput{
				Name:           name,
				APIFormat:      item.APIFormat,
				BaseURL:        item.BaseURL,
				Timeout:        item.Timeout,
				Enabled:        &disabled,
				Remark:         item.Remark,
				BridgeID:       item.BridgeID,
				MediaTransport: item.MediaTransport,
				SortOrder:      &sortOrder,
			})
			if createErr != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("渠道 %s：%s", name, createErr.Error()))
				continue
			}
			channelID = created.ID
			result.CreatedChannels = append(result.CreatedChannels, name)
		}

		for _, modelInput := range item.Models {
			modelKey := strings.TrimSpace(modelInput.ModelKey)
			if modelKey == "" {
				result.Errors = append(result.Errors, fmt.Sprintf("渠道 %s 存在缺少 modelKey 的模型", name))
				continue
			}
			// 跨环境导入兼容：若导入的 protocolRelease SHA-256 在目标环境不存在但协议已安装启用，自动回退绑定 Current 并记入 Warnings。
			if digest := strings.TrimSpace(modelInput.ProtocolRelease); digest != "" && strings.TrimSpace(modelInput.Protocol) != "" {
				capability := strings.ToLower(strings.TrimSpace(modelInput.Capability))
				if protocolID, canonErr := batchSvc.CanonicalizeChannelModelProtocolForSave(modelInput.Protocol, capability); canonErr == nil && !channelsdto.IsWorkflowProviderProtocol(protocolID) {
					if registry, regErr := batchSvc.protocolRegistry(); regErr == nil {
						if _, selErr := channelssvc.SelectModelRelease(registry, protocolID, digest); selErr != nil {
							if currentRel, curErr := channelssvc.SelectModelRelease(registry, protocolID, ""); curErr == nil {
								modelInput.ProtocolRelease = currentRel.SHA256
								result.Warnings = append(result.Warnings, fmt.Sprintf("渠道 %s 模型 %s：协议 %s 发行版 %s 在当前环境不存在，已自动回退绑定至当前版本 %s", name, modelKey, protocolID, digest, currentRel.Version))
							}
						}
					}
				}
			}
			existingModel, found, lookupErr := repo.GetChannelModel(channelID, modelKey)
			if lookupErr != nil {
				result.Errors = append(result.Errors, fmt.Sprintf("渠道 %s 模型 %s：%s", name, modelKey, lookupErr.Error()))
				continue
			}
			if found && existingModel.ID != "" {
				if _, patchErr := batchSvc.AdminPatchChannelModel(actor, channelID, existingModel.ID, modelInput); patchErr != nil {
					result.Errors = append(result.Errors, fmt.Sprintf("渠道 %s 模型 %s：%s", name, modelKey, patchErr.Error()))
					continue
				}
			} else {
				if _, createErr := batchSvc.AdminCreateChannelModel(actor, channelID, modelInput); createErr != nil {
					result.Errors = append(result.Errors, fmt.Sprintf("渠道 %s 模型 %s：%s", name, modelKey, createErr.Error()))
					continue
				}
			}
			result.SavedModels++
		}
	}
	if auditErr := svc.appendAudit(map[string]any{
		"created":      len(result.CreatedChannels),
		"updated":      len(result.UpdatedChannels),
		"savedModels":  result.SavedModels,
		"warningCount": len(result.Warnings),
		"errorCount":   len(result.Errors),
	}, actor.ID, "channel.import", "model_channel", "batch", "增量导入系统渠道配置"); auditErr != nil {
		svc.InvalidateCatalog()
		return nil, auditErr
	}
	svc.InvalidateCatalog()
	return result, nil
}
