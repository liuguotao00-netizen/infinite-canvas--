package service

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
)

// LockPersonalCreditAccountInTx 在事务内按用户锁定/创建个人算力账户，
// 供支付履约等跨模块联合写入在锁定订单前预锁算力账户（保持统一锁序）。
func LockPersonalCreditAccountInTx(tx *gorm.DB, userID string) error {
	_, err := billingrepository.LockCreditAccountInTx(tx, userID)
	return err
}

// LockTaskSettlementAccountInTx 供任务终态联合事务在写任务行前预锁账单归属的算力账户，
// 保证联合事务内算力账户锁先于任务/账单/订单锁，避免与建单预占/退款的归账顺序反转。
func LockTaskSettlementAccountInTx(tx *gorm.DB, orderID string) error {
	return billingrepository.LockOrderCreditAccountInTx(tx, orderID)
}

// FinalizeTaskOutcomeInTx 是任务终态与账单终态同事务收敛的唯一入口：
//   - succeeded：证据完整则结算；业务原因（证据缺失/金额非法/超过预授权）不返回错误，
//     而是在同一事务内把账单置为 uncertain + error_text；数据库/状态冲突错误返回 error 让事务回滚重试。
//   - failed/cancelled：确认未提交上游且无交付/恢复/结果保存失败才退款，否则置 uncertain。
//   - 已处于终态（settled/refunded/uncertain）的账单幂等跳过，不自动补扣/重复退款/自动重试 uncertain。
func (s SettlementSources) FinalizeTaskOutcomeInTx(tx *gorm.DB, orderID string, outcome billingdto.TaskSettlementOutcome) error {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" {
		return nil
	}
	// 算力账户锁必须先于账单锁获取（结算/退款会在已锁账单后更新账户）。
	if err := billingrepository.LockOrderCreditAccountInTx(tx, orderID); err != nil {
		return err
	}
	store := billingrepository.NewStore(tx)
	order, err := billingrepository.LockBillingOrder(tx, orderID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	switch order.Status {
	case billingdto.BillingStatusSettled, billingdto.BillingStatusRefunded, billingdto.BillingStatusUncertain:
		return nil
	}
	status := strings.ToLower(strings.TrimSpace(outcome.Status))
	evidence := outcome.Evidence
	providerRequestID := firstNonBlankText(outcome.ProviderRequestID, evidence.ProviderRequestID, order.ProviderRequestID)
	previousStatus := order.Status
	switch status {
	case billingdto.TaskOutcomeSucceeded:
		if outcome.Review || evidence.ResultPersistenceFailed {
			reason := firstNonBlankText(outcome.Reason, "任务完成但结果保存失败，费用待人工核对")
			if err := markLockedOrderUncertain(tx, order, reason); err != nil {
				return err
			}
			s.recordBillingTransition(previousStatus, billingdto.BillingStatusUncertain)
			return nil
		}
		if !evidence.Delivered {
			reason := firstNonBlankText(outcome.Reason, "任务尚未完成结果交付，费用待人工核对")
			if err := markLockedOrderUncertain(tx, order, reason); err != nil {
				return err
			}
			s.recordBillingTransition(previousStatus, billingdto.BillingStatusUncertain)
			return nil
		}
		if order.BillingMode == billingdto.BillingModeImageUsage && strings.TrimSpace(order.ImageUsageJSON) == "" {
			if evidence.ImageUsage == nil {
				reason := "生成成功但积分结算失败：缺少图片实际用量证据"
				if err := markLockedOrderUncertain(tx, order, reason); err != nil {
					return err
				}
				s.recordBillingTransition(previousStatus, billingdto.BillingStatusUncertain)
				return nil
			}
			if err := store.RecordImageBillingUsageInTx(tx, order.ID, evidence.ImageUsage); err != nil {
				reason := "生成成功但积分结算失败：图片实际用量证据无效：" + err.Error()
				if markErr := markLockedOrderUncertain(tx, order, reason); markErr != nil {
					return markErr
				}
				s.recordBillingTransition(previousStatus, billingdto.BillingStatusUncertain)
				return nil
			}
			reloaded, loadErr := billingrepository.GetBillingOrderInTx(tx, order.ID)
			if loadErr != nil {
				return loadErr
			}
			if reloaded != nil {
				*order = *reloaded
			}
		}
		if providerRequestID != "" {
			order.ProviderRequestID = providerRequestID
		}
		settlePatch, businessFailure, settleErr := settlementEvidenceForOrder(order, evidence, evidence.AudioDurationMs)
		if businessFailure || settleErr != nil {
			reason := "生成成功但积分结算失败：" + firstNonBlankText(errorText(settleErr), "结算证据不完整")
			if err := markLockedOrderUncertain(tx, order, reason); err != nil {
				return err
			}
			s.recordBillingTransition(previousStatus, billingdto.BillingStatusUncertain)
			return nil
		}
		if err := store.ApplySettlementToLockedOrder(tx, order, settlePatch); err != nil {
			return err
		}
		s.recordBillingTransition(previousStatus, billingdto.BillingStatusSettled)
		return nil
	case billingdto.TaskOutcomeFailed, billingdto.TaskOutcomeCancelled:
		if taskOutcomeRequiresReview(outcome, evidence) {
			reason := firstNonBlankText(outcome.Reason, "任务未完成且上游费用状态不明确，费用待人工核对")
			if err := markLockedOrderUncertain(tx, order, reason); err != nil {
				return err
			}
			s.recordBillingTransition(previousStatus, billingdto.BillingStatusUncertain)
			return nil
		}
		note := firstNonBlankText(outcome.Reason, "任务失败退款")
		entry := billingdto.CreditLedgerEntry{
			UserID: order.UserID, Pool: order.Pool, Model: order.ModelKey, Scene: order.Scene,
			Type: billingdto.CreditLedgerRefund, Note: note,
		}
		if err := store.RefundLockedOrderInTx(tx, order, note, entry); err != nil {
			return err
		}
		s.recordBillingTransition(previousStatus, billingdto.BillingStatusRefunded)
		return nil
	default:
		return errors.New("未知任务终态: " + outcome.Status)
	}
}

