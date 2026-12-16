package repository

import (
	"mfncanvas/internal/model"
)

// CreateResource 新建资源行。
func CreateResource(resource *model.Resource) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(resource).Error
}

// SaveResource 保存资源行。
func SaveResource(resource *model.Resource) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(resource).Error
}

// GetResource 按 ID 取资源。
func GetResource(id string) (model.Resource, error) {
	db, err := DB()
	if err != nil {
		return model.Resource{}, err
	}
	var resource model.Resource
	err = db.First(&resource, "id = ?", id).Error
	return resource, err
}

// GetResourceForUser 按用户取资源。
func GetResourceForUser(userID, id string) (model.Resource, error) {
	db, err := DB()
	if err != nil {
		return model.Resource{}, err
	}
	var resource model.Resource
	err = db.First(&resource, "id = ? AND user_id = ?", id, userID).Error
	return resource, err
}
