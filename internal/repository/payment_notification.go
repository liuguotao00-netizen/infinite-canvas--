package repository

import (
	"errors"
	"time"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SaveVerifiedPaymentNotification 写入验签后的收件箱；同 Provider 事件幂等。
func SaveVerifiedPaymentNotification(notification *model.PaymentNotification) (created bool, err error) {
	if notification == nil {
		return false, errors.New("支付通知无效")
	}
	db, err := DB()
	if err != nil {
		return false, err
	}
	result := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "provider_id"}, {Name: "provider_event_id"}},
		DoNothing: true,
	}).Create(notification)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func PendingPaymentNotifications(limit int) ([]model.PaymentNotification, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 32
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var items []model.PaymentNotification
	err = db.Where("status IN ? AND next_attempt_at <= ? AND attempts < ?", []string{
		model.PaymentNotificationPending, model.PaymentNotificationFailed,
	}, now, 20).Order("created_at asc").Limit(limit).Find(&items).Error
	return items, err
}

func CompletePaymentNotification(id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	return db.Model(&model.PaymentNotification{}).Where("id = ?", id).Updates(map[string]any{
		"status": model.PaymentNotificationProcessed, "processed_at": now, "last_error": "", "updated_at": now,
	}).Error
}

func RetryPaymentNotification(id, message string, next time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	return db.Model(&model.PaymentNotification{}).Where("id = ?", id).Updates(map[string]any{
		"status": model.PaymentNotificationFailed, "attempts": gorm.Expr("attempts + 1"),
		"last_error": message, "next_attempt_at": next.UTC().Format(time.RFC3339),
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
}
