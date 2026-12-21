package repository

import (
	"errors"
	usersdto "mfncanvas/internal/modules/users/dto"
	"strings"

	"gorm.io/gorm"
)

// HasAdmin 判断系统中是否存在管理员。
func (store *Store) HasAdmin() (bool, error) {
	db := store.DB()
	var err error
	var total int64
	err = db.Model(&usersdto.User{}).Where("role = ?", usersdto.UserRoleAdmin).Count(&total).Error
	return total > 0, err
}

// UserIDsMatchingKeyword 按用户名/手机号模糊匹配，返回最多 limit 个用户 ID。
func (store *Store) UserIDsMatchingKeyword(keyword string, limit int) ([]string, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	db := store.DB()
	var err error
	like := "%" + keyword + "%"
	var ids []string
	err = db.Model(&usersdto.User{}).
		Where("id = ? OR username LIKE ? OR phone LIKE ?", keyword, like, like).
		Limit(limit).
		Pluck("id", &ids).Error
	return ids, err
}

// UsersByIDs 按 ID 批量取用户，供管理端解析显示名。
func (store *Store) UsersByIDs(ids []string) (map[string]usersdto.User, error) {
	result := map[string]usersdto.User{}
	if len(ids) == 0 {
		return result, nil
	}
	db := store.DB()
	var users []usersdto.User
	// ids 来自分页结果集合，范围由调用方控制。
	// 批量 ID 查询配合 1000 条上限，满足用户资料补全且避免无界 IN 扫描。
	if err := db.Select("id", "username", "extra").Where("id IN ?", ids).Limit(1000).Find(&users).Error; err != nil {
		return nil, err
	}
	for _, user := range users {
		result[user.ID] = user
	}
	return result, nil
}

// GetUserByID 根据 ID 查询用户。
func (store *Store) GetUserByID(id string) (usersdto.User, bool, error) {
	db := store.DB()
	return findUser(db, "id = ?", id)
}

// GetUserByUsername 根据用户名查询用户。
func (store *Store) GetUserByUsername(username string) (usersdto.User, bool, error) {
	db := store.DB()
	return findUser(db, "username = ?", username)
}

// SaveUser 保存用户信息；元数据更新使用显式列集合，禁止 GORM Save 全字段覆盖。
func (store *Store) SaveUser(user usersdto.User) (usersdto.User, error) {
	db := store.DB()
	var existing usersdto.User
	err := db.Select("id").Where("id = ?", user.ID).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return user, db.Create(&user).Error
	}
	if err != nil {
		return user, err
	}
	if err := store.UpdateUserProfile(user.ID, map[string]any{
		"username":            user.Username,
		"password":            user.Password,
		"phone":               user.Phone,
		"avatar_url":          user.AvatarURL,
		"role":                user.Role,
		"user_group":          user.UserGroup,
		"membership_until":    user.MembershipUntil,
		"wechat_id":           user.WechatID,
		"status":              user.Status,
		"last_login_at":       user.LastLoginAt,
		"password_updated_at": user.PasswordUpdatedAt,
		"extra":               user.Extra,
		"updated_at":          user.UpdatedAt,
	}); err != nil {
		return user, err
	}
	return user, nil
}

// UpdateUserProfile 按显式字段集合更新用户，避免覆盖并发登录/会话等无关列。
func (store *Store) UpdateUserProfile(id string, fields map[string]any) error {
	if len(fields) == 0 {
		return nil
	}
	return store.DB().Model(&usersdto.User{}).Where("id = ?", id).Updates(fields).Error
}

// UpdateUserLastLogin 仅更新最后登录时间，不触碰密码/状态等并发字段。
func (store *Store) UpdateUserLastLogin(id string, now string) error {
	return store.UpdateUserProfile(id, map[string]any{"last_login_at": now, "updated_at": now})
}

// UpdateUserStatus 仅更新用户状态。
func (store *Store) UpdateUserStatus(id string, status usersdto.UserStatus, now string) error {
	return store.UpdateUserProfile(id, map[string]any{"status": status, "updated_at": now})
}

// SaveCreditLedgerEntry 保存算力流水。
func (store *Store) DeleteUser(id string) error {
	db := store.DB()
	return db.Delete(&usersdto.User{}, "id = ?", id).Error
}

// GetUserByPhone 根据手机号查询用户。
func (store *Store) GetUserByPhone(phone string) (usersdto.User, bool, error) {
	db := store.DB()
	return findUser(db, "phone = ?", phone)
}

// UpdateUserPassword 更新密码并记录修改时间。
func (store *Store) UpdateUserPassword(id string, passwordHash string, now string) error {
	db := store.DB()
	return db.Model(&usersdto.User{}).Where("id = ?", id).Updates(map[string]any{
		"password":            passwordHash,
		"password_updated_at": now,
		"updated_at":          now,
	}).Error
}

// UpdateUserPhone 更新手机号。
func (store *Store) UpdateUserPhone(id string, phone string, now string) error {
	db := store.DB()
	return db.Model(&usersdto.User{}).Where("id = ?", id).Updates(map[string]any{
		"phone":      phone,
		"updated_at": now,
	}).Error
}

// findUser 查询单个用户，并将未命中转换为 ok=false。
func findUser(db *gorm.DB, query string, args ...any) (usersdto.User, bool, error) {
	user := usersdto.User{}
	err := db.Where(query, args...).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersdto.User{}, false, nil
	}
	return user, err == nil, err
}
