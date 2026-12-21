package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
)

func releasePoolHoldInTx(tx *gorm.DB, hold PoolHold) (*billingdto.CreditAccount, error) {
	if hold.FromPreferred == 0 && hold.FromGeneral == 0 {
		return lockHoldAccount(tx, hold)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	account, err := lockHoldAccount(tx, hold)
	if err != nil {
		return nil, err
	}
	preferred := hold.Preferred
	if preferred == "" {
		preferred = billingdto.CreditPoolGeneral
	}
	if hold.FromPreferred > 0 {
		if err := applyPoolDelta(account, preferred, hold.FromPreferred, -hold.FromPreferred); err != nil {
			return nil, err
		}
	}
	if hold.FromGeneral > 0 {
		if err := applyPoolDelta(account, billingdto.CreditPoolGeneral, hold.FromGeneral, -hold.FromGeneral); err != nil {
			return nil, err
		}
	}
	account.UpdatedAt = now
	account.Version++
	if err := tx.Save(account).Error; err != nil {
		return nil, err
	}
	return account, nil
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint") ||
		strings.Contains(message, "duplicate key") ||
		strings.Contains(message, "23505") ||
		strings.Contains(message, "constraint failed")
}

// ReserveBillingAtomic 预留池子 + 创建 billing_order + 账本 reserve，同一事务。
// 幂等语义：按 (user_id, idempotency_key) 查找；同键同 request_hash 返回原单，同键不同指纹返回
// ErrIdempotencyKeyConflict（409 idempotency_key_conflict），不同用户互不复用。
func (store *Store) ReserveBillingAtomic(order *billingdto.BillingOrder, ledger billingdto.CreditLedgerEntry) (*billingdto.BillingOrder, error) {
	if order == nil {
		return nil, errors.New("billing order required")
	}
	order.UserID = strings.TrimSpace(order.UserID)
	if order.UserID == "" {
		return nil, errors.New("billing order user required")
	}
	key := strings.TrimSpace(order.IdempotencyKey)
	db := store.DB()
	var err error
	var saved *billingdto.BillingOrder
	err = db.Transaction(func(tx *gorm.DB) error {
		if key != "" {
			var existing billingdto.BillingOrder
			findErr := tx.Where("user_id = ? AND idempotency_key = ?", order.UserID, key).First(&existing).Error
			if findErr == nil {
				if existing.RequestHash != strings.TrimSpace(order.RequestHash) {
					return newIdempotencyKeyConflictError()
				}
				saved = &existing
				return nil
			}
			if !errors.Is(findErr, gorm.ErrRecordNotFound) {
				return findErr
			}
		}
		now := time.Now().UTC().Format(time.RFC3339)
		var hold PoolHold
		var account *billingdto.CreditAccount
		accountID := strings.TrimSpace(order.BillingAccountID)
		if accountID != "" && accountID != billingdto.PersonalAccountID(order.UserID) {
			hold = PoolHold{
				AccountID:   accountID,
				Preferred:   billingdto.CreditPoolGeneral,
				Amount:      order.ReservedAmountMicrocredits,
				FromGeneral: order.ReservedAmountMicrocredits,
			}
			var txErr error
			account, txErr = lockAccountByID(tx, accountID)
			if txErr != nil {
				return txErr
			}
			if err := applyPoolDelta(account, billingdto.CreditPoolGeneral, -hold.FromGeneral, hold.FromGeneral); err != nil {
				return insufficientPoolCreditsError(billingdto.CreditPool(order.Pool))
			}
			account.UpdatedAt = now
			account.Version++
			if err := tx.Save(account).Error; err != nil {
				return err
			}
		} else {
			pool := NormalizePool(order.Pool)
			var txErr error
			hold, account, txErr = reservePoolCreditsInTx(tx, order.UserID, pool, order.ReservedAmountMicrocredits)
			if txErr != nil {
				return txErr
			}
		}
		if order.ID == "" {
			order.ID = "bo-" + uuid.NewString()
		}
		if key == "" {
			order.IdempotencyKey = order.ID
		} else {
			order.IdempotencyKey = key
		}
		order.CreatedAt = now
		order.UpdatedAt = now
		if order.Status == "" {
			order.Status = billingdto.BillingStatusReserved
		}
		order.BillingAccountID = hold.AccountID
		order.FromPreferredMicro = hold.FromPreferred
		order.FromGeneralMicro = hold.FromGeneral
		if err := tx.Create(order).Error; err != nil {
			return err
		}
		ledger.BillingOrderID = order.ID
		if ledger.AccountID == "" {
			ledger.AccountID = hold.AccountID
		}
		billingdto.FillCreditLedger(&ledger, account, -order.ReservedAmountMicrocredits, order.ReservedAmountMicrocredits)
		if ledger.ID == "" {
			ledger.ID = "credit-" + uuid.NewString()
		}
		if ledger.CreatedAt == "" {
			ledger.CreatedAt = now
		}
		if err := tx.Create(&ledger).Error; err != nil {
			return err
		}
		saved = order
		return nil
	})
	if err != nil && key != "" && isUniqueConstraintError(err) {
		// 并发同键插入冲突：事务已回滚，事务外重查以区分幂等重放与参数冲突。
		var existing billingdto.BillingOrder
		if findErr := db.Where("user_id = ? AND idempotency_key = ?", order.UserID, key).First(&existing).Error; findErr == nil {
			if existing.RequestHash != strings.TrimSpace(order.RequestHash) {
				return nil, newIdempotencyKeyConflictError()
			}
			return &existing, nil
		}
	}
	return saved, err
}

type BillingSettlePatch struct {
	ActualMicro int64
	Consume     billingdto.CreditLedgerEntry
	Refund      *billingdto.CreditLedgerEntry
}

// applySettlementToLockedOrder 对已锁定的账单执行结算入账并 CAS 迁移到 settled。
func applySettlementToLockedOrder(tx *gorm.DB, order *billingdto.BillingOrder, patchResult BillingSettlePatch) error {
	actualMicro := patchResult.ActualMicro
	if actualMicro < 0 {
		return errors.New("结算金额非法")
	}
	hold := HoldFromOrder(order)
	account, err := settlePoolHoldInTx(tx, hold, actualMicro, true)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	refund := order.ReservedAmountMicrocredits - actualMicro
	if refund < 0 {
		refund = 0
	}
	expectedStatus := order.Status
	order.ActualAmountMicrocredits = actualMicro
	order.RefundedAmountMicrocredits = refund
	order.SettledAt = now
	order.UpdatedAt = now
	updates := BillingOrderSettlementUpdates(order, now)
	updates["status"] = billingdto.BillingStatusSettled
	if err := TransitionBillingOrderTx(tx, order.ID, expectedStatus, billingdto.BillingStatusSettled, updates); err != nil {
		return err
	}
	order.Status = billingdto.BillingStatusSettled
	consumeEntry := patchResult.Consume
	consumeEntry.BillingOrderID = order.ID
	if consumeEntry.AccountID == "" {
		consumeEntry.AccountID = order.BillingAccountID
	}
	billingdto.FillCreditLedger(&consumeEntry, account, 0, -actualMicro)
	if consumeEntry.ID == "" {
		consumeEntry.ID = "credit-" + uuid.NewString()
	}
	if consumeEntry.CreatedAt == "" {
		consumeEntry.CreatedAt = now
	}
	if err := tx.Create(&consumeEntry).Error; err != nil {
		return err
	}
	refundEntry := patchResult.Refund
	if refundEntry == nil && refund > 0 {
		refundEntry = &billingdto.CreditLedgerEntry{
			UserID: order.UserID, Type: billingdto.CreditLedgerRefund, Pool: order.Pool,
			AmountMicrocredits: refund, Note: "预授权差额退回",
		}
	}
	if refundEntry != nil && refund > 0 {
		refundEntry.BillingOrderID = order.ID
		if refundEntry.AccountID == "" {
			refundEntry.AccountID = order.BillingAccountID
		}
		if refundEntry.AmountMicrocredits == 0 {
			refundEntry.AmountMicrocredits = refund
		}
		billingdto.FillCreditLedger(refundEntry, account, refund, -refund)
		if refundEntry.ID == "" {
			refundEntry.ID = "credit-" + uuid.NewString()
		}
		if refundEntry.CreatedAt == "" {
			refundEntry.CreatedAt = now
		}
		if err := tx.Create(refundEntry).Error; err != nil {
			return err
		}
	}
	return nil
}

// SettleBillingAtomic 池子结算 + 更新订单 + 消费/退回账本，同一事务。
func (store *Store) SettleBillingAtomic(orderID string, patch func(*gorm.DB, *billingdto.BillingOrder) (BillingSettlePatch, error)) (*billingdto.BillingOrder, error) {
	db := store.DB()
	var updated *billingdto.BillingOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		order, err := LockBillingOrder(tx, orderID)
		if err != nil {
			return err
		}
		if order.Status == billingdto.BillingStatusSettled || order.Status == billingdto.BillingStatusRefunded {
			updated = order
			return nil
		}
		patchResult, err := patch(tx, order)
		if err != nil {
			return err
		}
		if err := applySettlementToLockedOrder(tx, order, patchResult); err != nil {
			return err
		}
		updated = order
		return nil
	})
	return updated, err
}

