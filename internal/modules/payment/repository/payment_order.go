package repository

import (
	"errors"
	paymentdto "mfncanvas/internal/modules/payment/dto"
	paymentmodel "mfncanvas/internal/modules/payment/model"
	database "mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"
	"strings"

	"gorm.io/gorm"
)

func (store *Store) SavePaymentOrder(order paymentdto.PaymentOrder) (paymentdto.PaymentOrder, error) {
	db := store.DB()
	// 收银台返回可能晚于回调；禁止用旧订单覆盖履约终态或库存标记。
	// expires_at 为下单时固化的不可变订单期限，刷新收银台只能更新收银台字段，禁止借此延长订单有效期。
	row := paymentmodel.PaymentOrder(order)
	q := db.Model(&paymentmodel.PaymentOrder{}).Where("id = ? AND status IN ?", row.ID, []paymentdto.PaymentOrderStatus{paymentdto.PaymentOrderStatusCreated, paymentdto.PaymentOrderStatusCreateFailed, paymentdto.PaymentOrderStatusPending})
	if row.Status == paymentdto.PaymentOrderStatusCreateFailed {
		q = q.Where("status <> ?", paymentdto.PaymentOrderStatusPending)
	}
	result := q.Select("status", "checkout_mode", "checkout_value", "checkout_expires_at", "last_error", "updated_at").Updates(&row)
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
	var rows []paymentmodel.PaymentOrder
	// 批量支付单 ID 查询限制 500 条。
	if err := db.Where("id IN ?", unique).Limit(500).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = paymentdto.PaymentOrder(row)
	}
	return out, nil
}

func (store *Store) GetPaymentOrderByID(id string) (paymentdto.PaymentOrder, bool, error) {
	db := store.DB()
	var row paymentmodel.PaymentOrder
	err := db.Where("id = ?", id).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return paymentdto.PaymentOrder{}, false, nil
	}
	return paymentdto.PaymentOrder(row), err == nil, err
}

// GetPaymentOrderByUserIdempotency 按用户与幂等键查询既有支付订单，用于幂等重放。
func (store *Store) GetPaymentOrderByUserIdempotency(userID, idempotencyKey string) (paymentdto.PaymentOrder, bool, error) {
	db := store.DB()
	var row paymentmodel.PaymentOrder
	err := db.Where("user_id = ? AND idempotency_key = ?", userID, idempotencyKey).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return paymentdto.PaymentOrder{}, false, nil
	}
	return paymentdto.PaymentOrder(row), err == nil, err
}

// ActivatePaymentOrderCAS 按预期状态条件更新订单为待支付并写入收银台参数（不改写订单固化 expires_at）。
func (store *Store) ActivatePaymentOrderCAS(
	orderID string,
	expectedStatus paymentdto.PaymentOrderStatus,
	checkoutMode, checkoutValue, checkoutExpiresAt, updatedAt string,
) (bool, error) {
	update := store.DB().Model(&paymentmodel.PaymentOrder{}).
		Where("id = ? AND status = ?", orderID, expectedStatus).
		Updates(map[string]any{
			"status":              paymentdto.PaymentOrderStatusPending,
			"checkout_mode":       checkoutMode,
			"checkout_value":      checkoutValue,
			"checkout_expires_at": checkoutExpiresAt,
			"last_error":          "",
			"updated_at":          updatedAt,
		})
	if update.Error != nil {
		return false, update.Error
	}
	return update.RowsAffected == 1, nil
}

func (store *Store) GetPaymentOrderByMerchantOrderNo(merchantOrderNo string) (paymentdto.PaymentOrder, bool, error) {
	db := store.DB()
	var row paymentmodel.PaymentOrder
	err := db.Where("merchant_order_no = ?", merchantOrderNo).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return paymentdto.PaymentOrder{}, false, nil
	}
	return paymentdto.PaymentOrder(row), err == nil, err
}

func (store *Store) GetPaymentOrderByProviderMerchant(providerID, merchantOrderNo string) (paymentdto.PaymentOrder, bool, error) {
	db := store.DB()
	var row paymentmodel.PaymentOrder
	err := db.Where("provider_id = ? AND merchant_order_no = ?", providerID, merchantOrderNo).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return paymentdto.PaymentOrder{}, false, nil
	}
	return paymentdto.PaymentOrder(row), err == nil, err
}

const paymentOrderMerchantBatchSize = 500

// MapPaymentOrdersByProviderMerchants 按渠道与商户订单号批量查询支付订单，
// 内部按 500 条分批执行 WHERE provider_id = ? AND merchant_order_no IN ?，避免对账循环 N+1 查询与参数超限。
func (store *Store) MapPaymentOrdersByProviderMerchants(providerID string, merchantOrderNos []string) (map[string]paymentdto.PaymentOrder, error) {
	db := store.DB()
	providerID = strings.TrimSpace(providerID)
	out := make(map[string]paymentdto.PaymentOrder)
	if providerID == "" || len(merchantOrderNos) == 0 {
		return out, nil
	}
	unique := make([]string, 0, len(merchantOrderNos))
	seen := make(map[string]struct{}, len(merchantOrderNos))
	for _, raw := range merchantOrderNos {
		no := strings.TrimSpace(raw)
		if no == "" {
			continue
		}
		if _, exists := seen[no]; exists {
			continue
		}
		seen[no] = struct{}{}
		unique = append(unique, no)
	}
	if len(unique) == 0 {
		return out, nil
	}
	for start := 0; start < len(unique); start += paymentOrderMerchantBatchSize {
		end := start + paymentOrderMerchantBatchSize
		if end > len(unique) {
			end = len(unique)
		}
		var rows []paymentmodel.PaymentOrder
		if err := db.Where("provider_id = ? AND merchant_order_no IN ?", providerID, unique[start:end]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			out[row.MerchantOrderNo] = paymentdto.PaymentOrder(row)
		}
	}
	return out, nil
}

