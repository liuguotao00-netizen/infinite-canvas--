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
)

const resourceOffloadLocalRetention = 15 * time.Minute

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
	db, err := repository.DB()
	if err != nil {
		return err
	}
	return db.Where("resource_id = ?", resourceID).Assign(map[string]any{
		"status": model.ResourceOffloadPending, "next_attempt_at": now, "updated_at": now, "attempts": 0,
		"target_provider": providerID, "target_storage_setting_id": locationID, "target_endpoint": endpoint, "target_bucket": bucket,
		"target_object_key": objectKey, "local_object_key": localKey, "size": size, "user_id": userID,
		"last_error": "", "last_error_code": "", "lease_owner": "", "lease_expires_at": nil,
		"local_playback_key": "", "local_delete_after": nil, "local_deleted_at": nil,
	}).FirstOrCreate(job).Error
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
	db, err := repository.DB()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	var job model.ResourceOffloadJob
	err = db.Where("(status = ? OR (status = ? AND lease_expires_at IS NOT NULL AND lease_expires_at <= ?)) AND next_attempt_at <= ?",
		model.ResourceOffloadPending, model.ResourceOffloadProcessing, now, now).
		Order("next_attempt_at asc, created_at asc").First(&job).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	attempts := job.Attempts + 1
	leaseUntil := now.Add(15 * time.Minute)
	claimed := db.Model(&model.ResourceOffloadJob{}).Where(
		"id = ? AND (status = ? OR (status = ? AND lease_expires_at IS NOT NULL AND lease_expires_at <= ?))",
		job.ID, model.ResourceOffloadPending, model.ResourceOffloadProcessing, now,
	).Updates(map[string]any{
		"status": model.ResourceOffloadProcessing, "attempts": attempts,
		"lease_expires_at": leaseUntil, "updated_at": now,
	})
	if claimed.Error != nil {
		return claimed.Error
	}
	if claimed.RowsAffected == 0 {
		return nil
	}

	resource, getErr := repository.GetResource(job.ResourceID)
	if getErr != nil && !errors.Is(getErr, gorm.ErrRecordNotFound) {
		return markResourceOffloadRetry(db, &job, attempts, "resource_read", getErr.Error())
	}
	if getErr != nil || resource.UserID != job.UserID || resource.Status != model.ResourceStatusReady || !resourceStoredLocally(resource.Provider) || resource.ObjectKey != job.LocalObjectKey {
		removeUnreferencedLocalObject(db, job.LocalObjectKey, job.LocalPlaybackKey)
		return finishResourceOffload(db, &job, model.ResourceOffloadCancelled, "资源已删除或已不使用这份本地文件")
	}
	if resource.PlaybackStatus == model.PlaybackStatusProcessing {
		return deferResourceOffload(db, &job, "playback_processing", "等待播放副本转码完成", 30*time.Second)
	}

	localPath, err := localObjectPath(job.LocalObjectKey)
	if err != nil {
		return markResourceOffloadFailed(db, &job, attempts, "local_path", err.Error())
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		if os.IsNotExist(err) {
			return markResourceOffloadFailed(db, &job, attempts, "local_missing", "本地兜底文件不存在")
		}
		return markResourceOffloadRetry(db, &job, attempts, "local_read", err.Error())
	}

	settings, err := repository.GetSettings()
	if err != nil {
		return markResourceOffloadRetry(db, &job, attempts, "settings", err.Error())
	}
	storage := normalizePrivateStorageSetting(settings.Private.Storage)
	provider, ok := providerFromLocationID(job.TargetStorageSettingID)
	if !ok {
		provider, ok = findStorageProviderByID(storage, job.TargetProvider)
	}
	if !ok {
		provider, ok = findStorageProviderByEndpoint(storage, job.TargetEndpoint, job.TargetBucket)
	}
	if !ok {
		return markResourceOffloadFailed(db, &job, attempts, "provider_missing", "target provider unavailable")
	}
	breakerKey := storageBreakerKey(provider)
	if mediaStorageBreaker.isOpen(breakerKey) {
		return markResourceOffloadRetry(db, &job, attempts, "circuit_open", errStorageCircuitOpen.Error())
	}
	contentType := strings.TrimSpace(resource.MimeType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	if err := putStorageObject(provider, job.TargetObjectKey, contentType, data, ""); err != nil {
		mediaStorageBreaker.record(breakerKey, err)
		return markResourceOffloadRetry(db, &job, attempts, "put_target", err.Error())
	}
	mediaStorageBreaker.record(breakerKey, nil)

	publicURL := objectURL(provider, job.TargetObjectKey)
	playbackKey := ""
	if resource.PlaybackStatus == model.PlaybackStatusReady {
		playbackKey = resource.PlaybackObjectKey
	}
	switched := db.Model(&model.Resource{}).Where(
		"id = ? AND user_id = ? AND object_key = ? AND status = ? AND provider IN ?",
		job.ResourceID, job.UserID, job.LocalObjectKey, model.ResourceStatusReady, []string{"local", localStorageProviderID},
	).Updates(map[string]any{
		"provider": firstNonEmpty(provider.Vendor, provider.Type, provider.ID),
		"endpoint": job.TargetEndpoint, "bucket": job.TargetBucket,
		"storage_setting_id": job.TargetStorageSettingID, "object_key": job.TargetObjectKey, "public_url": publicURL,
		"playback_status": model.PlaybackStatusNone, "playback_object_key": "", "playback_error": "",
		"updated_at": time.Now().UTC(),
	})
	if switched.Error != nil {
		return markResourceOffloadRetry(db, &job, attempts, "cas_switch", switched.Error.Error())
	}
	if switched.RowsAffected == 0 {
		removeUnreferencedLocalObject(db, job.LocalObjectKey, playbackKey)
		return finishResourceOffload(db, &job, model.ResourceOffloadCancelled, "上传完成时资源已变化")
	}
	deleteAfter := now.Add(resourceOffloadLocalRetention)
	return db.Model(&job).Updates(map[string]any{
		"status": model.ResourceOffloadDone, "updated_at": time.Now().UTC(), "last_error": "", "last_error_code": "",
		"lease_owner": "", "lease_expires_at": nil,
		"local_playback_key": playbackKey, "local_delete_after": deleteAfter,
	}).Error
}