// SettleLockedOrderWithAmountInTx 按管理员人工核定的金额结算已锁定账单（不超过预授权金额，写消费流水与补扣备注）。
func (store *Store) SettleLockedOrderWithAmountInTx(tx *gorm.DB, order *billingdto.BillingOrder, amountMicro int64, note, providerRequestID string) error {
	if order == nil {
		return ErrBillingStateConflict
	}
	if amountMicro <= 0 || amountMicro > order.ReservedAmountMicrocredits {
		return errors.New("结算金额必须大于 0 且不超过预授权金额")
	}
	if strings.TrimSpace(providerRequestID) != "" {
		order.ProviderRequestID = strings.TrimSpace(providerRequestID)
	}
	order.CostQuantity = order.Quantity
	entry := billingdto.CreditLedgerEntry{
		UserID: order.UserID, Type: billingdto.CreditLedgerConsume,
		AmountMicrocredits: -amountMicro, Pool: order.Pool, Model: order.ModelKey, Scene: order.Scene, Note: note,
	}
	if strings.TrimSpace(entry.Note) == "" {
		entry.Note = "人工核对结算 " + order.ModelKey
	}
	return applySettlementToLockedOrder(tx, order, BillingSettlePatch{ActualMicro: amountMicro, Consume: entry})
}

