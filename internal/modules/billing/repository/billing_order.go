package repository

import (
	"errors"
	"strings"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/platform/kernel"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// newIdempotencyKeyConflictError 构造同用户幂等键复用于不同请求参数的 409 冲突错误，避免包级可变错误单例。
func newIdempotencyKeyConflictError() error {
	return kernel.NewBusinessError(kernel.ReasonIdempotencyKeyConflict, "幂等键已用于不同的请求参数")
}

func (store *Store) GetBillingOrder(id string) (*billingdto.BillingOrder, error) {
	return GetBillingOrderInTx(store.DB(), id)
}

// GetBillingOrderInTx 在指定连接/事务内查询账单，不存在返回 (nil, nil)。
func GetBillingOrderInTx(tx *gorm.DB, id string) (*billingdto.BillingOrder, error) {
	var item billingdto.BillingOrder
	err := tx.Where("id = ?", strings.TrimSpace(id)).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// LockBillingOrder 在事务内以 FOR UPDATE 锁定账单（SQLite 由 immediate 事务串行化）。
func LockBillingOrder(tx *gorm.DB, id string) (*billingdto.BillingOrder, error) {
	var item billingdto.BillingOrder
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).First(&item).Error; err != nil {
		return nil, err
	}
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
	result := tx.Model(&billingdto.BillingOrder{}).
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
