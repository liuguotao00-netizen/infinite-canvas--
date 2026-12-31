package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"

	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	"mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"
)

const (
	staleUnreadyCleanupMaxPages     = 256
	staleOrphanReadyCleanupMaxPages = 128
	staleOrphanReadyMinAge          = 24 * time.Hour
)

// DeleteStorageObject 在账号配额锁 + owner 锁 + 单事务 FOR UPDATE 行锁内复查 resource_references，
// 确认零引用后软删资源并投递物理删除 outbox，杜绝查引用与软删之间的 TOCTOU 竞态；
// 提交后立即失效本机及全集群用量缓存，并在事务外异步排空物理删除任务。
func (svc Service) DeleteStorageObject(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil
	}
	initial, err := storagerepository.NewStore(svc.store).GetResource(id)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		return err
	}
	actorID := ""
	hasActor := false
	if svc.deps.Users != nil {
		if actor, ok := svc.deps.Users.UserFromContext(ctx); ok {
			actorID = actor.ID
			hasActor = true
			if initial.UserID != "" && initial.UserID != actor.ID {
				return errors.New("无权删除该对象")
			}
		}
	}
	ownerKey := strings.TrimSpace(initial.UserID)
	quotaKey := ownerKey
	if quotaKey == "" {
		quotaKey = "__global__"
	}
	var (
		deleted bool
		jobs    []storagemodel.ResourceDeletionJob
	)
	err = svc.runtime().WithQuota(quotaKey, func() error {
		return svc.store.Transaction(func(tx *gorm.DB) error {
			if ownerKey != "" {
				if lockErr := storagerepository.LockResourceOwnerTx(tx, ownerKey); lockErr != nil {
					return lockErr
				}
			}
			storeTx := storagerepository.NewStore(tx)
			locked, lockErr := storeTx.GetResourceForUpdateTx(tx, id)
			if lockErr != nil {
				if errors.Is(lockErr, gorm.ErrRecordNotFound) {
					return nil
				}
				return lockErr
			}
			if hasActor && locked.UserID != "" && locked.UserID != actorID {
				return errors.New("无权删除该对象")
			}
			blocked, refErr := svc.blockedStorageResources(tx, []string{id})
			if refErr != nil {
				return refErr
			}
			if blocked[id] {
				return errors.New("资源仍被引用，无法删除")
			}
			builtJobs, jobErr := svc.buildResourceDeletionJobsWithDB(tx, []storagedto.Resource{locked})
			if jobErr != nil {
				return jobErr
			}
			if delErr := storeTx.SoftDeleteResourcesWithJobsTx(tx, []storagedto.Resource{locked}, builtJobs); delErr != nil {
				if errors.Is(delErr, gorm.ErrRecordNotFound) {
					return nil
				}
				return delErr
			}
			deleted = true
			jobs = builtJobs
			return nil
		})
	})
	if err != nil {
		return err
	}
	if deleted {
		if ownerKey != "" {
			svc.runtime().Invalidate(ownerKey)
		} else {
			svc.runtime().InvalidateAll()
		}
		svc.RefreshStorageJobBacklog()
	}
	if len(jobs) > 0 {
		count := len(jobs)
		svc.runAsync(func(parent context.Context) {
			// 后台物理删除由回调异步执行：使用 2 分钟有界上下文，并继承关停取消信号。
			jobCtx, cancel := context.WithTimeout(kernel.EnsureContext(parent), 2*time.Minute)
			defer cancel()
			svc.drainResourceDeletionJobsContext(jobCtx, count)
		})
	}
	return nil
}

