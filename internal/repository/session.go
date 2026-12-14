package repository

import (
	"mfncanvas/internal/model"
	"gorm.io/gorm"
)

// SaveSession 保存登录会话。
func SaveSession(session model.UserSession) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Save(&session).Error
}

// GetSessionByID 按会话 ID 查询。
func GetSessionByID(id string) (model.UserSession, bool, error) {
	db, err := DB()
	if err != nil {
		return model.UserSession{}, false, err
	}
	session := model.UserSession{}
	err = db.Where("id = ?", id).First(&session).Error
	if err == gorm.ErrRecordNotFound {
		return model.UserSession{}, false, nil
	}
	return session, err == nil, err
}

// GetSessionByRefreshHash 按 Refresh Token 哈希查询。
func GetSessionByRefreshHash(hash string) (model.UserSession, bool, error) {
	db, err := DB()
	if err != nil {
		return model.UserSession{}, false, err
	}
	session := model.UserSession{}
	err = db.Where("refresh_token_hash = ?", hash).First(&session).Error
	if err == gorm.ErrRecordNotFound {
		return model.UserSession{}, false, nil
	}
	return session, err == nil, err
}

// UpdateSessionRefresh 轮换 Refresh Token 哈希与过期时间。
func UpdateSessionRefresh(id string, hash string, expiresAt string, lastSeenAt string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.UserSession{}).Where("id = ?", id).Updates(map[string]any{
		"refresh_token_hash": hash,
		"expires_at":         expiresAt,
		"last_seen_at":       lastSeenAt,
	}).Error
}

// TouchSession 更新会话最后活跃时间。
func TouchSession(id string, lastSeenAt string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.UserSession{}).Where("id = ?", id).Update("last_seen_at", lastSeenAt).Error
}

// RevokeSession 吊销单个会话。
func RevokeSession(id string, revokedAt string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.UserSession{}).Where("id = ?", id).Update("revoked_at", revokedAt).Error
}

// RevokeUserSessions 吊销用户全部会话，exceptID 用于保留当前会话。
func RevokeUserSessions(userID string, exceptID string, revokedAt string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	tx := db.Model(&model.UserSession{}).Where("user_id = ? AND revoked_at = ?", userID, "")
	if exceptID != "" {
		tx = tx.Where("id <> ?", exceptID)
	}
	return tx.Update("revoked_at", revokedAt).Error
}

// ListActiveSessions 查询用户未吊销且未过期的会话。
func ListActiveSessions(userID string, now string) ([]model.UserSession, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var sessions []model.UserSession
	err = db.Where("user_id = ? AND revoked_at = ? AND expires_at > ?", userID, "", now).
		Order("last_seen_at desc").
		Find(&sessions).Error
	return sessions, err
}

// DeleteExpiredSessions 清理过期会话。
func DeleteExpiredSessions(before string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Where("expires_at < ? OR revoked_at <> ''", before).Delete(&model.UserSession{}).Error
}
