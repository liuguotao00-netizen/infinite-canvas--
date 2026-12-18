package service

import (
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"time"

	"gorm.io/gorm"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
	"mfncanvas/internal/storage"
)

const resourceOffloadLocalRetention = 15 * time.Minute

var resourceOffloadWorkerID = newID("offload-worker")

func ensureLocalOffloadBudget(storage model.PrivateStorageSetting, incoming int64) error {
	used, err := measureLocalStorage()
	if err != nil {
		return err
	}
	budget := storage.LocalOffloadBudgetBytes
	if budget <= 0 {
		budget = 10 << 30
	}
	if used+incoming > budget {
		return storageCapacityError{message: "本地补传预算不足", code: "storage_offload_budget"}
	}
	return nil
}

// EnqueueResourceOffload 在对象存储主存失败后登记 Resource 补传任务。同一资源只保留一条记录。
func EnqueueResourceOffload(resourceID, userID, localKey, providerID, locationID, endpoint, bucket, objectKey string, size int64) error {
	settings, err := repository.GetSettings()
	if err != nil {
		return err
	}
	storage := normalizePrivateStorageSetting(settings.Private.Storage)
	if storage.OffloadEnabled != nil && !*storage.OffloadEnabled {
		return storageCapacityError{message: "本地补传已关闭", code: "storage_offload_budget"}
	}
	now := time.Now().UTC()
	job := &model.ResourceOffloadJob{
		ID: newID("offload"), ResourceID: resourceID, UserID: userID, LocalObjectKey: localKey, Size: size,
		TargetProvider: providerID, TargetStorageSettingID: locationID, TargetEndpoint: endpoint, TargetBucket: bucket,
		TargetObjectKey: objectKey, Status: model.ResourceOffloadPending, NextAttemptAt: now,
		CreatedAt: now, UpdatedAt: now,
	}
	return repository.EnqueueResourceOffloadJob(job, map[string]any{
		"status": model.ResourceOffloadPending, "next_attempt_at": now, "updated_at": now, "attempts": 0,
		"target_provider": providerID, "target_storage_setting_id": locationID, "target_endpoint": endpoint, "target_bucket": bucket,
		"target_object_key": objectKey, "local_object_key": localKey, "size": size, "user_id": userID,
		"last_error": "", "last_error_code": "", "lease_owner": "", "lease_expires_at": nil,
		"local_playback_key": "", "local_delete_after": nil, "local_deleted_at": nil,
	})
}

// StartResourceOffloadWorker 后台轮询 Resource 补传队列。
func StartResourceOffloadWorker(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				for i := 0; i < 10; i++ {
					if err := processOneResourceOffloadJob(); err != nil {
						log.Printf("resource offload: %v", err)
						break
					}
				}
				cleanupResourceOffloadLocals()
			}
		}
	}()
}