// ComputeSettlementPatchForOrder 按订单快照与证据计算人工核对/恢复所需金额，不写数据库。
func (store *Store) ComputeSettlementPatchForOrder(order *billingdto.BillingOrder, evidence SettlementEvidence, audioDurationMs int64) (BillingSettlePatch, error) {
	if order == nil {
		return BillingSettlePatch{}, ErrBillingStateConflict
	}
	clone := *order
	if audioDurationMs > 0 && clone.BillingMode == billingdto.BillingModePerSecond && clone.Capability == "audio" {
		clone.Quantity = (audioDurationMs + 999) / 1000
	}
	amount, note, uncertain, err := store.computeBillingSettleAmount(&clone, evidence)
	if uncertain || err != nil {
		if err == nil {
			err = errors.New("结算金额无法确认")
		}
		return BillingSettlePatch{}, err
	}
	if amount <= 0 {
		return BillingSettlePatch{}, errors.New("结算金额非法")
	}
	clone.CostQuantity = clone.Quantity
	return BillingSettlePatch{
		ActualMicro: amount,
		Consume: billingdto.CreditLedgerEntry{
			UserID: clone.UserID, Type: billingdto.CreditLedgerConsume,
			AmountMicrocredits: -amount, Pool: clone.Pool, Model: clone.ModelKey, Scene: clone.Scene, Note: note,
		},
	}, nil
}

