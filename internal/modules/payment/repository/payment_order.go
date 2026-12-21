package repository

import (
	"errors"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	kernel "mfncanvas/internal/platform/kernel"
	"strings"

	"gorm.io/gorm"
)

func (store *Store) SavePaymentOrder(order paymentdto.PaymentOrder) (paymentdto.PaymentOrder, error) {
	db := store.DB()
	// 收银台返回可能晚于回调；禁止用旧订单覆盖履约终态或库存标记。
	q := db.Model(&paymentdto.PaymentOrder{}).Where("id = ? AND status IN ?", order.ID, []paymentdto.PaymentOrderStatus{paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusCreateFailed, paymentdto.PaymentOrderStatusPending})
	if order.Status == paymentdto.PaymentOrderStatusCreateFailed {
		q = q.Where("status <> ?", paymentdto.PaymentOrderStatusPending)
	}
	result := q.Select("status", "checkout_mode", "checkout_value", "checkout_expires_at", "last_error", "updated_at").Updates(&order)
	if result.Error != nil {
		return order, result.Error
	}
	if result.RowsAffected != 1 {
		// 零行更新说明订单已被通知/worker 推进；回查真实状态，由调用方按终态幂等返回而非报错。
		current, ok, err := store.GetPaymentOrderByID(order.ID)
		if err != nil {
			return order, err
		}
		if !ok {
			return order, gorm.ErrRecordNotFound
		}
		return current, nil
	}
	return order, nil
}

func (store *Store) MapPaymentOrdersByIDs(ids []string) (map[string]paymentdto.PaymentOrder, error) {
	db := store.DB()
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
	out := map[string]paymentdto.PaymentOrder{}
	if len(unique) == 0 {
		return out, nil
	}
	var rows []paymentdto.PaymentOrder
	// 批量支付单 ID 查询限制 500 条。
	if err := db.Where("id IN ?", unique).Limit(500).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = row
	}
	return out, nil
}

func (store *Store) GetPaymentOrderByID(id string) (paymentdto.PaymentOrder, bool, error) {
	db := store.DB()
	var err error
	order := paymentdto.PaymentOrder{}
	err = db.Where("id = ?", id).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return paymentdto.PaymentOrder{}, false, nil
	}
	return order, err == nil, err
}

func (store *Store) GetPaymentOrderByMerchantOrderNo(merchantOrderNo string) (paymentdto.PaymentOrder, bool, error) {
	db := store.DB()
	var err error
	order := paymentdto.PaymentOrder{}
	err = db.Where("merchant_order_no = ?", merchantOrderNo).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return paymentdto.PaymentOrder{}, false, nil
	}
	return order, err == nil, err
}

func (store *Store) GetPaymentOrderByProviderMerchant(providerID, merchantOrderNo string) (paymentdto.PaymentOrder, bool, error) {
	db := store.DB()
	var err error
	order := paymentdto.PaymentOrder{}
	err = db.Where("provider_id = ? AND merchant_order_no = ?", providerID, merchantOrderNo).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return paymentdto.PaymentOrder{}, false, nil
	}
	return order, err == nil, err
}

func (store *Store) CountPaymentOrdersForProvider(providerID string) (int64, error) {
	db := store.DB()
	var err error
	var n int64
	err = db.Model(&paymentdto.PaymentOrder{}).Where("provider_id = ?", providerID).Count(&n).Error
	return n, err
}

func (store *Store) ListPendingPaymentOrders(limit int) ([]paymentdto.PaymentOrder, error) {
	db := store.DB()
	var err error
	if limit <= 0 {
		limit = 50
	}
	var orders []paymentdto.PaymentOrder
	err = db.Where("status = ?", paymentdto.PaymentOrderStatusPending).
		Order("created_at asc").Limit(limit).Find(&orders).Error
	return orders, err
}

func (store *Store) ListPaymentOrders(directory *gorm.DB, q kernel.Query, userID string) ([]paymentdto.PaymentOrder, int64, error) {
	db := store.DB()
	var err error
	q.Normalize()
	tx := db.Model(&paymentdto.PaymentOrder{})
	if uid := strings.TrimSpace(userID); uid != "" {
		tx = tx.Where("user_id = ?", uid)
	} else {
		if directory == nil {
			return nil, 0, errors.New("支付订单列表缺少用户目录投影")
		}
		tx = tx.Joins("LEFT JOIN (?) AS directory ON directory.id = payment_orders.user_id", directory)
		if keyword := strings.TrimSpace(q.Keyword); keyword != "" {
			like := "%" + keyword + "%"
			tx = tx.Where("payment_orders.product_name LIKE ? OR payment_orders.merchant_order_no LIKE ? OR directory.username LIKE ?", like, like, like)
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
	var orders []paymentdto.PaymentOrder
	if userID == "" {
		err = tx.Select("payment_orders.*, directory.username AS user_display_name").
			Order("payment_orders.created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&orders).Error
	} else {
		err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&orders).Error
	}
	return orders, total, err
}

// ActivePaymentOrderCountForPlugin reports orders that still need the plugin
// runtime for create retries, callbacks, queries or close operations.
func (store *Store) ActivePaymentOrderCountForPlugin(pluginID, pluginVersion string) (int64, error) {
	db := store.DB()
	query := db.Model(&paymentdto.PaymentOrder{}).Where("plugin_id = ? AND status IN ?", strings.TrimSpace(pluginID), []paymentdto.PaymentOrderStatus{
		paymentdto.PaymentOrderStatusCreated,
		paymentdto.PaymentOrderStatusPending,
		paymentdto.PaymentOrderStatusClosing,
		paymentdto.PaymentOrderStatusCreateFailed,
	})
	if strings.TrimSpace(pluginVersion) != "" {
		query = query.Where("plugin_version = ?", strings.TrimSpace(pluginVersion))
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}