func (store *Store) CountPaymentOrdersForProvider(providerID string) (int64, error) {
	db := store.DB()
	var n int64
	err := db.Model(&paymentmodel.PaymentOrder{}).Where("provider_id = ?", providerID).Count(&n).Error
	return n, err
}

// ListPaymentOrdersNeedingQuery 按 last_queried_at 节流拉取待确认支付订单（覆盖 created/pending/create_failed），
// 避免待支付订单超过批次上限时永远重复查最老订单导致饥饿与子进程风暴。
func (store *Store) ListPaymentOrdersNeedingQuery(queriedBeforeRFC3339 string, limit int) ([]paymentdto.PaymentOrder, error) {
	db := store.DB()
	if limit <= 0 {
		limit = 50
	}
	statuses := []paymentdto.PaymentOrderStatus{
		paymentdto.PaymentOrderStatusCreated,
		paymentdto.PaymentOrderStatusPending,
		paymentdto.PaymentOrderStatusCreateFailed,
	}
	var rows []paymentmodel.PaymentOrder
	query := db.Where("status IN ?", statuses)
	if strings.TrimSpace(queriedBeforeRFC3339) != "" {
		query = query.Where("last_queried_at = '' OR last_queried_at < ?", queriedBeforeRFC3339)
	}
	err := query.Order("last_queried_at asc, created_at asc").Limit(limit).Find(&rows).Error
	return paymentOrdersToDTO(rows), err
}

// TouchPaymentOrderQueriedAt 更新订单最近主动查单时间，用于后台轮询节流。
func (store *Store) TouchPaymentOrderQueriedAt(orderID, queriedAtRFC3339 string) error {
	return store.DB().Model(&paymentmodel.PaymentOrder{}).
		Where("id = ?", strings.TrimSpace(orderID)).
		Update("last_queried_at", queriedAtRFC3339).Error
}

// CountActiveUnpaidPaymentOrdersByUser 统计单用户当前未终态支付订单数量（含 30 分钟占用态 create_failed），
// 用于下单防刷与防占库存，避免渠道短暂失败后用户无限刷单绕过五单上限。
func (store *Store) CountActiveUnpaidPaymentOrdersByUser(userID string) (int64, error) {
	var count int64
	err := store.DB().Model(&paymentmodel.PaymentOrder{}).
		Where("user_id = ? AND status IN ?", strings.TrimSpace(userID), []paymentdto.PaymentOrderStatus{
			paymentdto.PaymentOrderStatusCreated,
			paymentdto.PaymentOrderStatusPending,
			paymentdto.PaymentOrderStatusClosing,
			paymentdto.PaymentOrderStatusCreateFailed,
		}).
		Count(&count).Error
	return count, err
}

// CountActiveCheckoutPaymentOrdersByUser 统计单用户当前处于建单/待支付/关单中的订单数（不含 create_failed），
// 用于既有 create_failed 订单恢复激活为 pending 时控制同时活跃收银台订单不超过上限。
func (store *Store) CountActiveCheckoutPaymentOrdersByUser(userID string) (int64, error) {
	var count int64
	err := store.DB().Model(&paymentmodel.PaymentOrder{}).
		Where("user_id = ? AND status IN ?", strings.TrimSpace(userID), []paymentdto.PaymentOrderStatus{
			paymentdto.PaymentOrderStatusCreated,
			paymentdto.PaymentOrderStatusPending,
			paymentdto.PaymentOrderStatusClosing,
		}).
		Count(&count).Error
	return count, err
}

func (store *Store) ListPaymentOrders(directory *gorm.DB, q kernel.Query, userID string) ([]paymentdto.PaymentOrder, int64, error) {
	db := store.DB()
	q.Normalize()
	tx := db.Model(&paymentmodel.PaymentOrder{})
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
		if start, nextDay, ok := database.DateStringRange(q.Date); ok {
			tx = tx.Where("payment_orders.created_at >= ? AND payment_orders.created_at < ?", start, nextDay)
		} else {
			tx = tx.Where("1 = 0")
		}
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []paymentmodel.PaymentOrder
	var err error
	if userID == "" {
		err = tx.Select("payment_orders.*, directory.username AS user_display_name").
			Order("payment_orders.created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error
	} else {
		err = tx.Order("created_at desc").Offset(q.Offset()).Limit(q.PageSize).Find(&rows).Error
	}
	return paymentOrdersToDTO(rows), total, err
}

// ActivePaymentOrderCountForPlugin reports orders that still need the plugin
// runtime for create retries, callbacks, queries or close operations.
func (store *Store) ActivePaymentOrderCountForPlugin(pluginID, pluginVersion string) (int64, error) {
	db := store.DB()
	query := db.Model(&paymentmodel.PaymentOrder{}).Where("plugin_id = ? AND status IN ?", strings.TrimSpace(pluginID), []paymentdto.PaymentOrderStatus{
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

func paymentOrdersToDTO(rows []paymentmodel.PaymentOrder) []paymentdto.PaymentOrder {
	if rows == nil {
		return nil
	}
	out := make([]paymentdto.PaymentOrder, len(rows))
	for i, row := range rows {
		out[i] = paymentdto.PaymentOrder(row)
	}
	return out
}
