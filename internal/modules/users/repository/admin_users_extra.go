package repository

import (
	kernel "mfncanvas/internal/platform/kernel"

	usersdto "mfncanvas/internal/modules/users/dto"
	usersmodel "mfncanvas/internal/modules/users/model"
	"strings"
)

func (store *Store) ListUsersFiltered(q kernel.Query, role, group string) ([]usersdto.User, int64, error) {
	db := store.DB()
	var err error
	q.Normalize()
	tx := db.Model(&usersmodel.User{})
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + escapeUserLikePattern(keyword) + "%"
		tx = tx.Where("username ILIKE ? ESCAPE '\\' OR display_name ILIKE ? ESCAPE '\\' OR phone LIKE ? ESCAPE '\\'", like, like, like)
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
	var rows []usersmodel.User
	err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error
	users := make([]usersdto.User, len(rows))
	for i := range rows {
		users[i] = usersdto.User(rows[i])
	}
	return users, total, err
}
