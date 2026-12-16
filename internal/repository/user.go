package repository

import (
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
)

// ListUsers 分页查询用户。
func ListUsers(q model.Query) ([]model.User, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	tx := db.Model(&model.User{})
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		tx = tx.Where("username LIKE ? OR phone LIKE ?", like, like)
	}

	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var users []model.User
	err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&users).Error
	return users, total, err
}

// CountUsers 返回用户总数。
func CountUsers() (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	return total, db.Model(&model.User{}).Count(&total).Error
}

// HasAdmin 判断系统中是否存在管理员。
func HasAdmin() (bool, error) {
	db, err := DB()
	if err != nil {
		return false, err
	}
	var total int64
	err = db.Model(&model.User{}).Where("role = ?", model.UserRoleAdmin).Count(&total).Error
	return total > 0, err
}

// UserIDsMatchingKeyword 按用户名/手机号模糊匹配，返回最多 limit 个用户 ID。
func UserIDsMatchingKeyword(keyword string, limit int) ([]string, error) {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 50
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	like := "%" + keyword + "%"
	var ids []string
	err = db.Model(&model.User{}).
		Where("id = ? OR username LIKE ? OR phone LIKE ?", keyword, like, like).
		Limit(limit).
		Pluck("id", &ids).Error
	return ids, err
}

// UsersByIDs 按 ID 批量取用户，供管理端解析显示名。
func UsersByIDs(ids []string) (map[string]model.User, error) {
	result := map[string]model.User{}
	if len(ids) == 0 {
		return result, nil
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var users []model.User
	if err := db.Select("id", "username", "extra").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return nil, err
	}
	for _, user := range users {
		result[user.ID] = user
	}
	return result, nil
}

// GetUserByID 根据 ID 查询用户。
func GetUserByID(id string) (model.User, bool, error) {
	db, err := DB()
	if err != nil {
		return model.User{}, false, err
	}
	return findUser(db, "id = ?", id)
}

// GetUserByUsername 根据用户名查询用户。
func GetUserByUsername(username string) (model.User, bool, error) {
	db, err := DB()
	if err != nil {
		return model.User{}, false, err
	}
	return findUser(db, "username = ?", username)
}

// SaveUser 保存用户信息。
func CreateRecord(record any) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(record).Error
}

func SaveUser(user model.User) (model.User, error) {
	db, err := DB()
	if err != nil {
		return user, err
	}
	return user, db.Save(&user).Error
}

// SaveCreditLedgerEntry 保存算力流水。
func SaveCreditLedgerEntry(entry model.CreditLedgerEntry) (model.CreditLedgerEntry, error) {
	db, err := DB()
	if err != nil {
		return entry, err
	}
	if strings.TrimSpace(entry.AccountID) == "" {
		return entry, errors.New("流水 account_id 不能为空")
	}
	return entry, db.Save(&entry).Error
}

func ListUserWalletLedgerEntries(q model.Query) ([]model.CreditLedgerEntry, int64, error) {
	accountID := strings.TrimSpace(q.AccountID)
	if accountID == "" && strings.TrimSpace(q.UserID) != "" {
		accountID = model.PersonalAccountID(q.UserID)
	}
	if accountID == "" {
		return nil, 0, errors.New("wallet account required")
	}
	return WalletHistory(accountID, q)
}

func hydrateLedgerDisplay(entry *model.CreditLedgerEntry) {
	if entry == nil {
		return
	}
	entry.Amount = model.MicroToCredits(entry.AmountMicrocredits)
	entry.BalanceMicrocredits = entry.AvailableAfterMicrocredits
	entry.Balance = model.MicroToCredits(entry.BalanceMicrocredits)
}

// DeleteUser 删除指定用户。
func DeleteUser(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Delete(&model.User{}, "id = ?", id).Error
}

// GetUserByPhone 根据手机号查询用户。
func GetUserByPhone(phone string) (model.User, bool, error) {
	db, err := DB()
	if err != nil {
		return model.User{}, false, err
	}
	return findUser(db, "phone = ?", phone)
}

// UpdateUserPassword 更新密码并记录修改时间。
func UpdateUserPassword(id string, passwordHash string, now string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.User{}).Where("id = ?", id).Updates(map[string]any{
		"password":            passwordHash,
		"password_updated_at": now,
		"updated_at":          now,
	}).Error
}

// UpdateUserPhone 更新手机号。
func UpdateUserPhone(id string, phone string, now string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.User{}).Where("id = ?", id).Updates(map[string]any{
		"phone":      phone,
		"updated_at": now,
	}).Error
}

// findUser 查询单个用户，并将未命中转换为 ok=false。
func findUser(db *gorm.DB, query string, args ...any) (model.User, bool, error) {
	user := model.User{}
	err := db.Where(query, args...).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.User{}, false, nil
	}
	return user, err == nil, err
}
