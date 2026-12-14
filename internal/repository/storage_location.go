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

func StorageObjectReferenceCount(locationID, bucket, objectKey string, excludeIDs []string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	tx := db.Model(&model.StorageObject{}).Where("bucket = ? AND object_key = ?", bucket, objectKey)
	if locationID != "" {
		tx = tx.Where("location_id = ?", locationID)
	}
	if len(excludeIDs) > 0 {
		tx = tx.Where("id NOT IN ?", excludeIDs)
	}
	var total int64
	err = tx.Count(&total).Error
	return total, err
}

func StorageKindStats() ([]map[string]any, error) {
	return groupStorageStats("kind")
}

func StorageProviderStats() ([]map[string]any, error) {
	return groupStorageStats("vendor")
}

func groupStorageStats(column string) ([]map[string]any, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Key   string
		Count int64
		Bytes int64
	}
	if err := db.Model(&model.StorageObject{}).
		Select(column+" as key, COUNT(*) as count, COALESCE(SUM(bytes),0) as bytes").
		Where("deleted_at = '' OR deleted_at IS NULL").
		Group(column).Scan(&rows).Error; err != nil {
		return nil, err
	}
	result := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		key := row.Key
		if key == "" {
			key = "unknown"
		}
		result = append(result, map[string]any{"key": key, "count": row.Count, "bytes": row.Bytes})
	}
	return result, nil
}

func StorageObjectSummary() (count int64, bytes int64, err error) {
	db, err := DB()
	if err != nil {
		return 0, 0, err
	}
	var row struct {
		Count int64
		Bytes int64
	}
	err = db.Model(&model.StorageObject{}).
		Select("COUNT(*) as count, COALESCE(SUM(bytes),0) as bytes").
		Where("deleted_at = '' OR deleted_at IS NULL").
		Scan(&row).Error
	return row.Count, row.Bytes, err
}

func OffloadJobSummary() (map[string]any, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Status string
		Count  int64
	}
	if err := db.Model(&model.StorageOffloadJob{}).Select("status, COUNT(*) as count").Group("status").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string]any{"pending": int64(0), "processing": int64(0), "failed": int64(0), "done": int64(0), "cancelled": int64(0)}
	for _, row := range rows {
		out[row.Status] = row.Count
	}
	return out, nil
}
