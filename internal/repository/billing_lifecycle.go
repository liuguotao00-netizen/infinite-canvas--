package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"mfncanvas/internal/model"
)

func releasePoolHoldInTx(tx *gorm.DB, hold PoolHold) (*model.CreditAccount, error) {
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
		preferred = model.CreditPoolGeneral
	}
	if hold.FromPreferred > 0 {
		if err := applyPoolDelta(account, preferred, hold.FromPreferred, -hold.FromPreferred); err != nil {
			return nil, err
		}
	}
	if hold.FromGeneral > 0 {
		if err := applyPoolDelta(account, model.CreditPoolGeneral, hold.FromGeneral, -hold.FromGeneral); err != nil {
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

// ReserveBillingAtomic 预留池子 + 创建 billing_order + 账本 reserve，同一事务。
func ReserveBillingAtomic(order *model.BillingOrder, ledger model.CreditLedgerEntry) (*model.BillingOrder, error) {
	if order == nil {
		return nil, errors.New("billing order required")
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var saved *model.BillingOrder
	err = db.Transaction(func(tx *gorm.DB) error {
		key := strings.TrimSpace(order.IdempotencyKey)
		if key != "" {
			var existing model.BillingOrder
			err := tx.Where("idempotency_key = ?", key).First(&existing).Error
			if err == nil {
				saved = &existing
				return nil
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		now := time.Now().UTC().Format(time.RFC3339)
		var hold PoolHold
		var account *model.CreditAccount
		accountID := strings.TrimSpace(order.BillingAccountID)
		if accountID != "" && accountID != model.PersonalAccountID(order.UserID) {
			hold = PoolHold{
				AccountID:     accountID,
				Preferred:     model.CreditPoolGeneral,
				Amount:        order.ReservedAmountMicrocredits,
				FromGeneral:   order.ReservedAmountMicrocredits,
			}
			var txErr error
			account, txErr = lockAccountByID(tx, accountID)
			if txErr != nil {
				return txErr
			}
			if err := applyPoolDelta(account, model.CreditPoolGeneral, -hold.FromGeneral, hold.FromGeneral); err != nil {
				return ErrInsufficientPoolCredits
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
		}
		order.CreatedAt = now
		order.UpdatedAt = now
		if order.Status == "" {
			order.Status = model.BillingStatusReserved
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
		model.FillCreditLedger(&ledger, account, -order.ReservedAmountMicrocredits, order.ReservedAmountMicrocredits)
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
	return saved, err
}

type BillingSettlePatch struct {
	ActualMicro int64
	Consume     model.CreditLedgerEntry
	Refund      *model.CreditLedgerEntry
}

// SettleBillingAtomic 池子结算 + 更新订单 + 消费/退回账本，同一事务。
func SettleBillingAtomic(orderID string, patch func(*model.BillingOrder) (BillingSettlePatch, error)) (*model.BillingOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var updated *model.BillingOrder
	err = db.Transaction(func(tx *gorm.DB) error {
		order, err := LockBillingOrder(tx, orderID)
		if err != nil {
			return err
		}
		if order.Status == model.BillingStatusSettled || order.Status == model.BillingStatusRefunded {
			updated = order
			return nil
		}
		patchResult, err := patch(order)
		if err != nil {
			return err
		}
		actualMicro := patchResult.ActualMicro
		consumeEntry := patchResult.Consume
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
		order.ActualAmountMicrocredits = actualMicro
		order.RefundedAmountMicrocredits = refund
		order.SettledAt = now
		order.UpdatedAt = now
		updates := billingOrderSettlementUpdates(order, now)
		updates["status"] = model.BillingStatusSettled
		if err := updateBillingOrderState(tx, order, updates); err != nil {
			return err
		}
		consumeEntry.BillingOrderID = order.ID
		if consumeEntry.AccountID == "" {
			consumeEntry.AccountID = order.BillingAccountID
		}
		model.FillCreditLedger(&consumeEntry, account, 0, -actualMicro)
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
			refundEntry = &model.CreditLedgerEntry{
				UserID: order.UserID, Type: model.CreditLedgerRefund, Pool: order.Pool,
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
			model.FillCreditLedger(refundEntry, account, refund, -refund)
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
		updated = order
		return nil
	})
	return updated, err
}

// RefundBillingAtomic 释放预留 + 更新订单 + refund 账本，同一事务。
func RefundBillingAtomic(orderID string, note string, entry model.CreditLedgerEntry) (*model.BillingOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var updated *model.BillingOrder
	err = db.Transaction(func(tx *gorm.DB) error {
		order, err := LockBillingOrder(tx, orderID)
		if err != nil {
			return err
		}
		if order.Status == model.BillingStatusRefunded {
			updated = order
			return nil
		}
		if order.Status == model.BillingStatusSettled {
			return errors.New("已结算账单不能退回冻结")
		}
		hold := HoldFromOrder(order)
		account, err := releasePoolHoldInTx(tx, hold)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Format(time.RFC3339)
		releaseMicro := order.ReservedAmountMicrocredits
		order.RefundedAmountMicrocredits = releaseMicro
		order.Note = note
		order.UpdatedAt = now
		if err := updateBillingOrderState(tx, order, billingOrderRefundUpdates(order, note, now)); err != nil {
			return err
		}
		entry.BillingOrderID = order.ID
		if entry.AccountID == "" {
			entry.AccountID = order.BillingAccountID
		}
		entry.Type = model.CreditLedgerRefund
		model.FillCreditLedger(&entry, account, releaseMicro, -releaseMicro)
		if entry.ID == "" {
			entry.ID = "credit-" + uuid.NewString()
		}
		if entry.CreatedAt == "" {
			entry.CreatedAt = now
		}
		if err := tx.Create(&entry).Error; err != nil {
			return err
		}
		updated = order
		return nil
	})
	return updated, err
}

var ErrBillingStateConflict = errors.New("billing order state conflict")

// RestoreRefundedBillingAtomic 已退款订单按实际用量从可用余额补扣并结清。
func RestoreRefundedBillingAtomic(orderID, providerRequestID string, patch func(*model.BillingOrder) (BillingSettlePatch, error)) (*model.BillingOrder, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var updated *model.BillingOrder
	err = db.Transaction(func(tx *gorm.DB) error {
		order, err := LockBillingOrder(tx, orderID)
		if err != nil {
			return err
		}
		if order.Status == model.BillingStatusSettled {
			updated = order
			return nil
		}
		if order.Status != model.BillingStatusRefunded {
			return ErrBillingStateConflict
		}
		if strings.TrimSpace(order.TeamID) != "" {
			return errors.New("团队订单已退款，不能自动恢复扣款")
		}
		patchResult, err := patch(order)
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
		order.Status = model.BillingStatusSettled
		order.SettledAt = now
		order.UpdatedAt = now
		if providerRequestID != "" {
			order.ProviderRequestID = providerRequestID
		}
		if err := updateBillingOrderState(tx, order, billingOrderSettlementUpdates(order, now)); err != nil {
			return err
		}
		consumeEntry := patchResult.Consume
		consumeEntry.BillingOrderID = order.ID
		if consumeEntry.AccountID == "" {
			consumeEntry.AccountID = order.BillingAccountID
		}
		model.FillCreditLedger(&consumeEntry, account, -actualMicro, 0)
		if consumeEntry.ID == "" {
			consumeEntry.ID = "credit-" + uuid.NewString()
		}
		if consumeEntry.CreatedAt == "" {
			consumeEntry.CreatedAt = now
		}
		if err := tx.Create(&consumeEntry).Error; err != nil {
			return err
		}
		updated = order
		return nil
	})
	return updated, err
}