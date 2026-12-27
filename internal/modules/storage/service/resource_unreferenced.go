package service

import (
	"context"
	"errors"
	"log/slog"
	"sort"
	"strings"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	kernel "mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
)

// ResourceReleaseOutcome 是系统回收无引用资源的结果。
type ResourceReleaseOutcome string

const (
	// ResourceReleaseDeleted 已软删资源并写入删除 outbox。
	ResourceReleaseDeleted ResourceReleaseOutcome = "deleted"
	// ResourceReleaseRetained 仍被业务引用，保留对象。
	ResourceReleaseRetained ResourceReleaseOutcome = "retained"
	// ResourceReleaseMissing 资源不存在或已删除，视为幂等完成。
	ResourceReleaseMissing ResourceReleaseOutcome = "missing"
)

// ResourceReleaseResult 是单事务批量复核并回收无引用资源的结果：
// Deleted 为已软删并进入删除 outbox 的资源；Retained 仍被其他画布/素材/任务/历史引用；
// Missing 不存在或已删除；SkippedForeign 为不属于当前归属者或缺少归属者的资源（仅记日志跳过，不阻断批次）。
type ResourceReleaseResult struct {
	Deleted        []string
	Retained       []string
	Missing        []string
	SkippedForeign []string
	DeletionJobs   int
}

// ReleaseUnreferencedResourcesTx 在调用方已持有的账号配额锁 + 账号 owner 锁 + 外层事务内，
// 对候选资源逐个复核其他画布、素材、任务、日志/工作流历史引用，只对仍无引用原件软删资源并登记现有
// resource_deletion_jobs outbox；共享同一对象身份的其他资源行只释放本次引用而不重复登记对象删除。
// 遇到跨归属或无主资源时记录日志并跳过，不越权删除也不阻断整批到期画布回收；
// 任何引用查询失败都会返回错误回滚外层事务；本方法绝不执行对象字节删除或外部调用，实际对象由删除 worker 事务外回收。
func (svc Service) ReleaseUnreferencedResourcesTx(tx *gorm.DB, ownerKey string, resourceIDs []string) (ResourceReleaseResult, error) {
	result := ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}
	if tx == nil {
		return result, errors.New("缺失资源回执事务")
	}
	ownerKey = strings.TrimSpace(ownerKey)
	if ownerKey == "" {
		return result, kernel.BadRequest("资源归属键无效")
	}
	ids := normalizeResourceIDs(resourceIDs)
	if len(ids) == 0 {
		return result, nil
	}
	storeTx := storagerepository.NewStore(tx)
	resourcesByID, err := storeTx.GetResourcesByIDs(ids)
	if err != nil {
		return ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}, err
	}
	ownedIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		current, exists := resourcesByID[id]
		if !exists {
			result.Missing = append(result.Missing, id)
			continue
		}
		resourceOwner := strings.TrimSpace(current.UserID)
		if resourceOwner == "" || resourceOwner != ownerKey {
			slog.Warn("跳过非当前归属或无主资源回收，避免越权删除或阻断批次",
				"owner_key", ownerKey, "resource_id", id, "resource_user_id", resourceOwner)
			result.SkippedForeign = append(result.SkippedForeign, id)
			continue
		}
		ownedIDs = append(ownedIDs, id)
	}
	if len(ownedIDs) == 0 {
		return result, nil
	}
	blockedByID, refErr := svc.blockedStorageResources(tx, ownedIDs)
	if refErr != nil {
		return ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}, refErr
	}
	toDelete := make([]storagedto.Resource, 0, len(ownedIDs))
	for _, id := range ownedIDs {
		if blockedByID[id] {
			result.Retained = append(result.Retained, id)
			continue
		}
		result.Deleted = append(result.Deleted, id)
		toDelete = append(toDelete, resourcesByID[id])
	}
	if len(toDelete) == 0 {
		return result, nil
	}
	jobs, jobErr := svc.buildResourceDeletionJobsWithDB(tx, toDelete)
	if jobErr != nil {
		return ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}, jobErr
	}
	if softErr := storeTx.SoftDeleteResourcesWithJobsTx(tx, toDelete, jobs); softErr != nil {
		return ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}, softErr
	}
	result.DeletionJobs = len(jobs)
	return result, nil
}

// AssetResourceReleaseOptions 控制素材删除后同事务释放底层存储资源的引用策略。
type AssetResourceReleaseOptions struct {
	// PurgeCanvasRefs 为 true 表示用户二次确认强制删除，跳过画布文档与画布历史版本对资源的拦截，
	// 并在释放该资源时同事务剥离该用户的画布/画布版本引用索引（旧画布断链由画布加载/保存修复）。
	PurgeCanvasRefs bool
	// AllowCompletedTaskRefs 为 true 表示调用方已在同事务确认候选资源未被在途任务引用，
	// 剩余的 task 引用属于已终态生成历史，允许一并释放并剥离该用户的历史任务引用索引。
	AllowCompletedTaskRefs bool
}

