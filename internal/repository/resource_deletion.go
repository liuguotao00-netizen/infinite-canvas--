package repository

import (
	"strings"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

const localPlaybackEndpointSentinel = "__local_playback__"

// LocalPlaybackEndpointSentinel 标记删除任务清理的是本地播放副本目录，而非对象存储/本地资源目录。
func LocalPlaybackEndpointSentinel() string { return localPlaybackEndpointSentinel }

// ResourceStorageReferenceCount 统计其它资源行是否共享同一对象身份（不含 excludeIDs）。
func ResourceStorageReferenceCount(resource model.Resource, excludeIDs []string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	provider := normalizeResourceProvider(resource.Provider)
	tx := db.Model(&model.Resource{}).Where(
		resourceProviderSQL+" = ? AND COALESCE(endpoint, '') = ? AND COALESCE(bucket, '') = ? AND COALESCE(object_key, '') = ?",
		provider, strings.TrimSpace(resource.Endpoint), strings.TrimSpace(resource.Bucket), strings.TrimSpace(resource.ObjectKey),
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

// HardDeleteResourcesWithJobs 同事务写入物理删除 outbox 并硬删资源行。
func HardDeleteResourcesWithJobs(resources []model.Resource, jobs []model.ResourceDeletionJob) error {
	if len(resources) == 0 {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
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
		if err := tx.Model(&model.ResourceOffloadJob{}).
			Where("resource_id IN ? AND status IN ?", ids, []model.ResourceOffloadStatus{
				model.ResourceOffloadPending, model.ResourceOffloadProcessing, model.ResourceOffloadFailed,
			}).
			Updates(map[string]any{
				"status":     model.ResourceOffloadCancelled,
				"updated_at": time.Now().UTC(),
			}).Error; err != nil {
			return err
		}
		result := tx.Where("id IN ?", ids).Delete(&model.Resource{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != int64(len(ids)) {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
}

// ClaimNextResourceDeletionJob 领取一条到期的物理删除任务。
func ClaimNextResourceDeletionJob(owner string, leaseDuration time.Duration) (*model.ResourceDeletionJob, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	var job model.ResourceDeletionJob
	err = db.Transaction(func(tx *gorm.DB) error {
		available := "(status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))) AND next_attempt_at <= ?"
		result := tx.Where(available, model.ResourceDeletionStatusPending, model.ResourceDeletionStatusProcessing, now, now).
			Order("next_attempt_at asc, created_at asc").
			Limit(1).
			Find(&job)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			job = model.ResourceDeletionJob{}
			return nil
		}
		updated := tx.Model(&model.ResourceDeletionJob{}).
			Where("id = ? AND "+available, job.ID, model.ResourceDeletionStatusPending, model.ResourceDeletionStatusProcessing, now, now).
			Updates(map[string]any{
				"status":           model.ResourceDeletionStatusProcessing,
				"attempts":         gorm.Expr("attempts + ?", 1),
				"lease_owner":      owner,
				"lease_expires_at": now.Add(leaseDuration),
				"updated_at":       now,
			})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected == 0 {
			job = model.ResourceDeletionJob{}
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
func CompleteResourceDeletionJob(id, owner string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("id = ? AND lease_owner = ?", id, owner).Delete(&model.ResourceDeletionJob{}).Error
}

// RetryResourceDeletionJob 失败后回到 pending 并延期。
func RetryResourceDeletionJob(id, owner, lastError string, nextAttemptAt time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.ResourceDeletionJob{}).
		Where("id = ? AND lease_owner = ?", id, owner).
		Updates(map[string]any{
			"status":           model.ResourceDeletionStatusPending,
			"last_error":       lastError,
			"next_attempt_at":  nextAttemptAt,
			"lease_owner":      "",
			"lease_expires_at": nil,
			"updated_at":       time.Now().UTC(),
		}).Error
}