// taskOutcomeRequiresReview 判断失败/取消是否必须转人工核对：
// 存在上游成功/交付/恢复/结果保存失败证据或状态不明确时必须待核对；已确认上游失败可安全退款。
func taskOutcomeRequiresReview(outcome billingdto.TaskSettlementOutcome, evidence billingdto.SettlementEvidence) bool {
	if outcome.Review || evidence.ResultPersistenceFailed || evidence.UpstreamSucceeded || evidence.MediaRecovery || evidence.Delivered {
		return true
	}
	if evidence.UpstreamFailed {
		return false
	}
	if evidence.ProviderSubmitted {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(evidence.SubmissionOutcome)) {
	case billingdto.SubmissionOutcomeAccepted, billingdto.SubmissionOutcomeUnknown:
		return true
	}
	return false
}

func markLockedOrderUncertain(tx *gorm.DB, order *billingdto.BillingOrder, reason string) error {
	if order == nil {
		return billingrepository.ErrBillingStateConflict
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "结算待核对"
	}
	now := time.Now().UTC().Format(time.RFC3339)
	updates := map[string]any{
		"error_text": reason,
		"note":       reason,
		"updated_at": now,
	}
	// 同步持久化已计算出的超限未截断金额与真实用量快照，避免转 uncertain 后丢失核对依据。
	if order.UncappedAmountMicrocredits > 0 {
		updates["uncapped_amount_microcredits"] = order.UncappedAmountMicrocredits
	}
	if order.Quantity > 0 {
		updates["quantity"] = order.Quantity
	}
	if order.UsageAvailable {
		updates["input_tokens"] = order.InputTokens
		updates["output_tokens"] = order.OutputTokens
		updates["cached_tokens"] = order.CachedTokens
		updates["cache_write_tokens"] = order.CacheWriteTokens
		updates["token_price_rule"] = order.TokenPriceRule
		updates["usage_source"] = order.UsageSource
		updates["usage_available"] = order.UsageAvailable
	}
	if strings.TrimSpace(order.ProviderRequestID) != "" {
		updates["provider_request_id"] = strings.TrimSpace(order.ProviderRequestID)
	}
	if err := billingrepository.TransitionBillingOrderTx(tx, order.ID, order.Status, billingdto.BillingStatusUncertain, updates); err != nil {
		return err
	}
	order.Status = billingdto.BillingStatusUncertain
	order.ErrorText = reason
	order.Note = reason
	order.UpdatedAt = now
	return nil
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func firstNonBlankText(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
