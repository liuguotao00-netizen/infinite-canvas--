package service

import (
	"context"
	"log"
	"os"
	"time"

	"gorm.io/gorm"
	"mfncanvas/model"
	"mfncanvas/repository"
)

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

// EnqueueStorageOffload 在 S3 主存失败后登记本地补传任务。
func EnqueueStorageOffload(objectID, userID, localKey, providerID, locationID, endpoint, bucket, objectKey string) error {
	settings, err := repository.GetSettings()
	if err != nil {
		return err
	}
	storage := normalizePrivateStorageSetting(settings.Private.Storage)
	if storage.OffloadEnabled != nil && !*storage.OffloadEnabled {
		return storageCapacityError{message: "本地补传已关闭", code: "storage_offload_budget"}
	}
	now := time.Now().UTC().Format(time.RFC3339)
	job := &model.StorageOffloadJob{
		ID: newID("offload"), ObjectID: objectID, UserID: userID, LocalKey: localKey,
		TargetProviderID: providerID, TargetLocationID: locationID, TargetEndpoint: endpoint, TargetBucket: bucket,
		TargetObjectKey: objectKey, Status: model.StorageOffloadPending, RunAfter: now,
		CreatedAt: now, UpdatedAt: now,
	}
	db, err := repository.DB()
	if err != nil {
		return err
	}
	return db.Where("object_id = ?", objectID).Assign(map[string]any{
		"status": model.StorageOffloadPending, "run_after": now, "updated_at": now,
		"target_provider_id": providerID, "target_location_id": locationID, "target_endpoint": endpoint, "target_bucket": bucket,
		"target_object_key": objectKey, "local_key": localKey,
	}).FirstOrCreate(job).Error
}

// StartStorageOffloadWorker 后台轮询补传队列（进程内轻量 worker）。
func StartStorageOffloadWorker(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				for i := 0; i < 10; i++ {
					if err := processOneOffloadJob(); err != nil {
						log.Printf("storage offload: %v", err)
						break
					}
				}
			}
		}
	}()
}

func processOneOffloadJob() error {
	db, err := repository.DB()
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	var job model.StorageOffloadJob
	err = db.Where("status = ? AND run_after <= ?", model.StorageOffloadPending, now.Format(time.RFC3339)).
		Order("created_at asc").First(&job).Error
	if err == gorm.ErrRecordNotFound {
		return nil
	}
	if err != nil {
		return err
	}
	attempts := job.Attempts + 1
	claimed := db.Model(&model.StorageOffloadJob{}).Where("id = ? AND status = ?", job.ID, model.StorageOffloadPending).Updates(map[string]any{
		"status": model.StorageOffloadProcessing, "attempts": attempts,
		"lease_until": now.Add(15 * time.Minute).Format(time.RFC3339),
		"updated_at":  now.Format(time.RFC3339),
	})
	if claimed.Error != nil {
		return claimed.Error
	}
	if claimed.RowsAffected == 0 {
		return nil
	}

	localPath, err := localObjectPath(job.LocalKey)
	if err != nil {
		return markOffloadFailed(db, &job, attempts, "local_path", err.Error())
	}
	data, err := os.ReadFile(localPath)
	if err != nil {
		if os.IsNotExist(err) {
			return db.Model(&job).Updates(map[string]any{
				"status": model.StorageOffloadCancelled, "last_error": "local object missing",
				"updated_at": now.Format(time.RFC3339),
			}).Error
		}
		return markOffloadRetry(db, &job, attempts, "local_read", err.Error())
	}

	settings, err := repository.GetSettings()
	if err != nil {
		return markOffloadRetry(db, &job, attempts, "settings", err.Error())
	}
	storage := normalizePrivateStorageSetting(settings.Private.Storage)
	provider, ok := providerFromLocationID(job.TargetLocationID)
	if !ok {
		provider, ok = findStorageProviderByID(storage, job.TargetProviderID)
	}
	if !ok {
		return markOffloadFailed(db, &job, attempts, "provider_missing", "target provider unavailable")
	}
	breakerKey := storageBreakerKey(provider)
	if mediaStorageBreaker.isOpen(breakerKey) {
		return markOffloadRetry(db, &job, attempts, "circuit_open", errStorageCircuitOpen.Error())
	}
	contentType := "application/octet-stream"
	if object, getErr := repository.GetStorageObject(job.ObjectID); getErr == nil {
		if object.MimeType != "" {
			contentType = object.MimeType
		}
	}
	if err := putStorageObject(provider, job.TargetObjectKey, contentType, data, ""); err != nil {
		mediaStorageBreaker.record(breakerKey, err)
		return markOffloadRetry(db, &job, attempts, "put_target", err.Error())
	}
	mediaStorageBreaker.record(breakerKey, nil)

	object, err := repository.GetStorageObject(job.ObjectID)
	if err != nil {
		return markOffloadRetry(db, &job, attempts, "object_missing", err.Error())
	}
	if object.ProviderID != localStorageProviderID || object.ObjectKey != job.LocalKey {
		return db.Model(&job).Updates(map[string]any{
			"status": model.StorageOffloadCancelled, "last_error": "object no longer local",
			"updated_at": now.Format(time.RFC3339),
		}).Error
	}
	publicURL := objectURL(provider, job.TargetObjectKey)
	if err := db.Model(&model.StorageObject{}).Where("id = ? AND provider_id = ? AND object_key = ?", job.ObjectID, localStorageProviderID, job.LocalKey).
		Updates(map[string]any{
			"provider_id": provider.ID, "location_id": job.TargetLocationID, "vendor": firstNonEmpty(provider.Vendor, provider.Type),
			"endpoint": provider.Endpoint, "bucket": provider.Bucket, "object_key": job.TargetObjectKey, "public_url": publicURL,
		}).Error; err != nil {
		return markOffloadRetry(db, &job, attempts, "cas_switch", err.Error())
	}
	_ = deleteLocalObject(job.LocalKey)
	return db.Model(&job).Updates(map[string]any{
		"status": model.StorageOffloadDone, "updated_at": now.Format(time.RFC3339), "last_error": "",
	}).Error
}

func findStorageProviderByID(storage model.PrivateStorageSetting, id string) (model.StorageProvider, bool) {
	for _, p := range storage.Providers {
		if p.ID == id && p.Enabled {
			return p, true
		}
	}
	for _, p := range storage.LegacyProviders {
		if p.ID == id {
			return p, true
		}
	}
	return model.StorageProvider{}, false
}

func markOffloadRetry(db *gorm.DB, job *model.StorageOffloadJob, attempts int, code, message string) error {
	now := time.Now().UTC()
	if attempts >= 12 {
		return markOffloadFailed(db, job, attempts, code, message)
	}
	next := now.Add(time.Duration(minInt(attempts, 10)) * time.Minute)
	return db.Model(job).Updates(map[string]any{
		"status": model.StorageOffloadPending, "run_after": next.Format(time.RFC3339),
		"last_error_code": code, "last_error": message, "updated_at": now.Format(time.RFC3339),
	}).Error
}

func markOffloadFailed(db *gorm.DB, job *model.StorageOffloadJob, attempts int, code, message string) error {
	return db.Model(job).Updates(map[string]any{
		"status": model.StorageOffloadFailed, "attempts": attempts,
		"last_error_code": code, "last_error": message,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
