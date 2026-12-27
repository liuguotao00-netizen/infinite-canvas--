package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingsvc "mfncanvas/internal/modules/billing/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	"mfncanvas/internal/platform/database"
	taskstate "mfncanvas/internal/shared/taskstate"

	"github.com/google/uuid"
)

const (
	billingReconcileInterval = time.Minute
	billingReconcileBatch    = 100
)

// RunBillingReconcileWorker 周期扫描“任务已终态但账单仍 reserved/running”的记录，
// 使用已持久化的 settlement_evidence_json 调用同一 FinalizeTaskOutcomeInTx 收敛；
// 单条失败记录后继续并推进 (created_at,id) 游标，不自动重试 uncertain。
func (svc Service) RunBillingReconcileWorker(ctx context.Context) error {
	ticker := time.NewTicker(billingReconcileInterval)
	defer ticker.Stop()
	var cursor *generationrepository.BillingReconcileCursor
	svc.reconcileBillingOnce(ctx, &cursor)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			svc.reconcileBillingOnce(ctx, &cursor)
		}
	}
}

func (svc Service) reconcileBillingOnce(ctx context.Context, cursor **generationrepository.BillingReconcileCursor) {
	if ctx.Err() != nil || svc.store == nil {
		return
	}
	// 多实例部署下通过 PG 独占连接咨询锁互斥执行账单对账批扫描，避免同批任务行锁争抢。
	if _, err := database.TryWithAdvisoryLock(ctx, svc.store, "billing-reconcile", func(lockCtx context.Context) error {
		svc.reconcileBillingLocked(lockCtx, cursor)
		return nil
	}); err != nil && ctx.Err() == nil {
		slog.Warn("billing reconcile advisory lock failed", "err", err)
	}
}

func (svc Service) reconcileBillingLocked(ctx context.Context, cursor **generationrepository.BillingReconcileCursor) {
	if ctx.Err() != nil {
		return
	}
	store := svc.store
	rows, err := generationrepository.NewStore(store).ListBillingReconcileCandidates(billingsvc.OpenReconcileBillingOrderIDs(store), *cursor, billingReconcileBatch)
	if err != nil {
		slog.Warn("billing reconcile query failed", "err", err)
		return
	}
	svc.metrics.SetWorkerPendingItems("task_billing_reconcile", len(rows))
	owner := "billing-reconcile:" + uuid.NewString()
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		processErr := store.Transaction(func(tx *gorm.DB) error {
			if lockErr := svc.lockTaskSettlementAccountTx(tx, row.BillingOrderID); lockErr != nil {
				return lockErr
			}
			locked, lockErr := generationrepository.NewStore(tx).LockTaskForBillingReconcile(tx, row.ID, owner)
			if lockErr != nil {
				return lockErr
			}
			if locked == nil {
				return nil
			}
			outcome, outcomeErr := settlementOutcomeFromTask(locked)
			if outcomeErr != nil {
				return outcomeErr
			}
			if strings.TrimSpace(locked.BillingOrderID) == "" {
				return nil
			}
			if err := svc.finalizeTaskOutcomeInTx(tx, locked.BillingOrderID, outcome); err != nil {
				return err
			}
			return generationrepository.NewStore(tx).ReleaseBillingReconcileLease(tx, locked.ID, owner)
		})
		if processErr != nil {
			slog.Warn("billing reconcile failed", "task", row.ID, "order", row.BillingOrderID, "err", processErr)
		}
		*cursor = &generationrepository.BillingReconcileCursor{CreatedAt: row.CreatedAt, ID: row.ID}
	}
	if len(rows) < billingReconcileBatch {
		*cursor = nil
	}
	svc.reconcileStaleDirectTextOrdersOnce(ctx)
}

// reconcileStaleDirectTextOrdersOnce 兜底收敛超时未收口的 Agent 同步直连思考步预占单：
// 按运行时单步超时 + 宽限时间（默认 20 分钟）把 task_id=” AND scene='agent_direct_text' 且仍为 reserved/running 的账单转 uncertain。
func (svc Service) reconcileStaleDirectTextOrdersOnce(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	staleAfter := billingsvc.DefaultDirectTextStepReconcileTimeout
	if svc.deps.Settings.AgentStepLimits != nil {
		if _, timeoutSeconds, err := svc.deps.Settings.AgentStepLimits(svc.store); err == nil && timeoutSeconds > 0 {
			staleAfter = time.Duration(timeoutSeconds)*time.Second + billingsvc.DefaultDirectTextStepReconcileGrace
		}
	}
	if _, err := billingsvc.ReconcileStaleDirectTextOrders(svc.store, time.Now().UTC(), staleAfter, billingReconcileBatch); err != nil {
		slog.Warn("direct text billing reconcile failed", "err", err)
	}
}

// settlementOutcomeFromTask 从已终态任务 + 已持久化证据快照还原 Finalize 输入。
func settlementOutcomeFromTask(task *generationdto.Task) (billingdto.TaskSettlementOutcome, error) {
	if task == nil {
		return billingdto.TaskSettlementOutcome{}, errors.New("缺少任务")
	}
	evidence := billingdto.DecodeSettlementEvidence(task.SettlementEvidenceJSON)
	if evidence.ProviderRequestID == "" && strings.TrimSpace(task.ProviderRequestID) != "" {
		evidence.ProviderRequestID = task.ProviderRequestID
	}
	outcome := billingdto.TaskSettlementOutcome{
		ProviderRequestID: task.ProviderRequestID,
		Evidence:          evidence,
	}
	switch task.Status {
	case taskstate.TaskStatusSucceeded:
		if !evidence.Delivered && !evidence.ResultPersistenceFailed && strings.TrimSpace(task.ResultJSON) != "" {
			evidence.Delivered = true
		}
		outcome.Evidence = evidence
		outcome.Status = billingdto.TaskOutcomeSucceeded
		outcome.Review = evidence.ResultPersistenceFailed
		outcome.Reason = evidence.Summary
	case taskstate.TaskStatusFailed:
		outcome.Status = billingdto.TaskOutcomeFailed
		outcome.Reason = strings.TrimSpace(task.Error)
		if evidence.ResultPersistenceFailed || evidence.MediaRecovery {
			outcome.Review = true
		}
	case taskstate.TaskStatusCancelled:
		outcome.Status = billingdto.TaskOutcomeCancelled
		outcome.Reason = strings.TrimSpace(task.Error)
		if outcome.Reason == "" {
			outcome.Reason = "任务已取消"
		}
	default:
		return billingdto.TaskSettlementOutcome{}, fmt.Errorf("任务状态 %s 不可对账", task.Status)
	}
	return outcome, nil
}
