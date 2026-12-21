package service

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
)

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
		settleEvidence := billingrepository.SettlementEvidence{VideoSeconds: evidence.VideoSeconds}
		if order.BillingMode == billingdto.BillingModeToken {
			settleEvidence.Usage = taskOutcomeTokenUsage(order, evidence.TokenUsage)
		}
		businessFailure, settleErr := store.SettleLockedOrderWithEvidence(tx, order, settleEvidence, evidence.AudioDurationMs, providerRequestID)
		if businessFailure {
			reason := "生成成功但积分结算失败：" + firstNonBlankText(errorText(settleErr), "结算证据不完整")
			if err := markLockedOrderUncertain(tx, order, reason); err != nil {
				return err
			}
			s.recordBillingTransition(previousStatus, billingdto.BillingStatusUncertain)
			return nil
		}
		if settleErr != nil {
			return settleErr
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

func taskOutcomeTokenUsage(order *billingdto.BillingOrder, evidence *billingdto.SettlementTokenUsage) billingrepository.BillingTokenUsage {
	if evidence != nil && evidence.Available {
		return billingrepository.BillingTokenUsage{
			InputTokens: evidence.InputTokens, OutputTokens: evidence.OutputTokens,
			CachedTokens: evidence.CachedTokens, CacheWriteTokens: evidence.CacheWriteTokens,
			Available: true,
		}
	}
	// 兼容已在同一事务前固化用量（如工作流预写）；若证据明确标记不可用则不再回退，交由 uncertain。
	if evidence == nil && order.UsageAvailable && (order.Capability != "video" || order.OutputTokens > 0) {
		return billingrepository.BillingTokenUsage{
			InputTokens: order.InputTokens, OutputTokens: order.OutputTokens,
			CachedTokens: order.CachedTokens, CacheWriteTokens: order.CacheWriteTokens,
			Available: true,
		}
	}
	return billingrepository.BillingTokenUsage{}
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
