package application

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	settingssvc "mfncanvas/internal/modules/settings/service"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagesvc "mfncanvas/internal/modules/storage/service"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersrepository "mfncanvas/internal/modules/users/repository"
	userssvc "mfncanvas/internal/modules/users/service"
	kernel "mfncanvas/internal/platform/kernel"
	sharedassets "mfncanvas/internal/shared/assets"
)

const maxAssetResourceKeyLookup = 200

// CurrentAssetsByResourceKeys 按稳定资源键批量查询当前用户既有素材（上限 200，单次查询返回命中集合），
// 替代前端按资源键串行分页扫描。
func (svc Service) CurrentAssetsByResourceKeys(ctx context.Context, actor usersdto.AuthUser, resourceKeys []string) ([]json.RawMessage, error) {
	if actor.ID == "" {
		return nil, errors.New(kernel.MsgLoginRequired)
	}
	uniqueInputs := userssvc.UniqueNonemptyStrings(resourceKeys)
	if len(uniqueInputs) > maxAssetResourceKeyLookup {
		return nil, kernel.NewBusinessError(kernel.ReasonInvalidArgument, "一次最多查询 200 个资源键")
	}
	if len(uniqueInputs) == 0 {
		return []json.RawMessage{}, nil
	}
	wanted := make(map[string]struct{}, len(uniqueInputs))
	exactKeys := make([]string, 0, len(uniqueInputs)*2)
	tokens := make([]string, 0, len(uniqueInputs))
	for _, raw := range uniqueInputs {
		canonical := userssvc.NormalizeAssetMediaResourceKey(raw)
		if canonical == "" {
			continue
		}
		lower := strings.ToLower(canonical)
		if !strings.HasPrefix(canonical, "resource:") && !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
			continue
		}
		wanted[canonical] = struct{}{}
		exactKeys = append(exactKeys, raw, canonical)
		if token := userssvc.AssetIdentitySearchToken(canonical); token != "" {
			tokens = append(tokens, token)
		}
	}
	if len(wanted) == 0 {
		return []json.RawMessage{}, nil
	}
	candidates, err := usersrepository.NewStore(svc.store).FindAssetsByResourceKeys(ctx, actor.ID, exactKeys, tokens)
	if err != nil {
		return nil, err
	}
	out := make([]json.RawMessage, 0, len(candidates))
	for _, candidate := range candidates {
		canonical := userssvc.AssetPrimaryResourceKey(candidate.Payload)
		if _, ok := wanted[canonical]; !ok {
			continue
		}
		if payload := userssvc.ClientAssetPayload(candidate); len(payload) > 0 {
			out = append(out, payload)
		}
	}
	return out, nil
}

// UpsertCurrentAssetJSON 创建或更新当前用户素材。引用校验、配额准入与写入共用同一事务，
// 并按 owner → 素材 → 画布 固定锁顺序串行；纯标题/标签/分类更新不触发画布引用检查。
func (svc Service) UpsertCurrentAssetJSON(actor usersdto.AuthUser, id string, raw json.RawMessage) (*usersdto.Asset, error) {
	store := svc.store
	if actor.ID == "" {
		return nil, errors.New(kernel.MsgLoginRequired)
	}
	if svc.deps.RequireStorageWritable != nil {
		if err := svc.deps.RequireStorageWritable(actor.ID); err != nil {
			return nil, err
		}
	}
	if id != "" {
		var identity struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(raw, &identity) != nil || (strings.TrimSpace(identity.ID) != "" && strings.TrimSpace(identity.ID) != id) {
			return nil, errors.New("素材 ID 与请求路径不一致")
		}
		if strings.TrimSpace(identity.ID) == "" {
			var payload map[string]any
			if json.Unmarshal(raw, &payload) == nil && payload != nil {
				payload["id"] = id
				if encoded, err := json.Marshal(payload); err == nil {
					raw = encoded
				}
			}
		}
	}
	item, err := UserAssetFromJSON(actor.ID, raw)
	if err != nil {
		return nil, err
	}
	err = svc.withQuota(actor.ID, func() error {
		return store.Transaction(func(tx *gorm.DB) error {
			if svc.deps.AssetMutationLock != nil {
				if err := svc.deps.AssetMutationLock(tx, actor.ID); err != nil {
					return err
				}
			}
			repository := usersrepository.NewStore(tx)
			if item.FolderID != "" {
				if _, err := repository.AssetFolderForUser(actor.ID, item.FolderID); err != nil {
					if errors.Is(err, gorm.ErrRecordNotFound) {
						return errors.New("素材分类不存在")
					}
					return err
				}
			}
			existing, existingErr := repository.GetAssetForUpdateTx(tx, actor.ID, item.ID)
			creating := errors.Is(existingErr, usersrepository.ErrAssetNotFound)
			if existingErr != nil && !creating {
				return existingErr
			}
			if creating {
				if identity, token, ok := userssvc.AssetRegistrationIdentity(item.Payload); ok {
					candidates, findErr := repository.FindAssetsByPrimaryResourceToken(actor.ID, token, item.ID)
					if findErr != nil {
						return findErr
					}
					for _, candidate := range candidates {
						candidateIdentity, _, candidateOK := userssvc.AssetRegistrationIdentity(candidate.Payload)
						if candidateOK && candidateIdentity == identity {
							item = candidate
							return nil
						}
					}
				}
				item.CreatedAt = kernel.DefaultString(item.CreatedAt, time.Now().UTC().Format(time.RFC3339Nano))
				if err := svc.admitStructuredAndCountsLocked(tx, actor.ID, int64(len(item.Payload)), 1); err != nil {
					return err
				}
			} else {
				item.CreatedAt = existing.CreatedAt
				if err := svc.guardAssetMutationTx(tx, actor.ID, *existing, item); err != nil {
					return err
				}
				delta := int64(len(item.Payload)) - int64(len(existing.Payload))
				if delta > 0 {
					if err := svc.admitStructuredAndCountsLocked(tx, actor.ID, delta, 0); err != nil {
						return err
					}
				}
			}
			return repository.SaveAssetRowTx(tx, &item)
		})
	})
	if err != nil {
		return nil, err
	}
	if svc.deps.Storage != nil {
		svc.deps.Storage.Invalidate(actor.ID)
	}
	return &item, nil
}

