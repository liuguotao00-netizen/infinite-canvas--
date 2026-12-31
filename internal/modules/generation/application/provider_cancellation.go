package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// RunProviderCancellationWorker 对账已请求的上游取消，ctx 取消即退出。
func (svc Service) RunProviderCancellationWorker(ctx context.Context) error {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			owner := "provider-cancel:" + uuid.NewString()
			task, err := generationrepository.NewStore(svc.store).ClaimNextTaskProviderCancellation(owner, generationsvc.ProviderCancellationLeaseDuration)
			if err != nil || task == nil {
				if err != nil {
					slog.Warn(fmt.Sprintf("provider cancellation claim failed err=%v", err))
				}
				continue
			}
			opCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
			if err := svc.reconcileProviderCancellation(opCtx, task); err != nil && ctx.Err() == nil {
				slog.Warn(fmt.Sprintf("provider cancellation reconcile failed id=%s err=%v", task.ID, err))
			}
			cancel()
		}
	}
}

func (svc Service) requestProviderCancellation(store *gorm.DB, ctx context.Context, task *generationdto.Task) error {
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return errors.New("任务取消状态无效")
	}
	if err := generationrepository.NewStore(store).ClaimTaskProviderCancellation(task.UserID, task.ID, time.Now()); err != nil {
		if errors.Is(err, generationrepository.ErrTaskProviderCancellationConflict) {
			return nil
		}
		return err
	}
	if strings.TrimSpace(task.ExecutionKind) == generationdto.ExecutionKindWorkflow {
		return svc.markProviderCancellationUncertain(store, task, "当前工作流上游不支持取消接口，费用待终态核对")
	}
	if strings.TrimSpace(task.ProviderRequestID) == "" {
		return svc.markProviderCancellationUncertain(store, task, "上游未返回任务 ID，无法发送取消请求，费用待核对")
	}
	execCtx, input, adapter, _, rebuildErr := svc.rebuildTaskProtocolExecution(ctx, task)
	mode := generationsvc.ClassifyProviderCancellation(adapter)
	if rebuildErr != nil {
		return svc.markProviderCancellationUncertain(store, task, "读取上游取消配置失败，费用待核对："+storagesvc.TruncateRunes(rebuildErr.Error(), 240))
	}
	requestCtx, cancel := context.WithTimeout(context.WithoutCancel(execCtx), 30*time.Second)
	defer cancel()
	var cancelErr error
	switch mode {
	case generationsvc.ProviderCancelDeclarative:
		cancelErr = svc.cancelDeclarativeProviderTask(requestCtx, input, adapter, task.ProviderRequestID)
	case generationsvc.ProviderCancelPollOnly:
		next := time.Now().Add(15 * time.Second)
		return generationrepository.NewStore(store).UpdateTaskProviderCancellation(
			task.ID, task.LeaseOwner, taskstate.ProviderCancelStatusRequested, taskstate.ProviderCancelStatusRequested,
			"当前上游不支持取消，将等待任务终态核对费用", &next, nil,
		)
	default:
		return svc.markProviderCancellationUncertain(store, task, "当前上游协议不支持取消，费用待核对")
	}
	if cancelErr != nil {
		return svc.markProviderCancellationUncertain(store, task, "上游取消请求结果不明确，费用待核对："+storagesvc.TruncateRunes(cancelErr.Error(), 240))
	}
	slog.Warn(fmt.Sprintf("provider cancellation requested id=%s upstream=%s", task.ID, task.ProviderRequestID))
	return nil
}

