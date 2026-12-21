package repository

import (
	"errors"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"strings"
	"time"

	"gorm.io/gorm"
)

// EnqueueResourceOffloadJob 按 resource_id 幂等登记 / 重置一条补传任务。
func (store *Store) EnqueueResourceOffloadJob(job *storagedto.ResourceOffloadJob, assign map[string]any) error {
	db := store.DB()
	return db.Where("resource_id = ?", job.ResourceID).Assign(assign).FirstOrCreate(job).Error
}

// ClaimNextResourceOffloadJob 领取下一条到期的补传任务并标记为处理中（记录租约 owner 供后续 fencing）。
func (store *Store) ClaimNextResourceOffloadJob(now, leaseUntil time.Time, owner string) (*storagedto.ResourceOffloadJob, int, error) {
	db := store.DB()
	var err error
	var job storagedto.ResourceOffloadJob
	err = db.Where("(status = ? OR (status = ? AND lease_expires_at IS NOT NULL AND lease_expires_at <= ?)) AND next_attempt_at <= ?",
		storagedto.ResourceOffloadPending, storagedto.ResourceOffloadProcessing, now, now).
		Order("next_attempt_at asc, created_at asc").First(&job).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	attempts := job.Attempts + 1
	claimed := db.Model(&storagedto.ResourceOffloadJob{}).Where(
		"id = ? AND (status = ? OR (status = ? AND lease_expires_at IS NOT NULL AND lease_expires_at <= ?))",
		job.ID, storagedto.ResourceOffloadPending, storagedto.ResourceOffloadProcessing, now,
	).Updates(map[string]any{
		"status":           storagedto.ResourceOffloadProcessing,
		"attempts":         attempts,
		"lease_owner":      owner,
		"lease_expires_at": leaseUntil,
		"updated_at":       now,
	})
	if claimed.Error != nil {
		return nil, 0, claimed.Error
	}
	if claimed.RowsAffected == 0 {
		return nil, 0, nil
	}
	job.Attempts = attempts
	job.LeaseOwner = owner
	job.LeaseExpiresAt = &leaseUntil
	job.Status = storagedto.ResourceOffloadProcessing
	return &job, attempts, nil
}

// SwitchResourceOffloadToCloud 以 CAS 方式把本地 Resource 切到目标对象存储位置并清空播放副本字段。
func (store *Store) SwitchResourceOffloadToCloud(resourceID, userID, localObjectKey string, job *storagedto.ResourceOffloadJob, provider string, now time.Time) (bool, error) {
	db := store.DB()
	switched := db.Model(&storagedto.Resource{}).Where(
		"id = ? AND user_id = ? AND object_key = ? AND status = ? AND provider IN ?",
		resourceID, userID, localObjectKey, storagedto.ResourceStatusReady, []string{"local", "local-disk"},
	).Updates(map[string]any{
		"provider":            provider,
		"endpoint":            job.TargetEndpoint,
		"bucket":              job.TargetBucket,
		"storage_setting_id":  job.TargetStorageSettingID,
		"object_key":          job.TargetObjectKey,
		"playback_status":     storagedto.PlaybackStatusNone,
		"playback_object_key": "",
		"playback_error":      "",
		"updated_at":          now,
	})
	return switched.RowsAffected > 0, switched.Error
}

// UpdateResourceOffloadJobFenced 仅在当前租约 owner 仍持有 processing 状态时更新，防止过期 worker 覆盖新状态。
func (store *Store) UpdateResourceOffloadJobFenced(jobID, owner string, updates map[string]any) (bool, error) {
	db := store.DB()
	res := db.Model(&storagedto.ResourceOffloadJob{}).
		Where("id = ? AND lease_owner = ? AND status = ?", jobID, owner, storagedto.ResourceOffloadProcessing).
		Updates(updates)
	return res.RowsAffected > 0, res.Error
}

// ListDoneResourceOffloadJobsForCleanup 查询本地副本已过保留期、待清理的补传任务。
func (store *Store) ListDoneResourceOffloadJobsForCleanup(now time.Time, limit int) ([]storagedto.ResourceOffloadJob, error) {
	db := store.DB()
	var err error
	var jobs []storagedto.ResourceOffloadJob
	err = db.Where("status = ? AND local_deleted_at IS NULL AND local_delete_after IS NOT NULL AND local_delete_after <= ?", storagedto.ResourceOffloadDone, now).
		Order("local_delete_after asc").Limit(limit).Find(&jobs).Error
	return jobs, err
}

// ResourceLocalObjectReferenced 判断本地 objectKey 是否仍被本地 Resource 引用。
func (store *Store) ResourceLocalObjectReferenced(objectKey string) (bool, error) {
	objectKey = strings.TrimSpace(objectKey)
	if objectKey == "" {
		return true, nil
	}
	db := store.DB()
	var err error
	var count int64
	err = db.Model(&storagedto.Resource{}).
		Where("object_key = ? AND provider IN ?", objectKey, []string{"", "local", "local-disk"}).
		Count(&count).Error
	return count > 0, err
}

// MarkResourceOffloadLocalDeleted 记录补传任务本地副本已清理。
func (store *Store) MarkResourceOffloadLocalDeleted(jobID string, deletedAt time.Time) error {
	db := store.DB()
	return db.Model(&storagedto.ResourceOffloadJob{}).Where("id = ? AND local_deleted_at IS NULL", jobID).
		Updates(map[string]any{"local_deleted_at": deletedAt, "updated_at": deletedAt}).Error
}
