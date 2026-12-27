package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"gorm.io/gorm"

	storageMod "mfncanvas/internal/modules/storage"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagerepository "mfncanvas/internal/modules/storage/repository"
	audit "mfncanvas/internal/platform/audit"
	"mfncanvas/internal/platform/config"
	kernel "mfncanvas/internal/platform/kernel"
)

// newResourceOffloadJob 构造补传任务与幂等重置字段，同时写入本实例 origin_instance_id 实现节点亲和。
func newResourceOffloadJob(resourceID, userID, localKey, providerID, locationID, endpoint, bucket, objectKey string, size int64) (*storagedto.ResourceOffloadJob, map[string]any) {
	now := time.Now().UTC()
	originInstanceID := config.InstanceID()
	job := &storagedto.ResourceOffloadJob{
		ID: kernel.PrefixedID("offload"), ResourceID: resourceID, UserID: userID, LocalObjectKey: localKey,
		OriginInstanceID: originInstanceID, Size: size,
		TargetProvider: providerID, TargetStorageSettingID: locationID, TargetEndpoint: endpoint, TargetBucket: bucket,
		TargetObjectKey: objectKey, Status: storagedto.ResourceOffloadPending, NextAttemptAt: now,
		CreatedAt: now, UpdatedAt: now,
	}
	assign := map[string]any{
		"status": storagedto.ResourceOffloadPending, "next_attempt_at": now, "updated_at": now, "attempts": 0,
		"origin_instance_id": originInstanceID,
		"target_provider":    providerID, "target_storage_setting_id": locationID, "target_endpoint": endpoint, "target_bucket": bucket,
		"target_object_key": objectKey, "local_object_key": localKey, "size": size, "user_id": userID,
		"last_error": "", "last_error_code": "", "lease_owner": "", "lease_expires_at": nil,
		"local_playback_key": "", "local_delete_after": nil, "local_deleted_at": nil,
	}
	return job, assign
}

// EnqueueResourceOffload 在对象存储主存失败后登记 Resource 补传任务，同一资源唯一。
func (svc Service) EnqueueResourceOffload(resourceID, userID, localKey, providerID, locationID, endpoint, bucket, objectKey string, size int64) error {
	storageSetting, err := svc.loadStorageSettings()
	if err != nil {
		return err
	}
	storageSetting = NormalizePrivateStorageSetting(storageSetting)
	if storageSetting.OffloadEnabled != nil && !*storageSetting.OffloadEnabled {
		return StorageCapacityError(kernel.ReasonStorageOffloadBudget, "本地补传已关闭")
	}
	job, assign := newResourceOffloadJob(resourceID, userID, localKey, providerID, locationID, endpoint, bucket, objectKey, size)
	err = storagerepository.NewStore(svc.store).EnqueueResourceOffloadJob(job, assign)
	if err == nil {
		svc.RefreshStorageJobBacklog()
	}
	return err
}

// RunResourceOffloadWorker 后台轮询补传队列，ctx 取消即退出；启动时先恢复上次进程异常残留的转码中记录。
func (svc Service) RunResourceOffloadWorker(ctx context.Context) error {
	_, _ = RecoverStuckPlaybackTranscodes(svc.store)
	workerID := kernel.PrefixedID("offload-worker")
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			for i := 0; i < 10; i++ {
				if err := svc.processOneResourceOffloadJobContext(ctx, workerID); err != nil {
					slog.Warn(fmt.Sprintf("resource offload: %v", err))
					break
				}
			}
			svc.reapStaleOrphanOffloadJobs()
			svc.RefreshStorageJobBacklog()
			CleanupResourceOffloadLocals(svc.store)
		}
	}
}

const staleOrphanOffloadTimeout = 24 * time.Hour

// reapStaleOrphanOffloadJobs 对滞留超过 24 小时的异机失主补传任务执行超时收敛并输出告警日志。
func (svc Service) reapStaleOrphanOffloadJobs() {
	cutoff := time.Now().UTC().Add(-staleOrphanOffloadTimeout)
	count, err := storagerepository.NewStore(svc.store).FailStaleOrphanOffloadJobs(cutoff, config.InstanceID(), 100)
	if err != nil {
		slog.Warn("reap stale orphan offload jobs failed", "err", err)
		return
	}
	if count > 0 {
		slog.Warn("reaped stale orphan resource offload jobs exceeding 24h", "count", count, "cutoff", cutoff.Format(time.RFC3339))
	}
}

