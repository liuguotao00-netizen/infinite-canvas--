package application

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// handleMediaRecoveryFailure 把作品下载失败写入检查点并按退避重新排队；超过次数才失败并转待核对。
func (svc Service) handleMediaRecoveryFailure(store *gorm.DB, task *generationdto.Task, owner string, cause error) error {
	if task == nil {
		return cause
	}
	owner = strings.TrimSpace(owner)
	latest, err := generationrepository.NewStore(store).GetTask(task.ID)
	if err != nil {
		return err
	}
	if latest == nil || latest.Status != taskstate.TaskStatusRunning || latest.LeaseOwner != owner {
		return generationrepository.ErrTaskStateConflict
	}
	task.MediaRecoveryJSON, task.MediaStage, task.LeaseOwner, task.RouteRun = latest.MediaRecoveryJSON, latest.MediaStage, owner, latest.RouteRun
	var failure *generationsvc.MediaRecoveryError
	if !errors.As(cause, &failure) {
		failure = &generationsvc.MediaRecoveryError{Stage: task.MediaStage, Retryable: true, Cause: cause}
	}
	if strings.TrimSpace(task.MediaRecoveryJSON) != "" {
		checkpoint, decodeErr := generationsvc.DecodeMediaCheckpoint(task)
		if decodeErr != nil {
			if terminalErr := svc.handleMediaRecoveryTerminalFailure(store, task, owner, "作品恢复信息无效", decodeErr); terminalErr != nil {
				return terminalErr
			}
			return decodeErr
		}
		if delay, ok := generationsvc.MediaRecoveryRetryDelay(checkpoint, failure, cause); ok {
			if !errors.Is(cause, generationsvc.ErrMediaRecoveryBusy) {
				checkpoint.Attempts++
			}
			if err := generationsvc.SaveMediaCheckpoint(store, task, checkpoint, kernel.FirstNonBlankRaw(failure.Stage, "download")); err != nil {
				return err
			}
			stage := "作品已生成，保存遇到问题，正在自动恢复"
			if errors.Is(cause, generationsvc.ErrMediaRecoveryBusy) {
				stage = "作品已生成，等待保存"
			}
			return generationrepository.NewStore(store).DeferRunningTaskForProviderPoll(task.ID, owner, stage, delay)
		}
		if err := generationsvc.SaveMediaCheckpoint(store, task, checkpoint, kernel.FirstNonBlankRaw(failure.Stage, "download")); err != nil {
			return err
		}
	}
	message := "作品已生成，但保存未完成"
	if failure != nil {
		message = failure.Error()
	}
	if err := svc.handleMediaRecoveryTerminalFailure(store, task, owner, message, cause); err != nil {
		return err
	}
	return cause
}

// handleMediaRecoveryTerminalFailure 在同一事务内写任务失败终态、诊断与账单 uncertain。
func (svc Service) handleMediaRecoveryTerminalFailure(store *gorm.DB, task *generationdto.Task, owner, message string, cause error) error {
	if task == nil {
		return nil
	}
	if svc.deps.Logs.EnsureFailedAttemptLogged != nil {
		logCtx, cancelLog := kernel.BoundedContext(10 * time.Second)
		svc.deps.Logs.EnsureFailedAttemptLogged(store, logCtx, svc.logTaskSnapshot(task), cause)
		cancelLog()
	}
	message = kernel.FirstNonBlankRaw(strings.TrimSpace(message), "作品保存失败")
	task.Status = taskstate.TaskStatusFailed
	task.Stage = "失败"
	task.Error = message
	task.LeaseOwner = owner
	generationsvc.RecordTaskDiagnostic(task, "persistence", "result_persistence_failed", billingdto.SubmissionOutcomeAccepted, "reconcile_submission", cause)
	evidence := svc.baseSettlementEvidence(store, task)
	evidence.MediaRecovery = true
	evidence.ResultPersistenceFailed = true
	evidence.UpstreamSucceeded = true
	evidence.SubmissionOutcome = billingdto.SubmissionOutcomeAccepted
	evidence.Summary = "上游已成功但作品保存未完成"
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
			Status: billingdto.TaskOutcomeFailed, Reason: "上游已成功但作品保存失败：" + message,
			Review: true, ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
		})
	})
	if txErr != nil {
		return txErr
	}
	svc.afterTaskTerminalCommit(task.ID, task.Type, taskstate.TaskStatusRunning, taskstate.TaskStatusFailed)
	return nil
}
