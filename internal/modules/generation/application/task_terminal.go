package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

const (
	billingStatusSettled   = "settled"
	billingStatusRefunded  = "refunded"
	billingStatusUncertain = "uncertain"
)

func (svc Service) getBillingOrder(store *gorm.DB, orderID string) (*generationdto.BillingOrderView, error) {
	orderID = strings.TrimSpace(orderID)
	if orderID == "" || svc.deps.Billing.GetBillingOrder == nil {
		return nil, nil
	}
	return svc.deps.Billing.GetBillingOrder(store, orderID)
}

func (svc Service) billingFailureRequiresReview(store *gorm.DB, orderID, dispatchState string, cause error) bool {
	if strings.TrimSpace(orderID) == "" {
		return false
	}
	if svc.deps.Billing.BillingFailureRequiresReview != nil {
		return svc.deps.Billing.BillingFailureRequiresReview(store, orderID, dispatchState, cause)
	}
	order, orderErr := svc.getBillingOrder(store, orderID)
	if orderErr != nil {
		return true
	}
	if order != nil && order.Status == billingStatusUncertain {
		return true
	}
	state := strings.TrimSpace(dispatchState)
	switch state {
	case taskstate.DispatchSending, taskstate.DispatchUnknown, taskstate.DispatchAccepted:
		return true
	case taskstate.DispatchPending:
		if errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
			return true
		}
		var netErr net.Error
		if errors.As(cause, &netErr) && netErr.Timeout() {
			return true
		}
		var upstreamErr taskstate.UpstreamHTTPStatusError
		if errors.As(cause, &upstreamErr) && upstreamErr != nil && !taskstate.IsDefinitiveRejectionStatus(upstreamErr.UpstreamHTTPStatus()) {
			return true
		}
		if svc.deps.Logs.DocumentLooksSuccessful != nil {
			success, logErr := svc.deps.Logs.DocumentLooksSuccessful(store, orderID)
			return logErr != nil || success
		}
		return false
	default:
		if billingsvc.BillingFailureUncertain(cause) {
			return true
		}
		if svc.deps.Logs.DocumentLooksSuccessful != nil {
			success, logErr := svc.deps.Logs.DocumentLooksSuccessful(store, orderID)
			return logErr != nil || success
		}
		return false
	}
}

func isConfirmedPendingUnsubmitted(task *generationdto.Task, cause error) bool {
	if task == nil || strings.TrimSpace(task.ProviderRequestID) != "" {
		return false
	}
	if strings.TrimSpace(task.ProviderDispatchState) != generationdto.ProviderDispatchPending {
		return false
	}
	if errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
		return false
	}
	var netErr net.Error
	if errors.As(cause, &netErr) && netErr.Timeout() {
		return false
	}
	var upstreamErr taskstate.UpstreamHTTPStatusError
	if errors.As(cause, &upstreamErr) && upstreamErr != nil && !taskstate.IsDefinitiveRejectionStatus(upstreamErr.UpstreamHTTPStatus()) {
		return false
	}
	return true
}

func (svc Service) billingFailureRequiresReviewForTask(store *gorm.DB, task *generationdto.Task, orderID string, cause error) bool {
	dispatchState := ""
	if task != nil {
		if strings.TrimSpace(task.ProviderRequestID) != "" {
			dispatchState = taskstate.DispatchAccepted
		} else {
			dispatchState = strings.TrimSpace(task.ProviderDispatchState)
		}
	}
	return svc.billingFailureRequiresReview(store, orderID, dispatchState, cause)
}

// billingSubmissionOutcome 判断失败/取消时上游提交状态：有上游 ID/accepted 为 accepted；
// sending/unknown 或超时/网络等未知为 unknown（必须待核对，绝不静默退款）；
// 本地校验/准备阶段显式失败或明确未受理（回退至 pending）为 not_submitted（允许自动退款/切线）。
func billingSubmissionOutcome(task *generationdto.Task, channelSlotFailedBeforeRequest bool, providerSucceeded bool, cause error) string {
	if providerSucceeded {
		return billingdto.SubmissionOutcomeAccepted
	}
	var dispatch string
	if task != nil {
		dispatch = strings.TrimSpace(task.ProviderRequestID)
		if dispatch != "" || strings.TrimSpace(task.ProviderDispatchState) == generationdto.ProviderDispatchAccepted {
			return billingdto.SubmissionOutcomeAccepted
		}
		dispatch = strings.TrimSpace(task.ProviderDispatchState)
	}
	if channelSlotFailedBeforeRequest {
		return billingdto.SubmissionOutcomeNotSubmitted
	}
	if dispatch == generationdto.ProviderDispatchSending || dispatch == generationdto.ProviderDispatchUnknown {
		return billingdto.SubmissionOutcomeUnknown
	}
	if isConfirmedPendingUnsubmitted(task, cause) {
		return billingdto.SubmissionOutcomeNotSubmitted
	}
	if billingsvc.BillingFailureUncertain(cause) {
		return billingdto.SubmissionOutcomeUnknown
	}
	return billingdto.SubmissionOutcomeNotSubmitted
}

