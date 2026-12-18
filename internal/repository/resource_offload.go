package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"mfncanvas/internal/model"
)

// EnqueueResourceOffloadJob 按 resource_id 幂等登记 / 重置一条补传任务。
func EnqueueResourceOffloadJob(job *model.ResourceOffloadJob, assign map[string]any) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("resource_id = ?", job.ResourceID).Assign(assign).FirstOrCreate(job).Error
}

// ClaimNextResourceOffloadJob 领取下一条到期的补传任务并标记为处理中（记录租约 owner 供后续 fencing）。
func ClaimNextResourceOffloadJob(now, leaseUntil time.Time, owner string) (*model.ResourceOffloadJob, int, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	var job model.ResourceOffloadJob
	err = db.Where("(status = ? OR (status = ? AND lease_expires_at IS NOT NULL AND lease_expires_at <= ?)) AND next_attempt_at <= ?",
		model.ResourceOffloadPending, model.ResourceOffloadProcessing, now, now).
		Order("next_attempt_at asc, created_at asc").First(&job).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	attempts := job.Attempts + 1
	claimed := db.Model(&model.ResourceOffloadJob{}).Where(
		"id = ? AND (status = ? OR (status = ? AND lease_expires_at IS NOT NULL AND lease_expires_at <= ?))",
		job.ID, model.ResourceOffloadPending, model.ResourceOffloadProcessing, now,
	).Updates(map[string]any{
		"status":           model.ResourceOffloadProcessing,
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
	job.Status = model.ResourceOffloadProcessing
	return &job, attempts, nil
}

// SwitchResourceOffloadToCloud 以 CAS 方式把本地 Resource 切到目标对象存储位置并清空播放副本字段。
func SwitchResourceOffloadToCloud(resourceID, userID, localObjectKey string, job *model.ResourceOffloadJob, provider string, now time.Time) (bool, error) {
	db, err := DB()
	if err != nil {
		return false, err
	}
	switched := db.Model(&model.Resource{}).Where(
		"id = ? AND user_id = ? AND object_key = ? AND status = ? AND provider IN ?",
		resourceID, userID, localObjectKey, model.ResourceStatusReady, []string{"local", "local-disk"},
	).Updates(map[string]any{
		"provider":            provider,
		"endpoint":            job.TargetEndpoint,
		"bucket":              job.TargetBucket,
		"storage_setting_id":  job.TargetStorageSettingID,
		"object_key":          job.TargetObjectKey,
		"playback_status":     model.PlaybackStatusNone,
		"playback_object_key": "",
		"playback_error":      "",
		"updated_at":          now,
	})
	return switched.RowsAffected > 0, switched.Error
}

// UpdateResourceOffloadJob 更新补传任务状态字段。
func UpdateResourceOffloadJob(jobID string, updates map[string]any) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.ResourceOffloadJob{}).Where("id = ?", jobID).Updates(updates).Error
}

// UpdateResourceOffloadJobFenced 仅在当前租约 owner 仍持有 processing 状态时更新，防止过期 worker 覆盖新状态。
func UpdateResourceOffloadJobFenced(jobID, owner string, updates map[string]any) (bool, error) {
	db, err := DB()
	if err != nil {
		return false, err
	}
	res := db.Model(&model.ResourceOffloadJob{}).
		Where("id = ? AND lease_owner = ? AND status = ?", jobID, owner, model.ResourceOffloadProcessing).
		Updates(updates)
	return res.RowsAffected > 0, res.Error
}

// ListDoneResourceOffloadJobsForCleanup 查询本地副本已过保留期、待清理的补传任务。
func ListDoneResourceOffloadJobsForCleanup(now time.Time, limit int) ([]model.ResourceOffloadJob, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var jobs []model.ResourceOffloadJob
	err = db.Where("status = ? AND local_deleted_at IS NULL AND local_delete_after IS NOT NULL AND local_delete_after <= ?", model.ResourceOffloadDone, now).
		Order("local_delete_after asc").Limit(limit).Find(&jobs).Error
	return jobs, err
}

// ResourceLocalObjectReferenced 判断本地 objectKey 是否仍被本地 Resource 引用。
func ResourceLocalObjectReferenced(objectKey string) (bool, error) {
	objectKey = strings.TrimSpace(objectKey)
	if objectKey == "" {
		return true, nil
	}
	db, err := DB()
	if err != nil {
		return false, err
	}
	var count int64
	err = db.Model(&model.Resource{}).
		Where("object_key = ? AND provider IN ?", objectKey, []string{"", "local", "local-disk"}).
		Count(&count).Error
	return count > 0, err
}

// MarkResourceOffloadLocalDeleted 记录补传任务本地副本已清理。
func MarkResourceOffloadLocalDeleted(jobID string, deletedAt time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.ResourceOffloadJob{}).Where("id = ? AND local_deleted_at IS NULL", jobID).
		Updates(map[string]any{"local_deleted_at": deletedAt, "updated_at": deletedAt}).Error
}
