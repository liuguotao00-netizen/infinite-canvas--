package application

import (
	"context"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
)

const maxChannelKeysBatchInput = 100

// AcquireChannelRuntime 是多 Key 渠道的唯一运行时凭据选取入口：
//   - 先通过 GetModelChannelMeta 读取未解密的密钥元数据（零全池解密开销）；
//   - 首次派发按轮询/随机/亲和跳过已熔断与已排除 Key，异步任务轮询/取消/视频样片升成片通过 opts.PinnedKeyID 严格锁定原 Key；
//   - 选定目标 key.ID 后仅对该单把密钥按需执行 AES-GCM 解密填入 ChannelRuntime.APIKey。
func (svc Service) AcquireChannelRuntime(ctx context.Context, store *gorm.DB, channelID string, opts channelssvc.KeySelectOptions) (channelsdto.ChannelRuntime, bool, error) {
	db := store
	if db == nil {
		db = svc.store
	}
	channel, found, err := channelsrepository.NewStore(db).WithContext(ctx).GetModelChannelMeta(strings.TrimSpace(channelID))
	if err != nil || !found {
		return channelsdto.ChannelRuntime{}, found, err
	}
	if strings.TrimSpace(opts.PinnedKeyID) == "" && strings.TrimSpace(opts.PreferredKeyID) == "" &&
		strings.TrimSpace(opts.AffinityKey) != "" && svc.deps.RouteAffinity != nil && svc.deps.PolicyHolder != nil && svc.deps.PolicyHolder.Policy().AffinityEnabled {
		opts.PreferredKeyID = svc.deps.RouteAffinity.LookupKey(ctx, channel.ID, opts.AffinityKey)
	}
	rt, selectErr := svc.keySelector.SelectExecutionKey(ctx, channel, opts, svc.deps.CircuitBreaker)
	if selectErr != nil {
		return channelsdto.ChannelRuntime{}, true, selectErr
	}
	if rt.SelectedKeyID != "" && strings.TrimSpace(rt.APIKey) == "" {
		plain, decErr := channelsrepository.DecryptChannelAPIKeyByID(db.WithContext(kernel.EnsureContext(ctx)), channel.ID, rt.SelectedKeyID)
		if decErr != nil {
			return channelsdto.ChannelRuntime{}, true, decErr
		}
		rt.APIKey = plain
	}
	return rt, true, nil
}

// AdminGetChannelKeyPool 读取单渠道的脱敏密钥池列表、实时熔断剩余秒数与健康汇总。
func (svc Service) AdminGetChannelKeyPool(ctx context.Context, actor Actor, channelID string) (*channelsdto.ChannelKeyPoolResponse, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channel, err := adminSystemChannel(svc.store, channelID)
	if err != nil {
		return nil, err
	}
	return &channelsdto.ChannelKeyPoolResponse{
		ChannelID:        channel.ID,
		KeySelectionMode: channelssvc.NormalizeKeySelectionMode(channel.KeySelectionMode),
		Summary:          channelssvc.SummarizeChannelKeyPool(ctx, channel, svc.deps.CircuitBreaker),
		Keys:             channelssvc.ToAdminChannelKeyViews(ctx, channel.Keys, svc.deps.CircuitBreaker),
	}, nil
}

