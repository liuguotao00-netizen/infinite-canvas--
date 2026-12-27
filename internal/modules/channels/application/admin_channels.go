package application

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
	mediaconfig "mfncanvas/internal/shared/mediaconfig"
)

const (
	maxImportedChannels      = 200
	maxImportedChannelModels = 500
)

// AdminListChannels 返回全部未软删系统渠道（脱敏 apiKey，包含 hasApiKey、updatedAt、bridgeId 与库存统计）。
func (svc Service) AdminListChannels(actor Actor) ([]channelssvc.AdminChannelView, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	rows, err := channelssvc.LoadSystemChannels(svc.store)
	if err != nil {
		return nil, err
	}
	if err := channelssvc.AttachChannelModelInventoryStats(svc.store, rows); err != nil {
		return nil, err
	}
	views := make([]channelssvc.AdminChannelView, 0, len(rows))
	for _, row := range rows {
		views = append(views, channelssvc.ToAdminChannelView(row))
	}
	return views, nil
}

// AdminCreateChannel 单条新建系统渠道：分配 UUID，校验名称/格式/地址，加密落库并同事务写管理审计。
func (svc Service) AdminCreateChannel(actor Actor, input channelssvc.AdminChannelCreateInput) (channelssvc.AdminChannelView, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return channelssvc.AdminChannelView{}, err
	}
	name, apiFormat, baseURL, err := channelssvc.ValidateChannelBasics(input.Name, input.APIFormat, input.BaseURL)
	if err != nil {
		return channelssvc.AdminChannelView{}, err
	}
	transport, err := channelssvc.NormalizeMediaTransport(input.MediaTransport)
	if err != nil {
		return channelssvc.AdminChannelView{}, err
	}
	if transport == nil {
		transport = &mediaconfig.ReferenceMediaTransport{}
	}
	transportJSON, err := json.Marshal(transport)
	if err != nil {
		return channelssvc.AdminChannelView{}, err
	}
	timeout := input.Timeout
	if timeout <= 0 {
		timeout = 600
	}
	// 未显式指定 enabled 时：有密钥默认启用，无密钥默认停用，避免空密钥渠道进入调度池。
	enabled := strings.TrimSpace(input.APIKey) != ""
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	id := uuid.NewString()
	var created channelsdto.ModelChannel
	err = svc.mutateCatalog(actor, "channel.create", "model_channel", id, "新增系统渠道 "+name, map[string]any{
		"name":      name,
		"apiFormat": apiFormat,
		"baseUrl":   baseURL,
		"enabled":   enabled,
	}, func(tx *gorm.DB) error {
		repo := channelsrepository.NewStore(tx)
		sortOrder := 0
		if input.SortOrder != nil {
			sortOrder = *input.SortOrder
		} else {
			nextOrder, orderErr := repo.NextChannelSortOrder()
			if orderErr != nil {
				return orderErr
			}
			sortOrder = nextOrder
		}
		row := channelsdto.ModelChannel{
			ID:                 id,
			APIFormat:          apiFormat,
			Name:               name,
			BaseURL:            baseURL,
			APIKey:             strings.TrimSpace(input.APIKey),
			UploadAPIKey:       strings.TrimSpace(input.UploadAPIKey),
			Models:             []string{},
			Timeout:            timeout,
			Enabled:            enabled,
			Remark:             strings.TrimSpace(input.Remark),
			BridgeID:           strings.TrimSpace(input.BridgeID),
			MediaTransport:     transport,
			MediaTransportJSON: string(transportJSON),
			SortOrder:          sortOrder,
		}
		saved, createErr := repo.CreateModelChannel(row)
		if createErr != nil {
			return createErr
		}
		created = saved
		return nil
	})
	if err != nil {
		return channelssvc.AdminChannelView{}, err
	}
	return channelssvc.ToAdminChannelView(created), nil
}