// RunResourceDeletionWorker 后台排空资源物理删除 outbox，并每小时回收超时的未就绪僵尸资源、
// 过期的临时衍生媒体对象与满 24h 无主孤儿 ready 资源，ctx 取消即退出。
func (svc Service) RunResourceDeletionWorker(ctx context.Context) error {
	svc.drainResourceDeletionJobsContext(ctx, 32)
	svc.cleanupStaleUnreadyResourcesContext(ctx, 64)
	svc.cleanupExpiredEphemeralProviderMediaContext(ctx)
	svc.cleanupStaleOrphanReadyResourcesContext(ctx, 64)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	cleanupTicker := time.NewTicker(time.Hour)
	defer cleanupTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			svc.drainResourceDeletionJobsContext(ctx, 32)
		case <-cleanupTicker.C:
			svc.cleanupStaleUnreadyResourcesContext(ctx, 64)
			svc.cleanupExpiredEphemeralProviderMediaContext(ctx)
			svc.cleanupStaleOrphanReadyResourcesContext(ctx, 64)
		}
	}
}

func (svc Service) cleanupExpiredEphemeralProviderMediaContext(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	run := func(lockCtx context.Context) error {
		if _, err := cleanupExpiredEphemeralProviderMediaLocal(lockCtx, time.Now().UTC()); err != nil && lockCtx.Err() == nil {
			slog.Warn("ephemeral provider media cleanup failed", "err", err)
		}
		return nil
	}
	if svc.store == nil {
		_ = run(ctx)
		return
	}
	if _, err := database.TryWithAdvisoryLock(ctx, svc.store, "storage-ephemeral-media-cleanup", run); err != nil && ctx.Err() == nil {
		slog.Warn("ephemeral provider media cleanup advisory lock failed", "err", err)
	}
}

func (svc Service) cleanupStaleOrphanReadyResourcesContext(ctx context.Context, limit int) {
	if ctx.Err() != nil || svc.store == nil {
		return
	}
	// 多实例部署下通过 PG 独占连接咨询锁互斥扫描满 24h 的无主孤儿 ready 资源，避免并发扫表争抢行锁。
	if _, err := database.TryWithAdvisoryLock(ctx, svc.store, "storage-stale-orphan-ready-cleanup", func(lockCtx context.Context) error {
		if _, err := svc.ReleaseOrphanReadyResources(lockCtx, limit, svc.deps.IsResourceReferencedByOtherModules); err != nil && lockCtx.Err() == nil {
			slog.Warn("stale orphan ready resources cleanup failed", "err", err)
		}
		return nil
	}); err != nil && ctx.Err() == nil {
		slog.Warn("stale orphan ready resources cleanup advisory lock failed", "err", err)
	}
}

// ReleaseOrphanReadyResources 安全分批回收创建与更新均满 24h、状态为 ready、在 resource_references 中零引用
// 且通过 filterActiveFn（可选跨模块活跃引用复核）确认无主的孤儿资源：
//   - 严格只查询 storage 自有表，绝不跨层 JOIN 其他模块业务表；
//   - 单条认领严格遵守跨模块锁序（配额锁 → 事务 → owner 锁 → FOR UPDATE → 引用复核 → 软删 + outbox）；
//   - 未配置 References 端口或任一引用检查报错均 fail-closed 保留资源，提交后事务外失效缓存并排空物理删除。
func (svc Service) ReleaseOrphanReadyResources(
	ctx context.Context,
	limit int,
	filterActiveFn func(tx *gorm.DB, resourceIDs []string) (map[string]bool, error),
) (int, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil || svc.store == nil {
		return 0, ctx.Err()
	}
	if svc.deps.References == nil {
		return 0, errors.New("资源引用查询端口未配置")
	}
	if limit <= 0 {
		limit = 64
	}
	cutoff := time.Now().UTC().Add(-staleOrphanReadyMinAge)
	store := storagerepository.NewStore(svc.store).WithContext(ctx)
	cursorCreatedAt := time.Time{}
	cursorID := ""
	claimedResources, claimedJobs := 0, 0
	affectedOwners := make(map[string]struct{})

	for page := 0; page < staleOrphanReadyCleanupMaxPages; page++ {
		if ctx.Err() != nil {
			break
		}
		candidates, err := store.ListStaleOrphanReadyResources(cutoff, cursorCreatedAt, cursorID, limit)
		if err != nil {
			return claimedResources, err
		}
		if len(candidates) == 0 {
			break
		}
		last := candidates[len(candidates)-1]
		cursorCreatedAt, cursorID = last.CreatedAt, last.ID

		// 批量快速预检（不持账号锁）：过滤掉仍被引用或被跨模块活跃检查器标记的候选资源。
		candidateIDs := make([]string, 0, len(candidates))
		for _, res := range candidates {
			candidateIDs = append(candidateIDs, res.ID)
		}
		blocked, refErr := svc.blockedStorageResources(svc.store.WithContext(ctx), candidateIDs)
		if refErr != nil {
			return claimedResources, refErr
		}
		var activeByOther map[string]bool
		if filterActiveFn != nil {
			activeByOther, refErr = filterActiveFn(svc.store.WithContext(ctx), candidateIDs)
			if refErr != nil {
				return claimedResources, refErr
			}
		}

		for _, res := range candidates {
			if ctx.Err() != nil {
				break
			}
			if blocked[res.ID] || activeByOther[res.ID] {
				continue
			}
			claimed, jobCount := svc.claimStaleOrphanReadyResource(ctx, res, cutoff, filterActiveFn)
			if !claimed {
				continue
			}
			claimedResources++
			claimedJobs += jobCount
			if ownerKey := strings.TrimSpace(res.UserID); ownerKey != "" {
				affectedOwners[ownerKey] = struct{}{}
			}
		}
		if len(candidates) < limit {
			break
		}
	}
	if claimedResources == 0 {
		return 0, nil
	}
	for ownerKey := range affectedOwners {
		svc.runtime().Invalidate(ownerKey)
	}
	svc.RefreshStorageJobBacklog()
	if claimedJobs > 0 {
		svc.drainResourceDeletionJobsContext(ctx, claimedJobs)
	}
	return claimedResources, nil
}