// handleExecutionFailure 处理执行失败/取消的统一终态：记录诊断与日志、任务终态与账单终态同事务收敛。
func (svc Service) handleExecutionFailure(store *gorm.DB, task *generationdto.Task, cause error, providerSucceeded, channelSlotFailedBeforeRequest bool) error {
	if task == nil {
		return cause
	}
	if errors.Is(cause, context.Canceled) {
		latest, latestErr := generationrepository.NewStore(store).GetTask(task.ID)
		if latestErr == nil && latest != nil && latest.Status == taskstate.TaskStatusCancelled {
			return generationsvc.HandleAlreadyCancelled(*latest)
		}
		task.Status = taskstate.TaskStatusCancelled
		task.Stage = "已取消"
		task.Error = "任务已取消"
		now := time.Now()
		task.CancellationSource, task.CancellationRequestedAt = taskstate.TaskCancellationUserRequest, &now
		generationsvc.RecordTaskDiagnostic(task, "cancellation", "task_cancelled", billingSubmissionOutcome(task, channelSlotFailedBeforeRequest, false, cause), "reconcile_cancellation", cause)
		evidence := svc.baseSettlementEvidence(store, task)
		evidence.SubmissionOutcome = billingSubmissionOutcome(task, channelSlotFailedBeforeRequest, false, cause)
		evidence.ProviderSubmitted = strings.TrimSpace(task.ProviderRequestID) != ""
		evidence.ResultPersistenceFailed = false
		task.SettlementEvidenceJSON = billingdto.EncodeSettlementEvidence(evidence)
		txErr := store.Transaction(func(tx *gorm.DB) error {
			if lockErr := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); lockErr != nil {
				return lockErr
			}
			if terminalErr := generationsvc.MarkTerminalState(tx, task); terminalErr != nil {
				return terminalErr
			}
			reason := "任务取消时上游费用状态不明确"
			if channelSlotFailedBeforeRequest {
				reason = "等待渠道槽位期间取消，上游请求未发出"
			}
			return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
				Status: billingdto.TaskOutcomeCancelled, Reason: reason, Review: !channelSlotFailedBeforeRequest,
				ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
			})
		})
		if txErr != nil {
			return txErr
		}
		svc.afterTaskTerminalCommit(task.ID, task.Type, taskstate.TaskStatusRunning, taskstate.TaskStatusCancelled)
		return nil
	}

	task.Status = taskstate.TaskStatusFailed
	task.Stage = "失败"
	if svc.deps.Logs.EnsureFailedAttemptLogged != nil {
		logCtx, cancelLog := kernel.BoundedContext(10 * time.Second)
		svc.deps.Logs.EnsureFailedAttemptLogged(store, logCtx, svc.logTaskSnapshot(task), cause)
		cancelLog()
	}
	if strings.TrimSpace(task.Error) == "" && cause != nil {
		task.Error = cause.Error()
	}
	outcome := billingSubmissionOutcome(task, channelSlotFailedBeforeRequest, providerSucceeded, cause)
	generationsvc.RecordTaskDiagnostic(task, "execution", "provider_execution_failed", outcome, retryClassForOutcome(outcome), cause)
	evidence := svc.baseSettlementEvidence(store, task)
	evidence.SubmissionOutcome = outcome
	evidence.UpstreamSucceeded = providerSucceeded
	evidence.ProviderSubmitted = strings.TrimSpace(task.ProviderRequestID) != ""
	// sending / unknown / accepted 状态严禁被 UpstreamFailed=true 覆盖走静默退款。
	requiresReview := providerSucceeded || outcome == billingdto.SubmissionOutcomeAccepted || outcome == billingdto.SubmissionOutcomeUnknown
	txErr := store.Transaction(func(tx *gorm.DB) error {
		if lockErr := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); lockErr != nil {
			return lockErr
		}
		if !requiresReview && !channelSlotFailedBeforeRequest {
			requiresReview = svc.billingFailureRequiresReviewForTask(tx, task, task.BillingOrderID, cause)
		}
		if !requiresReview && outcome == billingdto.SubmissionOutcomeNotSubmitted {
			evidence.UpstreamFailed = true
		}
		// 证据全部定齐后再落库，避免 MarkTerminalState 持久化不完整的旧快照。
		task.SettlementEvidenceJSON = billingdto.EncodeSettlementEvidence(evidence)
		if terminalErr := generationsvc.MarkTerminalState(tx, task); terminalErr != nil {
			return terminalErr
		}
		return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeFailed, Reason: kernel.FirstNonBlankRaw(task.Error, causeText(cause), "任务失败"),
			Review: requiresReview, ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
		})
	})
	if txErr != nil {
		return errors.Join(cause, txErr)
	}
	svc.afterTaskTerminalCommit(task.ID, task.Type, taskstate.TaskStatusRunning, taskstate.TaskStatusFailed)
	return cause
}

