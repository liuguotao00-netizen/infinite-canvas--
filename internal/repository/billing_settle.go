package repository

import (
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/imagebilling"
	"mfncanvas/internal/model"

	"gorm.io/gorm"
)

// BillingOrder 读取账单（影策 repository 入口）。
func BillingOrder(id string) (*model.BillingOrder, error) {
	order, err := GetBillingOrder(strings.TrimSpace(id))
	if err != nil {
		return nil, err
	}
	if order == nil {
		return nil, gorm.ErrRecordNotFound
	}
	return order, nil
}

// SettleBillingOrder 按账单 ID 结算；用量须已写入订单或由 taskId 解析秒数。
func SettleBillingOrder(id, providerRequestID string) error {
	return settleBillingOrder(id, providerRequestID, 0)
}

// SettleBillingOrderWithAudioDuration 音频按实测毫秒结算。
func SettleBillingOrderWithAudioDuration(id, providerRequestID string, durationMs int64) error {
	if durationMs <= 0 {
		return errors.New("音频实际时长不可用，无法按秒结算")
	}
	return settleBillingOrder(id, providerRequestID, durationMs)
}

func settleBillingOrder(id, providerRequestID string, audioDurationMs int64) error {
	_, err := SettleBillingAtomic(strings.TrimSpace(id), func(order *model.BillingOrder) (BillingSettlePatch, error) {
		if providerRequestID != "" {
			order.ProviderRequestID = providerRequestID
		}
		if audioDurationMs > 0 && order.BillingMode == model.BillingModePerSecond && order.Capability == "audio" {
			order.Quantity = (audioDurationMs + 999) / 1000
		}
		amount, note, uncertain, err := computeBillingSettleAmount(order)
		if uncertain || err != nil {
			return BillingSettlePatch{}, err
		}
		if amount <= 0 {
			return BillingSettlePatch{}, errors.New("结算金额非法")
		}
		order.CostQuantity = order.Quantity
		entry := model.CreditLedgerEntry{
			UserID: order.UserID, Type: model.CreditLedgerConsume,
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

func computeBillingSettleAmount(order *model.BillingOrder) (amount int64, note string, markUncertain bool, err error) {
	switch order.BillingMode {
	case model.BillingModeImageUsage:
		if order.ImageUsageJSON == "" || order.ImagePricingJSON == "" {
			return 0, "", false, errors.New("缺少图片用量或定价快照")
		}
		var usage model.ImageBillingUsage
		if json.Unmarshal([]byte(order.ImageUsageJSON), &usage) != nil {
			return 0, "", false, errors.New("图片用量快照无效")
		}
		if order.ImageMaxOutputImages > 0 && int64(len(usage.Outputs)) > order.ImageMaxOutputImages {
			return 0, "", true, errors.New("图片输出数量超过预授权上限，待核对")
		}
		var pricing model.ImagePricing
		if json.Unmarshal([]byte(order.ImagePricingJSON), &pricing) != nil {
			return 0, "", false, errors.New("图片定价快照无效")
		}
		computed, err := imagebilling.Amount(&pricing, &usage, order.MultiplierBasisPoints)
		if err != nil {
			return 0, "", false, err
		}
		if computed > order.ReservedAmountMicrocredits {
			return 0, "", true, errors.New("图片实际费用超过预授权，待核对")
		}
		order.Quantity = int64(len(usage.Outputs))
		return computed, "图片按实际输入张数及逐张输出像素结算", false, nil
	case model.BillingModePerSecond:
		seconds := order.Quantity
		if seconds <= 0 || order.Capability != "audio" {
			var secErr error
			seconds, secErr = videoSecondsForBillingOrder(order)
			if secErr != nil {
				return 0, "", false, secErr
			}
		}
		computed, err := billingCreditAmount(order.UnitPriceMicrocredits, seconds, order.MultiplierBasisPoints)
		if err != nil {
			return 0, "", false, err
		}
		order.Quantity = seconds
		return computed, "账单结算 " + order.ModelKey, false, nil
	case model.BillingModeToken:
		return settleTokenBillingAmount(order)
	default:
		return order.ReservedAmountMicrocredits, "账单结算 " + order.ModelKey, false, nil
	}
}

func videoSecondsForBillingOrder(order *model.BillingOrder) (int64, error) {
	taskID := strings.TrimSpace(order.TaskID)
	if taskID == "" {
		return 0, errors.New("账单缺少 taskId")
	}
	return videoSecondsForTaskID(taskID)
}

func settleTokenBillingAmount(order *model.BillingOrder) (int64, string, bool, error) {
	usage, source, usageErr := tokenSettlementUsage(order)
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
	if amount > order.ReservedAmountMicrocredits && source == billingUsageSourceProvider {
		if uncapped > order.ChargeLimitMicrocredits {
			note = "Token 实际用量超过授权报价，已按本轮硬上限结算；" + note
		} else {
			note = "Token 实际用量超过预授权，已补扣差额；" + note
		}
	}
	return amount, note, false, nil
}

// RefundBillingOrder 释放预授权并退款入账本。
func RefundBillingOrder(id, errorText string) error {
	order, err := GetBillingOrder(id)
	if err != nil {
		return err
	}
	entry := model.CreditLedgerEntry{Type: model.CreditLedgerRefund, Note: errorText}
	if order != nil {
		entry.UserID = order.UserID
		entry.Pool = order.Pool
		entry.Model = order.ModelKey
		entry.Scene = order.Scene
	}
	_, err = RefundBillingAtomic(id, errorText, entry)
	return err
}

// RestoreRefundedBillingOrder 已退款账单按实测补扣。
func RestoreRefundedBillingOrder(id, providerRequestID string) error {
	_, err := RestoreRefundedBillingAtomic(id, providerRequestID, func(order *model.BillingOrder) (BillingSettlePatch, error) {
		amount, note, uncertain, settleErr := computeBillingSettleAmount(order)
		if uncertain || settleErr != nil {
			return BillingSettlePatch{}, settleErr
		}
		entry := model.CreditLedgerEntry{
			UserID: order.UserID, Type: model.CreditLedgerConsume,
			AmountMicrocredits: -amount, Pool: order.Pool, Model: order.ModelKey, Scene: order.Scene, Note: note,
		}
		if entry.Note == "" {
			entry.Note = "账单恢复扣款 " + order.ModelKey
		}
		return BillingSettlePatch{ActualMicro: amount, Consume: entry}, nil
	})
	return err
}