package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/model"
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

// GetUserByQwenSub 根据千问开放平台 sub 查询用户。
func GetUserByQwenSub(sub string) (model.User, bool, error) {
	db, err := DB()
	if err != nil {
		return model.User{}, false, err
	}
	return findUser(db, "qwen_sub = ?", strings.TrimSpace(sub))
}

// SaveUser 保存用户信息。
func SaveUser(user model.User) (model.User, error) {
	db, err := DB()
	if err != nil {
		return user, err
	}
	return user, db.Save(&user).Error
}

func ConsumeUserCredits(id string, credits float64, now string, log model.CreditLog, task any) (model.User, bool, error) {
	db, err := DB()
	if err != nil {
		return model.User{}, false, err
	}
	if credits <= 0 {
		user, ok, err := GetUserByID(id)
		return user, ok, err
	}
	credits = roundCredits(credits)
	var user model.User
	consumed := false
	err = db.Transaction(func(tx *gorm.DB) error {
		if _, err := ExpireUserLotsLazy(tx, id, now); err != nil {
			return err
		}
		if err := deductLots(tx, id, credits, now); err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return gorm.ErrRecordNotFound
			}
			return err
		}
		balance, err := syncUserCreditsFromLots(tx, id, now)
		if err != nil {
			return err
		}
		current, found, err := findUser(tx, "id = ?", id)
		if err != nil {
			return err
		}
		if !found {
			return gorm.ErrRecordNotFound
		}
		user, consumed = current, true
		log.Balance = balance
		if err := tx.Save(&log).Error; err != nil {
			return err
		}
		if task != nil {
			return tx.Create(task).Error
		}
		return nil
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.User{}, false, nil
	}
	return user, consumed, err
}

func RefundUserCredits(id string, credits float64, now string) (model.User, bool, error) {
	db, err := DB()
	if err != nil {
		return model.User{}, false, err
	}
	return refundUserCredits(db, id, credits, now)
}

func refundUserCredits(db *gorm.DB, id string, credits float64, now string) (model.User, bool, error) {
	if credits <= 0 {
		return findUser(db, "id = ?", id)
	}
	credits = roundCredits(credits)
	var user model.User
	ok := false
	err := db.Transaction(func(tx *gorm.DB) error {
		if _, err := ExpireUserLotsLazy(tx, id, now); err != nil {
			return err
		}
		_, err := GrantCreditLot(tx, model.CreditLot{
			UserID:    id,
			Source:    model.CreditLotSourceAIRefund,
			Amount:    credits,
			Remaining: credits,
		}, now)
		if err != nil {
			return err
		}
		current, found, err := findUser(tx, "id = ?", id)
		if err != nil {
			return err
		}
		if !found {
			return gorm.ErrRecordNotFound
		}
		user, ok = current, true
		return nil
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.User{}, false, nil
	}
	return user, ok, err
}

// SaveCreditLog 保存算力点变更流水。
func SaveCreditLog(log model.CreditLog) (model.CreditLog, error) {
	db, err := DB()
	if err != nil {
		return log, err
	}
	return log, db.Save(&log).Error
}

func ListCreditLogs(q model.Query) ([]model.CreditLog, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	tx := db.Model(&model.CreditLog{}).Joins("LEFT JOIN users ON users.id = credit_logs.user_id")
	if userID := strings.TrimSpace(q.UserID); userID != "" {
		tx = tx.Where("credit_logs.user_id = ?", userID)
	}
	if typeFilter := strings.TrimSpace(q.Type); typeFilter != "" {
		tx = tx.Where("credit_logs.type = ?", typeFilter)
	}
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		tx = tx.Where("user_id LIKE ? OR type LIKE ? OR remark LIKE ? OR related_id LIKE ? OR users.username LIKE ?", like, like, like, like, like)
	}
	if q.Date != "" {
		if date, parseErr := time.Parse(time.DateOnly, q.Date); parseErr == nil {
			tx = tx.Where("credit_logs.created_at >= ? AND credit_logs.created_at < ?", q.Date, date.AddDate(0, 0, 1).Format(time.DateOnly))
		} else {
			tx = tx.Where("SUBSTR(credit_logs.created_at, 1, 10) = ?", q.Date)
		}
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var logs []model.CreditLog
	order := "credit_logs.created_at desc"
	if db.Dialector.Name() == "sqlite" {
		order += ", credit_logs.rowid desc"
	}
	err = tx.Select("credit_logs.*, users.username AS user_display_name").Order(order).Offset(q.Offset()).Limit(q.PageSize).Find(&logs).Error
	return logs, total, err
}

func DeleteCreditLog(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Delete(&model.CreditLog{}, "id = ?", id).Error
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