func (svc Service) processOneResourceOffloadJobContext(ctx context.Context, workerID string) error {
	now := time.Now().UTC()
	job, attempts, err := storagerepository.NewStore(svc.store).ClaimNextResourceOffloadJob(now, now.Add(15*time.Minute), workerID, config.InstanceID())
	if err != nil || job == nil {
		return err
	}
	resource, getErr := storagerepository.NewStore(svc.store).GetResource(job.ResourceID)
	if getErr != nil && !errors.Is(getErr, gorm.ErrRecordNotFound) {
		return MarkResourceOffloadRetry(svc.store, job, attempts, "resource_read", getErr.Error())
	}
	if getErr != nil || resource.UserID != job.UserID || resource.Status != storagedto.ResourceStatusReady || !ResourceStoredLocally(resource.Provider) || resource.ObjectKey != job.LocalObjectKey {
		RemoveUnreferencedLocalObject(svc.store, job.LocalObjectKey, job.LocalPlaybackKey)
		return FinishResourceOffload(svc.store, job, storagedto.ResourceOffloadCancelled, "资源已删除或已不使用这份本地文件")
	}
	if resource.PlaybackStatus == storagedto.PlaybackStatusProcessing {
		return DeferResourceOffload(svc.store, job, "playback_processing", "等待播放副本转码完成", 30*time.Second)
	}
	localPath, err := LocalObjectPath(job.LocalObjectKey)
	if err != nil {
		return MarkResourceOffloadFailed(svc.store, job, attempts, "local_path", err.Error())
	}
	info, err := os.Stat(localPath)
	if err != nil {
		if os.IsNotExist(err) {
			return MarkResourceOffloadFailed(svc.store, job, attempts, "local_missing", "本地兜底文件不存在")
		}
		return MarkResourceOffloadRetry(svc.store, job, attempts, "local_stat", err.Error())
	}
	if info.IsDir() {
		return MarkResourceOffloadFailed(svc.store, job, attempts, "local_invalid", "本地兜底路径为目录")
	}
	provider, ok := svc.providerFromLocationID(job.TargetStorageSettingID)
	if !ok {
		return MarkResourceOffloadFailed(svc.store, job, attempts, "provider_missing", "target provider unavailable")
	}
	contentType := strings.TrimSpace(resource.MimeType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	// putStorageObjectStreamContext 内部已统一接入 svc.deps.Runtime.Write 熔断器，此处不再重复嵌套熔断。
	err = svc.putStorageObjectStreamContext(ctx, provider, job.TargetObjectKey, contentType, info.Size(), func() (io.ReadCloser, error) {
		return os.Open(localPath)
	})
	if storageMod.IsCircuitOpen(err) {
		return MarkResourceOffloadRetry(svc.store, job, attempts, "circuit_open", ErrStorageCircuitOpen.Error())
	}
	if err != nil {
		return MarkResourceOffloadRetry(svc.store, job, attempts, "put_target", err.Error())
	}
	playbackKey := ""
	if resource.PlaybackStatus == storagedto.PlaybackStatusReady {
		playbackKey = resource.PlaybackObjectKey
	}
	switched, err := storagerepository.NewStore(svc.store).SwitchResourceOffloadToCloud(
		job.ResourceID, job.UserID, job.LocalObjectKey, job,
		kernel.FirstNonBlankRaw(provider.Vendor, provider.Type, provider.ID), time.Now().UTC(),
	)
	if err != nil {
		return MarkResourceOffloadRetry(svc.store, job, attempts, "cas_switch", err.Error())
	}
	if !switched {
		providerName := kernel.FirstNonBlankRaw(provider.Vendor, provider.Type, provider.ID)
		adopted, refErr := storagerepository.NewStore(svc.store).ResourceStorageIdentityReferenced(
			providerName, job.TargetEndpoint, job.TargetBucket, job.TargetObjectKey,
		)
		if refErr != nil {
			return MarkResourceOffloadRetry(svc.store, job, attempts, "cas_reference", refErr.Error())
		}
		if !adopted {
			// 目标对象未被任何未删除资源采用：登记独立孤儿删除任务，失败由删除 worker 重试，
			// 即使进程重启也不会误删已被采用的对象。
			orphan := storagedto.Resource{
				UserID: job.UserID, Provider: providerName, Endpoint: job.TargetEndpoint, Bucket: job.TargetBucket,
				StorageSettingID: job.TargetStorageSettingID, ObjectKey: job.TargetObjectKey,
			}
			orphanJob := resourceObjectDeletionJob(orphan, orphan.ObjectKey, time.Now().UTC(), false)
			if enqueueErr := storagerepository.NewStore(svc.store).CreateResourceDeletionJob(&orphanJob); enqueueErr != nil {
				return MarkResourceOffloadRetry(svc.store, job, attempts, "orphan_enqueue", enqueueErr.Error())
			}
			svc.RefreshStorageJobBacklog()
		}
		svc.cleanupOffloadLocalCopy(job, playbackKey)
		return FinishResourceOffload(svc.store, job, storagedto.ResourceOffloadCancelled, "上传完成时资源已变化")
	}
	deleteAfter := now.Add(ResourceOffloadLocalRetention)
	_, err = storagerepository.NewStore(svc.store).UpdateResourceOffloadJobFenced(job.ID, job.LeaseOwner, map[string]any{
		"status": storagedto.ResourceOffloadDone, "attempts": attempts, "updated_at": time.Now().UTC(),
		"last_error": "", "last_error_code": "", "lease_owner": "", "lease_expires_at": nil,
		"local_playback_key": playbackKey, "local_delete_after": deleteAfter,
	})
	return err
}

// cleanupOffloadLocalCopy 清理补传 CAS 冲突后不再被本地资源引用的旧本地副本；
// 删除失败时登记删除 outbox 保留可重试事实，不影响已切换/已采用的对象。
func (svc Service) cleanupOffloadLocalCopy(job *storagedto.ResourceOffloadJob, playbackKey string) {
	if strings.TrimSpace(job.LocalObjectKey) == "" {
		return
	}
	repo := storagerepository.NewStore(svc.store)
	referenced, err := repo.ResourceLocalObjectReferenced(job.LocalObjectKey)
	if err != nil || referenced {
		return
	}
	if RemoveUnreferencedLocalObject(svc.store, job.LocalObjectKey, playbackKey) {
		return
	}
	now := time.Now().UTC()
	orphan := storagedto.Resource{UserID: job.UserID, Provider: "local", ObjectKey: job.LocalObjectKey}
	originalJob := resourceObjectDeletionJob(orphan, job.LocalObjectKey, now, false)
	if err := repo.CreateResourceDeletionJob(&originalJob); err != nil {
		slog.Warn("offload local orphan deletion enqueue failed", "job_id", job.ID, "err", err)
	}
	if playbackKey != "" {
		playbackJob := resourceObjectDeletionJob(orphan, playbackKey, now, true)
		if err := repo.CreateResourceDeletionJob(&playbackJob); err != nil {
			slog.Warn("offload playback orphan deletion enqueue failed", "job_id", job.ID, "err", err)
		}
	}
}

// AdminListOffloadJobs 管理端分页查询补传队列并写审计。
func (svc Service) AdminListOffloadJobs(actor Actor, query kernel.Query) (AdminOffloadJobList, error) {
	if err := requireStorageAdmin(actor); err != nil {
		return AdminOffloadJobList{}, err
	}
	query.Normalize()
	var items []storagedto.ResourceOffloadJob
	var total int64
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		loaded, count, loadErr := storagerepository.NewStore(tx).ListResourceOffloadJobs(query)
		if loadErr != nil {
			return loadErr
		}
		if loaded == nil {
			loaded = []storagedto.ResourceOffloadJob{}
		}
		items, total = loaded, count
		return audit.AppendAdminAudit(tx, actor.ID, "storage_offload.list", "resource_offload_job", "", "查看补传队列", map[string]any{
			"status": query.Status, "page": query.Page, "pageSize": query.PageSize,
		})
	})
	if err != nil {
		return AdminOffloadJobList{}, err
	}
	return AdminOffloadJobList{Items: items, Total: total}, nil
}

// AdminCancelOffloadJob 管理端取消等待中的补传任务并写审计。
func (svc Service) AdminCancelOffloadJob(actor Actor, id string) (*storagedto.ResourceOffloadJob, error) {
	if err := requireStorageAdmin(actor); err != nil {
		return nil, err
	}
	var job *storagedto.ResourceOffloadJob
	err := svc.store.Transaction(func(tx *gorm.DB) error {
		cancelled, cancelErr := storagerepository.NewStore(tx).CancelResourceOffloadJob(strings.TrimSpace(id))
		if cancelErr != nil {
			return cancelErr
		}
		if err := audit.AppendAdminAudit(tx, actor.ID, "storage_offload.cancel", "resource_offload_job", cancelled.ID, "取消补传任务", map[string]any{
			"userId": cancelled.UserID, "resourceId": cancelled.ResourceID, "status": cancelled.Status,
		}); err != nil {
			return err
		}
		job = cancelled
		return nil
	})
	if err != nil {
		return nil, err
	}
	return job, nil
}