// AdminUpdateChannel 单条更新系统渠道：
//   - 强校验 expectedUpdatedAt 乐观锁，版本冲突返回 409 Conflict（reason=conflict）；
//   - 保留未传入的 bridgeId；
//   - 安全规则：若修改了 baseUrl，严禁沿用旧加密密钥（APIKey/UploadAPIKey），必须显式提供新密钥或置 clearApiKey=true。
func (svc Service) AdminUpdateChannel(actor Actor, id string, input channelssvc.AdminChannelUpdateInput) (channelssvc.AdminChannelView, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return channelssvc.AdminChannelView{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return channelssvc.AdminChannelView{}, kernel.BadRequest("渠道 ID 不能为空")
	}
	if input.ExpectedUpdatedAt.IsZero() {
		return channelssvc.AdminChannelView{}, kernel.BadRequest("缺少乐观锁版本 expectedUpdatedAt，请刷新后重试")
	}

	var updated channelsdto.ModelChannel
	err := svc.mutateCatalog(actor, "channel.update", "model_channel", id, "更新系统渠道", map[string]any{"channelId": id}, func(tx *gorm.DB) error {
		repo := channelsrepository.NewStore(tx)
		existing, found, err := repo.GetModelChannel(id)
		if err != nil {
			return err
		}
		if !found {
			return kernel.NotFound("系统渠道不存在或已删除")
		}
		existing = channelssvc.NormalizeModelChannel(existing)
		expected := input.ExpectedUpdatedAt.UTC().Truncate(time.Microsecond)
		currentUpdated := existing.UpdatedAt.UTC().Truncate(time.Microsecond)
		if !currentUpdated.Equal(expected) {
			return kernel.NewBusinessError(kernel.ReasonConflict, "该渠道已被其他管理员修改，请刷新后重试")
		}

		next := existing
		if input.Name != nil {
			next.Name = *input.Name
		}
		if input.APIFormat != nil {
			next.APIFormat = *input.APIFormat
		}
		if input.BaseURL != nil {
			next.BaseURL = *input.BaseURL
		}
		name, apiFormat, baseURL, err := channelssvc.ValidateChannelBasics(next.Name, next.APIFormat, next.BaseURL)
		if err != nil {
			return err
		}
		baseURLChanged := !channelssvc.SameChannelBaseURL(existing.BaseURL, baseURL)
		next.Name = name
		next.APIFormat = apiFormat
		next.BaseURL = baseURL

		// 密钥继承安全边界：改 baseUrl 时绝不允许隐式沿用旧密钥（APIKey 与 UploadAPIKey 实行一致的显式拦截）。
		if input.ClearAPIKey {
			next.APIKey = ""
		} else if input.APIKey != nil && strings.TrimSpace(*input.APIKey) != "" {
			next.APIKey = strings.TrimSpace(*input.APIKey)
		} else if baseURLChanged && strings.TrimSpace(existing.APIKey) != "" {
			return kernel.BadRequest("修改接口地址时不能沿用原 API Key，请重新填写或显式清空密钥")
		}

		if input.ClearUploadAPIKey {
			next.UploadAPIKey = ""
		} else if input.UploadAPIKey != nil && strings.TrimSpace(*input.UploadAPIKey) != "" {
			next.UploadAPIKey = strings.TrimSpace(*input.UploadAPIKey)
		} else if baseURLChanged && strings.TrimSpace(existing.UploadAPIKey) != "" {
			return kernel.BadRequest("修改接口地址时不能沿用原 Upload API Key，请重新填写或显式清空上传密钥")
		}

		if input.Timeout != nil {
			if *input.Timeout <= 0 {
				return kernel.BadRequest("请求超时必须大于 0 秒")
			}
			next.Timeout = *input.Timeout
		}
		if input.Enabled != nil {
			next.Enabled = *input.Enabled
		}
		if input.Remark != nil {
			next.Remark = strings.TrimSpace(*input.Remark)
		}
		if input.BridgeID != nil {
			next.BridgeID = strings.TrimSpace(*input.BridgeID)
		}
		if input.SortOrder != nil {
			next.SortOrder = *input.SortOrder
		}
		if input.MediaTransport != nil {
			normalizedTransport, transportErr := channelssvc.NormalizeMediaTransport(input.MediaTransport)
			if transportErr != nil {
				return transportErr
			}
			if normalizedTransport == nil {
				normalizedTransport = &mediaconfig.ReferenceMediaTransport{}
			}
			encoded, marshalErr := json.Marshal(normalizedTransport)
			if marshalErr != nil {
				return marshalErr
			}
			next.MediaTransport = normalizedTransport
			next.MediaTransportJSON = string(encoded)
		}

		saved, ok, err := repo.UpdateModelChannelCAS(next, currentUpdated)
		if err != nil {
			return err
		}
		if !ok {
			return kernel.NewBusinessError(kernel.ReasonConflict, "该渠道已被其他管理员修改，请刷新后重试")
		}
		rows := []channelsdto.ModelChannel{saved}
		if err := channelssvc.AttachChannelModelInventoryStats(tx, rows); err != nil {
			return err
		}
		updated = rows[0]
		return nil
	})
	if err != nil {
		return channelssvc.AdminChannelView{}, err
	}
	return channelssvc.ToAdminChannelView(updated), nil
}