func retryClassForOutcome(outcome string) string {
	if outcome == billingdto.SubmissionOutcomeUnknown {
		return "reconcile_submission"
	}
	return "new_generation_authorization"
}

func causeText(cause error) string {
	if cause == nil {
		return ""
	}
	return cause.Error()
}

func (svc Service) handleCancelledResult(store *gorm.DB, task generationdto.Task) error {
	task.Status = taskstate.TaskStatusCancelled
	evidence := svc.baseSettlementEvidence(store, &task)
	evidence.SubmissionOutcome = billingdto.SubmissionOutcomeAccepted
	evidence.ProviderSubmitted = strings.TrimSpace(task.ProviderRequestID) != ""
	evidence.UpstreamSucceeded = true
	evidence.Summary = "上游已返回结果，但任务被取消"
	err := store.Transaction(func(tx *gorm.DB) error {
		if lockErr := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); lockErr != nil {
			return lockErr
		}
		// 证据先持久化，保证 billing-reconcile 与人工核对可重放；账单置待核对，不自动结算也不退款。
		if err := generationrepository.UpdateTaskSettlementEvidenceInTx(tx, task.ID, billingdto.EncodeSettlementEvidence(evidence)); err != nil {
			return err
		}
		return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeCancelled, Reason: "上游已返回结果，但任务被取消",
			Review: true, ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
		})
	})
	if err != nil {
		return fmt.Errorf("丢弃已生成结果后的计费收尾失败：%w", err)
	}
	svc.afterTaskTerminalCommit(task.ID, task.Type, taskstate.TaskStatusSucceeded, taskstate.TaskStatusCancelled)
	return nil
}

// markPreparationFailure 处理任务准备阶段失败：显式未提交时退款，状态不明确时转待核对。
func (svc Service) markPreparationFailure(store *gorm.DB, task *generationdto.Task, stage string, cause error, billingUncertain bool, refundReason string) error {
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return cause
	}
	if svc.deps.Logs.EnsureFailedAttemptLogged != nil {
		logCtx, cancelLog := kernel.BoundedContext(10 * time.Second)
		svc.deps.Logs.EnsureFailedAttemptLogged(store, logCtx, svc.logTaskSnapshot(task), cause)
		cancelLog()
	}
	task.Status = taskstate.TaskStatusFailed
	task.Stage = stage
	if cause != nil {
		task.Error = cause.Error()
	}
	outcome, retryClass := billingdto.SubmissionOutcomeNotSubmitted, "correct_input"
	if billingUncertain {
		outcome, retryClass = billingdto.SubmissionOutcomeUnknown, "reconcile_submission"
	}
	generationsvc.RecordTaskDiagnostic(task, "preparation", "preparation_failed", outcome, retryClass, cause)
	evidence := svc.baseSettlementEvidence(store, task)
	evidence.SubmissionOutcome = outcome
	task.SettlementEvidenceJSON = billingdto.EncodeSettlementEvidence(evidence)
	reason := kernel.FirstNonBlankRaw(storagesvc.TruncateRunes(refundReason, 400), task.Error, "任务准备失败")
	if task.BillingOrderID != "" {
		if err := store.Transaction(func(tx *gorm.DB) error {
			if lockErr := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); lockErr != nil {
				return lockErr
			}
			if terminalErr := generationsvc.MarkTerminalState(tx, task); terminalErr != nil {
				return terminalErr
			}
			return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
				Status: billingdto.TaskOutcomeFailed, Reason: reason, Review: billingUncertain,
				ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
			})
		}); err != nil {
			return errors.Join(cause, err)
		}
		svc.afterTaskTerminalCommit(task.ID, task.Type, taskstate.TaskStatusRunning, taskstate.TaskStatusFailed)
		return cause
	}
	if err := generationsvc.MarkTerminalState(store, task); err != nil {
		return errors.Join(cause, err)
	}
	svc.afterTaskTerminalCommit(task.ID, task.Type, taskstate.TaskStatusQueued, taskstate.TaskStatusFailed)
	return cause
}