func (svc Service) reconcileProviderCancellation(ctx context.Context, task *generationdto.Task) error {
	if task == nil {
		return nil
	}
	store := svc.store
	if strings.TrimSpace(task.ExecutionKind) == generationdto.ExecutionKindWorkflow {
		return svc.markProviderCancellationUncertain(store, task, "当前工作流上游不支持取消接口，费用待终态核对")
	}
	if task.ProviderCancelAttempts >= generationsvc.ProviderCancellationMaxAttempts {
		return svc.markProviderCancellationUncertain(store, task, "上游取消状态长时间未确认，费用待核对")
	}
	execCtx, input, adapter, _, err := svc.rebuildTaskProtocolExecution(ctx, task)
	mode := generationsvc.ClassifyProviderCancellation(adapter)
	if err != nil {
		return svc.markProviderCancellationUncertain(store, task, "读取上游对账配置失败，费用待核对："+storagesvc.TruncateRunes(err.Error(), 240))
	}
	var outcome generationsvc.ProviderCancellationOutcome
	var providerStatus string
	var queryErr error
	switch mode {
	case generationsvc.ProviderCancelDeclarative, generationsvc.ProviderCancelPollOnly:
		outcome, providerStatus, queryErr = svc.queryDeclarativeProviderCancellation(execCtx, input, adapter, task.ProviderRequestID)
	default:
		return svc.markProviderCancellationUncertain(store, task, "读取上游对账配置失败，费用待核对")
	}
	if queryErr != nil {
		if task.ProviderCancelAttempts >= generationsvc.ProviderCancellationMaxAttempts-1 {
			return svc.markProviderCancellationUncertain(store, task, "连续查询上游取消状态失败，费用待核对："+storagesvc.TruncateRunes(queryErr.Error(), 240))
		}
		next := time.Now().Add(30 * time.Second)
		return generationrepository.NewStore(store).UpdateTaskProviderCancellation(task.ID, task.LeaseOwner, taskstate.ProviderCancelStatusRequested, taskstate.ProviderCancelStatusRequested, storagesvc.TruncateRunes(queryErr.Error(), 1000), &next, nil)
	}
	switch outcome {
	case generationsvc.ProviderCancellationConfirmed:
		now := time.Now()
		if err := store.Transaction(func(tx *gorm.DB) error {
			// 全局锁序：先锁账单归属的算力账户，再以 lease_owner fencing 锁并更新 tasks，最后收敛账单。
			if err := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); err != nil {
				return err
			}
			if err := generationrepository.NewStore(tx).UpdateTaskProviderCancellation(task.ID, task.LeaseOwner, taskstate.ProviderCancelStatusRequested, taskstate.ProviderCancelStatusConfirmed, "", nil, &now); err != nil {
				return err
			}
			evidence := svc.baseSettlementEvidence(tx, task)
			evidence.ProviderSubmitted = false
			evidence.UpstreamFailed = true
			return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
				Status: billingdto.TaskOutcomeCancelled, Reason: "上游已确认取消", ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
			})
		}); err != nil {
			if errors.Is(err, generationrepository.ErrTaskProviderCancellationConflict) {
				return err
			}
			return generationsvc.DeferProviderCancellation(store, task, "上游已取消，但积分退回失败："+err.Error())
		}
		slog.Warn(fmt.Sprintf("provider cancellation confirmed id=%s status=%s", task.ID, providerStatus))
	case generationsvc.ProviderCancellationSucceeded:
		// 取消请求发出前上游已完成：结果已被丢弃，费用不自动结算，转待核对由人工确认。
		errorText := "取消请求发出前上游已完成，费用待人工核对"
		evidence := billingdto.DecodeSettlementEvidence(task.SettlementEvidenceJSON)
		if evidence.ProviderRequestID == "" {
			evidence.ProviderRequestID = task.ProviderRequestID
		}
		evidence.UpstreamSucceeded = true
		evidence.ProviderSubmitted = true
		evidence.SubmissionOutcome = billingdto.SubmissionOutcomeAccepted
		evidence.Summary = errorText
		if err := store.Transaction(func(tx *gorm.DB) error {
			// 全局锁序：先锁算力账户，再以 lease_owner fencing 锁并写 tasks 状态与证据，最后收敛账单。
			if err := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); err != nil {
				return err
			}
			if err := generationrepository.NewStore(tx).UpdateTaskProviderCancellation(task.ID, task.LeaseOwner, taskstate.ProviderCancelStatusRequested, taskstate.ProviderCancelStatusUncertain, errorText, nil, nil); err != nil {
				return err
			}
			if err := generationrepository.UpdateTaskSettlementEvidenceInTx(tx, task.ID, billingdto.EncodeSettlementEvidence(evidence)); err != nil {
				return err
			}
			return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
				Status: billingdto.TaskOutcomeCancelled, Reason: errorText, Review: true, ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
			})
		}); err != nil {
			if errors.Is(err, generationrepository.ErrTaskProviderCancellationConflict) {
				return err
			}
			return generationsvc.DeferProviderCancellation(store, task, "取消请求发出前上游已完成，但转待核对失败："+err.Error())
		}
		slog.Warn(fmt.Sprintf("provider finished before cancellation id=%s status=%s", task.ID, providerStatus))
	case generationsvc.ProviderCancellationFailed:
		errorText := "上游任务已失败，取消状态无法确认，积分已退回"
		if err := store.Transaction(func(tx *gorm.DB) error {
			// 全局锁序：先锁算力账户，再以 lease_owner fencing 锁并更新 tasks，最后收敛账单。
			if err := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); err != nil {
				return err
			}
			if err := generationrepository.NewStore(tx).UpdateTaskProviderCancellation(task.ID, task.LeaseOwner, taskstate.ProviderCancelStatusRequested, taskstate.ProviderCancelStatusUncertain, errorText, nil, nil); err != nil {
				return err
			}
			evidence := svc.baseSettlementEvidence(tx, task)
			evidence.UpstreamFailed = true
			return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
				Status: billingdto.TaskOutcomeCancelled, Reason: errorText, ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
			})
		}); err != nil {
			if errors.Is(err, generationrepository.ErrTaskProviderCancellationConflict) {
				return err
			}
			return generationsvc.DeferProviderCancellation(store, task, "上游任务已失败，但积分退回失败："+err.Error())
		}
		slog.Warn(fmt.Sprintf("provider failed before cancellation confirm id=%s status=%s", task.ID, providerStatus))
	default:
		next := time.Now().Add(15 * time.Second)
		return generationrepository.NewStore(store).UpdateTaskProviderCancellation(task.ID, task.LeaseOwner, taskstate.ProviderCancelStatusRequested, taskstate.ProviderCancelStatusRequested, "", &next, nil)
	}
	return nil
}