func cleanupResourceOffloadLocals() {
	db, err := repository.DB()
	if err != nil {
		return
	}
	now := time.Now().UTC()
	var jobs []model.ResourceOffloadJob
	if err := db.Where("status = ? AND local_deleted_at IS NULL AND local_delete_after IS NOT NULL AND local_delete_after <= ?", model.ResourceOffloadDone, now).
		Order("local_delete_after asc").Limit(20).Find(&jobs).Error; err != nil {
		log.Printf("resource offload cleanup: %v", err)
		return
	}
	for _, job := range jobs {
		referenced, refErr := localObjectReferenced(db, job.LocalObjectKey)
		if refErr != nil {
			continue
		}
		if !referenced && !removeUnreferencedLocalObject(db, job.LocalObjectKey, job.LocalPlaybackKey) {
			continue
		}
		deletedAt := time.Now().UTC()
		_ = db.Model(&model.ResourceOffloadJob{}).Where("id = ? AND local_deleted_at IS NULL", job.ID).
			Updates(map[string]any{"local_deleted_at": deletedAt, "updated_at": deletedAt}).Error
	}
}

func localObjectReferenced(db *gorm.DB, objectKey string) (bool, error) {
	if strings.TrimSpace(objectKey) == "" {
		return true, nil
	}
	var count int64
	err := db.Model(&model.Resource{}).
		Where("object_key = ? AND provider IN ?", objectKey, []string{"", "local", localStorageProviderID}).
		Count(&count).Error
	return count > 0, err
}

func removeUnreferencedLocalObject(db *gorm.DB, objectKey, playbackKey string) bool {
	referenced, err := localObjectReferenced(db, objectKey)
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

func finishResourceOffload(db *gorm.DB, job *model.ResourceOffloadJob, status model.ResourceOffloadStatus, message string) error {
	return db.Model(job).Updates(map[string]any{
		"status": status, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil, "updated_at": time.Now().UTC(),
	}).Error
}

func deferResourceOffload(db *gorm.DB, job *model.ResourceOffloadJob, code, message string, delay time.Duration) error {
	now := time.Now().UTC()
	return db.Model(job).Updates(map[string]any{
		"status": model.ResourceOffloadPending, "attempts": job.Attempts,
		"next_attempt_at": now.Add(delay), "last_error_code": code, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil, "updated_at": now,
	}).Error
}

func findStorageProviderByID(storage model.PrivateStorageSetting, id string) (model.StorageProvider, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return model.StorageProvider{}, false
	}
	for _, provider := range storage.Providers {
		if provider.ID == id && provider.Enabled {
			return provider, true
		}
	}
	return model.StorageProvider{}, false
}

func findStorageProviderByEndpoint(storage model.PrivateStorageSetting, endpoint, bucket string) (model.StorageProvider, bool) {
	endpoint = strings.TrimSpace(endpoint)
	bucket = strings.TrimSpace(bucket)
	if endpoint == "" || bucket == "" {
		return model.StorageProvider{}, false
	}
	for _, provider := range storage.Providers {
		if provider.Enabled && provider.Endpoint == endpoint && provider.Bucket == bucket {
			return provider, true
		}
	}
	return model.StorageProvider{}, false
}

func resourceStoredLocally(provider string) bool {
	switch strings.TrimSpace(provider) {
	case "", "local", localStorageProviderID:
		return true
	default:
		return false
	}
}

func markResourceOffloadRetry(db *gorm.DB, job *model.ResourceOffloadJob, attempts int, code, message string) error {
	now := time.Now().UTC()
	if attempts >= 12 {
		return markResourceOffloadFailed(db, job, attempts, code, message)
	}
	next := now.Add(time.Duration(minInt(attempts, 10)) * time.Minute)
	return db.Model(job).Updates(map[string]any{
		"status": model.ResourceOffloadPending, "next_attempt_at": next,
		"last_error_code": code, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil, "updated_at": now,
	}).Error
}

func markResourceOffloadFailed(db *gorm.DB, job *model.ResourceOffloadJob, attempts int, code, message string) error {
	return db.Model(job).Updates(map[string]any{
		"status": model.ResourceOffloadFailed, "attempts": attempts,
		"last_error_code": code, "last_error": clipText(message, 1000),
		"lease_owner": "", "lease_expires_at": nil,
		"updated_at": time.Now().UTC(),
	}).Error
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