// AdminDeleteChannel 单条软删渠道：先校验旗下模型不被活跃逻辑模型或在途任务占用，
// 再同事务清空加密密钥、软删本渠道下 channel_models 与价档，并写管理审计。
func (svc Service) AdminDeleteChannel(actor Actor, id string) error {
	if err := requireAdminChannelActor(actor); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return kernel.BadRequest("渠道 ID 不能为空")
	}
	err := svc.mutateCatalog(actor, "channel.delete", "model_channel", id, "删除系统渠道并清空密钥", map[string]any{"channelId": id}, func(tx *gorm.DB) error {
		deleted, err := channelsrepository.NewStore(tx).SoftDeleteModelChannelAndModelsWithUsage(id, time.Now().UTC(), svc.deps.ActiveChannelModelTasks)
		if err != nil {
			return err
		}
		if !deleted {
			return kernel.NotFound("系统渠道不存在或已删除")
		}
		return nil
	})
	if conflictErr := channelModelInUseConflictError(err, "该渠道下存在"); conflictErr != nil {
		return conflictErr
	}
	return err
}

// channelModelInUseConflictError 将仓储层 ChannelModelInUseError 统一转换为 409 Conflict，
// 同时携带 blockingLogicalModels 与 activeTaskCount 完整阻塞详情。
func channelModelInUseConflictError(err error, subject string) error {
	var inUse *channelsrepository.ChannelModelInUseError
	if !errors.As(err, &inUse) || inUse == nil {
		return nil
	}
	reasons := make([]string, 0, 2)
	details := map[string]any{}
	if len(inUse.BlockingLogicalModels) > 0 {
		labels := make([]string, 0, len(inUse.BlockingLogicalModels))
		for _, item := range inUse.BlockingLogicalModels {
			label := strings.TrimSpace(item.Name)
			if code := strings.TrimSpace(item.Code); code != "" {
				if label != "" {
					label += " (" + code + ")"
				} else {
					label = code
				}
			}
			if label != "" {
				labels = append(labels, label)
			}
		}
		reasons = append(reasons, fmt.Sprintf("%s被活跃前台逻辑模型引用的模型：%s", subject, strings.Join(labels, "、")))
		details["blockingLogicalModels"] = inUse.BlockingLogicalModels
	}
	if inUse.ActiveTaskCount > 0 {
		reasons = append(reasons, fmt.Sprintf("仍有 %d 个排队中或运行中的任务占用", inUse.ActiveTaskCount))
		details["activeTaskCount"] = inUse.ActiveTaskCount
	}
	msg := "所选对象仍被活跃前台逻辑模型或在途任务占用，无法删除"
	if len(reasons) > 0 {
		msg = strings.Join(reasons, "；") + "，无法删除"
	}
	appErr := kernel.NewBusinessError(kernel.ReasonConflict, msg)
	appErr.Details = details
	return appErr
}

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
		source, found, err := repo.GetModelChannel(id)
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
		refreshed, foundRefreshed, err := repo.GetModelChannel(saved.ID)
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
