package repository

import (
	"encoding/json"
	"errors"
	billingdto "mfncanvas/internal/modules/billing/dto"
	"mfncanvas/internal/shared/billingrules"
	pricevalue "mfncanvas/internal/shared/pricing"
	"strings"

	"gorm.io/gorm"
)

// SettleBillingOrder 按账单 ID 结算；用量须已写入订单或由 taskId 解析秒数。
func (store *Store) SettleBillingOrder(read EvidenceReader, id, providerRequestID string) error {
	return store.settleBillingOrder(read, id, providerRequestID, 0)
}

// SettleBillingOrderWithAudioDuration 音频按实测毫秒结算。
func (store *Store) SettleBillingOrderWithAudioDuration(read EvidenceReader, id, providerRequestID string, durationMs int64) error {
	if durationMs <= 0 {
		return errors.New("音频实际时长不可用，无法按秒结算")
	}
	return store.settleBillingOrder(read, id, providerRequestID, durationMs)
}

func (store *Store) settleBillingOrder(read EvidenceReader, id, providerRequestID string, audioDurationMs int64) error {
	_, err := store.SettleBillingAtomic(strings.TrimSpace(id), func(tx *gorm.DB, order *billingdto.BillingOrder) (BillingSettlePatch, error) {
		if providerRequestID != "" {
			order.ProviderRequestID = providerRequestID
		}
		if audioDurationMs > 0 && order.BillingMode == billingdto.BillingModePerSecond && order.Capability == "audio" {
			order.Quantity = (audioDurationMs + 999) / 1000
		}
		evidence, readErr := read(tx, order)
		if readErr != nil {
			return BillingSettlePatch{}, readErr
		}
		amount, note, uncertain, err := store.computeBillingSettleAmount(order, evidence)
		if uncertain || err != nil {
			return BillingSettlePatch{}, err
		}
		if amount <= 0 {
			return BillingSettlePatch{}, errors.New("结算金额非法")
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
		return BillingSettlePatch{ActualMicro: amount, Consume: entry}, nil
	})
	return err
}

func (store *Store) computeBillingSettleAmount(order *billingdto.BillingOrder, evidence SettlementEvidence) (amount int64, note string, markUncertain bool, err error) {
	switch order.BillingMode {
	case billingdto.BillingModeImageUsage:
		if order.ImageUsageJSON == "" || order.ImagePricingJSON == "" {
			return 0, "", false, errors.New("缺少图片用量或定价快照")
		}
		var usage billingdto.ImageBillingUsage
		if json.Unmarshal([]byte(order.ImageUsageJSON), &usage) != nil {
			return 0, "", false, errors.New("图片用量快照无效")
		}
		if order.ImageMaxOutputImages > 0 && int64(len(usage.Outputs)) > order.ImageMaxOutputImages {
			return 0, "", true, errors.New("图片输出数量超过预授权上限，待核对")
		}
		var pricing pricevalue.ImagePricing
		if json.Unmarshal([]byte(order.ImagePricingJSON), &pricing) != nil {
			return 0, "", false, errors.New("图片定价快照无效")
		}
		computed, err := billingrules.Amount(BillingImagePricingProjection(&pricing), BillingImageUsageProjection(&usage), order.MultiplierBasisPoints)
		if err != nil {
			return 0, "", false, err
		}
		if computed > order.ReservedAmountMicrocredits {
			return 0, "", true, errors.New("图片实际费用超过预授权，待核对")
		}
		order.Quantity = int64(len(usage.Outputs))
		return computed, "图片按实际输入张数及逐张输出像素结算", false, nil
	case billingdto.BillingModePerSecond:
		seconds := order.Quantity
		if seconds <= 0 || order.Capability != "audio" {
			seconds = evidence.VideoSeconds
			if seconds <= 0 {
				return 0, "", false, errors.New("缺少视频秒数")
			}
		}
		computed, err := billingrules.CreditAmount(order.UnitPriceMicrocredits, seconds, order.MultiplierBasisPoints)
		if err != nil {
			return 0, "", false, err
		}
		order.Quantity = seconds
		return computed, "账单结算 " + order.ModelKey, false, nil
	case billingdto.BillingModeToken:
		return store.settleTokenBillingAmount(order, evidence.Usage)
	default:
		return order.ReservedAmountMicrocredits, "账单结算 " + order.ModelKey, false, nil
	}
}

func (store *Store) settleTokenBillingAmount(order *billingdto.BillingOrder, fallback BillingTokenUsage) (int64, string, bool, error) {
	usage, source, usageErr := store.tokenSettlementUsage(order, fallback)
	if usageErr != nil {
		return 0, "", false, usageErr
	}
	order.InputTokens = usage.InputTokens
	order.OutputTokens = usage.OutputTokens
	order.CachedTokens = usage.CachedTokens
	order.CacheWriteTokens = usage.CacheWriteTokens
	order.UsageAvailable = usage.Available
	order.UsageSource = source
	amount, rule, err := tokenUsageAmount(order, usage)
	if err != nil {
		return 0, "", false, err
	}
	uncapped := amount
	if order.ChargeLimitMicrocredits > 0 && amount > order.ChargeLimitMicrocredits {
		amount = order.ChargeLimitMicrocredits
	}
	order.UncappedAmountMicrocredits = uncapped
	order.TokenPriceRule = rule
	note := tokenConsumeNote(order, rule, source)
	if amount > order.ReservedAmountMicrocredits && source == billingrules.UsageSourceProvider {
		if uncapped > order.ChargeLimitMicrocredits {
			note = "Token 实际用量超过授权报价，已按本轮硬上限结算；" + note
		} else {
			note = "Token 实际用量超过预授权，已补扣差额；" + note
		}
	}
	return amount, note, false, nil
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

// RestoreRefundedBillingOrder 已退款账单按实测补扣。
func (store *Store) RestoreRefundedBillingOrder(read EvidenceReader, id, providerRequestID string) error {
	_, err := store.RestoreRefundedBillingAtomic(id, providerRequestID, func(tx *gorm.DB, order *billingdto.BillingOrder) (BillingSettlePatch, error) {
		evidence, readErr := read(tx, order)
		if readErr != nil {
			return BillingSettlePatch{}, readErr
		}
		amount, note, uncertain, settleErr := store.computeBillingSettleAmount(order, evidence)
		if uncertain || settleErr != nil {
			return BillingSettlePatch{}, settleErr
		}
		entry := billingdto.CreditLedgerEntry{
			UserID: order.UserID, Type: billingdto.CreditLedgerConsume,
			AmountMicrocredits: -amount, Pool: order.Pool, Model: order.ModelKey, Scene: order.Scene, Note: note,
		}
		if entry.Note == "" {
			entry.Note = "账单恢复扣款 " + order.ModelKey
		}
		return BillingSettlePatch{ActualMicro: amount, Consume: entry}, nil
	})
	return err
}