// DeleteCurrentAssets 在单一事务内删除当前用户指定素材并释放无其他引用的存储资源、失效容量缓存。
//   - purge=false（默认）：保持 AssetUseGuard 画布/历史引用保护，任一素材被画布引用时整批回滚并返回稳定 asset_in_use；
//   - purge=true（二次确认强删）：跳过画布/历史引用拦截，仍保护官方素材、跨用户资源与在途生成任务，
//     立即删除素材与不再被非画布实体引用的 resources 行并投递物理删除 outbox，秒级释放存储配额。
//
// 锁顺序严格遵循：配额锁（WithQuota）→ 账号写锁（AssetMutationLock）→ 素材行（按 ID 升序）→ 画布/资源。
func (svc Service) DeleteCurrentAssets(actor usersdto.AuthUser, ids []string, purge bool) error {
	store := svc.store
	if actor.ID == "" {
		return errors.New(kernel.MsgLoginRequired)
	}
	ids = userssvc.UniqueNonemptyStrings(ids)
	if len(ids) == 0 || len(ids) > 1000 {
		return errors.New("每次删除须提供 1–1000 个素材 ID")
	}
	err := svc.withQuota(actor.ID, func() error {
		return store.Transaction(func(tx *gorm.DB) error {
			if svc.deps.AssetMutationLock != nil {
				if err := svc.deps.AssetMutationLock(tx, actor.ID); err != nil {
					return err
				}
			}
			repository := usersrepository.NewStore(tx)
			rows, err := repository.AssetsForUserIDsForUpdateTx(tx, actor.ID, ids)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return nil
			}
			if !purge && svc.deps.AssetUseGuard != nil {
				checks := make([]AssetUseCheck, 0, len(rows))
				for _, row := range rows {
					checks = append(checks, AssetUseCheck{
						AssetID: row.ID, ResourceIDs: userssvc.AssetPrimaryResourceIDs(row.Payload), CheckHistory: true,
					})
				}
				conflicts, guardErr := svc.deps.AssetUseGuard(tx, actor.ID, checks)
				if guardErr != nil {
					return guardErr
				}
				if len(conflicts) > 0 {
					return assetInUseError(conflicts)
				}
			}
			candidateResourceIDs := collectAssetResourceIDs(rows)
			if len(candidateResourceIDs) > 0 {
				officialRefs, officialErr := storagesvc.BlockedResourceIDsTx(
					context.Background(),
					tx,
					candidateResourceIDs,
					[]string{storagedto.ResourceReferenceOwnerOfficialAsset},
					"",
					nil,
				)
				if officialErr != nil {
					return officialErr
				}
				if len(officialRefs) > 0 {
					return kernel.NewBusinessError(kernel.ReasonAssetInUse, "素材正在被官方素材库引用，暂不能删除")
				}
				if svc.deps.ActiveTaskResourceIDsTx != nil {
					activeTaskRefs, taskErr := svc.deps.ActiveTaskResourceIDsTx(tx, actor.ID, candidateResourceIDs)
					if taskErr != nil {
						return taskErr
					}
					if len(activeTaskRefs) > 0 {
						return kernel.NewBusinessError(kernel.ReasonAssetInUse, "素材正在被进行中的生成任务使用，请等待任务完成后再删除")
					}
				}
			}
			deleteIDs := make([]string, 0, len(rows))
			for _, row := range rows {
				deleteIDs = append(deleteIDs, row.ID)
			}
			if err := repository.DeleteAssetsTx(tx, actor.ID, deleteIDs); err != nil {
				return err
			}
			if len(candidateResourceIDs) > 0 {
				_, releaseErr := storagesvc.ReleaseAssetResourcesTx(tx, actor.ID, candidateResourceIDs, storagesvc.AssetResourceReleaseOptions{
					PurgeCanvasRefs:        purge,
					AllowCompletedTaskRefs: purge && svc.deps.ActiveTaskResourceIDsTx != nil,
				})
				if releaseErr != nil {
					return releaseErr
				}
			}
			return nil
		})
	})
	if err != nil {
		return err
	}
	if svc.deps.Storage != nil {
		svc.deps.Storage.Invalidate(actor.ID)
	}
	return nil
}