// failUnifiedTaskForPersistence 处理“上游成功但本地结果保存失败”：同一事务写任务 failed + 诊断
// result_persistence_failed + 账单 uncertain，绝不静默退款。
func (svc Service) failUnifiedTaskForPersistence(task *generationdto.Task, owner string, cause error, evidence billingdto.SettlementEvidence) error {
	store := svc.store
	if task == nil {
		return cause
	}
	if svc.deps.Logs.EnsureFailedAttemptLogged != nil {
		logCtx, cancelLog := kernel.BoundedContext(10 * time.Second)
		svc.deps.Logs.EnsureFailedAttemptLogged(store, logCtx, svc.logTaskSnapshot(task), cause)
		cancelLog()
	}
	message := "结果保存失败"
	if cause != nil && strings.TrimSpace(cause.Error()) != "" {
		message = "结果保存失败：" + cause.Error()
	}
	task.LeaseOwner = owner
	task.Status = taskstate.TaskStatusFailed
	task.Stage = "失败"
	task.Error = message
	evidence.ResultPersistenceFailed = true
	evidence.UpstreamSucceeded = true
	evidence.SubmissionOutcome = billingdto.SubmissionOutcomeAccepted
	if strings.TrimSpace(evidence.ProviderRequestID) == "" {
		evidence.ProviderRequestID = strings.TrimSpace(task.ProviderRequestID)
	}
	evidence.Summary = "上游已成功但本地结果保存失败"
	if evidence.RecordedAt == "" {
		evidence.RecordedAt = time.Now().UTC().Format(time.RFC3339)
	}
	generationsvc.RecordTaskDiagnostic(task, "persistence", "result_persistence_failed", billingdto.SubmissionOutcomeAccepted, "reconcile_submission", cause)
	evidenceJSON := billingdto.EncodeSettlementEvidence(evidence)
	task.SettlementEvidenceJSON = evidenceJSON
	txErr := store.Transaction(func(tx *gorm.DB) error {
		if lockErr := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); lockErr != nil {
			return lockErr
		}
		if err := generationrepository.NewStore(tx).MarkTaskFailedWithEvidence(task.ID, owner, message, task.ExecutionDiagnosticJSON, evidenceJSON); err != nil {
			return err
		}
		return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeFailed, Reason: "上游已成功但结果保存失败：" + storagesvc.TruncateRunes(message, 400),
			Review: true, ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
		})
	})
	if txErr != nil {
		return errors.Join(cause, txErr)
	}
	svc.afterTaskTerminalCommit(task.ID, task.Type, taskstate.TaskStatusRunning, taskstate.TaskStatusFailed)
	return cause
}

// completeUnifiedTextTask 处理文本任务成功终态：Token 用量解析为独立证据，记账失败不回滚任务成功。
func (svc Service) completeUnifiedTextTask(ctx context.Context, task *generationdto.Task, owner string, out map[string]interface{}, usageBody []byte) error {
	return svc.completeUnifiedTextTaskWithEvidence(ctx, task, owner, out, usageBody, nil)
}