// ReleaseAssetResourcesTx 在素材删除同一外层事务（已持账号配额锁 + owner 锁，且待删素材与 asset 引用已删除）中，
// 检查候选资源剩余引用：跨用户资源与仍被其他素材/技能/工作流/用户配置/请求日志等非画布实体引用的资源一律保留；
// 不再被引用的当前用户资源立即软删 status=deleted 并投递物理删除 outbox，实现存储配额秒级释放。
func ReleaseAssetResourcesTx(tx *gorm.DB, ownerKey string, resourceIDs []string, opts AssetResourceReleaseOptions) (ResourceReleaseResult, error) {
	result := ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}
	if tx == nil {
		return result, errors.New("缺失资源回执事务")
	}
	ownerKey = strings.TrimSpace(ownerKey)
	if ownerKey == "" {
		return result, kernel.BadRequest("资源归属键无效")
	}
	ids := normalizeResourceIDs(resourceIDs)
	if len(ids) == 0 {
		return result, nil
	}
	storeTx := storagerepository.NewStore(tx)
	resourcesByID, err := storeTx.GetResourcesByIDs(ids)
	if err != nil {
		return ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}, err
	}
	ownedIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		current, exists := resourcesByID[id]
		if !exists {
			result.Missing = append(result.Missing, id)
			continue
		}
		resourceOwner := strings.TrimSpace(current.UserID)
		if resourceOwner == "" || resourceOwner != ownerKey {
			slog.Warn("跳过非当前归属或无主素材资源回收，避免越权删除",
				"owner_key", ownerKey, "resource_id", id, "resource_user_id", resourceOwner)
			result.SkippedForeign = append(result.SkippedForeign, id)
			continue
		}
		ownedIDs = append(ownedIDs, id)
	}
	if len(ownedIDs) == 0 {
		return result, nil
	}
	var ignoreOwnerTypes []string
	if opts.PurgeCanvasRefs {
		ignoreOwnerTypes = []string{
			storagedto.ResourceReferenceOwnerCanvasProject,
			storagedto.ResourceReferenceOwnerCanvasMediaVersion,
		}
		if opts.AllowCompletedTaskRefs {
			ignoreOwnerTypes = append(ignoreOwnerTypes, storagedto.ResourceReferenceOwnerTask)
		}
	}
	txCtx := context.Background()
	if tx.Statement != nil && tx.Statement.Context != nil {
		txCtx = tx.Statement.Context
	}
	retainedByID, refErr := storeTx.BlockedResourceIDs(
		txCtx,
		tx,
		ownedIDs,
		storagedto.StorageBlockingReferenceOwnerTypes(),
		ownerKey,
		ignoreOwnerTypes,
	)
	if refErr != nil {
		return ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}, refErr
	}
	toDelete := make([]storagedto.Resource, 0, len(ownedIDs))
	deletedIDs := make([]string, 0, len(ownedIDs))
	for _, id := range ownedIDs {
		if retainedByID[id] {
			result.Retained = append(result.Retained, id)
			continue
		}
		result.Deleted = append(result.Deleted, id)
		deletedIDs = append(deletedIDs, id)
		toDelete = append(toDelete, resourcesByID[id])
	}
	if len(toDelete) == 0 {
		return result, nil
	}
	if opts.PurgeCanvasRefs {
		detachedTypes := []string{
			storagedto.ResourceReferenceOwnerCanvasProject,
			storagedto.ResourceReferenceOwnerCanvasMediaVersion,
		}
		if opts.AllowCompletedTaskRefs {
			detachedTypes = append(detachedTypes, storagedto.ResourceReferenceOwnerTask)
		}
		if err := storeTx.DeleteResourceReferencesByResourcesAndOwnerTypesTx(
			txCtx, tx, ownerKey, deletedIDs, detachedTypes,
		); err != nil {
			return ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}, err
		}
	}
	jobs, jobErr := buildResourceDeletionJobsTx(tx, toDelete)
	if jobErr != nil {
		return ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}, jobErr
	}
	if softErr := storeTx.SoftDeleteResourcesWithJobsTx(tx, toDelete, jobs); softErr != nil {
		return ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}, softErr
	}
	result.DeletionJobs = len(jobs)
	return result, nil
}