// RestoreRefundedOrderWithAmountInTx 管理员对已退款账单显式补扣并结清（写补扣流水）。
func (store *Store) RestoreRefundedOrderWithAmountInTx(tx *gorm.DB, order *billingdto.BillingOrder, actualMicro int64, note, providerRequestID string) error {
	if order == nil {
		return ErrBillingStateConflict
	}
	if order.Status != billingdto.BillingStatusRefunded {
		return ErrBillingStateConflict
	}
	if actualMicro <= 0 {
		return errors.New("补扣金额必须大于 0")
	}
	if strings.TrimSpace(order.TeamID) != "" {
		return errors.New("团队订单已退款，不能自动恢复扣款")
	}
	account, err := chargeBillingAvailableInTx(tx, order, actualMicro)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	order.ActualAmountMicrocredits = actualMicro
	order.RefundedAmountMicrocredits = 0
	order.SettledAt = now
	order.UpdatedAt = now
	if strings.TrimSpace(providerRequestID) != "" {
		order.ProviderRequestID = strings.TrimSpace(providerRequestID)
	}
	updates := BillingOrderSettlementUpdates(order, now)
	updates["status"] = billingdto.BillingStatusSettled
	if err := TransitionBillingOrderTx(tx, order.ID, billingdto.BillingStatusRefunded, billingdto.BillingStatusSettled, updates); err != nil {
		return err
	}
	order.Status = billingdto.BillingStatusSettled
	if strings.TrimSpace(note) == "" {
		note = "管理员恢复已退款账单补扣"
	}
	consumeEntry := billingdto.CreditLedgerEntry{
		UserID: order.UserID, Type: billingdto.CreditLedgerConsume,
		AmountMicrocredits: -actualMicro, Pool: order.Pool, Model: order.ModelKey, Scene: order.Scene,
		Note: note, BillingOrderID: order.ID, AccountID: order.BillingAccountID,
	}
	billingdto.FillCreditLedger(&consumeEntry, account, -actualMicro, 0)
	consumeEntry.ID = "credit-" + uuid.NewString()
	consumeEntry.CreatedAt = now
	return tx.Create(&consumeEntry).Error
}

// SettleLockedOrderWithEvidence 在调用方事务内按证据结算已锁定订单。
// 返回 businessFailure=true 表示业务原因（证据缺失/金额非法/超过预授权等）无法结算，
// 调用方应在同一事务内把账单置为 uncertain；err 非空仅表示数据库/状态冲突等基础设施错误，必须回滚。
func (store *Store) SettleLockedOrderWithEvidence(tx *gorm.DB, order *billingdto.BillingOrder, evidence SettlementEvidence, audioDurationMs int64, providerRequestID string) (bool, error) {
	if order == nil {
		return false, ErrBillingStateConflict
	}
	if providerRequestID != "" {
		order.ProviderRequestID = providerRequestID
	}
	if audioDurationMs > 0 && order.BillingMode == billingdto.BillingModePerSecond && order.Capability == "audio" {
		order.Quantity = (audioDurationMs + 999) / 1000
	}
	amount, note, uncertain, err := store.computeBillingSettleAmount(order, evidence)
	if uncertain || err != nil {
		if err == nil {
			err = errors.New("结算金额无法确认")
		}
		return true, err
	}
	if amount <= 0 {
		return true, errors.New("结算金额非法")
	}
	order.CostQuantity = order.Quantity
	entry := billingdto.CreditLedgerEntry{
		UserID: order.UserID, Type: billingdto.CreditLedgerConsume,
		AmountMicrocredits: -amount, Pool: order.Pool, Model: order.ModelKey, Scene: order.Scene,
		Note: note,
	}
	if entry.Note == "" {
		entry.Note = "账单结算 " + order.ModelKey
	}
	if err := applySettlementToLockedOrder(tx, order, BillingSettlePatch{ActualMicro: amount, Consume: entry}); err != nil {
		return false, err
	}
	return false, nil
}