func (svc Service) completeUnifiedTextTaskWithEvidence(ctx context.Context, task *generationdto.Task, owner string, out map[string]interface{}, usageBody []byte, extra func(*billingdto.SettlementEvidence)) error {
	result := generationsvc.CanvasTextResultPayload(out)
	if text, ok := result["text"].(string); ok {
		task.TextDraft = text
	}
	evidence := svc.baseSettlementEvidence(svc.store, task)
	if len(usageBody) == 0 {
		usageBody = generationsvc.TextUsageBody(out)
	}
	if strings.TrimSpace(task.BillingOrderID) != "" {
		capability := evidence.Capability
		if capability == "" {
			capability = "text"
		}
		evidence.TokenUsage = svc.tokenUsageEvidence(usageBody, capability)
	}
	if extra != nil {
		extra(&evidence)
	}
	return svc.finishUnifiedTaskWithEvidence(ctx, task, owner, result, 100, false, evidence, mediaRecoveryBillingDecision{})
}

type mediaRecoveryBillingDecision struct {
	RefundedBilling string
	ActorID         string
	ActorRole       string
}

func (svc Service) succeedUnifiedTask(ctx context.Context, task *generationdto.Task, owner string, result map[string]any, progress int) error {
	return svc.finishUnifiedTask(ctx, task, owner, result, progress, false, mediaRecoveryBillingDecision{})
}

func (svc Service) succeedUnifiedTaskWithMediaRecovery(ctx context.Context, task *generationdto.Task, owner string, result map[string]any, progress int, decision mediaRecoveryBillingDecision) error {
	return svc.finishUnifiedTask(ctx, task, owner, result, progress, true, decision)
}

func (svc Service) finishUnifiedTask(ctx context.Context, task *generationdto.Task, owner string, result map[string]any, progress int, recoverAssets bool, decision mediaRecoveryBillingDecision) error {
	evidence := svc.baseSettlementEvidence(svc.store, task)
	if task != nil && task.Type == "canvas_audio" {
		ms, source, errMsg := audioEvidenceFromResult(result)
		evidence.AudioDurationMs, evidence.AudioEvidenceSource, evidence.AudioEvidenceError = ms, source, errMsg
	}
	return svc.finishUnifiedTaskWithEvidence(ctx, task, owner, result, progress, recoverAssets, evidence, decision)
}

