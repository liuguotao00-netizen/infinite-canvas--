package service

import (
	usersmodel "mfncanvas/internal/modules/users/model"
	usersrepository "mfncanvas/internal/modules/users/repository"

	"gorm.io/gorm"
)

// LockUserTx 按用户行加锁，串行化同一用户的支付下单准入与会员履约等关键写入。
// 调用方必须处于同一数据库事务内；行不存在时返回错误，避免在无主体的情况下继续写入。
func LockUserTx(tx *gorm.DB, userID string) error {
	return usersrepository.NewStore(tx).LockUserRowTx(tx, userID)
}

// ApplyMembership 仅更新用户的会员到期时间，绝不覆写基础分组 users.user_group；
// 会员生效期内的动态分组由 EffectiveUserGroupCodeWith 结合活跃会员订单计算，过期后自动回落原基础分组。
func ApplyMembership(tx *gorm.DB, userID, endsAt, updatedAt string) error {
	return tx.Model(&usersmodel.User{}).Where("id = ?", userID).Updates(map[string]any{
		"membership_until": endsAt,
		"updated_at":       updatedAt,
	}).Error
}
