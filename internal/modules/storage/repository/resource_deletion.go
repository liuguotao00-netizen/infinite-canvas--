package repository

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
	"strings"
	"time"

	"gorm.io/gorm"
)

const localPlaybackEndpointSentinel = "__local_playback__"

// LocalPlaybackEndpointSentinel 标记删除任务清理的是本地播放副本目录，而非对象存储/本地资源目录。
func LocalPlaybackEndpointSentinel() string { return localPlaybackEndpointSentinel }

// ResourceStorageReferenceCount 统计其它资源行是否共享同一对象身份（不含 excludeIDs）。
func (store *Store) ResourceStorageReferenceCount(resource storagedto.Resource, excludeIDs []string) (int64, error) {
	db := store.DB()
	var err error
	provider := normalizeResourceProvider(resource.Provider)
	tx := db.Model(&storagedto.Resource{}).Where(
		resourceProviderSQL+" = ? AND COALESCE(endpoint, '') = ? AND COALESCE(bucket, '') = ? AND COALESCE(object_key, '') = ? AND status <> ?",
		provider, strings.TrimSpace(resource.Endpoint), strings.TrimSpace(resource.Bucket), strings.TrimSpace(resource.ObjectKey), storagedto.ResourceStatusDeleted,
	)
	if len(excludeIDs) > 0 {
		tx = tx.Where("id NOT IN ?", excludeIDs)
	}
	var count int64
	err = tx.Count(&count).Error
	return count, err
}

func normalizeResourceProvider(provider string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "" || provider == "local" || provider == "local-disk" {
		return "local"
	}
	return provider
}

// SoftDeleteResourcesWithJobs 同事务把资源标记为 status=deleted（软删）并写入物理删除 outbox。
// 资源行保留用于审计/幂等追踪，物理字节由带租约的 resource_deletion_jobs worker 异步清理。
func (store *Store) SoftDeleteResourcesWithJobs(resources []storagedto.Resource, jobs []storagedto.ResourceDeletionJob) error {
	if len(resources) == 0 {
		return nil
	}
	db := store.DB()
	ids := make([]string, 0, len(resources))
	for _, resource := range resources {
		ids = append(ids, resource.ID)
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if len(jobs) > 0 {
			if err := tx.Create(&jobs).Error; err != nil {
				return err
			}
		}
		// 顺带取消仍挂着的补传任务，避免 worker 再碰已删行。
		if err := tx.Model(&storagedto.ResourceOffloadJob{}).
			Where("resource_id IN ? AND status IN ?", ids, []storagedto.ResourceOffloadStatus{
				storagedto.ResourceOffloadPending, storagedto.ResourceOffloadProcessing, storagedto.ResourceOffloadFailed,
			}).
			Updates(map[string]any{
				"status":     storagedto.ResourceOffloadCancelled,
				"updated_at": time.Now().UTC(),
			}).Error; err != nil {
			return err
		}
		result := tx.Model(&storagedto.Resource{}).
			Where("id IN ? AND status <> ?", ids, storagedto.ResourceStatusDeleted).
			Updates(map[string]any{
				"status":     storagedto.ResourceStatusDeleted,
				"updated_at": time.Now().UTC(),
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

// ClaimNextResourceDeletionJob 领取一条到期的物理删除任务。
func (store *Store) ClaimNextResourceDeletionJob(owner string, leaseDuration time.Duration) (*storagedto.ResourceDeletionJob, error) {
	db := store.DB()
	var err error
	now := time.Now().UTC()
	var job storagedto.ResourceDeletionJob
	err = db.Transaction(func(tx *gorm.DB) error {
		available := "(status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))) AND next_attempt_at <= ?"
		result := tx.Where(available, storagedto.ResourceDeletionStatusPending, storagedto.ResourceDeletionStatusProcessing, now, now).
			Order("next_attempt_at asc, created_at asc").
			Limit(1).
			Find(&job)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			job = storagedto.ResourceDeletionJob{}
			return nil
		}
		updated := tx.Model(&storagedto.ResourceDeletionJob{}).
			Where("id = ? AND "+available, job.ID, storagedto.ResourceDeletionStatusPending, storagedto.ResourceDeletionStatusProcessing, now, now).
			Updates(map[string]any{
				"status":           storagedto.ResourceDeletionStatusProcessing,
				"attempts":         gorm.Expr("attempts + ?", 1),
				"lease_owner":      owner,
				"lease_expires_at": now.Add(leaseDuration),
				"updated_at":       now,
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected == 0 {
			job = storagedto.ResourceDeletionJob{}
			return nil
		}
		return tx.First(&job, "id = ?", job.ID).Error
	})
	if err != nil || job.ID == "" {
		return nil, err
	}
	return &job, nil
}

// CompleteResourceDeletionJob 物理对象清理成功后删除任务行。
func (store *Store) CompleteResourceDeletionJob(id, owner string) error {
	db := store.DB()
	return db.Where("id = ? AND lease_owner = ?", id, owner).Delete(&storagedto.ResourceDeletionJob{}).Error
}

// RetryResourceDeletionJob 失败后回到 pending 并延期。
func (store *Store) RetryResourceDeletionJob(id, owner, lastError string, nextAttemptAt time.Time) error {
	db := store.DB()
	return db.Model(&storagedto.ResourceDeletionJob{}).
		Where("id = ? AND lease_owner = ?", id, owner).
		Updates(map[string]any{
			"status":           storagedto.ResourceDeletionStatusPending,
			"last_error":       lastError,
			"next_attempt_at":  nextAttemptAt,
			"lease_owner":      "",
			"lease_expires_at": nil,
			"updated_at":       time.Now().UTC(),
		}).Error
}