// finishUnifiedTaskWithEvidence 把结果回写、任务成功终态与计费终态放进同一事务；
// 媒体存储等外部操作在事务前完成；业务结算失败由 Finalize 在事务内置 uncertain，不影响任务成功与结果可读。
func (svc Service) finishUnifiedTaskWithEvidence(ctx context.Context, task *generationdto.Task, owner string, result map[string]any, progress int, recoverAssets bool, evidence billingdto.SettlementEvidence, decision mediaRecoveryBillingDecision) error {
	store := svc.store
	durable, err := taskResultReferencesOnly(ctx, task, result, func(taskCtx context.Context, v0 *generationdto.Task, v1 string, v2 []byte, v3 generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
		return svc.storeTaskResultMedia(taskCtx, store, v0, v1, v2, v3)
	})
	if err != nil {
		return svc.failUnifiedTaskForPersistence(task, owner, err, evidence)
	}
	durable, err = svc.normalizeGenerationResult(store, task, durable)
	if err != nil {
		return svc.failUnifiedTaskForPersistence(task, owner, err, evidence)
	}
	if recoverAssets {
		if err := svc.registerGenerationAssets(store, task, durable); err != nil {
			return svc.failUnifiedTaskForPersistence(task, owner, err, evidence)
		}
	}
	raw, err := json.Marshal(durable)
	if err != nil {
		return svc.failUnifiedTaskForPersistence(task, owner, err, evidence)
	}
	if task != nil && task.Type == "canvas_image" && evidence.ImageUsage == nil {
		usageTask := *task
		usageTask.ResultJSON = string(raw)
		evidence.ImageUsage = generationsvc.BuildImageBillingUsageFromTask(&usageTask, 0)
	}
	// 媒体恢复（recoverAssets=true）面向已失败/待核对/已退款的历史任务，账单可能已进入终态，
	// 不得再调用 MarkBillingRunning 回退账单状态；账单终态统一由下方事务按恢复决策收敛。
	if !recoverAssets && strings.TrimSpace(task.ProviderRequestID) != "" {
		if err := generationsvc.BindAcceptedProviderRequestForLease(store, task.ID, owner, task.ProviderRequestID); err != nil {
			if errors.Is(err, generationrepository.ErrTaskStateConflict) {
				if latest, readErr := generationrepository.NewStore(store).GetTask(task.ID); readErr == nil && latest != nil && latest.Status == taskstate.TaskStatusCancelled {
					return svc.handleCancelledResult(store, *latest)
				}
			}
			return svc.failUnifiedTaskForLeaseConflict(task, owner, err)
		}
	}
	if evidence.ProviderRequestID == "" {
		evidence.ProviderRequestID = strings.TrimSpace(task.ProviderRequestID)
	}
	if evidence.RecordedAt == "" {
		evidence.RecordedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if evidence.SubmissionOutcome == "" {
		evidence.SubmissionOutcome = billingdto.SubmissionOutcomeAccepted
	}
	evidence.UpstreamSucceeded = true
	evidence.Delivered = true
	evidenceJSON := billingdto.EncodeSettlementEvidence(evidence)
	txErr := store.Transaction(func(tx *gorm.DB) error {
		if lockErr := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); lockErr != nil {
			return lockErr
		}
		if err := generationrepository.NewStore(tx).MarkTaskSucceeded(task.ID, owner, string(raw), evidenceJSON, progress); err != nil {
			return err
		}
		if strings.TrimSpace(task.BillingOrderID) != "" && decision.RefundedBilling == generationsvc.RefundedBillingCharge {
			// 管理员显式选择补扣已退款订单：在事务锁内复核账单最新状态，若仍为 refunded 则走唯一补扣入口；
			// 余额不足或管理员身份缺失直接报错回滚，绝不白送作品。
			order, orderErr := svc.getBillingOrder(tx, task.BillingOrderID)
			if orderErr != nil {
				return orderErr
			}
			if order != nil && order.Status == billingStatusRefunded {
				restoreReq := buildRestoreRefundedChargeRequest(order, task, evidence, "管理员媒体恢复完成补扣")
				adminActor := Actor{ID: strings.TrimSpace(decision.ActorID), Role: strings.TrimSpace(decision.ActorRole)}
				if _, err := billingsvc.RestoreRefundedOrderChargeInTx(tx, adminActor, order.ID, restoreReq); err != nil {
					return err
				}
				return nil
			}
		}
		return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeSucceeded, ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
		})
	})
	if txErr != nil {
		if errors.Is(txErr, generationrepository.ErrTaskStateConflict) {
			if latest, readErr := generationrepository.NewStore(store).GetTask(task.ID); readErr == nil && latest != nil && latest.Status == taskstate.TaskStatusCancelled {
				return svc.handleCancelledResult(store, *latest)
			}
		}
		return txErr
	}
	task.Status = taskstate.TaskStatusSucceeded
	task.ResultJSON = string(raw)
	task.SettlementEvidenceJSON = evidenceJSON
	task.Progress = progress
	svc.afterTaskTerminalCommit(task.ID, task.Type, taskstate.TaskStatusRunning, taskstate.TaskStatusSucceeded)
	return nil
}

// finalizeFailedUnifiedTask 在单事务内写失败终态、诊断与账单终态（失败/取消通用）。
func (svc Service) finalizeFailedUnifiedTask(task *generationdto.Task, owner, message string, evidence billingdto.SettlementEvidence, review bool, reason string) error {
	store := svc.store
	diagnosticJSON := task.ExecutionDiagnosticJSON
	evidenceJSON := billingdto.EncodeSettlementEvidence(evidence)
	task.SettlementEvidenceJSON = evidenceJSON
	// sending/unknown 失败时在终态 CAS 内固化未知发送状态，供对账与人工恢复判定。
	dispatchState := ""
	if task != nil {
		switch strings.TrimSpace(task.ProviderDispatchState) {
		case generationdto.ProviderDispatchSending, generationdto.ProviderDispatchUnknown:
			dispatchState = generationdto.ProviderDispatchUnknown
		}
	}
	txErr := store.Transaction(func(tx *gorm.DB) error {
		if lockErr := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); lockErr != nil {
			return lockErr
		}
		if err := generationrepository.NewStore(tx).MarkTaskFailedWithEvidenceAndDispatchState(task.ID, owner, message, diagnosticJSON, evidenceJSON, dispatchState); err != nil {
			return err
		}
		return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeFailed, Reason: reason, Review: review,
			ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
		})
	})
	if txErr != nil {
		return txErr
	}
	if dispatchState != "" {
		task.ProviderDispatchState = dispatchState
	}
	task.Status = taskstate.TaskStatusFailed
	task.Stage = "失败"
	task.Error = message
	svc.afterTaskTerminalCommit(task.ID, task.Type, taskstate.TaskStatusRunning, taskstate.TaskStatusFailed)
	return nil
}

