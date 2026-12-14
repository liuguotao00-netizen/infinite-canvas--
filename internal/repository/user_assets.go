package repository

import (
	"errors"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
)

func ListUserAssets(userID string, query model.Query) ([]model.UserAsset, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	query.Normalize()
	q := db.Model(&model.UserAsset{}).Where("user_id = ?", userID)
	if query.Keyword != "" {
		like := "%" + query.Keyword + "%"
		q = q.Where("title LIKE ? OR category LIKE ?", like, like)
	}
	if query.Type != "" {
		q = q.Where("kind = ?", query.Type)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.UserAsset
	err = q.Order("updated_at desc").Offset(query.Offset()).Limit(query.PageSize).Find(&items).Error
	return items, total, err
}

func GetUserAsset(userID, id string) (*model.UserAsset, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.UserAsset
	if err := db.Where("id = ? AND user_id = ?", id, userID).First(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("素材不存在")
		}
		return nil, err
	}
	return &item, nil
}

func SaveUserAsset(item *model.UserAsset) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(item).Error
}

func DeleteUserAssets(userID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("user_id = ? AND id IN ?", userID, ids).Delete(&model.UserAsset{}).Error
}

func CountUserAssets(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var count int64
	err = db.Model(&model.UserAsset{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}

func SumUserAssetPayloadBytes(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.UserAsset{}).Select("COALESCE(SUM(LENGTH(payload)), 0)").Where("user_id = ?", userID).Scan(&total).Error
	return total, err
}

func SumCanvasProjectDataBytes(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.CanvasProject{}).Select("COALESCE(SUM(LENGTH(project_data)), 0)").Where("user_id = ?", userID).Scan(&total).Error
	return total, err
}

func CountCanvasProjects(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var count int64
	err = db.Model(&model.CanvasProject{}).Where("user_id = ?", userID).Count(&count).Error
	return count, err
}
