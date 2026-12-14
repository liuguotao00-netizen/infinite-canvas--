package repository

import (
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"gorm.io/gorm"
)

func SavePaymentOrder(order model.PaymentOrder) (model.PaymentOrder, error) {
	db, err := DB()
	if err != nil {
		return order, err
	}
	return order, db.Save(&order).Error
}

func MapPaymentOrdersByIDs(ids []string) (map[string]model.PaymentOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	unique := make([]string, 0, len(ids))
	seen := map[string]struct{}{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	out := map[string]model.PaymentOrder{}
	if len(unique) == 0 {
		return out, nil
	}
	var rows []model.PaymentOrder
	if err := db.Where("id IN ?", unique).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row
	}
	return out, nil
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

func GetPaymentOrderByMerchantOrderNo(merchantOrderNo string) (model.PaymentOrder, bool, error) {
	db, err := DB()
	if err != nil {
		return model.PaymentOrder{}, false, err
	}
	order := model.PaymentOrder{}
	err = db.Where("merchant_order_no = ?", merchantOrderNo).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.PaymentOrder{}, false, nil
	}
	return order, err == nil, err
}

func GetPaymentOrderByProviderMerchant(providerID, merchantOrderNo string) (model.PaymentOrder, bool, error) {
	db, err := DB()
	if err != nil {
		return model.PaymentOrder{}, false, err
	}
	order := model.PaymentOrder{}
	err = db.Where("provider_id = ? AND merchant_order_no = ?", providerID, merchantOrderNo).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return model.PaymentOrder{}, false, nil
	}
	return order, err == nil, err
}

func CountPaymentOrdersByStatus(status model.PaymentOrderStatus) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.Model(&model.PaymentOrder{}).Where("status = ?", status).Count(&n).Error
	return n, err
}

func CountPaymentOrdersForProvider(providerID string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.Model(&model.PaymentOrder{}).Where("provider_id = ?", providerID).Count(&n).Error
	return n, err
}

func ListPendingPaymentOrders(limit int) ([]model.PaymentOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	var orders []model.PaymentOrder
	err = db.Where("status = ?", model.PaymentOrderStatusPending).
		Order("created_at asc").Limit(limit).Find(&orders).Error
	return orders, err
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
			tx = tx.Where("payment_orders.product_name LIKE ? OR payment_orders.merchant_order_no LIKE ? OR users.username LIKE ?", like, like, like)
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

// ActivePaymentOrderCountForPlugin reports orders that still need the plugin
// runtime for create retries, callbacks, queries or close operations.
func ActivePaymentOrderCountForPlugin(pluginID, pluginVersion string) (int64, error) {
	db, err := DB()
	if err != nil {
		return 0, err
	}
	query := db.Model(&model.PaymentOrder{}).Where("plugin_id = ? AND status IN ?", strings.TrimSpace(pluginID), []model.PaymentOrderStatus{
		model.PaymentOrderStatusCreated,
		model.PaymentOrderStatusPending,
		model.PaymentOrderStatusClosing,
		model.PaymentOrderStatusCreateFailed,
	})
	if strings.TrimSpace(pluginVersion) != "" {
		query = query.Where("(plugin_version = ? OR plugin_version = '' OR plugin_version IS NULL)", strings.TrimSpace(pluginVersion))
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}
