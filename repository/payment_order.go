package repository

import (
	"errors"
	"strings"

	"mfncanvas/model"
	"gorm.io/gorm"
)

func SavePaymentOrder(order model.PaymentOrder) (model.PaymentOrder, error) {
	db, err := DB()
	if err != nil {
		return order, err
	}
	return order, db.Save(&order).Error
}

func GetPaymentOrderByID(id string) (model.PaymentOrder, bool, error) {
	db, err := DB()
	if err != nil {
		return model.PaymentOrder{}, false, err
	}
	order := model.PaymentOrder{}
	err = db.Where("id = ?", id).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.PaymentOrder{}, false, nil
	}
	return order, err == nil, err
}

func GetPaymentOrderByOutTradeNo(outTradeNo string) (model.PaymentOrder, bool, error) {
	db, err := DB()
	if err != nil {
		return model.PaymentOrder{}, false, err
	}
	order := model.PaymentOrder{}
	err = db.Where("out_trade_no = ?", outTradeNo).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.PaymentOrder{}, false, nil
	}
	return order, err == nil, err
}

func FindPendingPaymentOrder(userID, productID string) (model.PaymentOrder, bool, error) {
	db, err := DB()
	if err != nil {
		return model.PaymentOrder{}, false, err
	}
	order := model.PaymentOrder{}
	err = db.Where("user_id = ? AND product_id = ? AND status = ?", userID, productID, model.PaymentOrderStatusPending).
		Order("created_at desc").First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.PaymentOrder{}, false, nil
	}
	return order, err == nil, err
}

func ListPaymentOrders(q model.Query, userID string) ([]model.PaymentOrder, int64, error) {
	db, err := DB()
	if err != nil {
		return nil, 0, err
	}
	q.Normalize()
	tx := db.Model(&model.PaymentOrder{})
	if uid := strings.TrimSpace(userID); uid != "" {
		tx = tx.Where("user_id = ?", uid)
	} else {
		tx = tx.Joins("LEFT JOIN users ON users.id = payment_orders.user_id")
		if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
			like := "%" + keyword + "%"
			tx = tx.Where("payment_orders.product_name LIKE ? OR payment_orders.out_trade_no LIKE ? OR users.username LIKE ?", like, like, like)
		}
	}
	if status := strings.TrimSpace(q.Status); status != "" {
		tx = tx.Where("payment_orders.status = ?", status)
	}
	if q.Date != "" {
		tx = tx.Where("SUBSTR(payment_orders.created_at, 1, 10) = ?", q.Date)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var orders []model.PaymentOrder
	if userID == "" {
		err = tx.Select("payment_orders.*, users.username AS user_display_name").
			Order("payment_orders.created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&orders).Error
	} else {
		err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&orders).Error
	}
	return orders, total, err
}