// claimStaleOrphanReadyResource 在账号配额锁 + owner 锁 + 单事务 FOR UPDATE 内最终复核满 24h ready 孤儿资源，
// 确认仍为 ready、仍早于 cutoff、且无任何阻断引用或跨模块活跃引用后软删并登记 deletion outbox。
func (svc Service) claimStaleOrphanReadyResource(
	ctx context.Context,
	res storagedto.Resource,
	cutoff time.Time,
	filterActiveFn func(tx *gorm.DB, resourceIDs []string) (map[string]bool, error),
) (bool, int) {
	if ctx.Err() != nil {
		return false, 0
	}
	ownerKey := strings.TrimSpace(res.UserID)
	if ownerKey == "" {
		slog.Warn("跳过缺少归属用户的孤儿资源回收", "resource_id", res.ID)
		return false, 0
	}
	claimed := false
	jobCount := 0
	err := svc.runtime().WithQuota(ownerKey, func() error {
		return svc.store.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := storagerepository.LockResourceOwnerTx(tx, ownerKey); err != nil {
				return err
			}
			storeTx := storagerepository.NewStore(tx)
			locked, lockErr := storeTx.GetResourceForUpdateTx(tx, res.ID)
			if lockErr != nil {
				if errors.Is(lockErr, gorm.ErrRecordNotFound) {
					return nil
				}
				return lockErr
			}
			if locked.Status != storagedto.ResourceStatusReady || !locked.CreatedAt.Before(cutoff) || !locked.UpdatedAt.Before(cutoff) {
				return nil
			}
			blocked, refErr := svc.blockedStorageResources(tx, []string{locked.ID})
			if refErr != nil {
				return fmt.Errorf("孤儿资源引用复核失败: %w", refErr)
			}
			if blocked[locked.ID] {
				return nil
			}
			if filterActiveFn != nil {
				active, activeErr := filterActiveFn(tx, []string{locked.ID})
				if activeErr != nil {
					return fmt.Errorf("孤儿资源跨模块活跃复核失败: %w", activeErr)
				}
				if active[locked.ID] {
					return nil
				}
			}
			jobs, jobErr := svc.buildResourceDeletionJobsWithDB(tx, []storagedto.Resource{locked})
			if jobErr != nil {
				return fmt.Errorf("构建孤儿资源删除任务失败: %w", jobErr)
			}
			if delErr := storeTx.SoftDeleteResourcesWithJobsTx(tx, []storagedto.Resource{locked}, jobs); delErr != nil {
				if errors.Is(delErr, gorm.ErrRecordNotFound) {
					return nil
				}
				return delErr
			}
			claimed = true
			jobCount = len(jobs)
			return nil
		})
	})
	if err != nil {
		if !errors.Is(err, context.Canceled) && ctx.Err() == nil {
			slog.Warn("claim stale orphan ready resource failed", "resource_id", res.ID, "err", err)
		}
		return false, 0
	}
	return claimed, jobCount
}