func collectAssetResourceIDs(rows []usersdto.Asset) []string {
	set := map[string]struct{}{}
	for _, row := range rows {
		for _, id := range userssvc.AssetPrimaryResourceIDs(row.Payload) {
			set[id] = struct{}{}
		}
		for _, id := range sharedassets.ExtractResourceIDsFromTexts(row.Payload, row.CoverURL) {
			set[id] = struct{}{}
		}
	}
	if len(set) == 0 {
		return nil
	}
	ids := make([]string, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// CleanupExpiredArchivedAssets 按稳定游标分页清理超过回收站保留期的归档素材；策略读取失败显式返回错误。
// 仍被画布引用的归档素材跳过清理并保留，游标继续越过被引用项以清理后续未被引用素材。
// 单个账号的引用检查失败（如损坏画布文档或查询故障）时该账号本轮不删除任何候选并继续处理其他账号，
// 错误汇总返回，损坏文档不会被当成“无引用”。
func (svc Service) CleanupExpiredArchivedAssets(store *gorm.DB) error {
	if svc.deps.RuntimePolicy == nil {
		return errors.New("运行时策略读取能力未配置")
	}
	policy, err := svc.deps.RuntimePolicy(store)
	if err != nil {
		return err
	}
	days := policy.RecycleBinRetentionDays
	if days <= 0 {
		return nil
	}
	cutoff := time.Now().UTC().Add(-time.Duration(days) * 24 * time.Hour).Format(time.RFC3339Nano)
	const pageSize = 100
	cursorUpdatedAt, cursorID := "", ""
	blockedUsers := map[string]bool{}
	var cleanupErrs []error
	for {
		expired, err := usersrepository.NewStore(store).FindExpiredArchivedAssetsPage(cutoff, cursorUpdatedAt, cursorID, pageSize)
		if err != nil {
			cleanupErrs = append(cleanupErrs, err)
			break
		}
		if len(expired) == 0 {
			break
		}
		last := expired[len(expired)-1]
		cursorUpdatedAt, cursorID = last.UpdatedAt, last.ID
		order := make([]string, 0)
		grouped := map[string][]string{}
		for _, asset := range expired {
			if _, seen := grouped[asset.UserID]; !seen {
				order = append(order, asset.UserID)
			}
			grouped[asset.UserID] = append(grouped[asset.UserID], asset.ID)
		}
		for _, userID := range order {
			if blockedUsers[userID] {
				continue
			}
			deleted, txErr := svc.cleanupExpiredArchivedAssetsForUser(store, userID, grouped[userID], cutoff)
			if txErr != nil {
				// 引用检查或事务失败时 fail-closed：不删除该账号任何候选，后续页也跳过该账号。
				blockedUsers[userID] = true
				cleanupErrs = append(cleanupErrs, txErr)
				continue
			}
			if deleted && svc.deps.Storage != nil {
				svc.deps.Storage.Invalidate(userID)
			}
		}
		if len(expired) < pageSize {
			break
		}
	}
	return errors.Join(cleanupErrs...)
}

func (svc Service) cleanupExpiredArchivedAssetsForUser(store *gorm.DB, userID string, assetIDs []string, cutoff string) (bool, error) {
	deleted := false
	err := store.Transaction(func(tx *gorm.DB) error {
		if svc.deps.AssetMutationLock != nil {
			if err := svc.deps.AssetMutationLock(tx, userID); err != nil {
				return err
			}
		}
		repository := usersrepository.NewStore(tx)
		rows, err := repository.AssetsForUserIDsForUpdateTx(tx, userID, assetIDs)
		if err != nil {
			return err
		}
		candidates := make([]usersdto.Asset, 0, len(rows))
		for _, row := range rows {
			if row.Status == usersdto.AssetStatusArchived && row.UpdatedAt <= cutoff {
				candidates = append(candidates, row)
			}
		}
		if len(candidates) == 0 {
			return nil
		}
		blocked := map[string]bool{}
		if svc.deps.AssetUseGuard != nil {
			checks := make([]AssetUseCheck, 0, len(candidates))
			for _, row := range candidates {
				checks = append(checks, AssetUseCheck{
					AssetID: row.ID, ResourceIDs: userssvc.AssetPrimaryResourceIDs(row.Payload), CheckHistory: true,
				})
			}
			conflicts, guardErr := svc.deps.AssetUseGuard(tx, userID, checks)
			if guardErr != nil {
				return guardErr
			}
			for _, conflict := range conflicts {
				blocked[conflict.AssetID] = true
			}
		}
		deleteIDs := make([]string, 0, len(candidates))
		for _, row := range candidates {
			if !blocked[row.ID] {
				deleteIDs = append(deleteIDs, row.ID)
			}
		}
		if len(deleteIDs) == 0 {
			return nil
		}
		deleted = true
		return repository.DeleteAssetsTx(tx, userID, deleteIDs)
	})
	return deleted, err
}

// guardAssetMutationTx 在素材更新事务内按变更类型调用画布引用检查：
// 替换主资源、变更素材类型（kind）或文本主内容变化/结构异常均校验主媒体引用（fail-closed），
// 归档同时校验主媒体/历史/预览引用；纯标题/标签变更不检查。
func (svc Service) guardAssetMutationTx(tx *gorm.DB, userID string, existing usersdto.Asset, next usersdto.Asset) error {
	if svc.deps.AssetUseGuard == nil {
		return nil
	}
	before := userssvc.AssetPrimaryResourceIDs(existing.Payload)
	after := userssvc.AssetPrimaryResourceIDs(next.Payload)
	replaced := !sameStringSet(before, after) || strings.TrimSpace(existing.Kind) != strings.TrimSpace(next.Kind)
	if !replaced && (existing.Kind == "text" || next.Kind == "text") {
		beforeText, beforeOK := userssvc.AssetPrimaryTextContent(existing.Payload)
		afterText, afterOK := userssvc.AssetPrimaryTextContent(next.Payload)
		// 任一侧无法按文本结构解析时 fail-closed 视为内容变更，防止缺失/篡改 payload.kind 绕过守卫。
		if !beforeOK || !afterOK || beforeText != afterText {
			replaced = true
		}
	}
	archived := existing.Status != usersdto.AssetStatusArchived && next.Status == usersdto.AssetStatusArchived
	if !replaced && !archived {
		return nil
	}
	conflicts, err := svc.deps.AssetUseGuard(tx, userID, []AssetUseCheck{{
		AssetID:      next.ID,
		ResourceIDs:  unionStringSets(before, after),
		CheckHistory: archived,
	}})
	if err != nil {
		return err
	}
	if len(conflicts) > 0 {
		return assetInUseError(conflicts)
	}
	return nil
}

func assetInUseError(conflicts []AssetUseConflict) *kernel.AppError {
	hasCanvas := false
	hasCardsOrVoices := false
	for _, c := range conflicts {
		if len(c.CanvasIDs) > 0 {
			hasCanvas = true
		}
		for _, scope := range c.Scopes {
			switch scope {
			case "character_card", "product_card", "user_voice":
				hasCardsOrVoices = true
			}
		}
	}
	message := "素材正在被画布使用，请先解除引用后再替换、归档或删除"
	if hasCardsOrVoices && hasCanvas {
		message = "素材正在被画布、角色卡/商品卡或个人音色库使用，请先解除引用后再替换、归档或删除"
	} else if hasCardsOrVoices {
		message = "素材正在被角色卡、商品卡或个人音色库使用，请先解除引用后再替换、归档或删除"
	}
	err := kernel.NewBusinessError(kernel.ReasonAssetInUse, message)
	if len(conflicts) > 0 {
		err.Details = map[string]any{"assets": conflicts}
	}
	return err
}

func sameStringSet(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	seen := make(map[string]int, len(left))
	for _, value := range left {
		seen[value]++
	}
	for _, value := range right {
		seen[value]--
		if seen[value] < 0 {
			return false
		}
	}
	for _, count := range seen {
		if count != 0 {
			return false
		}
	}
	return true
}

func unionStringSets(left, right []string) []string {
	seen := map[string]bool{}
	result := make([]string, 0, len(left)+len(right))
	for _, value := range append(append([]string(nil), left...), right...) {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		result = append(result, value)
	}
	return result
}

// SaveGenerationAsset 在调用方已持有账号配额锁（WithQuota）的数据库事务 tx 内幂等写入生成结果素材，
// 复用无锁结构化容量准入（admitStructuredAndCountsLocked），严禁在数据库事务内反调 WithQuota。
func (svc Service) SaveGenerationAsset(tx *gorm.DB, userID, assetID, kind, title, url string, payload map[string]any) error {
	if existing, err := usersrepository.NewStore(tx).GetAsset(userID, assetID); err == nil && existing != nil {
		return nil
	} else if err != nil && !errors.Is(err, usersrepository.ErrAssetNotFound) {
		return err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err := svc.admitStructuredAndCountsLocked(tx, userID, int64(len(raw)), 1); err != nil {
		return err
	}
	createdAt, _ := payload["createdAt"].(string)
	updatedAt, _ := payload["updatedAt"].(string)
	row := usersdto.Asset{
		ID: assetID, UserID: userID, Kind: kind, Category: "material", Status: usersdto.AssetStatusConfirmed,
		Title: title, CoverURL: url, Tags: []string{"生成"}, Payload: string(raw),
		CreatedAt: createdAt, UpdatedAt: updatedAt,
	}
	if err := usersrepository.NewStore(tx).SaveAssetRowTx(tx, &row); err != nil {
		return err
	}
	if svc.deps.Storage != nil {
		svc.deps.Storage.Invalidate(userID)
	}
	return nil
}

// AdmitStructuredAndCounts 校验结构化数据容量与素材数量配额。
func (svc Service) AdmitStructuredAndCounts(store *gorm.DB, userID string, extraPayloadBytes, extraAssetCount int64) error {
	return svc.admitStructuredAndCounts(store, userID, extraPayloadBytes, extraAssetCount)
}

// withQuota 在开启素材数据库事务前获取账号级配额锁，保持与画布/建单一致的
// 配额锁（WithQuota）→ 账号级画布锁（AssetMutationLock）→ 素材/画布行顺序。
func (svc Service) withQuota(userID string, fn func() error) error {
	if svc.deps.Storage == nil {
		return fn()
	}
	return svc.deps.Storage.WithQuota(userID, fn)
}

func (svc Service) admitStructuredAndCounts(store *gorm.DB, userID string, extraPayloadBytes, extraAssetCount int64) error {
	if svc.deps.Storage == nil {
		return errors.New("存储运行时尚未初始化")
	}
	return svc.deps.Storage.WithQuota(userID, func() error {
		return svc.admitStructuredAndCountsLocked(store, userID, extraPayloadBytes, extraAssetCount)
	})
}

// admitStructuredAndCountsLocked 在调用方已持有账号配额锁的事务内校验结构化容量与素材数量。
func (svc Service) admitStructuredAndCountsLocked(store *gorm.DB, userID string, extraPayloadBytes, extraAssetCount int64) error {
	if svc.deps.Storage == nil {
		return errors.New("存储运行时尚未初始化")
	}
	if svc.deps.RuntimePolicy == nil {
		return errors.New("运行时策略读取能力未配置")
	}
	policy, err := svc.deps.RuntimePolicy(store)
	if err != nil {
		return err
	}
	if policy.AssetCount > 0 && extraAssetCount > 0 {
		count, err := usersrepository.NewStore(store).CountAssets(userID)
		if err != nil {
			return err
		}
		if count+extraAssetCount > policy.AssetCount {
			return kernel.NewBusinessError(kernel.ReasonAssetCountExceeded, "素材数量已达上限")
		}
	}
	var canvasBytes int64
	if svc.deps.CanvasBytes != nil {
		var err error
		canvasBytes, err = svc.deps.CanvasBytes(store, userID)
		if err != nil {
			return err
		}
	}
	assetBytes, err := usersrepository.NewStore(store).SumAssetPayloadBytes(userID)
	if err != nil {
		return err
	}
	if canvasBytes+assetBytes+extraPayloadBytes > settingssvc.Megabytes(policy.StructuredDataMB) {
		return kernel.NewBusinessError(kernel.ReasonStructuredDataExceeded, "结构化数据容量不足")
	}
	return nil
}
