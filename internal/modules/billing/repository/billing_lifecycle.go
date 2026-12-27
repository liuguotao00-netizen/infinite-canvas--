package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingmodel "mfncanvas/internal/modules/billing/model"
	"mfncanvas/internal/platform/kernel"
)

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
			var existing billingmodel.BillingOrder
			findErr := tx.Where("user_id = ? AND idempotency_key = ?", order.UserID, key).First(&existing).Error
			if findErr == nil {
				if existing.RequestHash != strings.TrimSpace(order.RequestHash) {
					return newIdempotencyKeyConflictError()
				}
				existingDTO := toBillingOrderDTO(existing)
				saved = &existingDTO
				return nil
			}
			if !errors.Is(findErr, gorm.ErrRecordNotFound) {
				return findErr
			}
		}
		now := time.Now().UTC().Format(time.RFC3339)
		var hold PoolHold
		var account *billingdto.CreditAccount
		var steps []poolLedgerStep
		accountID := strings.TrimSpace(order.BillingAccountID)
		pool := NormalizePool(order.Pool)
		if accountID != "" && accountID != billingdto.PersonalAccountID(order.UserID) {
			var txErr error
			account, txErr = lockAccountByID(tx, accountID)
			if txErr != nil {
				if errors.Is(txErr, gorm.ErrRecordNotFound) {
					return kernel.Forbidden("无权使用该计费账户")
				}
				return txErr
			}
			// 强制校验非个人计费账户归属权，彻底封堵跨账号盗刷他人个人户、团队池或其他成员算力账户。
			if strings.TrimSpace(account.UserID) != order.UserID {
				membershipID := strings.TrimSpace(account.MembershipID)
				if account.Kind != billingdto.CreditAccountTeamMember || membershipID == "" || account.ID != "team_member:"+membershipID {
					return kernel.Forbidden("无权使用该计费账户")
				}
				if strings.TrimSpace(order.MembershipID) != "" && strings.TrimSpace(order.MembershipID) != membershipID {
					return kernel.Forbidden("无权使用该计费账户")
				}
				var activeMembershipCount int64
				q := tx.Table("team_memberships").
					Where("id = ? AND user_id = ? AND status = ?", membershipID, order.UserID, "active")
				if teamID := strings.TrimSpace(account.TeamID); teamID != "" {
					q = q.Where("team_id = ?", teamID)
				}
				if err := q.Count(&activeMembershipCount).Error; err != nil {
					return err
				}
				if activeMembershipCount == 0 {
					return kernel.Forbidden("无权使用该计费账户")
				}
				order.MembershipID = membershipID
				if teamID := strings.TrimSpace(account.TeamID); teamID != "" {
					order.TeamID = teamID
				}
			}
			hold = PoolHold{
				AccountID:   accountID,
				Preferred:   billingdto.CreditPoolGeneral,
				Amount:      order.ReservedAmountMicrocredits,
				FromGeneral: order.ReservedAmountMicrocredits,
			}
			steps = append(steps, poolLedgerStep{
				Pool: billingdto.CreditPoolGeneral, AvailableDelta: -hold.FromGeneral, ReservedDelta: hold.FromGeneral,
				AmountMicrocredits: -hold.FromGeneral, InsufficientPool: pool,
				Entry: cloneLedgerTemplate(ledger, false),
			})
		} else {
			var txErr error
			account, txErr = lockCreditAccount(tx, order.UserID)
			if txErr != nil {
				return txErr
			}
			fromPreferred, fromGeneral := planPoolSplit(account, pool, order.ReservedAmountMicrocredits)
			if fromGeneral > 0 && fromGeneral > account.AvailableMicrocredits {
				return insufficientPoolCreditsError(pool)
			}
			hold = PoolHold{
				UserID: order.UserID, AccountID: account.ID, Preferred: pool,
				Amount: order.ReservedAmountMicrocredits, FromPreferred: fromPreferred, FromGeneral: fromGeneral,
			}
			if fromPreferred > 0 {
				steps = append(steps, poolLedgerStep{
					Pool: pool, AvailableDelta: -fromPreferred, ReservedDelta: fromPreferred,
					AmountMicrocredits: -fromPreferred, InsufficientPool: pool,
					Entry: cloneLedgerTemplate(ledger, false),
				})
			}
			if fromGeneral > 0 {
				steps = append(steps, poolLedgerStep{
					Pool: billingdto.CreditPoolGeneral, AvailableDelta: -fromGeneral, ReservedDelta: fromGeneral,
					AmountMicrocredits: -fromGeneral, InsufficientPool: pool,
					Entry: cloneLedgerTemplate(ledger, len(steps) > 0),
				})
			}
			if len(steps) == 0 {
				steps = append(steps, poolLedgerStep{
					Pool: pool, AmountMicrocredits: 0, Entry: cloneLedgerTemplate(ledger, false),
				})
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
		for i := range steps {
			steps[i].Entry.BillingOrderID = order.ID
			if steps[i].Entry.AccountID == "" {
				steps[i].Entry.AccountID = hold.AccountID
			}
			if steps[i].Entry.UserID == "" {
				steps[i].Entry.UserID = order.UserID
			}
		}
		// 保持锁顺序：先锁并更新 credit_accounts → 插入 billing_orders → 按单池守恒写入 credit_ledger_entries。
		entries, stepErr := preparePoolLedgerSteps(tx, account, now, steps)
		if stepErr != nil {
			return stepErr
		}
		orderRow := toBillingOrderModel(*order)
		if err := tx.Create(&orderRow).Error; err != nil {
			return err
		}
		if err := createPoolLedgerEntries(tx, entries); err != nil {
			return err
		}
		saved = order
		return nil
	})
	if err != nil && key != "" && isUniqueConstraintError(err) {
		// 并发同键插入冲突：事务已回滚，事务外重查以区分幂等重放与参数冲突。
		var existing billingmodel.BillingOrder
		if findErr := db.Where("user_id = ? AND idempotency_key = ?", order.UserID, key).First(&existing).Error; findErr == nil {
			if existing.RequestHash != strings.TrimSpace(order.RequestHash) {
				return nil, newIdempotencyKeyConflictError()
			}
			existingDTO := toBillingOrderDTO(existing)
			return &existingDTO, nil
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
// 先按实际扣款池核销预占/补扣、再逐池退回多余预占，每步实时采集单池快照确保流水余额数学守恒。
func applySettlementToLockedOrder(tx *gorm.DB, order *billingdto.BillingOrder, patchResult BillingSettlePatch) error {
	actualMicro := patchResult.ActualMicro
	if actualMicro < 0 {
		return errors.New("结算金额非法")
	}
	hold := HoldFromOrder(order)
	account, err := lockHoldAccount(tx, hold)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	refund := order.ReservedAmountMicrocredits - actualMicro
	if refund < 0 {
		refund = 0
	}
	consumeTemplate := patchResult.Consume
	consumeTemplate.BillingOrderID = order.ID
	if consumeTemplate.UserID == "" {
		consumeTemplate.UserID = order.UserID
	}
	if consumeTemplate.AccountID == "" {
		consumeTemplate.AccountID = order.BillingAccountID
	}
	if consumeTemplate.Type == "" {
		consumeTemplate.Type = billingdto.CreditLedgerConsume
	}
	var refundTemplate *billingdto.CreditLedgerEntry
	if refund > 0 || hold.FromPreferred+hold.FromGeneral > actualMicro {
		tpl := billingdto.CreditLedgerEntry{
			UserID: order.UserID, Type: billingdto.CreditLedgerRefund, Pool: order.Pool,
			Model: order.ModelKey, Scene: order.Scene, Note: "预授权差额退回",
		}
		if patchResult.Refund != nil {
			tpl = *patchResult.Refund
		}
		tpl.BillingOrderID = order.ID
		if tpl.UserID == "" {
			tpl.UserID = order.UserID
		}
		if tpl.AccountID == "" {
			tpl.AccountID = order.BillingAccountID
		}
		if tpl.Type == "" {
			tpl.Type = billingdto.CreditLedgerRefund
		}
		refundTemplate = &tpl
	}
	steps := buildSettlePoolSteps(account, hold, actualMicro, true, consumeTemplate, refundTemplate)
	entries, err := preparePoolLedgerSteps(tx, account, now, steps)
	if err != nil {
		return err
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
	return createPoolLedgerEntries(tx, entries)
}

// SettleBillingAtomic 池子结算 + 更新订单 + 消费/退回账本，同一事务。
func (store *Store) SettleBillingAtomic(orderID string, patch func(*gorm.DB, *billingdto.BillingOrder) (BillingSettlePatch, error)) (*billingdto.BillingOrder, error) {
	db := store.DB()
	var updated *billingdto.BillingOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：算力账户先于账单行锁定（credit_accounts → billing_orders）。
		if err := LockOrderCreditAccountInTx(tx, orderID); err != nil {
			return err
		}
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

// ApplySettlementToLockedOrder 执行由 billing/service 计算好的结算 patch：
// 更新池子与账本、按 CAS 将已锁定订单迁移为 settled，并持久化订单上的计费数量、用量证据与独立成本快照。
func (store *Store) ApplySettlementToLockedOrder(tx *gorm.DB, order *billingdto.BillingOrder, patch BillingSettlePatch) error {
	return applySettlementToLockedOrder(tx, order, patch)
}

// RestoreRefundedOrderWithAmountInTx 管理员对已退款账单显式补扣并结清（按实际扣款池写守恒补扣流水）。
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
		return kernel.BadRequest("团队订单已退款，不能自动恢复扣款")
	}
	account, err := lockHoldAccount(tx, HoldFromOrder(order))
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if strings.TrimSpace(note) == "" {
		note = "管理员恢复已退款账单补扣"
	}
	consumeTemplate := billingdto.CreditLedgerEntry{
		UserID: order.UserID, Type: billingdto.CreditLedgerConsume,
		Pool: order.Pool, Model: order.ModelKey, Scene: order.Scene,
		Note: note, BillingOrderID: order.ID, AccountID: order.BillingAccountID,
	}
	steps := buildChargeAvailableSteps(account, order, actualMicro, consumeTemplate)
	entries, err := preparePoolLedgerSteps(tx, account, now, steps)
	if err != nil {
		return err
	}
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
	return createPoolLedgerEntries(tx, entries)
}

// RefundLockedOrderInTx 在调用方事务内对已锁定账单按原预占池分拆释放并 CAS 迁移到 refunded。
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
	account, err := lockHoldAccount(tx, hold)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	releaseMicro := order.ReservedAmountMicrocredits
	entry.BillingOrderID = order.ID
	if entry.AccountID == "" {
		entry.AccountID = order.BillingAccountID
	}
	entry.Type = billingdto.CreditLedgerRefund
	if entry.UserID == "" {
		entry.UserID = order.UserID
	}
	preferred := NormalizePool(string(hold.Preferred))
	steps := make([]poolLedgerStep, 0, 2)
	if hold.FromPreferred > 0 {
		steps = append(steps, poolLedgerStep{
			Pool: preferred, AvailableDelta: hold.FromPreferred, ReservedDelta: -hold.FromPreferred,
			AmountMicrocredits: hold.FromPreferred, Entry: cloneLedgerTemplate(entry, false),
		})
	}
	if hold.FromGeneral > 0 {
		steps = append(steps, poolLedgerStep{
			Pool: billingdto.CreditPoolGeneral, AvailableDelta: hold.FromGeneral, ReservedDelta: -hold.FromGeneral,
			AmountMicrocredits: hold.FromGeneral, Entry: cloneLedgerTemplate(entry, len(steps) > 0),
		})
	}
	if len(steps) == 0 {
		steps = append(steps, poolLedgerStep{
			Pool: preferred, AmountMicrocredits: 0, Entry: cloneLedgerTemplate(entry, false),
		})
	}
	entries, err := preparePoolLedgerSteps(tx, account, now, steps)
	if err != nil {
		return err
	}
	expectedStatus := order.Status
	order.RefundedAmountMicrocredits = releaseMicro
	order.Note = note
	order.UpdatedAt = now
	if err := TransitionBillingOrderTx(tx, order.ID, expectedStatus, billingdto.BillingStatusRefunded, BillingOrderRefundUpdates(order, note, now)); err != nil {
		return err
	}
	order.Status = billingdto.BillingStatusRefunded
	return createPoolLedgerEntries(tx, entries)
}

// RefundBillingAtomic 释放预留 + 更新订单 + refund 账本，同一事务。
func (store *Store) RefundBillingAtomic(orderID string, note string, entry billingdto.CreditLedgerEntry) (*billingdto.BillingOrder, error) {
	db := store.DB()
	var updated *billingdto.BillingOrder
	err := db.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：算力账户先于账单行锁定（credit_accounts → billing_orders）。
		if err := LockOrderCreditAccountInTx(tx, orderID); err != nil {
			return err
		}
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