func (svc Service) markProviderCancellationUncertain(store *gorm.DB, task *generationdto.Task, errorText string) error {
	message := storagesvc.TruncateRunes(errorText, 1000)
	err := store.Transaction(func(tx *gorm.DB) error {
		// 全局锁序：先锁算力账户，再以 lease_owner fencing 锁并更新 tasks，最后收敛账单。
		if err := svc.lockTaskSettlementAccountTx(tx, task.BillingOrderID); err != nil {
			return err
		}
		if err := generationrepository.NewStore(tx).UpdateTaskProviderCancellation(task.ID, task.LeaseOwner, taskstate.ProviderCancelStatusRequested, taskstate.ProviderCancelStatusUncertain, message, nil, nil); err != nil {
			return err
		}
		evidence := svc.baseSettlementEvidence(tx, task)
		evidence.ProviderSubmitted = true
		return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeCancelled, Reason: message, Review: true,
			ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
		})
	})
	if err != nil {
		slog.Warn(fmt.Sprintf("provider cancellation uncertain but billing update failed id=%s err=%v", task.ID, err))
		return err
	}
	slog.Warn(fmt.Sprintf("provider cancellation uncertain id=%s message=%s", task.ID, message))
	return nil
}

func (svc Service) cancelDeclarativeProviderTask(ctx context.Context, input channelsvc.Input, adapter protocol.Adapter, providerRequestID string) error {
	if adapter == nil {
		return errors.New("当前上游协议不支持取消")
	}
	ctx = withAdapterProtocolAnalytics(ctx, adapter)
	request := protocolRequestFromInput(input)
	transport := generationsvc.ProtocolTransportFromInput(input)
	spec, err := adapter.BuildCancel(ctx, protocol.PollContext{
		BaseURL: transport.BaseURL, Model: request.Model, Request: request, TaskID: providerRequestID,
	})
	if err != nil {
		return err
	}
	_, err = svc.executeProtocolRequest(svc.store, ctx, transport, spec)
	return err
}

func (svc Service) queryDeclarativeProviderCancellation(ctx context.Context, input channelsvc.Input, adapter protocol.Adapter, providerRequestID string) (generationsvc.ProviderCancellationOutcome, string, error) {
	if adapter == nil {
		return "", "", errors.New("当前上游协议不支持取消状态查询")
	}
	state, err := svc.pollDeclarativeProtocolTask(svc.store, ctx, input, adapter, protocolRequestFromInput(input), providerRequestID)
	if err != nil {
		return "", "", err
	}
	status := string(state.Status)
	switch state.Status {
	case protocol.StatusCancelled:
		return generationsvc.ProviderCancellationConfirmed, status, nil
	case protocol.StatusSucceeded:
		return generationsvc.ProviderCancellationSucceeded, status, nil
	case protocol.StatusFailed:
		return generationsvc.ProviderCancellationFailed, kernel.FirstNonBlankRaw(state.Message, status), nil
	default:
		return generationsvc.ProviderCancellationPending, kernel.FirstNonBlankRaw(state.Stage, status), nil
	}
}
