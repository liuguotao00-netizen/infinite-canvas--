package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	storagedto "mfncanvas/internal/modules/storage/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	"mfncanvas/internal/platform/database"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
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

// FindUserVoiceByIDOrVoiceID 单条 SQL（LIMIT 1）按记录主键 id 或 provider voice_id 检索当前用户的单条音色，
// 优先精确命中主键 id，其次按最近更新时间命中 voice_id，消除全表拉取。
func (store *Store) FindUserVoiceByIDOrVoiceID(ctx context.Context, userID, key string) (usersmodel.UserVoice, bool, error) {
	userID = strings.TrimSpace(userID)
	key = strings.TrimSpace(key)
	if userID == "" || key == "" {
		return usersmodel.UserVoice{}, false, nil
	}
	var records []usersmodel.UserVoice
	err := store.DB().WithContext(ctx).
		Where("user_id = ? AND (id = ? OR voice_id = ?)", userID, key, key).
		Order(clause.Expr{SQL: "CASE WHEN id = ? THEN 0 ELSE 1 END, updated_at DESC, created_at DESC", Vars: []any{key}}).
		Limit(1).
		Find(&records).Error
	if err != nil {
		return usersmodel.UserVoice{}, false, err
	}
	if len(records) == 0 {
		return usersmodel.UserVoice{}, false, nil
	}
	return records[0], true, nil
}

// CountUserVoicesTx 在调用方事务内统计用户当前已保存的个人音色数量（配合 users 行锁防并发超限）。
func (store *Store) CountUserVoicesTx(ctx context.Context, tx *gorm.DB, userID string) (int64, error) {
	if tx == nil {
		return 0, errors.New("统计个人音色缺少事务连接")
	}
	var count int64
	err := tx.WithContext(ctx).
		Model(&usersmodel.UserVoice{}).
		Where("user_id = ?", userID).
		Count(&count).Error
	return count, err
}

// GetUserVoiceForUpdateTx 在事务内以 FOR UPDATE 锁定单条个人音色行。
func (store *Store) GetUserVoiceForUpdateTx(ctx context.Context, tx *gorm.DB, userID, id string) (usersmodel.UserVoice, bool, error) {
	if tx == nil {
		return usersmodel.UserVoice{}, false, errors.New("锁定个人音色缺少事务连接")
	}
	var record usersmodel.UserVoice
	err := lockRowsForUpdate(tx.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID)).First(&record).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersmodel.UserVoice{}, false, nil
	}
	if err != nil {
		return usersmodel.UserVoice{}, false, err
	}
	return record, true, nil
}

// CreateUserVoiceTx 在同一事务内插入个人音色并按已验权的结构化资源 ID 列表同步 resource_references。
func (store *Store) CreateUserVoiceTx(ctx context.Context, tx *gorm.DB, record usersmodel.UserVoice, verifiedResourceIDs []string) (usersmodel.UserVoice, error) {
	if tx == nil {
		return usersmodel.UserVoice{}, errors.New("创建个人音色缺少事务连接")
	}
	scopedTx := tx.WithContext(ctx)
	if err := scopedTx.Create(&record).Error; err != nil {
		return usersmodel.UserVoice{}, err
	}
	if err := database.SyncResourceReferencesTx(scopedTx, storagedto.ResourceReferenceOwnerUserVoice, record.ID, record.UserID, verifiedResourceIDs, time.Now().UTC()); err != nil {
		return usersmodel.UserVoice{}, err
	}
	return record, nil
}

// UpdateUserVoiceTx 在同一事务内更新个人音色并按已验权的结构化资源 ID 列表同步 resource_references。
func (store *Store) UpdateUserVoiceTx(ctx context.Context, tx *gorm.DB, record usersmodel.UserVoice, verifiedResourceIDs []string) (usersmodel.UserVoice, error) {
	if tx == nil {
		return usersmodel.UserVoice{}, errors.New("更新个人音色缺少事务连接")
	}
	scopedTx := tx.WithContext(ctx)
	if err := scopedTx.Save(&record).Error; err != nil {
		return usersmodel.UserVoice{}, err
	}
	if err := database.SyncResourceReferencesTx(scopedTx, storagedto.ResourceReferenceOwnerUserVoice, record.ID, record.UserID, verifiedResourceIDs, time.Now().UTC()); err != nil {
		return usersmodel.UserVoice{}, err
	}
	return record, nil
}

// DeleteUserVoiceTx 在同一事务内删除个人音色并清空其全部 resource_references。
func (store *Store) DeleteUserVoiceTx(ctx context.Context, tx *gorm.DB, userID, id string) (bool, error) {
	if tx == nil {
		return false, errors.New("删除个人音色缺少事务连接")
	}
	scopedTx := tx.WithContext(ctx)
	result := scopedTx.Where("id = ? AND user_id = ?", id, userID).Delete(&usersmodel.UserVoice{})
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected == 0 {
		return false, nil
	}
	if err := database.SyncResourceReferencesTx(scopedTx, storagedto.ResourceReferenceOwnerUserVoice, id, userID, nil, time.Now().UTC()); err != nil {
		return false, err
	}
	return true, nil
}

// DeleteAllUserVoicesTx 在调用方事务内批量删除指定用户的全部个人音色（供删号/注销级联清理使用）。
func (store *Store) DeleteAllUserVoicesTx(ctx context.Context, tx *gorm.DB, userID string) error {
	if tx == nil {
		return errors.New("清理用户个人音色缺少事务连接")
	}
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	return tx.WithContext(ctx).Where("user_id = ?", userID).Delete(&usersmodel.UserVoice{}).Error
}