func (svc Service) cleanupStaleUnreadyResourcesContext(ctx context.Context, limit int) {
	if ctx.Err() != nil || svc.store == nil {
		return
	}
	// 多实例部署下通过 PG 独占连接咨询锁互斥扫描超期未就绪僵尸资源，避免并发扫大表争抢行锁。
	if _, err := database.TryWithAdvisoryLock(ctx, svc.store, "storage-stale-unready-cleanup", func(lockCtx context.Context) error {
		svc.cleanupStaleUnreadyResourcesLocked(lockCtx, limit)
		return nil
	}); err != nil && ctx.Err() == nil {
		slog.Warn("stale unready resources cleanup advisory lock failed", "err", err)
	}
}

func (svc Service) cleanupStaleUnreadyResourcesLocked(ctx context.Context, limit int) {
	if ctx.Err() != nil {
		return
	}
	if limit <= 0 {
		limit = 64
	}
	cutoff := time.Now().UTC().Add(-time.Hour)
	store := storagerepository.NewStore(svc.store)
	cursorUpdatedAt := time.Time{}
	cursorID := ""
	claimedResources, claimedJobs := 0, 0
	for page := 0; page < staleUnreadyCleanupMaxPages; page++ {
		if ctx.Err() != nil {
			break
		}
		stale, err := store.ListStaleUnreadyResources(cutoff, cursorUpdatedAt, cursorID, limit)
		if err != nil {
			slog.Warn("list stale unready resources failed", "err", err)
			break
		}
		if len(stale) == 0 {
			break
		}
		last := stale[len(stale)-1]
		cursorUpdatedAt, cursorID = last.UpdatedAt, last.ID
		for _, res := range stale {
			if ctx.Err() != nil {
				break
			}
			// 快速预检不占账号锁：被引用/活跃上传占用的条目直接跳过，游标继续越过以清理后续条目。
			blocked, refErr := svc.blockedStorageResources(svc.store, []string{res.ID})
			if refErr != nil {
				// 引用查询失败必须 fail-closed，保留资源与对象，等待下次重试。
				slog.Warn("stale unready resource reference lookup failed", "resource_id", res.ID, "err", refErr)
				continue
			}
			if blocked[res.ID] {
				continue
			}
			claimed, jobCount := svc.claimStaleUnreadyResource(ctx, res, cutoff)
			if !claimed {
				continue
			}
			claimedResources++
			claimedJobs += jobCount
		}
		if len(stale) < limit {
			break
		}
	}
	if claimedResources == 0 {
		return
	}
	svc.RefreshStorageJobBacklog()
	if claimedJobs > 0 {
		// 对象删除全部在事务外由删除 outbox worker 执行，失败保留任务按退避重试。
		svc.drainResourceDeletionJobsContext(ctx, claimedJobs)
	}
}

