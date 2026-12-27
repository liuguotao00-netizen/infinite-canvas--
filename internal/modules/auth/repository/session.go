package repository

import (
	authmodel "mfncanvas/internal/modules/auth/model"

	"gorm.io/gorm"
)

// SaveSession 保存登录会话。
func (store *Store) SaveSession(session authmodel.UserSession) error {
	db := store.DB()
	return db.Save(&session).Error
}

// GetSessionByID 按会话 ID 查询。
func (store *Store) GetSessionByID(id string) (authmodel.UserSession, bool, error) {
	db := store.DB()
	var err error
	session := authmodel.UserSession{}
	err = db.Where("id = ?", id).First(&session).Error
	if err == gorm.ErrRecordNotFound {
		return authmodel.UserSession{}, false, nil
	}
	return session, err == nil, err
}

// GetSessionByRefreshHash 按 Refresh Token 哈希查询。
func (store *Store) GetSessionByRefreshHash(hash string) (authmodel.UserSession, bool, error) {
	db := store.DB()
	var err error
	session := authmodel.UserSession{}
	err = db.Where("refresh_token_hash = ?", hash).First(&session).Error
	if err == gorm.ErrRecordNotFound {
		return authmodel.UserSession{}, false, nil
	}
	return session, err == nil, err
}

// GetSessionByPreviousRefreshHash 按上一代 Refresh Token 哈希查询，用于轮换宽限窗/盗用判定。
func (store *Store) GetSessionByPreviousRefreshHash(hash string) (authmodel.UserSession, bool, error) {
	session := authmodel.UserSession{}
	err := store.DB().Where("previous_refresh_hash = ?", hash).First(&session).Error
	if err == gorm.ErrRecordNotFound {
		return authmodel.UserSession{}, false, nil
	}
	return session, err == nil, err
}

// RotateSessionRefresh 使用 WHERE id=? AND refresh_token_hash=? 的 CAS 原子轮换 Refresh Token：
// next 携带新哈希/过期时间/设备信息，旧哈希与轮换时间同事务落库作为宽限窗依据；
// rotated=false 表示旧令牌已被并发轮换/吊销，由调用方按宽限窗语义处理。
func (store *Store) RotateSessionRefresh(next authmodel.UserSession, oldHash string, rotatedAt string) (bool, error) {
	db := store.DB()
	var rotated bool
	err := db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&authmodel.UserSession{}).
			Where("id = ? AND refresh_token_hash = ? AND revoked_at = ?", next.ID, oldHash, "").
			Updates(map[string]any{
				"refresh_token_hash":    next.RefreshTokenHash,
				"previous_refresh_hash": oldHash,
				"rotated_at":            rotatedAt,
				"expires_at":            next.ExpiresAt,
				"last_seen_at":          next.LastSeenAt,
				"device_id":             next.DeviceID,
				"ip":                    next.IP,
				"user_agent":            next.UserAgent,
			})
		if result.Error != nil {
			return result.Error
		}
		rotated = result.RowsAffected == 1
		return nil
	})
	return rotated, err
}

// RevokeSession 吊销单个会话。
func (store *Store) RevokeSession(id string, revokedAt string) error {
	db := store.DB()
	return db.Model(&authmodel.UserSession{}).Where("id = ?", id).Update("revoked_at", revokedAt).Error
}

// RevokeUserSessions 吊销用户全部会话，exceptID 用于保留当前会话。
func (store *Store) RevokeUserSessions(userID string, exceptID string, revokedAt string) error {
	db := store.DB()
	tx := db.Model(&authmodel.UserSession{}).Where("user_id = ? AND revoked_at = ?", userID, "")
	if exceptID != "" {
		tx = tx.Where("id <> ?", exceptID)
	}
	return tx.Update("revoked_at", revokedAt).Error
}

// ListActiveSessions 查询用户未吊销且未过期的会话。
func (store *Store) ListActiveSessions(userID string, now string) ([]authmodel.UserSession, error) {
	db := store.DB()
	var err error
	var sessions []authmodel.UserSession
	err = db.Where("user_id = ? AND revoked_at = ? AND expires_at > ?", userID, "", now).
		Order("last_seen_at desc").
		Limit(500).
		Find(&sessions).Error
	return sessions, err
}

// ListUserSessions 查询用户全部会话记录，供吊销后清理缓存使用（含已吊销会话，施加硬上限防历史堆积拖垮内存）。
func (store *Store) ListUserSessions(userID string) ([]authmodel.UserSession, error) {
	db := store.DB()
	var sessions []authmodel.UserSession
	err := db.Where("user_id = ?", userID).Order("last_seen_at desc").Limit(1000).Find(&sessions).Error
	return sessions, err
}
