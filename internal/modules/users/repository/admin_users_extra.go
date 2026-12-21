package repository

import (
	kernel "mfncanvas/internal/platform/kernel"

	usersdto "mfncanvas/internal/modules/users/dto"
	"strings"
)

func (store *Store) ListUsersFiltered(q kernel.Query, role, group string) ([]usersdto.User, int64, error) {
	db := store.DB()
	var err error
	q.Normalize()
	tx := db.Model(&usersdto.User{})
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		tx = tx.Where("username LIKE ? OR phone LIKE ?", like, like)
	}
	if status := strings.TrimSpace(q.Status); status != "" {
		tx = tx.Where("status = ?", status)
	}
	if role = strings.TrimSpace(role); role != "" {
		tx = tx.Where("role = ?", role)
	}
	if group = strings.TrimSpace(group); group != "" {
		if group == usersdto.DefaultUserGroupCode {
			tx = tx.Where("user_group = ? OR user_group = '' OR user_group IS NULL", group)
		} else {
			tx = tx.Where("user_group = ?", group)
		}
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var users []usersdto.User
	err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&users).Error
	return users, total, err
}

func (store *Store) CountActiveAdmins() (int64, error) {
	db := store.DB()
	var err error
	var total int64
	err = db.Model(&usersdto.User{}).Where("role = ? AND status = ?", usersdto.UserRoleAdmin, usersdto.UserStatusActive).Count(&total).Error
	return total, err
}
