package repository

import (
	"errors"
	"strings"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	"mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// newIdempotencyKeyConflictError 构造同用户幂等键复用于不同请求参数的 409 冲突错误，避免包级可变错误单例。
func newIdempotencyKeyConflictError() error {
	return kernel.NewBusinessError(kernel.ReasonIdempotencyKeyConflict, "幂等键已用于不同的请求参数")
}

// CountBillingOrdersByStatus 统计指定状态的计费订单数量（供监控指标采集使用）。
func (store *Store) CountBillingOrdersByStatus(status string) (int64, error) {
	var count int64
	err := store.DB().Model(&billingmodel.BillingOrder{}).
		Where("status = ?", strings.TrimSpace(status)).
		Count(&count).Error
	return count, err
}

func (store *Store) GetBillingOrder(id string) (*billingdto.BillingOrder, error) {
	return GetBillingOrderInTx(store.DB(), id)
}

// GetBillingOrderInTx 在指定连接/事务内查询账单，不存在返回 (nil, nil)。
func GetBillingOrderInTx(tx *gorm.DB, id string) (*billingdto.BillingOrder, error) {
	var row billingmodel.BillingOrder
	err := tx.Where("id = ?", strings.TrimSpace(id)).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	item := toBillingOrderDTO(row)
	return &item, nil
}

// GetBillingOrdersByIDs 批量按 ID 查询账单，供执行计划列表等聚合视图避免 N+1 查询。
func (store *Store) GetBillingOrdersByIDs(ids []string) (map[string]*billingdto.BillingOrder, error) {
	result := make(map[string]*billingdto.BillingOrder, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	unique := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		unique = append(unique, id)
	}
	if len(unique) == 0 {
		return result, nil
	}
	var rows []billingmodel.BillingOrder
	if err := store.DB().Where("id IN ?", unique).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		item := toBillingOrderDTO(row)
		result[item.ID] = &item
	}
	return result, nil
}

// LockOrderCreditAccountInTx 在锁定账单前按账单归属预锁算力账户，统一锁序：
// 用户行 → 算力账户 → 审批/执行尝试 → 画布/素材行 → 任务/账单/订单。
// 账单不存在时返回 nil，由调用方按原有语义处理；团队/非个人账户按账单记录的账户行锁。
func LockOrderCreditAccountInTx(tx *gorm.DB, orderID string) error {
	orderID = strings.TrimSpace(orderID)
	if tx == nil || orderID == "" {
		return nil
	}
	var order billingmodel.BillingOrder
	err := tx.Select("id", "user_id", "billing_account_id").Where("id = ?", orderID).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	accountID := strings.TrimSpace(order.BillingAccountID)
	userID := strings.TrimSpace(order.UserID)
	if accountID != "" && accountID != billingdto.PersonalAccountID(userID) {
		_, lockErr := lockAccountByID(tx, accountID)
		return lockErr
	}
	if userID == "" {
		return nil
	}
	_, err = lockCreditAccount(tx, userID)
	return err
}

// LockBillingOrder 在事务内以 FOR UPDATE 锁定账单行。
func LockBillingOrder(tx *gorm.DB, id string) (*billingdto.BillingOrder, error) {
	var row billingmodel.BillingOrder
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&row).Error; err != nil {
		return nil, err
	}
	item := toBillingOrderDTO(row)
	return &item, nil
}

// allowedBillingTransition 判断账单状态对是否属于合法迁移（含同状态受限更新）。
// 同状态仅允许受限字段更新（证据、供应商请求号、核对人等），不得借同状态写入改写终态语义。
func allowedBillingTransition(expectedStatus, targetStatus string) bool {
	switch strings.TrimSpace(expectedStatus) {
	case billingdto.BillingStatusReserved:
		switch strings.TrimSpace(targetStatus) {
		case billingdto.BillingStatusReserved, billingdto.BillingStatusRunning, billingdto.BillingStatusSettled, billingdto.BillingStatusRefunded, billingdto.BillingStatusUncertain:
			return true
		}
	case billingdto.BillingStatusRunning:
		switch strings.TrimSpace(targetStatus) {
		case billingdto.BillingStatusRunning, billingdto.BillingStatusSettled, billingdto.BillingStatusRefunded, billingdto.BillingStatusUncertain:
			return true
		}
	case billingdto.BillingStatusUncertain:
		switch strings.TrimSpace(targetStatus) {
		case billingdto.BillingStatusUncertain, billingdto.BillingStatusSettled, billingdto.BillingStatusRefunded:
			return true
		}
	case billingdto.BillingStatusRefunded:
		switch strings.TrimSpace(targetStatus) {
		case billingdto.BillingStatusRefunded, billingdto.BillingStatusSettled:
			return true
		}
	case billingdto.BillingStatusSettled:
		return strings.TrimSpace(targetStatus) == billingdto.BillingStatusSettled
	}
	return false
}

// BillingTransitionAllowed 判断账单状态对是否属于合法迁移（含同状态受限更新）。
func BillingTransitionAllowed(expectedStatus, targetStatus string) bool {
	return allowedBillingTransition(expectedStatus, targetStatus)
}

// RefundBillingOrder 释放预授权并退款入账本。
func (store *Store) RefundBillingOrder(id, errorText string) error {
	order, err := store.GetBillingOrder(id)
	if err != nil {
		return err
	}
	entry := billingdto.CreditLedgerEntry{Type: billingdto.CreditLedgerRefund, Note: errorText}
	if order != nil {
		entry.UserID = order.UserID
		entry.Pool = order.Pool
		entry.Model = order.ModelKey
		entry.Scene = order.Scene
	}
	_, err = store.RefundBillingAtomic(id, errorText, entry)
	return err
}

// TransitionBillingOrderTx 是账单状态迁移的唯一入口：
// 使用 WHERE id=? AND status=? 的 CAS 条件更新，确保并发结算/退款/待核对/人工复核只有一个成功；
// 非法状态对与迁移冲突均返回 ErrBillingStateConflict。所有状态写入（含附加字段）必须经过本函数。
func TransitionBillingOrderTx(tx *gorm.DB, orderID, expectedStatus, targetStatus string, updates map[string]any) error {
	if tx == nil {
		return errors.New("账单状态迁移缺少事务")
	}
	orderID = strings.TrimSpace(orderID)
	expectedStatus = strings.TrimSpace(expectedStatus)
	targetStatus = strings.TrimSpace(targetStatus)
	if orderID == "" || expectedStatus == "" || targetStatus == "" {
		return ErrBillingStateConflict
	}
	if !BillingTransitionAllowed(expectedStatus, targetStatus) {
		return ErrBillingStateConflict
	}
	if existing, ok := updates["status"].(string); ok && existing != "" && existing != targetStatus {
		return ErrBillingStateConflict
	}
	payload := make(map[string]any, len(updates)+2)
	for key, value := range updates {
		if key == "id" || key == "user_id" || key == "idempotency_key" || key == "request_hash" {
			continue
		}
		payload[key] = value
	}
	payload["status"] = targetStatus
	if _, ok := payload["updated_at"]; !ok {
		payload["updated_at"] = time.Now().UTC().Format(time.RFC3339)
	}
	result := tx.Model(&billingmodel.BillingOrder{}).
		Where("id = ? AND status = ?", orderID, expectedStatus).
		Updates(payload)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrBillingStateConflict
	}
	return nil
}
