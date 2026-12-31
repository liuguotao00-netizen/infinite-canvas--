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

const localPlaybackEndpointSentinel = "__local_playback__"

// LocalPlaybackEndpointSentinel 标记删除任务清理的是本地播放副本目录，而非对象存储/本地资源目录。
func LocalPlaybackEndpointSentinel() string { return localPlaybackEndpointSentinel }

// ResourceStorageReferenceCount 统计其它资源行是否共享同一对象身份（不含 excludeIDs）。
func (store *Store) ResourceStorageReferenceCount(resource storagedto.Resource, excludeIDs []string) (int64, error) {
	db := store.DB()
	var err error
	provider := normalizeResourceProvider(resource.Provider)
	tx := db.Model(&storagemodel.Resource{}).Where(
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
func (store *Store) SoftDeleteResourcesWithJobs(resources []storagedto.Resource, jobs []storagemodel.ResourceDeletionJob) error {
	return store.DB().Transaction(func(tx *gorm.DB) error {
		return store.SoftDeleteResourcesWithJobsTx(tx, resources, jobs)
	})
}

// SoftDeleteResourcesWithJobsTx 在调用方事务内软删资源并登记删除 outbox。
func (store *Store) SoftDeleteResourcesWithJobsTx(tx *gorm.DB, resources []storagedto.Resource, jobs []storagemodel.ResourceDeletionJob) error {
	if len(resources) == 0 {
		return nil
	}
	ids := make([]string, 0, len(resources))
	for _, resource := range resources {
		ids = append(ids, resource.ID)
	}
	if len(jobs) > 0 {
		if err := tx.Create(&jobs).Error; err != nil {
			return err
		}
	}
	// 顺带取消仍挂着的补传任务，避免 worker 再碰已删行。
	if err := tx.Model(&storagemodel.ResourceOffloadJob{}).
		Where("resource_id IN ? AND status IN ?", ids, []storagedto.ResourceOffloadStatus{
			storagedto.ResourceOffloadPending, storagedto.ResourceOffloadProcessing, storagedto.ResourceOffloadFailed,
		}).
		Updates(map[string]any{
			"status":     storagedto.ResourceOffloadCancelled,
			"updated_at": time.Now().UTC(),
		}).Error; err != nil {
		return err
	}
	result := tx.Model(&storagemodel.Resource{}).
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
}

// ResourceStorageIdentityReferenced 判断某个云端对象身份（provider/endpoint/bucket/objectKey）是否仍被未删除资源引用。
func (store *Store) ResourceStorageIdentityReferenced(provider, endpoint, bucket, objectKey string) (bool, error) {
	objectKey = strings.TrimSpace(objectKey)
	if objectKey == "" {
		return false, nil
	}
	var count int64
	err := store.DB().Model(&storagemodel.Resource{}).Where(
		resourceProviderSQL+" = ? AND COALESCE(endpoint, '') = ? AND COALESCE(bucket, '') = ? AND COALESCE(object_key, '') = ? AND status <> ?",
		normalizeResourceProvider(provider), strings.TrimSpace(endpoint), strings.TrimSpace(bucket), objectKey, storagedto.ResourceStatusDeleted,
	).Count(&count).Error
	return count > 0, err
}

// CreateResourceDeletionJob 登记一条独立的物理对象删除任务（如补传 CAS 冲突产生的未采用云端对象）。
func (store *Store) CreateResourceDeletionJob(job *storagemodel.ResourceDeletionJob) error {
	if job == nil || strings.TrimSpace(job.ObjectKey) == "" {
		return errors.New("删除任务无效")
	}
	return store.DB().Create(job).Error
}

// CreateResourceDeletionJobIdempotent 按主键幂等登记或顺延一条物理对象延迟删除任务：
// 若同 ID 任务已存在且仍处于 pending 状态，则通过 ON CONFLICT (id) DO UPDATE 将 next_attempt_at
// 顺延至 GREATEST(原时间, 新时间) 并同步最新存储位置快照，根治同哈希衍生图二次复用被提前物理误删。
func (store *Store) CreateResourceDeletionJobIdempotent(job *storagemodel.ResourceDeletionJob) error {
	if job == nil || strings.TrimSpace(job.ID) == "" || strings.TrimSpace(job.ObjectKey) == "" {
		return errors.New("删除任务无效")
	}
	return store.DB().Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		Where: clause.Where{
			Exprs: []clause.Expression{
				clause.Eq{
					Column: clause.Column{Table: "resource_deletion_jobs", Name: "status"},
					Value:  storagedto.ResourceDeletionStatusPending,
				},
			},
		},
		DoUpdates: clause.Assignments(map[string]any{
			"next_attempt_at":    gorm.Expr("GREATEST(resource_deletion_jobs.next_attempt_at, EXCLUDED.next_attempt_at)"),
			"provider":           gorm.Expr("EXCLUDED.provider"),
			"endpoint":           gorm.Expr("EXCLUDED.endpoint"),
			"bucket":             gorm.Expr("EXCLUDED.bucket"),
			"storage_setting_id": gorm.Expr("EXCLUDED.storage_setting_id"),
			"object_key":         gorm.Expr("EXCLUDED.object_key"),
			"updated_at":         gorm.Expr("EXCLUDED.updated_at"),
		}),
	}).Create(job).Error
}

// ClaimNextResourceDeletionJob 使用 PostgreSQL FOR UPDATE SKIP LOCKED 领取一条到期的物理删除任务，
// 确保多实例并发排空 deletion outbox 时互不抢锁、互不重复认领。
func (store *Store) ClaimNextResourceDeletionJob(owner string, leaseDuration time.Duration) (*storagemodel.ResourceDeletionJob, error) {
	db := store.DB()
	var err error
	now := time.Now().UTC()
	var job storagemodel.ResourceDeletionJob
	err = db.Transaction(func(tx *gorm.DB) error {
		available := "(status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))) AND next_attempt_at <= ?"
		result := tx.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"}).
			Where(available, storagedto.ResourceDeletionStatusPending, storagedto.ResourceDeletionStatusProcessing, now, now).
			Order("next_attempt_at asc, created_at asc").
			Limit(1).
			Find(&job)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			job = storagemodel.ResourceDeletionJob{}
			return nil
		}
		updated := tx.Model(&storagemodel.ResourceDeletionJob{}).
			Where("id = ?", job.ID).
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
			job = storagemodel.ResourceDeletionJob{}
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
	return db.Where("id = ? AND lease_owner = ?", id, owner).Delete(&storagemodel.ResourceDeletionJob{}).Error
}

// RetryResourceDeletionJob 失败后回到 pending 并延期。
func (store *Store) RetryResourceDeletionJob(id, owner, lastError string, nextAttemptAt time.Time) error {
	db := store.DB()
	return db.Model(&storagemodel.ResourceDeletionJob{}).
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
