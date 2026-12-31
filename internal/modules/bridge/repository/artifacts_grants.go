package repository

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	bridgemodel "mfncanvas/internal/modules/bridge/model"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/database"
)

// CreateArtifact 创建跨机中转产物待上传槽位。
func (s *Store) CreateArtifact(row *bridgemodel.BridgeArtifact) error {
	return s.db.Create(row).Error
}

// ArtifactByID 按主键读取跨机中转产物。
func (s *Store) ArtifactByID(id string) (*bridgemodel.BridgeArtifact, error) {
	var row bridgemodel.BridgeArtifact
	if err := s.db.First(&row, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// ArtifactForUser 按用户与主键读取未删除的跨机产物。
func (s *Store) ArtifactForUser(userID, id string) (*bridgemodel.BridgeArtifact, error) {
	var row bridgemodel.BridgeArtifact
	if err := s.db.Where("id = ? AND user_id = ? AND status <> ?", id, userID, "deleted").First(&row).Error; err != nil {
		return nil, err
	}
	return &row, nil
}

// PendingUploadArtifactsForJob 查询指定任务待上传的产物槽位（供进入 PhaseOffered 时现场刷新 15m 令牌）。
func (s *Store) PendingUploadArtifactsForJob(jobID string) ([]bridgemodel.BridgeArtifact, error) {
	var rows []bridgemodel.BridgeArtifact
	err := s.db.Where("job_id = ? AND status = ?", jobID, "pending_upload").
		Order("created_at ASC").
		Find(&rows).Error
	return rows, err
}

// RefreshArtifactUploadToken 更新待上传产物槽位的短时效上传令牌哈希与过期时间。
func (s *Store) RefreshArtifactUploadToken(artifactID, uploadHash string, expiresAt, now time.Time) error {
	return s.db.Model(&bridgemodel.BridgeArtifact{}).
		Where("id = ? AND status = ?", artifactID, "pending_upload").
		Updates(map[string]any{
			"upload_hash":    uploadHash,
			"upload_expires": expiresAt,
			"updated_at":     now,
		}).Error
}

// ClaimArtifactUploadCAS 原子将产物状态从 pending_upload 推进为 uploading，防止并发重复上传覆写。
func (s *Store) ClaimArtifactUploadCAS(artifactID, expectedUploadHash string, now time.Time) (bool, error) {
	res := s.db.Model(&bridgemodel.BridgeArtifact{}).
		Where("id = ? AND status = ? AND upload_hash = ? AND upload_expires > ?", artifactID, "pending_upload", expectedUploadHash, now).
		Updates(map[string]any{
			"status":     "uploading",
			"updated_at": now,
		})
	return res.RowsAffected == 1, res.Error
}

// RevertArtifactUploading 在上传校验或对象写入失败时将状态从 uploading 回退为 pending_upload（已就绪或已删除则无操作）。
func (s *Store) RevertArtifactUploading(artifactID string, now time.Time) error {
	return s.db.Model(&bridgemodel.BridgeArtifact{}).
		Where("id = ? AND status = ?", artifactID, "uploading").
		Updates(map[string]any{
			"status":     "pending_upload",
			"updated_at": now,
		}).Error
}

// CompleteArtifactUpload 在单一事务内将跨机产物置为 ready 并登记 resource_references（owner_type = bridge_artifact），
// 使底层对象纳入 storage 模块阻断保护。若上传期间产物已被用户删除，返回 staleDeleted=true 以便外层立即释放临时对象。
func (s *Store) CompleteArtifactUpload(
	artifactID, resourceID, storageKey, mimeType, sha256Hex string,
	sizeBytes int64,
	now time.Time,
) (*bridgemodel.BridgeArtifact, bool, error) {
	var updated *bridgemodel.BridgeArtifact
	var staleDeleted bool
	err := s.db.Transaction(func(txDB *gorm.DB) error {
		var row bridgemodel.BridgeArtifact
		if err := txDB.Clauses(clause.Locking{Strength: "UPDATE"}).First(&row, "id = ?", artifactID).Error; err != nil {
			return err
		}
		if row.Status == "deleted" {
			staleDeleted = true
			return nil
		}
		if err := txDB.Model(&bridgemodel.BridgeArtifact{}).Where("id = ?", row.ID).Updates(map[string]any{
			"status":       "ready",
			"resource_id":  resourceID,
			"storage_key":  storageKey,
			"size_bytes":   sizeBytes,
			"sha256":       sha256Hex,
			"mime_type":    mimeType,
			"upload_hash":  "",
			"completed_at": now,
			"updated_at":   now,
		}).Error; err != nil {
			return err
		}
		if err := database.SyncResourceReferencesTx(
			txDB,
			storagedto.ResourceReferenceOwnerBridgeArtifact,
			row.ID,
			row.UserID,
			[]string{resourceID},
			now,
		); err != nil {
			return err
		}
		if err := txDB.First(&row, "id = ?", row.ID).Error; err != nil {
			return err
		}
		updated = &row
		return nil
	})
	return updated, staleDeleted, err
}

// ListReadyResourcesForUser 查询指定用户已就绪的云端媒体资源列表（经 DAG 白名单 bridge -> storage 只读投影）。
func (s *Store) ListReadyResourcesForUser(userID, kind string, limit int) ([]storagedto.Resource, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	q := s.db.Table("resources").Where("user_id = ? AND status = ?", userID, storagedto.ResourceStatusReady)
	if kind != "" {
		q = q.Where("kind = ?", kind)
	}
	var rows []storagedto.Resource
	err := q.Order("created_at DESC").Limit(limit).Find(&rows).Error
	return rows, err
}
