package repository

import (
	"errors"
	"strings"

	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// FindPaymentOrderByUserIdempotency 按用户与下单幂等键读取已有订单；不存在返回 (nil, nil)。
func FindPaymentOrderByUserIdempotency(tx *gorm.DB, userID, key string) (*paymentdto.PaymentOrder, error) {
	key = strings.TrimSpace(key)
	if tx == nil || key == "" {
		return nil, nil
	}
	var row paymentmodel.PaymentOrder
	err := tx.Where("user_id = ? AND idempotency_key = ?", userID, key).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	existing := paymentdto.PaymentOrder(row)
	return &existing, nil
}

// CountPeriodPurchases 统计周期窗口内占用限购名额的订单数。
func CountPeriodPurchases(tx *gorm.DB, userID, productID, cutoff string) (int64, error) {
	var count int64
	err := tx.Model(&paymentmodel.PaymentOrder{}).Where("user_id = ? AND product_id = ? AND status IN ? AND created_at >= ?", userID, productID, []paymentdto.PaymentOrderStatus{
		paymentdto.PaymentOrderStatusCreated,
		paymentdto.PaymentOrderStatusPending,
		paymentdto.PaymentOrderStatusClosing,
		paymentdto.PaymentOrderStatusCreateFailed,
		paymentdto.PaymentOrderStatusCredited,
		paymentdto.PaymentOrderStatusPaidAnomaly,
	}, cutoff).Count(&count).Error
	return count, err
}

// CreatePaymentOrder 在调用方事务内插入支付订单。
func CreatePaymentOrder(tx *gorm.DB, order *paymentdto.PaymentOrder) error {
	row := paymentmodel.PaymentOrder(*order)
	return tx.Create(&row).Error
}

// LockPaymentOrderByID 在事务内锁定支付订单。
func LockPaymentOrderByID(tx *gorm.DB, id string) (*paymentdto.PaymentOrder, error) {
	var row paymentmodel.PaymentOrder
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&row).Error; err != nil {
		return nil, err
	}
	order := paymentdto.PaymentOrder(row)
	return &order, nil
}

// LockPaymentOrdersByTradeNo 锁定占用同一非空渠道流水号的订单，供履约并发校验。
func LockPaymentOrdersByTradeNo(tx *gorm.DB, tradeNo, excludeID string) ([]paymentdto.PaymentOrder, error) {
	tradeNo = strings.TrimSpace(tradeNo)
	if tradeNo == "" {
		return nil, nil
	}
	var rows []paymentmodel.PaymentOrder
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("provider_trade_no = ? AND id <> ?", tradeNo, excludeID).
		Find(&rows).Error
	return paymentOrdersToDTO(rows), err
}
