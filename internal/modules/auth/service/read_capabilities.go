package service

import (
	authrepository "mfncanvas/internal/modules/auth/repository"

	"gorm.io/gorm"
)

// RevokeUserSessionsInStore 批量吊销用户会话记录，供装配层关闭或删除用户时调用。
func RevokeUserSessionsInStore(store *gorm.DB, userID, exceptSessionID, revokedAt string) error {
	return authrepository.NewStore(store).RevokeUserSessions(userID, exceptSessionID, revokedAt)
}