// RefundLockedOrderInTx 在调用方事务内对已锁定账单释放预授权并 CAS 迁移到 refunded。
func (store *Store) RefundLockedOrderInTx(tx *gorm.DB, order *billingdto.BillingOrder, note string, entry billingdto.CreditLedgerEntry) error {
	if order == nil {
		return ErrBillingStateConflict
	}
	if order.Status == billingdto.BillingStatusRefunded {
		return nil
	}
	if order.Status == billingdto.BillingStatusSettled {
		return errors.New("已结算账单不能退回冻结")
	}
	hold := HoldFromOrder(order)
	account, err := releasePoolHoldInTx(tx, hold)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	releaseMicro := order.ReservedAmountMicrocredits
	expectedStatus := order.Status
	order.RefundedAmountMicrocredits = releaseMicro
	order.Note = note
	order.UpdatedAt = now
	if err := TransitionBillingOrderTx(tx, order.ID, expectedStatus, billingdto.BillingStatusRefunded, BillingOrderRefundUpdates(order, note, now)); err != nil {
		return err
	}
	order.Status = billingdto.BillingStatusRefunded
	entry.BillingOrderID = order.ID
	if entry.AccountID == "" {
		entry.AccountID = order.BillingAccountID
	}
	entry.Type = billingdto.CreditLedgerRefund
	if entry.UserID == "" {
		entry.UserID = order.UserID
	}
	if entry.Pool == "" {
		entry.Pool = order.Pool
	}
	billingdto.FillCreditLedger(&entry, account, releaseMicro, -releaseMicro)
	if entry.ID == "" {
		entry.ID = "credit-" + uuid.NewString()
	}
	if entry.CreatedAt == "" {
		entry.CreatedAt = now
	}
	return tx.Create(&entry).Error
}

// RefundBillingAtomic 释放预留 + 更新订单 + refund 账本，同一事务。
func (store *Store) RefundBillingAtomic(orderID string, note string, entry billingdto.CreditLedgerEntry) (*billingdto.BillingOrder, error) {
	db := store.DB()
	var updated *billingdto.BillingOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		order, err := LockBillingOrder(tx, orderID)
		if err != nil {
			return err
		}
		if err := store.RefundLockedOrderInTx(tx, order, note, entry); err != nil {
			return err
		}
		updated = order
		return nil
	})
	return updated, err
}

var ErrBillingStateConflict = errors.New("billing order state conflict")

// RestoreRefundedBillingAtomic 已退款订单按实际用量从可用余额补扣并结清。
func (store *Store) RestoreRefundedBillingAtomic(orderID, providerRequestID string, patch func(*gorm.DB, *billingdto.BillingOrder) (BillingSettlePatch, error)) (*billingdto.BillingOrder, error) {
	db := store.DB()
	var updated *billingdto.BillingOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		order, err := LockBillingOrder(tx, orderID)
		if err != nil {
			return err
		}
		if order.Status == billingdto.BillingStatusSettled {
			updated = order
			return nil
		}
		if order.Status != billingdto.BillingStatusRefunded {
			return ErrBillingStateConflict
		}
		if strings.TrimSpace(order.TeamID) != "" {
			return errors.New("团队订单已退款，不能自动恢复扣款")
		}
		patchResult, err := patch(tx, order)
		if err != nil {
			return err
		}
		actualMicro := patchResult.ActualMicro
		if actualMicro < 0 {
			return errors.New("结算金额非法")
		}
		account, err := chargeBillingAvailableInTx(tx, order, actualMicro)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339)
		order.ActualAmountMicrocredits = actualMicro
		order.RefundedAmountMicrocredits = 0
		order.SettledAt = now
		order.UpdatedAt = now
		if providerRequestID != "" {
			order.ProviderRequestID = providerRequestID
		}
		// 恢复扣款必须用数据库中的期望状态 refunded 做 CAS 条件，不能在更新前改写内存状态下发 WHERE。
		updates := BillingOrderSettlementUpdates(order, now)
		updates["status"] = billingdto.BillingStatusSettled
		if err := TransitionBillingOrderTx(tx, order.ID, billingdto.BillingStatusRefunded, billingdto.BillingStatusSettled, updates); err != nil {
			return err
		}
		order.Status = billingdto.BillingStatusSettled
		consumeEntry := patchResult.Consume
		consumeEntry.BillingOrderID = order.ID
		if consumeEntry.AccountID == "" {
			consumeEntry.AccountID = order.BillingAccountID
		}
		billingdto.FillCreditLedger(&consumeEntry, account, -actualMicro, 0)
		if consumeEntry.ID == "" {
			consumeEntry.ID = "credit-" + uuid.NewString()
		}
		if consumeEntry.CreatedAt == "" {
			consumeEntry.CreatedAt = now
		}
		updated = order
		return tx.Create(&consumeEntry).Error
	})
	return updated, err
}
