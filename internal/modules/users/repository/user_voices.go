package repository

import (
	"context"
	"errors"

	usersmodel "mfncanvas/internal/modules/users/model"

	"gorm.io/gorm"
)

// ListUserVoices 按收藏优先、更新时间倒序读取用户的全部个人音色记录。
func (store *Store) ListUserVoices(ctx context.Context, userID string) ([]usersmodel.UserVoice, error) {
	var records []usersmodel.UserVoice
	err := store.DB().WithContext(ctx).
		Where("user_id = ?", userID).
		Order("is_favorite DESC, updated_at DESC, created_at DESC").
		Find(&records).Error
	if err != nil {
		return nil, err
	}
	return records, nil
}

// CountUserVoices 统计用户当前已保存的个人音色数量。
func (store *Store) CountUserVoices(ctx context.Context, userID string) (int64, error) {
	var count int64
	err := store.DB().WithContext(ctx).
		Model(&usersmodel.UserVoice{}).
		Where("user_id = ?", userID).
		Count(&count).Error
	return count, err
}

// GetUserVoice 按用户与 ID 查询单条个人音色记录。
func (store *Store) GetUserVoice(ctx context.Context, userID, id string) (usersmodel.UserVoice, bool, error) {
	var record usersmodel.UserVoice
	err := store.DB().WithContext(ctx).
		Where("id = ? AND user_id = ?", id, userID).
		First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersmodel.UserVoice{}, false, nil
	}
	if err != nil {
		return usersmodel.UserVoice{}, false, err
	}
	return record, true, nil
}

// CreateUserVoice 持久化新创建的个人音色记录。
func (store *Store) CreateUserVoice(ctx context.Context, record usersmodel.UserVoice) (usersmodel.UserVoice, error) {
	if err := store.DB().WithContext(ctx).Create(&record).Error; err != nil {
		return usersmodel.UserVoice{}, err
	}
	return record, nil
}

// UpdateUserVoice 更新已存在的个人音色记录。
func (store *Store) UpdateUserVoice(ctx context.Context, record usersmodel.UserVoice) (usersmodel.UserVoice, error) {
	if err := store.DB().WithContext(ctx).Save(&record).Error; err != nil {
		return usersmodel.UserVoice{}, err
	}
	return record, nil
}

// DeleteUserVoice 按用户与 ID 删除单条个人音色记录，返回是否命中删除。
func (store *Store) DeleteUserVoice(ctx context.Context, userID, id string) (bool, error) {
	result := store.DB().WithContext(ctx).
		Where("id = ? AND user_id = ?", id, userID).
		Delete(&usersmodel.UserVoice{})
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}
