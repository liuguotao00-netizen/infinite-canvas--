package repository

import (
	"errors"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// SaveVerifiedPaymentNotification 写入验签后的收件箱；同 Provider 事件幂等。
func (store *Store) SaveVerifiedPaymentNotification(notification *paymentmodel.PaymentNotification) (created bool, err error) {
	if notification == nil {
		return false, errors.New("支付通知无效")
	}
	db := store.DB()
	result := db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "provider_id"}, {Name: "provider_event_id"}},
		DoNothing: true,
	}).Create(notification)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected == 1, nil
}

func (store *Store) PendingPaymentNotifications(limit int) ([]paymentmodel.PaymentNotification, error) {
	db := store.DB()
	var err error
	if limit <= 0 || limit > 100 {
		limit = 32
	}
	now := time.Now().UTC().Format(time.RFC3339)
	var items []paymentmodel.PaymentNotification
	err = db.Where("status IN ? AND next_attempt_at <= ? AND attempts < ?", []string{
		paymentmodel.PaymentNotificationPending, paymentmodel.PaymentNotificationFailed,
	}, now, 20).Order("created_at asc").Limit(limit).Find(&items).Error
	return items, err
}

func (store *Store) CompletePaymentNotification(id string) error {
	db := store.DB()
	now := time.Now().UTC().Format(time.RFC3339)
	return db.Model(&paymentmodel.PaymentNotification{}).Where("id = ?", id).Updates(map[string]any{
		"status": paymentmodel.PaymentNotificationProcessed, "processed_at": now, "last_error": "", "updated_at": now,
	}).Error
}

func (store *Store) RetryPaymentNotification(id, message string, next time.Time) error {
	db := store.DB()
	return db.Model(&paymentmodel.PaymentNotification{}).Where("id = ?", id).Updates(map[string]any{
		"status": paymentmodel.PaymentNotificationFailed, "attempts": gorm.Expr("attempts + 1"),
		"last_error": message, "next_attempt_at": next.UTC().Format(time.RFC3339),
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}).Error
}