// failUnifiedTaskForLeaseConflict 在任务上下文绑定上游 ID 阶段处理租约冲突：
// 旧代次直接返回冲突不写终态；非租约基础设施错误沿用“结果保存失败 + 账单待核对”。
func (svc Service) failUnifiedTaskForLeaseConflict(task *generationdto.Task, owner string, cause error) error {
	if errors.Is(cause, generationrepository.ErrTaskStateConflict) {
		return cause
	}
	evidence := svc.baseSettlementEvidence(svc.store, task)
	return svc.failUnifiedTaskForPersistence(task, owner, cause, evidence)
}

// failUnifiedTask 处理执行失败/取消：worker 关停不写取消、业务失败/取消与账单终态同事务。
// 任何租约状态冲突（旧代次/失租）直接退出，绝不切线、退款或覆盖终态。
func (svc Service) failUnifiedTask(ctx context.Context, task *generationdto.Task, owner string, cause error) error {
	store := svc.store
	if task == nil {
		return cause
	}
	if errors.Is(cause, generationrepository.ErrTaskStateConflict) {
		return cause
	}
	var recovery *generationsvc.MediaRecoveryError
	if errors.As(cause, &recovery) {
		return svc.handleMediaRecoveryFailure(store, task, owner, cause)
	}
	if errors.Is(cause, context.Canceled) {
		latest, err := generationrepository.NewStore(store).GetTask(task.ID)
		if err == nil && latest != nil {
			if latest.Status == taskstate.TaskStatusCancelled {
				return generationsvc.HandleAlreadyCancelled(*latest)
			}
			// worker 生命周期 ctx 被取消：只中止执行，保留任务可恢复状态，绝不写用户取消。
			if ctx != nil && ctx.Err() == context.Canceled {
				if releaseErr := generationrepository.NewStore(store).ReleaseTaskForWorkerShutdown(task.ID, owner); releaseErr != nil && !errors.Is(releaseErr, generationrepository.ErrTaskStateConflict) {
					return releaseErr
				}
				return cause
			}
		}
		if ctx != nil && ctx.Err() == context.Canceled {
			if releaseErr := generationrepository.NewStore(store).ReleaseTaskForWorkerShutdown(task.ID, owner); releaseErr != nil && !errors.Is(releaseErr, generationrepository.ErrTaskStateConflict) {
				return releaseErr
			}
			return cause
		}
		task.LeaseOwner = owner
		return svc.handleExecutionFailure(store, task, cause, false, false)
	}
	if svc.deps.Logs.EnsureFailedAttemptLogged != nil {
		logCtx, cancelLog := kernel.BoundedContext(10 * time.Second)
		svc.deps.Logs.EnsureFailedAttemptLogged(store, logCtx, svc.logTaskSnapshot(task), cause)
		cancelLog()
	}
	message := "任务失败"
	if cause != nil && strings.TrimSpace(cause.Error()) != "" {
		message = cause.Error()
	}
	task.LeaseOwner = owner
	task.Error = message
	task.Status = taskstate.TaskStatusFailed
	task.Stage = "失败"
	submissionOutcome := billingSubmissionOutcome(task, false, false, cause)
	generationsvc.RecordTaskDiagnostic(task, "execution", "provider_execution_failed", submissionOutcome, retryClassForOutcome(submissionOutcome), cause)
	evidence := svc.baseSettlementEvidence(store, task)
	evidence.SubmissionOutcome = submissionOutcome
	evidence.ProviderSubmitted = strings.TrimSpace(task.ProviderRequestID) != ""
	if evidence.RecordedAt == "" {
		evidence.RecordedAt = time.Now().UTC().Format(time.RFC3339)
	}
	review := submissionOutcome == billingdto.SubmissionOutcomeAccepted || submissionOutcome == billingdto.SubmissionOutcomeUnknown
	if !review && svc.billingFailureRequiresReviewForTask(store, task, task.BillingOrderID, cause) {
		review = true
	}
	if !review {
		evidence.UpstreamFailed = true
	}
	if err := svc.finalizeFailedUnifiedTask(task, owner, message, evidence, review, kernel.FirstNonBlankRaw(message, "任务失败")); err != nil {
		return errors.Join(cause, err)
	}
	return cause
}
