package repository

import (
	"mfncanvas/internal/model"
)

func CreateStorageLocation(location *model.StorageLocation) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(location).Error
}

func SaveStorageLocation(location *model.StorageLocation) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(location).Error
}

func GetStorageLocation(id string) (*model.StorageLocation, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var location model.StorageLocation
	if err := db.First(&location, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &location, nil
}

func StorageLocationByDigest(scope, ownerID, provider, digest string) (*model.StorageLocation, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var location model.StorageLocation
	err = db.Where("scope = ? AND owner_id = ? AND provider = ? AND location_digest = ?", scope, ownerID, provider, digest).First(&location).Error
	if err != nil {
		return nil, err
	}
	return &location, nil
}

func CountStorageLocationHistory(scope, ownerID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.StorageLocation{}).Where("scope = ? AND owner_id = ?", scope, ownerID).Count(&total).Error
	return total, err
}

func OffloadJobSummary() (map[string]any, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	active := []model.ResourceOffloadStatus{model.ResourceOffloadPending, model.ResourceOffloadProcessing}
	var row struct {
		Count int64
		Bytes int64
	}
	if err := db.Model(&model.ResourceOffloadJob{}).
		Select("COUNT(*) AS count, COALESCE(SUM(size), 0) AS bytes").
		Where("status IN ?", active).
		Scan(&row).Error; err != nil {
		return nil, err
	}
	var failed int64
	if err := db.Model(&model.ResourceOffloadJob{}).Where("status = ?", model.ResourceOffloadFailed).Count(&failed).Error; err != nil {
		return nil, err
	}
	out := map[string]any{
		"pending":      row.Count,
		"pendingBytes": row.Bytes,
		"failed":       failed,
	}
	var oldest model.ResourceOffloadJob
	result := db.Where("status IN ?", active).Order("created_at asc").Limit(1).Find(&oldest)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 1 {
		out["oldestPending"] = oldest.CreatedAt
		var latest model.ResourceOffloadJob
		if err := db.Where("status IN ? AND last_error_code <> ''", active).Order("updated_at desc").Limit(1).Find(&latest).Error; err != nil {
			return nil, err
		}
		if latest.LastErrorCode != "" {
			out["lastErrorCode"] = latest.LastErrorCode
		}
	}
	return out, nil
}