// claimStaleUnreadyResource 在同一账号 quota 锁 + owner 事务锁 + 单事务内完成最终引用检查、条件认领与删除 outbox 登记；
// 与素材新增引用、上传完成使用相同锁顺序，只有仍未被引用且仍为 pending/failed 时才认领，提交后由调用方在事务外删除对象。
func (svc Service) claimStaleUnreadyResource(ctx context.Context, res storagedto.Resource, cutoff time.Time) (bool, int) {
	if ctx.Err() != nil {
		return false, 0
	}
	ownerKey := strings.TrimSpace(res.UserID)
	if ownerKey == "" {
		slog.Warn("跳过缺少归属用户的未就绪资源回收", "resource_id", res.ID)
		return false, 0
	}
	claimed := false
	jobCount := 0
	err := svc.runtime().WithQuota(ownerKey, func() error {
		return svc.store.Transaction(func(tx *gorm.DB) error {
			if err := storagerepository.LockResourceOwnerTx(tx, ownerKey); err != nil {
				return err
			}
			blocked, refErr := svc.blockedStorageResources(tx, []string{res.ID})
			if refErr != nil {
				return fmt.Errorf("引用查询失败: %w", refErr)
			}
			if blocked[res.ID] {
				return nil
			}
			jobs, jobErr := svc.buildResourceDeletionJobsWithDB(tx, []storagedto.Resource{res})
			if jobErr != nil {
				return fmt.Errorf("构建删除任务失败: %w", jobErr)
			}
			storeTx := storagerepository.NewStore(tx)
			ok, claimErr := storeTx.ClaimStaleUnreadyResourceWithJobsTx(tx, res.ID, cutoff, time.Now().UTC(), jobs)
			if claimErr != nil {
				return claimErr
			}
			if ok {
				claimed = true
				jobCount = len(jobs)
			}
			return nil
		})
	})
	if err != nil {
		if !errors.Is(err, context.Canceled) && ctx.Err() == nil {
			slog.Warn("claim stale unready resource failed", "resource_id", res.ID, "err", err)
		}
		return false, 0
	}
	return claimed, jobCount
}

func (svc Service) drainResourceDeletionJobsContext(ctx context.Context, limit int) {
	defer svc.RefreshStorageJobBacklog()
	owner := kernel.PrefixedID("delw")
	for index := 0; index < limit; index++ {
		if ctx.Err() != nil {
			return
		}
		job, err := storagerepository.NewStore(svc.store).ClaimNextResourceDeletionJob(owner, ResourceDeletionLease)
		if err != nil {
			slog.Warn(fmt.Sprintf("resource deletion claim: %v", err))
			return
		}
		if job == nil {
			return
		}
		// 每条物理删除使用独立有界 context，避免上游连接悬挂或请求断开影响清理与重试。
		jobCtx, cancelJob := context.WithTimeout(ctx, ResourceDeletionLease)
		err = svc.executeResourceDeletionJobContext(jobCtx, job)
		cancelJob()
		if err != nil {
			delay := ResourceDeletionRetryDelay(job.Attempts)
			if retryErr := storagerepository.NewStore(svc.store).RetryResourceDeletionJob(job.ID, owner, err.Error(), time.Now().UTC().Add(delay)); retryErr != nil {
				slog.Warn(fmt.Sprintf("resource deletion retry %s: %v", job.ID, retryErr))
			}
			continue
		}
		if err := storagerepository.NewStore(svc.store).CompleteResourceDeletionJob(job.ID, owner); err != nil {
			slog.Warn(fmt.Sprintf("resource deletion complete %s: %v", job.ID, err))
		}
	}
}

func (svc Service) executeResourceDeletionJobContext(ctx context.Context, job *storagemodel.ResourceDeletionJob) error {
	if job == nil {
		return errors.New("删除任务为空")
	}
	objectKey := strings.TrimSpace(job.ObjectKey)
	if objectKey == "" {
		return errors.New("删除任务缺少 objectKey")
	}
	if job.Endpoint == storagerepository.LocalPlaybackEndpointSentinel() {
		return DeleteLocalPlaybackObject(objectKey)
	}
	resource := storagedto.Resource{
		ID: job.ResourceID, UserID: job.UserID, Provider: job.Provider, Endpoint: job.Endpoint,
		Bucket: job.Bucket, StorageSettingID: job.StorageSettingID, ObjectKey: objectKey,
	}
	if strings.TrimSpace(job.ResourceID) != "" {
		blocked, refErr := svc.blockedStorageResources(svc.store, []string{job.ResourceID})
		if refErr != nil {
			return refErr
		}
		if blocked[job.ResourceID] {
			return errors.New("资源仍被引用，无法删除")
		}
	}
	if err := svc.deleteResourceBytesContext(ctx, resource); err != nil {
		// 临时衍生媒体对象可能已被本地目录扫除或云生命周期先行删除，缺失错误幂等视作清理完成。
		if strings.TrimSpace(job.ResourceID) == "" &&
			strings.Contains(objectKey, ephemeralProviderMediaPrefix+"/") &&
			(errors.Is(err, os.ErrNotExist) || isMissingSystemObjectErr(err)) {
			return nil
		}
		return err
	}
	return nil
}

