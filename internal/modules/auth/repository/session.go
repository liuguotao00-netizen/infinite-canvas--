package repository

import (
	authdto "mfncanvas/internal/modules/auth/dto"

	"gorm.io/gorm"
)

// SaveSession 保存登录会话。
func (store *Store) SaveSession(session authdto.UserSession) error {
	db := store.DB()
	return db.Save(&session).Error
}

// GetSessionByID 按会话 ID 查询。
func (store *Store) GetSessionByID(id string) (authdto.UserSession, bool, error) {
	db := store.DB()
	var err error
	session := authdto.UserSession{}
	err = db.Where("id = ?", id).First(&session).Error
	if err == gorm.ErrRecordNotFound {
		return authdto.UserSession{}, false, nil
	}
	return session, err == nil, err
}

// GetSessionByRefreshHash 按 Refresh Token 哈希查询。
func (store *Store) GetSessionByRefreshHash(hash string) (authdto.UserSession, bool, error) {
	db := store.DB()
	var err error
	session := authdto.UserSession{}
	err = db.Where("refresh_token_hash = ?", hash).First(&session).Error
	if err == gorm.ErrRecordNotFound {
		return authdto.UserSession{}, false, nil
	}
	return session, err == nil, err
}

// RotateSessionRefresh 使用 WHERE id=? AND refresh_token_hash=? 的 CAS 原子轮换 Refresh Token：
// RowsAffected==0 表示旧令牌已被并发轮换/吊销，调用方必须拒绝并触发复用检测。
func (store *Store) RotateSessionRefresh(id string, oldHash string, newHash string, expiresAt string, lastSeenAt string) (bool, error) {
	db := store.DB()
	var rotated bool
	err := db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&authdto.UserSession{}).
			Where("id = ? AND refresh_token_hash = ? AND revoked_at = ?", id, oldHash, "").
			Updates(map[string]any{
				"refresh_token_hash": newHash,
				"expires_at":         expiresAt,
				"last_seen_at":       lastSeenAt,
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
	return db.Model(&authdto.UserSession{}).Where("id = ?", id).Update("revoked_at", revokedAt).Error
}

// RevokeUserSessions 吊销用户全部会话，exceptID 用于保留当前会话。
func (store *Store) RevokeUserSessions(userID string, exceptID string, revokedAt string) error {
	db := store.DB()
	tx := db.Model(&authdto.UserSession{}).Where("user_id = ? AND revoked_at = ?", userID, "")
	if exceptID != "" {
		tx = tx.Where("id <> ?", exceptID)
	}
	return tx.Update("revoked_at", revokedAt).Error
}

// ListActiveSessions 查询用户未吊销且未过期的会话。
func (store *Store) ListActiveSessions(userID string, now string) ([]authdto.UserSession, error) {
	db := store.DB()
	var err error
	var sessions []authdto.UserSession
	err = db.Where("user_id = ? AND revoked_at = ? AND expires_at > ?", userID, "", now).
		Order("last_seen_at desc").
		Find(&sessions).Error
	return sessions, err
}

// ListUserSessions 查询用户全部会话记录，供吊销后清理缓存使用（含已吊销会话）。
func (store *Store) ListUserSessions(userID string) ([]authdto.UserSession, error) {
	db := store.DB()
	var sessions []authdto.UserSession
	err := db.Where("user_id = ?", userID).Find(&sessions).Error
	return sessions, err
}
