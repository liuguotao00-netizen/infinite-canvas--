package repository

import (
	"errors"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"strings"
	"time"

	"gorm.io/gorm"
)

func (store *Store) CreateUploadReservation(item *storagedto.UploadReservation) error {
	db := store.DB()
	return db.Create(item).Error
}

func (store *Store) GetUploadReservation(id string) (*storagedto.UploadReservation, error) {
	db := store.DB()
	var item storagedto.UploadReservation
	if err := db.Where("id = ?", id).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("上传会话不存在")
		}
		return nil, err
	}
	return &item, nil
}

func (store *Store) DeleteUploadReservation(id string) error {
	db := store.DB()
	return db.Where("id = ?", id).Delete(&storagedto.UploadReservation{}).Error
}

// ReleaseUploadReservation 释放未消费的临时上传预留（普通上传/生成失败时调用）。
func (store *Store) ReleaseUploadReservation(id string) error {
	db := store.DB()
	return db.Where("id = ? AND consumed_at = ''", id).Delete(&storagedto.UploadReservation{}).Error
}

// ConsumeUploadReservationWithResourceTx 以 CAS 标记上传预留已消费并按实际字节结算预留：
// 重复/并发 complete 只有第一个 RowsAffected=1，其余请求读取 ResourceID 幂等返回同一资源。
func (store *Store) ConsumeUploadReservationWithResourceTx(tx *gorm.DB, id, resourceID string, actualBytes int64, at time.Time) (bool, error) {
	db := tx
	if db == nil {
		db = store.DB()
	}
	result := db.Model(&storagedto.UploadReservation{}).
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

func (store *Store) ConsumeUploadReservationWithResource(id, resourceID string, at time.Time) (bool, error) {
	return store.ConsumeUploadReservationWithResourceTx(nil, id, resourceID, 0, at)
}

// DeleteExpiredUploadReservations 删除已消费或已过期的上传预留，返回被清理的 uploadID，
// 供清理 worker 同步删除对应分片目录。
func (store *Store) DeleteExpiredUploadReservations(now time.Time) ([]string, error) {
	db := store.DB()
	cutoff := now.UTC().Format(time.RFC3339)
	var rows []storagedto.UploadReservation
	if err := db.Where("status = ? OR consumed_at <> '' OR expires_at <= ?", storagedto.UploadReservationStatusConsumed, cutoff).Limit(1000).Find(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	if err := db.Where("status = ? OR consumed_at <> '' OR expires_at <= ?", storagedto.UploadReservationStatusConsumed, cutoff).Delete(&storagedto.UploadReservation{}).Error; err != nil {
		return nil, err
	}
	return ids, nil
}

func (store *Store) ListActiveUploadReservationIDs(now time.Time) (map[string]struct{}, error) {
	db := store.DB()
	var ids []string
	if err := db.Model(&storagedto.UploadReservation{}).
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

func (store *Store) CountActiveUploadReservations(userID string, now time.Time) (int64, error) {
	db := store.DB()
	var err error
	var count int64
	err = db.Model(&storagedto.UploadReservation{}).
		Where("user_id = ? AND status = ? AND consumed_at = '' AND expires_at > ?", userID, storagedto.UploadReservationStatusActive, now.UTC().Format(time.RFC3339)).
		Count(&count).Error
	return count, err
}
