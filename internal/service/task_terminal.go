package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func handleExecutionFailure(task *model.Task, err error, providerSucceeded, channelSlotFailedBeforeRequest bool) error {
	if task == nil {
		return err
	}
	if errors.Is(err, context.Canceled) {
		latest, latestErr := repository.GetTask(task.ID)
		if latestErr == nil && latest != nil && latest.Status == model.TaskStatusCancelled {
			return handleAlreadyCancelled(*latest)
		}
		task.Status = model.TaskStatusCancelled
		task.Stage = "已取消"
		task.Error = "任务已取消"
		now := time.Now()
		task.CancellationSource, task.CancellationRequestedAt = model.TaskCancellationWorkerContext, &now
		recordTaskDiagnostic(task, "cancellation", "task_cancelled", taskSubmissionOutcome(task, channelSlotFailedBeforeRequest), "reconcile_cancellation", err)
		if terminalErr := markTerminalState(task); terminalErr != nil {
			return terminalErr
		}
		var billingErr error
		if channelSlotFailedBeforeRequest {
			billingErr = taskBilling().RefundBilling(task.BillingOrderID, "等待渠道槽位期间取消，上游请求未发出")
		} else {
			billingErr = taskBilling().MarkBillingUncertain(task.BillingOrderID, "任务取消时上游费用状态不明确")
		}
		log.Printf("task cancelled id=%s", task.ID)
		if billingErr != nil {
			return fmt.Errorf("任务取消后的计费收尾失败：%w", billingErr)
		}
		return nil
	}

	task.Status = model.TaskStatusFailed
	task.Stage = "失败"
	ensureFailedProviderAttemptLogged(context.Background(), task, err)
	if strings.TrimSpace(task.Error) == "" && err != nil {
		task.Error = err.Error()
	}
	outcome := taskSubmissionOutcome(task, channelSlotFailedBeforeRequest)
	if providerSucceeded {
		outcome = "accepted"
	}
	retryClass := "new_generation_authorization"
	if outcome == "unknown" {
		retryClass = "reconcile_submission"
	}
	recordTaskDiagnostic(task, "execution", "provider_execution_failed", outcome, retryClass, err)
	if terminalErr := markTerminalState(task); terminalErr != nil {
		return errors.Join(err, terminalErr)
	}
	billingErr := settleFailedTaskBilling(task, err, providerSucceeded || (!channelSlotFailedBeforeRequest && taskBilling().BillingFailureRequiresReview(task.BillingOrderID, task.ID, err)))
	resultErr := err
	if billingErr != nil {
		resultErr = errors.Join(resultErr, fmt.Errorf("任务计费收尾失败：%w", billingErr))
	}
	return resultErr
}

func handleAlreadyCancelled(task model.Task) error {
	log.Printf("task already cancelled id=%s", task.ID)
	return nil
}

func handleCancelledResult(task model.Task) error {
	billingErr := taskBilling().MarkBillingUncertain(task.BillingOrderID, "上游已返回结果，但任务被取消")
	log.Printf("task cancelled after result id=%s", task.ID)
	if billingErr != nil {
		return fmt.Errorf("丢弃已生成结果后的计费收尾失败：%w", billingErr)
	}
	return nil
}

func markPreparationFailure(task *model.Task, stage string, err error, billingUncertain bool, refundReason string) error {
	if task == nil {
		return err
	}
	ensureFailedProviderAttemptLogged(context.Background(), task, err)
	task.Status = model.TaskStatusFailed
	task.Stage = stage
	if err != nil {
		task.Error = err.Error()
	}
	outcome, retryClass := "not_submitted", "correct_input"
	if billingUncertain {
		outcome, retryClass = "unknown", "reconcile_submission"
	}
	recordTaskDiagnostic(task, "preparation", "preparation_failed", outcome, retryClass, err)
	if terminalErr := markTerminalState(task); terminalErr != nil {
		return errors.Join(err, terminalErr)
	}
	var billingErr error
	if billingUncertain {
		billingErr = taskBilling().MarkBillingUncertain(task.BillingOrderID, task.Error)
	} else {
		billingErr = taskBilling().RefundBilling(task.BillingOrderID, refundReason)
	}
	if billingErr != nil {
		return errors.Join(err, fmt.Errorf("任务计费收尾失败：%w", billingErr))
	}
	return err
}

func handleSuccess(task *model.Task) error {
	if task == nil {
		return nil
	}
	if err := settleSuccessfulTaskBilling(task); err != nil {
		message := "生成成功但积分结算失败：" + err.Error()
		uncertainErr := taskBilling().MarkBillingUncertain(task.BillingOrderID, message)
		completionErr := fmt.Errorf("积分结算失败：%w", err)
		if uncertainErr != nil {
			completionErr = errors.Join(completionErr, fmt.Errorf("记录计费待核对状态失败：%w", uncertainErr))
		}
		return completionErr
	}
	return nil
}

func settleSuccessfulTaskBilling(task *model.Task) error {
	if task == nil {
		return nil
	}
	orderID := strings.TrimSpace(task.BillingOrderID)
	if orderID == "" {
		return nil
	}
	order, err := repository.GetBillingOrder(orderID)
	if err != nil {
		return err
	}
	if skipRefundedMediaCharge(task, order) {
		return nil
	}
	if order != nil && order.Capability == "audio" && order.BillingMode == model.BillingModePerSecond {
		durationMs, measureErr := measuredAudioOutput(*task)
		if measureErr != nil {
			return measureErr
		}
		return SettleBillingWithAudioDuration(orderID, task.ProviderRequestID, durationMs)
	}
	return taskBilling().SettleBilling(orderID, task.ProviderRequestID)
}

// skipRefundedMediaCharge 已退款订单在作品恢复后不自动补扣。
// 只有管理员恢复时写入 charge 才走补扣；waive 或未标记都跳过。
func skipRefundedMediaCharge(task *model.Task, order *model.BillingOrder) bool {
	if task == nil || order == nil || strings.TrimSpace(task.MediaRecoveryJSON) == "" {
		return false
	}
	if order.Status != model.BillingStatusRefunded {
		return false
	}
	checkpoint, err := decodeMediaCheckpoint(task)
	if err != nil {
		return true
	}
	return checkpoint.RefundedBilling != refundedBillingCharge
}

func markTerminalState(task *model.Task) error {
	if task == nil {
		return errors.New("缺少任务")
	}
	completedAt := time.Now()
	task.CompletedAt = &completedAt
	updated, err := repository.UpdateTaskTerminalDiagnostic(task, completedAt)
	if err != nil {
		return fmt.Errorf("写入任务终态失败：%w", err)
	}
	if !updated {
		return repository.ErrTaskStateConflict
	}
	return nil
}

func settleFailedTaskBilling(task *model.Task, cause error, uncertain bool) error {
	if task == nil || strings.TrimSpace(task.BillingOrderID) == "" {
		return nil
	}
	message := task.Error
	if message == "" && cause != nil {
		message = cause.Error()
	}
	if uncertain {
		return taskBilling().MarkBillingUncertain(task.BillingOrderID, message)
	}
	return taskBilling().RefundBilling(task.BillingOrderID, message)
}
