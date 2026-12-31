package repository

import (
	"context"
	"errors"
	"hash/fnv"
	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	"mfncanvas/internal/platform/database"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// LockActiveAdminGuardTx 在事务内以固定键事务级咨询锁串行化所有可能减少活跃管理员数量的账号写入（降级、禁用、删除、注销）。
// 锁顺序固定为管理员保护锁 → 目标用户行更新，禁止在持有用户行锁后再获取该锁。
func LockActiveAdminGuardTx(tx *gorm.DB) error {
	if tx == nil {
		return errors.New("缺失管理员保护事务")
	}
	hasher := fnv.New64a()
	_, _ = hasher.Write([]byte("users-active-admin-guard"))
	return database.AdvisoryXactLockKey(tx, int64(hasher.Sum64()))
}

// LockUserActiveTx 在事务内以 FOR UPDATE 锁定用户行并返回账号是否存在且状态为 active，供计费/建单事务与停用写入互相串行。
func LockUserActiveTx(tx *gorm.DB, id string) (bool, error) {
	if tx == nil {
		return false, errors.New("缺失用户状态事务")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false, nil
	}
	var user usersmodel.User
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("status").Where("id = ?", id).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return user.Status == usersdto.UserStatusActive, nil
}

// HasAdmin 判断系统中是否存在管理员。
func (store *Store) HasAdmin() (bool, error) {
	db := store.DB()
	var err error
	var total int64
	err = db.Model(&usersmodel.User{}).Where("role = ?", usersdto.UserRoleAdmin).Count(&total).Error
	return total > 0, err
}

// CountActiveAdminsExcept 统计除指定用户外的可用管理员数量，用于防降级/防删除最后一个管理员。
func (store *Store) CountActiveAdminsExcept(excludeUserID string) (int64, error) {
	q := store.DB().Model(&usersmodel.User{}).
		Where("role = ? AND status = ?", usersdto.UserRoleAdmin, usersdto.UserStatusActive)
	if id := strings.TrimSpace(excludeUserID); id != "" {
		q = q.Where("id <> ?", id)
	}
	var total int64
	err := q.Count(&total).Error
	return total, err
}

// LockUserRowTx 在事务内以 FOR UPDATE 锁定用户行，用于串行化会员续期等并发写。
func (store *Store) LockUserRowTx(tx *gorm.DB, userID string) error {
	return store.LockUserRowForUpdateTx(context.Background(), tx, userID)
}

// LockUserRowForUpdateTx 在事务内携带 ctx 以 FOR UPDATE 锁定用户行，严格遵守锁序并串行化单账号配额校验。
func (store *Store) LockUserRowForUpdateTx(ctx context.Context, tx *gorm.DB, userID string) error {
	if tx == nil {
		tx = store.DB()
	}
	if ctx != nil {
		tx = tx.WithContext(ctx)
	}
	var locked usersmodel.User
	return tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").Where("id = ?", userID).First(&locked).Error
}

// escapeUserLikePattern 转义 LIKE/ILIKE 中的通配符与转义符，防止用户输入 %/_/\ 导致通配失真。
func escapeUserLikePattern(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// UserIDsMatchingKeyword 按用户名/展示昵称/手机号模糊匹配，返回最多 limit 个用户 ID。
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
	like := "%" + escapeUserLikePattern(keyword) + "%"
	var ids []string
	err = db.Model(&usersmodel.User{}).
		Where("id = ? OR username ILIKE ? ESCAPE '\\' OR display_name ILIKE ? ESCAPE '\\' OR phone LIKE ? ESCAPE '\\'", keyword, like, like, like).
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
	var rows []usersmodel.User
	// ids 来自分页结果集合，范围由调用方控制。
	// 批量 ID 查询配合 1000 条上限，满足用户资料补全且避免无界 IN 扫描。
	if err := db.Select("id", "username", "display_name", "extra").Where("id IN ?", ids).Limit(1000).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ID] = usersdto.User(row)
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

// CreateUser 新建用户持久化行；已存在账号必须走显式列更新。
func (store *Store) CreateUser(user usersdto.User) error {
	row := usersmodel.User(user)
	return store.DB().Create(&row).Error
}

// SaveUser 保存用户信息；元数据更新使用显式列集合，禁止 GORM Save 全字段覆盖。
func (store *Store) SaveUser(user usersdto.User) (usersdto.User, error) {
	db := store.DB()
	var existing usersmodel.User
	err := db.Select("id").Where("id = ?", user.ID).First(&existing).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		row := usersmodel.User(user)
		return user, db.Create(&row).Error
	}
	if err != nil {
		return user, err
	}
	if err := store.UpdateUserProfile(user.ID, map[string]any{
		"username":            user.Username,
		"display_name":        user.DisplayName,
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
	return store.DB().Model(&usersmodel.User{}).Where("id = ?", id).Updates(fields).Error
}

// UpdateUserLastLogin 仅更新最后登录时间，不触碰密码/状态等并发字段。
func (store *Store) UpdateUserLastLogin(id string, now string) error {
	return store.UpdateUserProfile(id, map[string]any{"last_login_at": now, "updated_at": now})
}

// UpdateUserStatus 仅更新用户状态。
func (store *Store) UpdateUserStatus(id string, status usersdto.UserStatus, now string) error {
	return store.UpdateUserProfile(id, map[string]any{"status": status, "updated_at": now})
}

// DeleteUser 删除指定用户行。
func (store *Store) DeleteUser(id string) error {
	db := store.DB()
	return db.Delete(&usersmodel.User{}, "id = ?", id).Error
}

// GetUserByPhone 根据手机号查询用户。
func (store *Store) GetUserByPhone(phone string) (usersdto.User, bool, error) {
	db := store.DB()
	return findUser(db, "phone = ?", phone)
}

// UpdateUserPassword 更新密码并记录修改时间。
func (store *Store) UpdateUserPassword(id string, passwordHash string, now string) error {
	db := store.DB()
	return db.Model(&usersmodel.User{}).Where("id = ?", id).Updates(map[string]any{
		"password":            passwordHash,
		"password_updated_at": now,
		"updated_at":          now,
	}).Error
}

// UpdateUserPhone 更新手机号。
func (store *Store) UpdateUserPhone(id string, phone string, now string) error {
	db := store.DB()
	return db.Model(&usersmodel.User{}).Where("id = ?", id).Updates(map[string]any{
		"phone":      phone,
		"updated_at": now,
	}).Error
}

// UpdateUserDisplayName 更新用户展示昵称（允许不同用户重名，不触碰唯一登录 username）。
func (store *Store) UpdateUserDisplayName(id string, displayName string, now string) error {
	db := store.DB()
	return db.Model(&usersmodel.User{}).Where("id = ?", id).Updates(map[string]any{
		"display_name": displayName,
		"updated_at":   now,
	}).Error
}

// findUser 查询单个用户，并将未命中转换为 ok=false。
func findUser(db *gorm.DB, query string, args ...any) (usersdto.User, bool, error) {
	row := usersmodel.User{}
	err := db.Where(query, args...).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return usersdto.User{}, false, nil
	}
	return usersdto.User(row), err == nil, err
}