// AdminAddChannelKeys 向指定渠道单条或批量多行追加新 API Key（自动去重加密落库并写审计）。
func (svc Service) AdminAddChannelKeys(ctx context.Context, actor Actor, channelID string, input channelsdto.ChannelKeyBatchCreateInput) (*channelsdto.ChannelKeyPoolResponse, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, kernel.BadRequest("渠道 ID 不能为空")
	}
	plainKeys := collectBatchInputKeys(input.APIKeys, input.RawText)
	if len(plainKeys) == 0 {
		return nil, kernel.BadRequest("请至少填写一条有效的 API Key")
	}
	if len(plainKeys) > maxChannelKeysBatchInput {
		return nil, kernel.BadRequest("单次最多批量导入 100 条 API Key")
	}
	namePrefix := strings.TrimSpace(input.Name)
	if len([]rune(namePrefix)) > 80 {
		return nil, kernel.BadRequest("密钥备注名不能超过 80 个字符")
	}

	auditMeta := map[string]any{
		"channelId":  channelID,
		"inputSize":  len(plainKeys),
		"addedCount": 0,
	}
	err := svc.mutateCatalog(actor, "channel.keys.add", "model_channel", channelID, "追加渠道 API Key", auditMeta, func(tx *gorm.DB) error {
		if _, found, err := channelsrepository.NewStore(tx).GetModelChannelMeta(channelID); err != nil {
			return err
		} else if !found {
			return kernel.NotFound("系统渠道不存在或已删除")
		}
		created, addErr := channelsrepository.AddChannelAPIKeysTx(tx, channelID, namePrefix, plainKeys)
		if addErr != nil {
			return addErr
		}
		auditMeta["addedCount"] = len(created)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return svc.AdminGetChannelKeyPool(ctx, actor, channelID)
}

// AdminUpdateChannelKey 更新单把 Key 的备注名或启停状态；手动启用时立即清除熔断冷却。
func (svc Service) AdminUpdateChannelKey(ctx context.Context, actor Actor, channelID, keyID string, input channelsdto.ChannelKeyUpdateInput) (*channelsdto.ChannelKeyPoolResponse, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	keyID = strings.TrimSpace(keyID)
	if channelID == "" || keyID == "" {
		return nil, kernel.BadRequest("渠道 ID 与密钥 ID 不能为空")
	}
	if input.Name != nil && len([]rune(strings.TrimSpace(*input.Name))) > 80 {
		return nil, kernel.BadRequest("密钥备注名不能超过 80 个字符")
	}
	if input.Status != nil {
		s := strings.TrimSpace(*input.Status)
		if s != channelsdto.ChannelKeyStatusActive && s != channelsdto.ChannelKeyStatusDisabled {
			return nil, kernel.BadRequest("密钥状态仅支持 active 或 disabled")
		}
	}
	err := svc.mutateCatalog(actor, "channel.keys.update", "model_channel", channelID, "更新渠道 API Key 状态", map[string]any{
		"channelId": channelID,
		"keyId":     keyID,
	}, func(tx *gorm.DB) error {
		_, found, updErr := channelsrepository.NewStore(tx).UpdateChannelAPIKey(ctx, channelID, keyID, input.Name, input.Status)
		if updErr != nil {
			return updErr
		}
		if !found {
			return kernel.NotFound("渠道密钥不存在")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if input.Status != nil && strings.TrimSpace(*input.Status) == channelsdto.ChannelKeyStatusActive {
		if svc.deps.CircuitBreaker != nil {
			svc.deps.CircuitBreaker.ClearKeyCircuit(ctx, keyID)
		}
		if m := svc.metrics(); m != nil {
			m.IncChannelKeyEvent("recovered")
		}
	}
	return svc.AdminGetChannelKeyPool(ctx, actor, channelID)
}

// AdminDeleteChannelKey 物理删除单把渠道 API Key 并清理对应熔断键；若仍有在途任务绑定该 Key 则返回 409 Conflict 阻断。
func (svc Service) AdminDeleteChannelKey(ctx context.Context, actor Actor, channelID, keyID string) (*channelsdto.ChannelKeyPoolResponse, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	keyID = strings.TrimSpace(keyID)
	if channelID == "" || keyID == "" {
		return nil, kernel.BadRequest("渠道 ID 与密钥 ID 不能为空")
	}
	err := svc.mutateCatalog(actor, "channel.keys.delete", "model_channel", channelID, "删除渠道 API Key", map[string]any{
		"channelId": channelID,
		"keyId":     keyID,
	}, func(tx *gorm.DB) error {
		if svc.deps.CountActiveTasksUsingChannelKey != nil {
			activeCount, countErr := svc.deps.CountActiveTasksUsingChannelKey(tx, keyID)
			if countErr != nil {
				return countErr
			}
			if activeCount > 0 {
				return kernel.NewBusinessError(kernel.ReasonConflict, "该密钥仍被在途任务绑定，请先停用待在途任务结束后再删除")
			}
		}
		deleted, delErr := channelsrepository.NewStore(tx).DeleteChannelAPIKey(ctx, channelID, keyID)
		if delErr != nil {
			return delErr
		}
		if !deleted {
			return kernel.NotFound("渠道密钥不存在")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if svc.deps.CircuitBreaker != nil {
		svc.deps.CircuitBreaker.ClearKeyCircuit(ctx, keyID)
	}
	return svc.AdminGetChannelKeyPool(ctx, actor, channelID)
}

// AdminRecoverChannelKeys 一键恢复指定渠道下全部自动停用（auto_disabled）的 Key 并清除所有单 Key 与整渠熔断。
func (svc Service) AdminRecoverChannelKeys(ctx context.Context, actor Actor, channelID string) (*channelsdto.ChannelKeyPoolResponse, error) {
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channelID = strings.TrimSpace(channelID)
	if channelID == "" {
		return nil, kernel.BadRequest("渠道 ID 不能为空")
	}
	var allKeyIDs []string
	var recoveredIDs []string
	err := svc.mutateCatalog(actor, "channel.keys.recover", "model_channel", channelID, "一键恢复渠道异常 API Key", map[string]any{
		"channelId": channelID,
	}, func(tx *gorm.DB) error {
		repo := channelsrepository.NewStore(tx)
		channel, found, getErr := repo.GetModelChannelMeta(channelID)
		if getErr != nil {
			return getErr
		}
		if !found {
			return kernel.NotFound("系统渠道不存在或已删除")
		}
		for _, k := range channel.Keys {
			allKeyIDs = append(allKeyIDs, k.ID)
		}
		var recErr error
		recoveredIDs, recErr = repo.RecoverAutoDisabledKeysByChannel(ctx, channelID)
		return recErr
	})
	if err != nil {
		return nil, err
	}
	if svc.deps.CircuitBreaker != nil {
		svc.deps.CircuitBreaker.ClearChannelCircuit(ctx, channelID)
		for _, id := range allKeyIDs {
			svc.deps.CircuitBreaker.ClearKeyCircuit(ctx, id)
		}
	}
	if len(recoveredIDs) > 0 {
		if m := svc.metrics(); m != nil {
			for range recoveredIDs {
				m.IncChannelKeyEvent("recovered")
			}
		}
	}
	return svc.AdminGetChannelKeyPool(ctx, actor, channelID)
}

func collectBatchInputKeys(list []string, rawText string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(list))
	for _, raw := range list {
		for _, item := range channelsrepository.ParseRawAPIKeys(raw) {
			if !seen[item] {
				seen[item] = true
				out = append(out, item)
			}
		}
	}
	for _, item := range channelsrepository.ParseRawAPIKeys(rawText) {
		if !seen[item] {
			seen[item] = true
			out = append(out, item)
		}
	}
	return out
}
