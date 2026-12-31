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
	ctx := svc.requestContext()
	views := make([]channelssvc.AdminChannelView, 0, len(rows))
	for _, row := range rows {
		view := channelssvc.ToAdminChannelView(row)
		poolSummary := channelssvc.SummarizeChannelKeyPool(ctx, row, svc.deps.CircuitBreaker)
		view.KeyPool = &poolSummary
		views = append(views, view)
	}
	return views, nil
}

// AdminCreateChannel 单条新建系统渠道：分配 UUID，校验名称/格式/地址，直接传递结构化 Keys 切片加密落库并同事务写管理审计。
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
	initialKeys := collectBatchInputKeys(input.APIKeys, input.APIKey)
	if len(initialKeys) > maxChannelKeysBatchInput {
		return channelssvc.AdminChannelView{}, kernel.BadRequest("单次最多批量导入 100 条 API Key")
	}
	keyEntries := make([]channelsdto.ChannelAPIKey, 0, len(initialKeys))
	for _, rawKey := range initialKeys {
		keyEntries = append(keyEntries, channelsdto.ChannelAPIKey{APIKey: rawKey})
	}
	// 未显式指定 enabled 时：有密钥默认启用，无密钥默认停用，避免空密钥渠道进入调度池。
	enabled := len(initialKeys) > 0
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
		"keyCount":  len(initialKeys),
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
			Keys:               keyEntries,
			KeySelectionMode:   channelssvc.NormalizeKeySelectionMode(input.KeySelectionMode),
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
	view := channelssvc.ToAdminChannelView(created)
	poolSummary := channelssvc.SummarizeChannelKeyPool(svc.requestContext(), created, svc.deps.CircuitBreaker)
	view.KeyPool = &poolSummary
	return view, nil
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

	keyUpdateMode := strings.ToLower(strings.TrimSpace(input.APIKeyUpdateMode))
	if keyUpdateMode != "" && keyUpdateMode != channelssvc.ChannelAPIKeyUpdateModeAppend && keyUpdateMode != channelssvc.ChannelAPIKeyUpdateModeReplace {
		return channelssvc.AdminChannelView{}, kernel.BadRequest("apiKeyUpdateMode 仅支持 append 或 replace")
	}

	rawKeyInputCheck := ""
	if input.APIKey != nil {
		rawKeyInputCheck = *input.APIKey
	}
	if !input.ClearAPIKey && len(collectBatchInputKeys(input.APIKeys, rawKeyInputCheck)) > maxChannelKeysBatchInput {
		return channelssvc.AdminChannelView{}, kernel.BadRequest("单次最多批量导入 100 条 API Key")
	}

	var updated channelsdto.ModelChannel
	err := svc.mutateCatalog(actor, "channel.update", "model_channel", id, "更新系统渠道", map[string]any{"channelId": id}, func(tx *gorm.DB) error {
		repo := channelsrepository.NewStore(tx)
		existing, found, err := repo.GetModelChannelMeta(id)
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
		rawKeyInput := ""
		if input.APIKey != nil {
			rawKeyInput = *input.APIKey
		}
		incomingKeys := collectBatchInputKeys(input.APIKeys, rawKeyInput)
		hasExistingKeys := len(existing.Keys) > 0 || strings.TrimSpace(existing.APIKey) != ""
		replaceKeys := false
		if input.ClearAPIKey {
			replaceKeys = true
			incomingKeys = nil
		} else if len(incomingKeys) > 0 {
			if baseURLChanged && keyUpdateMode == channelssvc.ChannelAPIKeyUpdateModeAppend {
				return kernel.BadRequest("修改接口地址时不能追加沿用原 API Key，请使用 replace 替换或显式清空密钥")
			}
			// 显式指定 apiKeyUpdateMode 时按声明执行（replace 整池替换 / append 追加），
			// 未指定时保持兼容：修改 baseUrl 或原池 <= 1 把 Key 按替换，多 Key 池按追加。
			switch keyUpdateMode {
			case channelssvc.ChannelAPIKeyUpdateModeReplace:
				replaceKeys = true
			case channelssvc.ChannelAPIKeyUpdateModeAppend:
				replaceKeys = false
			default:
				if baseURLChanged || len(existing.Keys) <= 1 {
					replaceKeys = true
				}
			}
		} else if baseURLChanged && hasExistingKeys {
			return kernel.BadRequest("修改接口地址时不能沿用原 API Key，请重新填写或显式清空密钥")
		}

		if input.KeySelectionMode != nil {
			next.KeySelectionMode = channelssvc.NormalizeKeySelectionMode(*input.KeySelectionMode)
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

		saved, ok, err := repo.UpdateModelChannelCAS(next, currentUpdated, replaceKeys, incomingKeys)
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
	view := channelssvc.ToAdminChannelView(updated)
	poolSummary := channelssvc.SummarizeChannelKeyPool(svc.requestContext(), updated, svc.deps.CircuitBreaker)
	view.KeyPool = &poolSummary
	return view, nil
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
