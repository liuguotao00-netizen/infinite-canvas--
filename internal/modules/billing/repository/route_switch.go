package repository

import (
	"errors"
	"strings"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"

	"gorm.io/gorm"
)

// BillingHoldAdjustment 是线路切换后订单预占拆分结果。
type BillingHoldAdjustment struct {
	ReservedAmountMicrocredits int64
	FromPreferredMicro         int64
	FromGeneralMicro           int64
}

// AdjustBillingOrderReserveInTx 在同一事务内按目标预占额调整订单冻结差额：
// 增加差额按首选池优先、通用池补足分池补冻结并分别写 reserve 守恒流水；
// 减少差额先释放通用池再释放首选池并分别写 refund 守恒流水。
func AdjustBillingOrderReserveInTx(tx *gorm.DB, order *billingdto.BillingOrder, newReserved int64, newChannelID, newModelKey, note string) (*BillingHoldAdjustment, error) {
	if tx == nil || order == nil {
		return nil, ErrBillingStateConflict
	}
	if newReserved <= 0 {
		return nil, errors.New("线路切换预占金额非法")
	}
	current := order.ReservedAmountMicrocredits
	if current <= 0 {
		current = order.AmountMicrocredits
	}
	delta := newReserved - current
	adjustment := &BillingHoldAdjustment{
		ReservedAmountMicrocredits: newReserved,
		FromPreferredMicro:         order.FromPreferredMicro,
		FromGeneralMicro:           order.FromGeneralMicro,
	}
	if delta == 0 {
		return adjustment, nil
	}
	hold := HoldFromOrder(order)
	hold.Amount = current
	account, err := lockHoldAccount(tx, hold)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	preferred := NormalizePool(order.Pool)
	scopeModel := strings.TrimSpace(newModelKey)
	if scopeModel == "" {
		scopeModel = order.ModelKey
	}
	note = strings.TrimSpace(note)
	if delta > 0 {
		takePreferred, takeGeneral := planPoolSplit(account, preferred, delta)
		if takeGeneral > 0 && takeGeneral > account.AvailableMicrocredits {
			return nil, insufficientPoolCreditsError(preferred)
		}
		if note == "" {
			note = "备用供应线路价格调整"
		}
		template := billingdto.CreditLedgerEntry{
			UserID: order.UserID, Type: billingdto.CreditLedgerReserve,
			Model: scopeModel, ChannelID: strings.TrimSpace(newChannelID), Scene: order.Scene,
			BillingOrderID: order.ID, AccountID: order.BillingAccountID, Note: note,
		}
		steps := make([]poolLedgerStep, 0, 2)
		if takePreferred > 0 {
			steps = append(steps, poolLedgerStep{
				Pool: preferred, AvailableDelta: -takePreferred, ReservedDelta: takePreferred,
				AmountMicrocredits: -takePreferred, InsufficientPool: preferred, Entry: template,
			})
		}
		if takeGeneral > 0 {
			steps = append(steps, poolLedgerStep{
				Pool: billingdto.CreditPoolGeneral, AvailableDelta: -takeGeneral, ReservedDelta: takeGeneral,
				AmountMicrocredits: -takeGeneral, InsufficientPool: preferred, Entry: template,
			})
		}
		entries, stepErr := preparePoolLedgerSteps(tx, account, now, steps)
		if stepErr != nil {
			return nil, stepErr
		}
		if err := createPoolLedgerEntries(tx, entries); err != nil {
			return nil, err
		}
		adjustment.FromPreferredMicro += takePreferred
		adjustment.FromGeneralMicro += takeGeneral
		return adjustment, nil
	}
	release := -delta
	releaseGeneral := min(release, order.FromGeneralMicro)
	releasePreferred := release - releaseGeneral
	if releasePreferred > order.FromPreferredMicro {
		return nil, errors.New("线路切换释放预占超过原冻结拆分")
	}
	if note == "" {
		note = "备用供应线路预占差额释放"
	}
	template := billingdto.CreditLedgerEntry{
		UserID: order.UserID, Type: billingdto.CreditLedgerRefund,
		Model: scopeModel, ChannelID: strings.TrimSpace(newChannelID), Scene: order.Scene,
		BillingOrderID: order.ID, AccountID: order.BillingAccountID, Note: note,
	}
	steps := make([]poolLedgerStep, 0, 2)
	if releaseGeneral > 0 {
		steps = append(steps, poolLedgerStep{
			Pool: billingdto.CreditPoolGeneral, AvailableDelta: releaseGeneral, ReservedDelta: -releaseGeneral,
			AmountMicrocredits: releaseGeneral, Entry: template,
		})
	}
	if releasePreferred > 0 {
		steps = append(steps, poolLedgerStep{
			Pool: preferred, AvailableDelta: releasePreferred, ReservedDelta: -releasePreferred,
			AmountMicrocredits: releasePreferred, Entry: template,
		})
	}
	entries, stepErr := preparePoolLedgerSteps(tx, account, now, steps)
	if stepErr != nil {
		return nil, stepErr
	}
	if err := createPoolLedgerEntries(tx, entries); err != nil {
		return nil, err
	}
	adjustment.FromGeneralMicro -= releaseGeneral
	adjustment.FromPreferredMicro -= releasePreferred
	return adjustment, nil
}
