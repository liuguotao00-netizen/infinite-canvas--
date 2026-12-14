package repository

import (
	"mfncanvas/internal/model"
)

// SaveStorageObject 保存存储对象记录。
func SaveStorageObject(object model.StorageObject) (model.StorageObject, error) {
	db, err := DB()
	if err != nil {
		return model.StorageObject{}, err
	}
	return object, db.Save(&object).Error
}

// GetStorageObject 根据 ID 获取存储对象。
func GetStorageObject(id string) (model.StorageObject, error) {
	db, err := DB()
	if err != nil {
		return model.StorageObject{}, err
	}
	var object model.StorageObject
	err = db.First(&object, "id = ?", id).Error
	return object, err
}

// DeleteStorageObjectRecord 删除存储对象记录。
func DeleteStorageObjectRecord(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Delete(&model.StorageObject{}, "id = ?", id).Error
}

// SumStorageBytesByUser 按创建用户汇总未删除索引的字节数。
func SumStorageBytesByUser(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	query := db.Model(&model.StorageObject{}).Where("deleted_at = '' OR deleted_at IS NULL")
	if userID != "" {
		query = query.Where("created_by = ?", userID)
	}
	err = query.Select("COALESCE(SUM(bytes), 0)").Scan(&total).Error
	return total, err
}

// ListStorageObjects 分页列出存储对象。
func ListStorageObjects(query model.Query) ([]model.StorageObject, int64, error) {
	query.Normalize()
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	tx := db.Model(&model.StorageObject{}).Where("deleted_at = '' OR deleted_at IS NULL")
	if query.UserID != "" {
		tx = tx.Where("created_by = ?", query.UserID)
	}
	if query.Keyword != "" {
		like := "%" + query.Keyword + "%"
		tx = tx.Where("object_key LIKE ? OR id LIKE ? OR mime_type LIKE ?", like, like, like)
	}
	if query.Type != "" {
		tx = tx.Where("kind = ?", query.Type)
	}
	if query.Provider != "" {
		tx = tx.Where("vendor = ?", query.Provider)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.StorageObject
	err = tx.Order("created_at desc").Offset(query.Offset()).Limit(query.PageSize).Find(&items).Error
	return items, total, err
}
