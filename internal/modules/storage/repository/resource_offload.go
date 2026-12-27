package repository

import (
	"errors"
	storagedto "mfncanvas/internal/modules/storage/dto"
	storagemodel "mfncanvas/internal/modules/storage/model"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// EnqueueResourceOffloadJob 按 resource_id 幂等登记 / 重置一条补传任务。
func (store *Store) EnqueueResourceOffloadJob(job *storagedto.ResourceOffloadJob, assign map[string]any) error {
	db := store.DB()
	row := storagemodel.ResourceOffloadJob(*job)
	if err := db.Where("resource_id = ?", row.ResourceID).Assign(assign).FirstOrCreate(&row).Error; err != nil {
		return err
	}
	*job = storagedto.ResourceOffloadJob(row)
	return nil
}

// ClaimNextResourceOffloadJob 按节点亲和（origin_instance_id）与 PostgreSQL FOR UPDATE SKIP LOCKED
// 领取下一条到期的补传任务并标记为处理中，杜绝多实例异机误抢本地兜底文件并避免并发锁冲突。
func (store *Store) ClaimNextResourceOffloadJob(now, leaseUntil time.Time, owner, originInstanceID string) (*storagedto.ResourceOffloadJob, int, error) {
	db := store.DB()
	originInstanceID = strings.TrimSpace(originInstanceID)
	var claimedJob *storagedto.ResourceOffloadJob
	var claimedAttempts int
	err := db.Transaction(func(tx *gorm.DB) error {
		var row storagemodel.ResourceOffloadJob
		query := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where("(status = ? OR (status = ? AND lease_expires_at IS NOT NULL AND lease_expires_at <= ?)) AND next_attempt_at <= ?",
				storagedto.ResourceOffloadPending, storagedto.ResourceOffloadProcessing, now, now)
		if originInstanceID == "" {
			query = query.Where("origin_instance_id = ''")
		} else {
			query = query.Where("(origin_instance_id = '' OR origin_instance_id = ?)", originInstanceID)
		}
		err := query.Order("next_attempt_at asc, created_at asc").First(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		attempts := row.Attempts + 1
		claimed := tx.Model(&storagemodel.ResourceOffloadJob{}).Where("id = ?", row.ID).Updates(map[string]any{
			"status":           storagedto.ResourceOffloadProcessing,
			"attempts":         attempts,
			"lease_owner":      owner,
			"lease_expires_at": leaseUntil,
			"updated_at":       now,
		})
		if claimed.Error != nil {
			return claimed.Error
		}
		if claimed.RowsAffected == 0 {
			return nil
		}
		job := storagedto.ResourceOffloadJob(row)
		job.Attempts = attempts
		job.LeaseOwner = owner
		job.LeaseExpiresAt = &leaseUntil
		job.Status = storagedto.ResourceOffloadProcessing
		claimedJob = &job
		claimedAttempts = attempts
		return nil
	})
	if err != nil || claimedJob == nil {
		return nil, 0, err
	}
	return claimedJob, claimedAttempts, nil
}

// SwitchResourceOffloadToCloud 以 CAS 方式把本地 Resource 切到目标对象存储位置并清空播放副本字段。
func (store *Store) SwitchResourceOffloadToCloud(resourceID, userID, localObjectKey string, job *storagedto.ResourceOffloadJob, provider string, now time.Time) (bool, error) {
	db := store.DB()
	switched := db.Model(&storagemodel.Resource{}).Where(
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
	res := db.Model(&storagemodel.ResourceOffloadJob{}).
		Where("id = ? AND lease_owner = ? AND status = ?", jobID, owner, storagedto.ResourceOffloadProcessing).
		Updates(updates)
	return res.RowsAffected > 0, res.Error
}

// ListDoneResourceOffloadJobsForCleanup 按节点亲和查询本地副本已过保留期、待清理的补传任务，
// 避免异机误标 local_deleted_at 导致源实例本地兜底文件永久泄漏。
func (store *Store) ListDoneResourceOffloadJobsForCleanup(now time.Time, originInstanceID string, limit int) ([]storagedto.ResourceOffloadJob, error) {
	db := store.DB()
	originInstanceID = strings.TrimSpace(originInstanceID)
	query := db.Where("status = ? AND local_deleted_at IS NULL AND local_delete_after IS NOT NULL AND local_delete_after <= ?", storagedto.ResourceOffloadDone, now)
	if originInstanceID == "" {
		query = query.Where("origin_instance_id = ''")
	} else {
		query = query.Where("(origin_instance_id = '' OR origin_instance_id = ?)", originInstanceID)
	}
	var rows []storagemodel.ResourceOffloadJob
	err := query.Order("local_delete_after asc").Limit(limit).Find(&rows).Error
	jobs := make([]storagedto.ResourceOffloadJob, len(rows))
	for i := range rows {
		jobs[i] = storagedto.ResourceOffloadJob(rows[i])
	}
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
	err = db.Model(&storagemodel.Resource{}).
		Where("object_key = ? AND provider IN ?", objectKey, []string{"", "local", "local-disk"}).
		Count(&count).Error
	return count > 0, err
}

// MarkResourceOffloadLocalDeleted 记录补传任务本地副本已清理。
func (store *Store) MarkResourceOffloadLocalDeleted(jobID string, deletedAt time.Time) error {
	db := store.DB()
	return db.Model(&storagemodel.ResourceOffloadJob{}).Where("id = ? AND local_deleted_at IS NULL", jobID).
		Updates(map[string]any{"local_deleted_at": deletedAt, "updated_at": deletedAt}).Error
}

// FailStaleOrphanOffloadJobs 收敛来源实例已下线或失联超过 cutoff（通常 24 小时）且无活跃租约的异机补传任务为 failed，
// 避免多实例缩容/重建后失主补传任务永久滞留 pending/processing 队列，同时严禁误杀仍在有效租约内的在途大文件补传任务。
func (store *Store) FailStaleOrphanOffloadJobs(cutoff time.Time, currentInstanceID string, limit int) (int64, error) {
	if limit <= 0 {
		limit = 100
	}
	db := store.DB()
	now := time.Now().UTC()
	query := db.Model(&storagemodel.ResourceOffloadJob{}).
		Where("status IN ? AND origin_instance_id <> '' AND updated_at < ? AND (lease_expires_at IS NULL OR lease_expires_at < ?)",
			[]storagedto.ResourceOffloadStatus{storagedto.ResourceOffloadPending, storagedto.ResourceOffloadProcessing},
			cutoff,
			now,
		)
	if trimmed := strings.TrimSpace(currentInstanceID); trimmed != "" {
		query = query.Where("origin_instance_id <> ?", trimmed)
	}
	var ids []string
	if err := query.Order("updated_at asc").Limit(limit).Pluck("id", &ids).Error; err != nil {
		return 0, err
	}
	if len(ids) == 0 {
		return 0, nil
	}
	res := db.Model(&storagemodel.ResourceOffloadJob{}).
		Where("id IN ? AND status IN ? AND updated_at < ? AND (lease_expires_at IS NULL OR lease_expires_at < ?)",
			ids,
			[]storagedto.ResourceOffloadStatus{storagedto.ResourceOffloadPending, storagedto.ResourceOffloadProcessing},
			cutoff,
			now,
		).
		Updates(map[string]any{
			"status":           storagedto.ResourceOffloadFailed,
			"last_error_code":  "origin_instance_stale",
			"last_error":       "来源实例超过 24 小时未处理，本地兜底文件可能已随旧实例丢失",
			"lease_owner":      "",
			"lease_expires_at": nil,
			"updated_at":       now,
		})
	return res.RowsAffected, res.Error
}