func (svc Service) buildResourceDeletionJobs(resources []storagedto.Resource) ([]storagemodel.ResourceDeletionJob, error) {
	return buildResourceDeletionJobsTx(svc.store, resources)
}

func (svc Service) buildResourceDeletionJobsWithDB(db *gorm.DB, resources []storagedto.Resource) ([]storagemodel.ResourceDeletionJob, error) {
	return buildResourceDeletionJobsTx(db, resources)
}

// buildResourceDeletionJobsTx 在调用方连接/事务内校验对象共享计数并生成去重后的物理删除 outbox 任务；
// 仍被其他未删资源行共享同一对象身份的物理对象不会加入删除任务。
func buildResourceDeletionJobsTx(db *gorm.DB, resources []storagedto.Resource) ([]storagemodel.ResourceDeletionJob, error) {
	ids := make([]string, 0, len(resources))
	for _, resource := range resources {
		ids = append(ids, resource.ID)
	}
	physical := map[string]storagedto.Resource{}
	for _, resource := range resources {
		if strings.TrimSpace(resource.ObjectKey) == "" {
			continue
		}
		shared, err := storagerepository.NewStore(db).ResourceStorageReferenceCount(resource, ids)
		if err != nil {
			return nil, err
		}
		if shared > 0 {
			continue
		}
		physical[ResourceStorageIdentity(resource)] = resource
	}
	keys := make([]string, 0, len(physical))
	for key := range physical {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	now := time.Now().UTC()
	jobs := make([]storagemodel.ResourceDeletionJob, 0, len(keys)*2)
	for _, key := range keys {
		resource := physical[key]
		jobs = append(jobs, resourceObjectDeletionJob(resource, resource.ObjectKey, now, false))
		if resource.PlaybackStatus == storagedto.PlaybackStatusReady &&
			strings.TrimSpace(resource.PlaybackObjectKey) != "" &&
			resource.PlaybackObjectKey != resource.ObjectKey {
			localPlayback := strings.EqualFold(strings.TrimSpace(resource.Provider), "local") ||
				resource.Provider == "" || resource.Provider == LocalStorageProviderID || resource.Provider == storageProviderTypeLocal
			jobs = append(jobs, resourceObjectDeletionJob(resource, resource.PlaybackObjectKey, now, localPlayback))
		}
	}
	return jobs, nil
}

func resourceObjectDeletionJob(resource storagedto.Resource, objectKey string, now time.Time, localPlayback bool) storagemodel.ResourceDeletionJob {
	endpoint := resource.Endpoint
	if localPlayback {
		endpoint = storagerepository.LocalPlaybackEndpointSentinel()
	}
	return storagemodel.ResourceDeletionJob{
		ID: kernel.PrefixedID("rdel"), UserID: resource.UserID, ResourceID: resource.ID,
		Provider: resource.Provider, Endpoint: endpoint, Bucket: resource.Bucket,
		StorageSettingID: resource.StorageSettingID, ObjectKey: objectKey,
		Status: storagedto.ResourceDeletionStatusPending, NextAttemptAt: now,
		CreatedAt: now, UpdatedAt: now,
	}
}

func (svc Service) deleteResourceBytesContext(ctx context.Context, resource storagedto.Resource) error {
	if resource.PlaybackObjectKey != "" {
		if err := DeleteLocalPlaybackObject(resource.PlaybackObjectKey); err != nil {
			return err
		}
	}
	provider, err := svc.providerForResource(resource)
	if err != nil {
		return err
	}
	if provider.Type == storageProviderTypeLocal {
		return DeleteLocalObject(resource.ObjectKey)
	}
	return svc.deleteStorageObjectDataContext(ctx, provider, resource.ObjectKey)
}
