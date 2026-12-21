package repository

import (
	storagedto "mfncanvas/internal/modules/storage/dto"
	"time"

	"gorm.io/gorm"
)

func (store *Store) CreateStorageLocationTx(tx *gorm.DB, location *storagedto.StorageLocation) error {
	db, err := store.queryDB(tx)
	if err != nil {
		return err
	}
	return db.Create(location).Error
}

func (store *Store) SaveStorageLocationTx(tx *gorm.DB, location *storagedto.StorageLocation) error {
	db, err := store.queryDB(tx)
	if err != nil {
		return err
	}
	return db.Save(location).Error
}

func (store *Store) GetStorageLocation(id string) (*storagedto.StorageLocation, error) {
	db := store.DB()
	var location storagedto.StorageLocation
	if err := db.First(&location, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &location, nil
}

func (store *Store) StorageLocationByDigestTx(tx *gorm.DB, scope, ownerID, provider, digest string) (*storagedto.StorageLocation, error) {
	db, err := store.queryDB(tx)
	if err != nil {
		return nil, err
	}
	var location storagedto.StorageLocation
	err = db.Where("scope = ? AND owner_id = ? AND provider = ? AND location_digest = ?", scope, ownerID, provider, digest).First(&location).Error
	if err != nil {
		return nil, err
	}
	return &location, nil
}

// OffloadJobSummary 补传任务汇总。
type OffloadJobSummaryResult struct {
	Pending       int64      `json:"pending"`
	PendingBytes  int64      `json:"pendingBytes"`
	Failed        int64      `json:"failed"`
	OldestPending *time.Time `json:"oldestPending,omitempty"`
	LastErrorCode string     `json:"lastErrorCode,omitempty"`
}

func (store *Store) OffloadJobSummary() (OffloadJobSummaryResult, error) {
	db := store.DB()
	active := []storagedto.ResourceOffloadStatus{storagedto.ResourceOffloadPending, storagedto.ResourceOffloadProcessing}
	var row struct {
		Count int64
		Bytes int64
	}
	if err := db.Model(&storagedto.ResourceOffloadJob{}).
		Select("COUNT(*) AS count, COALESCE(SUM(size), 0) AS bytes").
		Where("status IN ?", active).
		Scan(&row).Error; err != nil {
		return OffloadJobSummaryResult{}, err
	}
	var failed int64
	if err := db.Model(&storagedto.ResourceOffloadJob{}).Where("status = ?", storagedto.ResourceOffloadFailed).Count(&failed).Error; err != nil {
		return OffloadJobSummaryResult{}, err
	}
	out := OffloadJobSummaryResult{
		Pending:      row.Count,
		PendingBytes: row.Bytes,
		Failed:       failed,
	}
	var oldest storagedto.ResourceOffloadJob
	result := db.Where("status IN ?", active).Order("created_at asc").Limit(1).Find(&oldest)
	if result.Error != nil {
		return OffloadJobSummaryResult{}, result.Error
	}
	if result.RowsAffected == 1 {
		createdAt := oldest.CreatedAt
		out.OldestPending = &createdAt
		var latest storagedto.ResourceOffloadJob
		if err := db.Where("status IN ? AND last_error_code <> ''", active).Order("updated_at desc").Limit(1).Find(&latest).Error; err != nil {
			return OffloadJobSummaryResult{}, err
		}
		if latest.LastErrorCode != "" {
			out.LastErrorCode = latest.LastErrorCode
		}
	}
	return out, nil
}
