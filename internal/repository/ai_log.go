package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

func GetAICallLog(id string) (*model.AICallLog, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var item model.AICallLog
	err = db.Where("id = ?", id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

func SaveAICallLog(item model.AICallLog) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Create(&item).Error
}

func ListAICallLogs(q model.Query) ([]model.AICallLog, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	tx := db.Model(&model.AICallLog{}).Joins("LEFT JOIN users ON users.id = ai_call_logs.user_id")
	if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
		like := "%" + keyword + "%"
		tx = tx.Where(
			"ai_call_logs.user_id LIKE ? OR users.username LIKE ? OR ai_call_logs.task_id LIKE ? OR ai_call_logs.endpoint LIKE ? OR ai_call_logs.method LIKE ? OR ai_call_logs.model LIKE ? OR ai_call_logs.channel_id LIKE ? OR ai_call_logs.channel_name LIKE ? OR ai_call_logs.request_body LIKE ? OR ai_call_logs.response_body LIKE ? OR ai_call_logs.error LIKE ? OR ai_call_logs.status LIKE ? OR ai_call_logs.request_kind LIKE ?",
			like, like, like, like, like, like, like, like, like, like, like, like, like,
		)
	}
	if q.Date != "" {
		if date, parseErr := time.Parse(time.DateOnly, q.Date); parseErr == nil {
			tx = tx.Where("ai_call_logs.created_at >= ? AND ai_call_logs.created_at < ?", q.Date, date.AddDate(0, 0, 1).Format(time.DateOnly))
		} else {
			tx = tx.Where("SUBSTR(ai_call_logs.created_at, 1, 10) = ?", q.Date)
		}
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var items []model.AICallLog
	order := "ai_call_logs.created_at desc"
	if db.Dialector.Name() == "sqlite" {
		order += ", ai_call_logs.rowid desc"
	}
	err = tx.Select("ai_call_logs.*, users.username AS user_display_name").Order(order).Offset(q.Offset()).Limit(q.PageSize).Find(&items).Error
	return items, total, err
}

// BillingOrderHasSuccessfulCreate 报告该账单是否已有成功的创建调用。
// mfn 调用日志没有 task_id / billable，用账单 ID + request_kind=create 代替。
func BillingOrderHasSuccessfulCreate(orderID string) (bool, error) {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return false, nil
	}
	db, err := DB()
	if err != nil {
		return false, err
	}
	var count int64
	err = db.Model(&model.AICallLog{}).
		Where("billing_order_id = ? AND status = ? AND request_kind = ?", orderID, model.AICallStatusSucceeded, model.AICallRequestKindCreate).
		Count(&count).Error
	return count > 0, err
}

func DeleteAICallLogsBefore(cutoff string) (int, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	res := db.Where("created_at < ?", cutoff).Delete(&model.AICallLog{})
	if res.Error != nil {
		return 0, res.Error
	}
	return int(res.RowsAffected), nil
}
