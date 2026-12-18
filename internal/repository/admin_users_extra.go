package repository

import (
	"strings"

	"mfncanvas/internal/model"
)

func ListUsersFiltered(q model.Query, role, group string) ([]model.User, int64, error) {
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
	if status := strings.TrimSpace(q.Status); status != "" {
		tx = tx.Where("status = ?", status)
	}
	if role = strings.TrimSpace(role); role != "" {
		tx = tx.Where("role = ?", role)
	}
	if group = strings.TrimSpace(group); group != "" {
		if group == model.DefaultUserGroupCode {
			tx = tx.Where("user_group = ? OR user_group = '' OR user_group IS NULL", group)
		} else {
			tx = tx.Where("user_group = ?", group)
		}
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var users []model.User
	err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&users).Error
	return users, total, err
}

func CountCreditLedgerByUser(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.CreditLedgerEntry{}).Where("user_id = ?", userID).Count(&total).Error
	return total, err
}

func CountAPICallLogsByUser(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.ApiCallLog{}).Where("user_id = ?", userID).Count(&total).Error
	return total, err
}

// CountVisibleAPICallLogsByUser 统计计入配额的可见根日志（排除轮询、下载等内部请求）。
func CountVisibleAPICallLogsByUser(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.ApiCallLog{}).
		Where("user_id = ? AND COALESCE(request_kind, '') NOT IN ? AND method <> ?", userID, []string{"poll", "download", "upload", "local_save", "local_fallback", "offload", "register"}, "INTERNAL").
		Count(&total).Error
	return total, err
}

func CountAdminAuditByTarget(targetType, targetID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.AdminAuditEvent{}).Where("target_type = ? AND target_id = ?", targetType, targetID).Count(&total).Error
	return total, err
}

func CountPaymentOrdersByUser(userID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.PaymentOrder{}).Where("user_id = ?", userID).Count(&total).Error
	return total, err
}

func CountActiveAdmins() (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var total int64
	err = db.Model(&model.User{}).Where("role = ? AND status = ?", model.UserRoleAdmin, model.UserStatusActive).Count(&total).Error
	return total, err
}

func ListAdminAuditEventsByTarget(targetType, targetID string, query model.Query) ([]model.AdminAuditEvent, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	query.Normalize()
	q := db.Model(&model.AdminAuditEvent{}).Where("target_type = ? AND target_id = ?", targetType, targetID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.AdminAuditEvent
	err = q.Order("created_at desc").Offset(query.Offset()).Limit(query.PageSize).Find(&items).Error
	return items, total, err
}