func processOneResourceOffloadJob() error {
	now := time.Now().UTC()
	job, attempts, err := repository.ClaimNextResourceOffloadJob(now, now.Add(15*time.Minute), resourceOffloadWorkerID)
	if err != nil || job == nil {
		return err
	}

	resource, getErr := repository.GetResource(job.ResourceID)
	if getErr != nil && !errors.Is(getErr, gorm.ErrRecordNotFound) {
		return markResourceOffloadRetry(job, attempts, "resource_read", getErr.Error())
	}
	if getErr != nil || resource.UserID != job.UserID || resource.Status != model.ResourceStatusReady || !resourceStoredLocally(resource.Provider) || resource.ObjectKey != job.LocalObjectKey {
		removeUnreferencedLocalObject(job.LocalObjectKey, job.LocalPlaybackKey)
		return finishResourceOffload(job, model.ResourceOffloadCancelled, "资源已删除或已不使用这份本地文件")
	}
	if resource.PlaybackStatus == model.PlaybackStatusProcessing {
		return deferResourceOffload(job, "playback_processing", "等待播放副本转码完成", 30*time.Second)
	}

	localPath, err := localObjectPath(job.LocalObjectKey)
	if err != nil {
		return markResourceOffloadFailed(job, attempts, "local_path", err.Error())
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		if os.IsNotExist(err) {
			return markResourceOffloadFailed(job, attempts, "local_missing", "本地兜底文件不存在")
		}
		return markResourceOffloadRetry(job, attempts, "local_read", err.Error())
	}

	provider, ok := providerFromLocationID(job.TargetStorageSettingID)
	if !ok {
		return markResourceOffloadFailed(job, attempts, "provider_missing", "target provider unavailable")
	}
	breakerKey := storageBreakerKey(provider)
	if mediaStorageBreaker.isOpen(breakerKey) {
		return markResourceOffloadRetry(job, attempts, "circuit_open", errStorageCircuitOpen.Error())
	}
	contentType := strings.TrimSpace(resource.MimeType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if err := putStorageObject(provider, job.TargetObjectKey, contentType, data, ""); err != nil {
		mediaStorageBreaker.record(breakerKey, err)
		return markResourceOffloadRetry(job, attempts, "put_target", err.Error())
	}
	mediaStorageBreaker.record(breakerKey, nil)

	playbackKey := ""
	if resource.PlaybackStatus == model.PlaybackStatusReady {
		playbackKey = resource.PlaybackObjectKey
	}
	switched, err := repository.SwitchResourceOffloadToCloud(
		job.ResourceID, job.UserID, job.LocalObjectKey, job,
		firstNonEmpty(provider.Vendor, provider.Type, provider.ID), time.Now().UTC(),
	)
	if err != nil {
		return markResourceOffloadRetry(job, attempts, "cas_switch", err.Error())
	}
	if !switched {
		removeUnreferencedLocalObject(job.LocalObjectKey, playbackKey)
		return finishResourceOffload(job, model.ResourceOffloadCancelled, "上传完成时资源已变化")
	}
	deleteAfter := now.Add(resourceOffloadLocalRetention)
	_, err = repository.UpdateResourceOffloadJobFenced(job.ID, job.LeaseOwner, map[string]any{
		"status": model.ResourceOffloadDone, "attempts": attempts, "updated_at": time.Now().UTC(), "last_error": "", "last_error_code": "",
		"lease_owner": "", "lease_expires_at": nil,
		"local_playback_key": playbackKey, "local_delete_after": deleteAfter,
	})
	return err
}

func cleanupResourceOffloadLocals() {
	now := time.Now().UTC()
	jobs, err := repository.ListDoneResourceOffloadJobsForCleanup(now, 20)
	if err != nil {
		log.Printf("resource offload cleanup: %v", err)
		return
	}
	for _, job := range jobs {
		referenced, refErr := repository.ResourceLocalObjectReferenced(job.LocalObjectKey)
		if refErr != nil {
			continue
		}
		if !referenced && !removeUnreferencedLocalObject(job.LocalObjectKey, job.LocalPlaybackKey) {
			continue
		}
		_ = repository.MarkResourceOffloadLocalDeleted(job.ID, time.Now().UTC())
	}
}

func removeUnreferencedLocalObject(objectKey, playbackKey string) bool {
	if strings.TrimSpace(objectKey) == "" {
		return false
	}
	referenced, err := repository.ResourceLocalObjectReferenced(objectKey)
	if err != nil || referenced {
		return false
	}
	if err := deleteLocalObject(objectKey); err != nil {
		log.Printf("resource offload local cleanup: %v", err)
		return false
	}
	if playbackKey != "" {
		if err := deleteLocalPlaybackObject(playbackKey); err != nil {
			log.Printf("resource offload playback cleanup: %v", err)
			return false
		}
	}
	return true
}

func finishResourceOffload(job *model.ResourceOffloadJob, status model.ResourceOffloadStatus, message string) error {
	_, err := repository.UpdateResourceOffloadJobFenced(job.ID, job.LeaseOwner, map[string]any{
		"status": status, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil, "updated_at": time.Now().UTC(),
	})
	return err
}

func deferResourceOffload(job *model.ResourceOffloadJob, code, message string, delay time.Duration) error {
	now := time.Now().UTC()
	_, err := repository.UpdateResourceOffloadJobFenced(job.ID, job.LeaseOwner, map[string]any{
		"status": model.ResourceOffloadPending,
		"next_attempt_at": now.Add(delay), "last_error_code": code, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil, "updated_at": now,
	})
	return err
}

func resourceStoredLocally(provider string) bool {
	return storage.IsLocalProvider(provider)
}

func markResourceOffloadRetry(job *model.ResourceOffloadJob, attempts int, code, message string) error {
	now := time.Now().UTC()
	if attempts >= 12 {
		return markResourceOffloadFailed(job, attempts, code, message)
	}
	next := now.Add(time.Duration(minInt(attempts, 10)) * time.Minute)
	_, err := repository.UpdateResourceOffloadJobFenced(job.ID, job.LeaseOwner, map[string]any{
		"status": model.ResourceOffloadPending, "attempts": attempts, "next_attempt_at": next,
		"last_error_code": code, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil, "updated_at": now,
	})
	return err
}

func markResourceOffloadFailed(job *model.ResourceOffloadJob, attempts int, code, message string) error {
	_, err := repository.UpdateResourceOffloadJobFenced(job.ID, job.LeaseOwner, map[string]any{
		"status": model.ResourceOffloadFailed, "attempts": attempts,
		"last_error_code": code, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil,
		"updated_at": time.Now().UTC(),
	})
	return err
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
