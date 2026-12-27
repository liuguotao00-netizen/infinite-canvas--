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

func (store *Store) CreateUploadReservation(item *storagemodel.UploadReservation) error {
	db := store.DB()
	return db.Create(item).Error
}

func (store *Store) GetUploadReservation(id string) (*storagemodel.UploadReservation, error) {
	db := store.DB()
	var item storagemodel.UploadReservation
	if err := db.Where("id = ?", id).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("上传会话不存在")
		}
		return nil, err
	}
	return &item, nil
}

// SetUploadReservationCloudMultipart 记录云端无状态分片上传的存储位置、对象键、云端 UploadID 与初始元信息。
func (store *Store) SetUploadReservationCloudMultipart(id, userID, locationID, objectKey, multipartUploadID, partsJSON string) error {
	res := store.DB().Model(&storagemodel.UploadReservation{}).
		Where("id = ? AND user_id = ? AND status = ? AND consumed_at = ''", id, userID, storagedto.UploadReservationStatusActive).
		Updates(map[string]any{
			"storage_location_id": strings.TrimSpace(locationID),
			"object_key":          strings.TrimSpace(objectKey),
			"multipart_upload_id": strings.TrimSpace(multipartUploadID),
			"parts_json":          partsJSON,
		})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return errors.New("上传会话不存在或已失效")
	}
	return nil
}

// UpdateUploadReservationPartsTx 在单事务 FOR UPDATE 行锁内原子更新云端分片列表（parts_json），
// 保证多实例并发上传不同分片时不会发生覆盖丢片。
func (store *Store) UpdateUploadReservationPartsTx(id, userID string, mutate func(current *storagemodel.UploadReservation) (string, error)) error {
	return store.DB().Transaction(func(tx *gorm.DB) error {
		var row storagemodel.UploadReservation
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", id).
			First(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errors.New("上传会话不存在")
			}
			return err
		}
		if row.UserID != userID {
			return errors.New("无权访问该上传会话")
		}
		if row.Status != storagedto.UploadReservationStatusActive || row.ConsumedAt != "" {
			return errors.New("上传会话已完成或已失效")
		}
		nextJSON, err := mutate(&row)
		if err != nil {
			return err
		}
		return tx.Model(&storagemodel.UploadReservation{}).
			Where("id = ?", row.ID).
			Update("parts_json", nextJSON).Error
	})
}

func (store *Store) DeleteUploadReservation(id string) error {
	db := store.DB()
	return db.Where("id = ?", id).Delete(&storagemodel.UploadReservation{}).Error
}

// ReleaseUploadReservation 释放未消费的临时上传预留（普通上传/生成失败时调用）。
func (store *Store) ReleaseUploadReservation(id string) error {
	db := store.DB()
	return db.Where("id = ? AND consumed_at = ''", id).Delete(&storagemodel.UploadReservation{}).Error
}

// ConsumeUploadReservationWithResourceTx 以 CAS 标记上传预留已消费并按实际字节结算预留：
// 重复/并发 complete 只有第一个 RowsAffected=1，其余请求读取 ResourceID 幂等返回同一资源。
func (store *Store) ConsumeUploadReservationWithResourceTx(tx *gorm.DB, id, resourceID string, actualBytes int64, at time.Time) (bool, error) {
	db := tx
	if db == nil {
		db = store.DB()
	}
	result := db.Model(&storagemodel.UploadReservation{}).
		Where("id = ? AND status = ? AND consumed_at = ''", id, storagedto.UploadReservationStatusActive).
		Updates(map[string]any{
			"status":         storagedto.UploadReservationStatusConsumed,
			"consumed_at":    at.UTC().Format(time.RFC3339),
			"resource_id":    strings.TrimSpace(resourceID),
			"reserved_bytes": actualBytes,
		})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

const uploadReservationDeleteBatchSize = 1000

// ListExpiredUploadReservations 按批（上限 1000）查询已消费或已过期的上传预留完整行，
// 供清理 worker 先中止云端未完成 Multipart 上传后再删除记录。
func (store *Store) ListExpiredUploadReservations(now time.Time) ([]storagemodel.UploadReservation, error) {
	db := store.DB()
	cutoff := now.UTC().Format(time.RFC3339)
	var rows []storagemodel.UploadReservation
	if err := db.Where("status = ? OR consumed_at <> '' OR expires_at <= ?", storagedto.UploadReservationStatusConsumed, cutoff).
		Order("expires_at ASC, id ASC").
		Limit(uploadReservationDeleteBatchSize).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// DeleteUploadReservationsByIDs 精准删除指定 ID 集合的上传预留行。
func (store *Store) DeleteUploadReservationsByIDs(ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return store.DB().Where("id IN ?", ids).Delete(&storagemodel.UploadReservation{}).Error
}

// DeleteExpiredUploadReservations 按批（上限 1000）删除已消费或已过期的上传预留，
// 严格仅删除本批查询出的 id 集合，避免第 1001+ 条数据库记录被提前删光导致分片目录泄漏。
func (store *Store) DeleteExpiredUploadReservations(now time.Time) ([]string, error) {
	rows, err := store.ListExpiredUploadReservations(now)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	if err := store.DeleteUploadReservationsByIDs(ids); err != nil {
		return nil, err
	}
	return ids, nil
}

func (store *Store) ListActiveUploadReservationIDs(now time.Time) (map[string]struct{}, error) {
	db := store.DB()
	var ids []string
	if err := db.Model(&storagemodel.UploadReservation{}).
		Where("status = ? AND consumed_at = '' AND expires_at > ?", storagedto.UploadReservationStatusActive, now.UTC().Format(time.RFC3339)).
		Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	result := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		result[id] = struct{}{}
	}
	return result, nil
}