// ListAssetIDsByResourcesTx 在调用方事务内查询指定用户关联给定资源 ID 集合的全部素材 ID（按资源分组并按素材 ID 升序排列），
// 供画布保存修复重绑已删除复用素材时使用。
func ListAssetIDsByResourcesTx(tx *gorm.DB, ownerKey string, resourceIDs []string) (map[string][]string, error) {
	out := make(map[string][]string)
	if tx == nil {
		return out, nil
	}
	ownerKey = strings.TrimSpace(ownerKey)
	ids := normalizeResourceIDs(resourceIDs)
	if ownerKey == "" || len(ids) == 0 {
		return out, nil
	}
	txCtx := context.Background()
	if tx.Statement != nil && tx.Statement.Context != nil {
		txCtx = tx.Statement.Context
	}
	refs, err := storagerepository.NewStore(tx).ListResourceReferencesByResourcesTx(
		txCtx, tx, ownerKey, storagedto.ResourceReferenceOwnerAsset, ids, 500,
	)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]map[string]struct{}, len(ids))
	for _, ref := range refs {
		resID := strings.TrimSpace(ref.ResourceID)
		assetID := strings.TrimSpace(ref.OwnerID)
		if resID == "" || assetID == "" {
			continue
		}
		if seen[resID] == nil {
			seen[resID] = make(map[string]struct{})
		}
		if _, dup := seen[resID][assetID]; dup {
			continue
		}
		seen[resID][assetID] = struct{}{}
		out[resID] = append(out[resID], assetID)
	}
	for resID := range out {
		sort.Strings(out[resID])
	}
	return out, nil
}

func normalizeResourceIDs(resourceIDs []string) []string {
	seen := map[string]struct{}{}
	ids := make([]string, 0, len(resourceIDs))
	for _, raw := range resourceIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// ReleaseUnreferencedResources 在账号配额锁 + owner 事务锁 + 单事务内批量复核并回收指定归属者已脱引的候选资源。
// 严格遵循跨模块锁序（配额锁在事务外，owner 锁在事务内最前），仅软删无阻断引用的资源并登记 deletion outbox；
// 仍被画布/素材/官方素材/任务/工作流/日志引用的资源完整保留，提交后刷新配额缓存与删除队列指标。
func (svc Service) ReleaseUnreferencedResources(ctx context.Context, ownerKey string, resourceIDs []string) (ResourceReleaseResult, error) {
	ownerKey = strings.TrimSpace(ownerKey)
	if ownerKey == "" {
		return ResourceReleaseResult{}, kernel.BadRequest("资源归属键无效")
	}
	ids := normalizeResourceIDs(resourceIDs)
	if len(ids) == 0 {
		return ResourceReleaseResult{Deleted: []string{}, Retained: []string{}, Missing: []string{}, SkippedForeign: []string{}}, nil
	}
	store := storagerepository.NewStore(svc.store).WithContext(ctx)
	var result ResourceReleaseResult
	err := svc.runtime().WithQuota(ownerKey, func() error {
		return store.DB().Transaction(func(tx *gorm.DB) error {
			if err := storagerepository.LockResourceOwnerTx(tx, ownerKey); err != nil {
				return err
			}
			released, releaseErr := svc.ReleaseUnreferencedResourcesTx(tx, ownerKey, ids)
			if releaseErr != nil {
				return releaseErr
			}
			result = released
			return nil
		})
	})
	if err != nil {
		return ResourceReleaseResult{}, err
	}
	if len(result.Deleted) > 0 {
		svc.runtime().Invalidate(ownerKey)
		svc.RefreshStorageJobBacklog()
	}
	return result, nil
}

// ReleaseUnreferencedResource 在账号配额锁 + owner 事务锁 + 单事务内完成最终引用检查并软删资源、写入 resource_deletion_jobs。
// 引用查询失败返回错误且不删除；仍被引用返回 retained；对象删除由删除 outbox worker 在事务外执行，不在本方法内调用云 SDK。
func (svc Service) ReleaseUnreferencedResource(ctx context.Context, userID, resourceID string) (ResourceReleaseOutcome, error) {
	resourceID = strings.TrimSpace(resourceID)
	userID = strings.TrimSpace(userID)
	if resourceID == "" {
		return ResourceReleaseMissing, nil
	}
	store := storagerepository.NewStore(svc.store).WithContext(ctx)
	resource, err := store.GetResource(resourceID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ResourceReleaseMissing, nil
		}
		return "", err
	}
	ownerKey := strings.TrimSpace(resource.UserID)
	if ownerKey == "" {
		return "", kernel.BadRequest("资源缺少有效归属，拒绝回收")
	}
	if userID != "" && ownerKey != userID {
		return "", kernel.Forbidden("无权回收该资源")
	}
	result, err := svc.ReleaseUnreferencedResources(ctx, ownerKey, []string{resourceID})
	if err != nil {
		return "", err
	}
	switch {
	case len(result.Deleted) > 0:
		return ResourceReleaseDeleted, nil
	case len(result.Retained) > 0:
		return ResourceReleaseRetained, nil
	default:
		return ResourceReleaseMissing, nil
	}
}
