package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	billingrepository "mfncanvas/internal/modules/billing/repository"
	usersdto "mfncanvas/internal/modules/users/dto"
	audit "mfncanvas/internal/platform/audit"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/shared/taskreview"
)

const (
	// DefaultDirectTextStepReconcileTimeout 是 Agent 同步思考步直连预占单兜底收敛的默认阈值（stepTimeout + grace）。
	DefaultDirectTextStepReconcileTimeout = 20 * time.Minute
	// DefaultDirectTextStepReconcileGrace 是在运行时 stepTimeout 基础上追加的收口宽限时长。
	DefaultDirectTextStepReconcileGrace = 10 * time.Minute
	// DirectTextStepStaleUncertainReason 是直连思考步超时未收口转为 uncertain 时的固定说明。
	DirectTextStepStaleUncertainReason = "Agent 同步思考步超时未收口，待人工核对"
)

// ReconcileStaleDirectTextOrders 兜底扫描超时未收口的全部无任务同步直连账单
// （task_id=” AND status IN ('reserved','running')，覆盖 agent_direct_text、voice_design、voice_clone 等），
// 按统一锁序（算力账户 → 账单）加锁复核后经唯一 CAS 状态机收敛为 uncertain，
// 绝不自动退款、也不让冻结算力永久滞留。now 为零时取当前 UTC 时间；staleAfter <= 0 时取默认 20 分钟。
func ReconcileStaleDirectTextOrders(store *gorm.DB, now time.Time, staleAfter time.Duration, limit int) (int, error) {
	if store == nil {
		return 0, errors.New("缺少数据库连接")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	if staleAfter <= 0 {
		staleAfter = DefaultDirectTextStepReconcileTimeout
	}
	cutoff := now.Add(-staleAfter)
	ids, err := billingrepository.ListStaleDirectTextBillingOrderIDs(store, cutoff, limit)
	if err != nil {
		return 0, err
	}
	reconciled := 0
	for _, orderID := range ids {
		changed := false
		txErr := store.Transaction(func(tx *gorm.DB) error {
			// 保持全局统一锁序：先预锁算力账户，再锁账单行。
			if lockErr := billingrepository.LockOrderCreditAccountInTx(tx, orderID); lockErr != nil {
				return lockErr
			}
			order, lockErr := billingrepository.LockBillingOrder(tx, orderID)
			if errors.Is(lockErr, gorm.ErrRecordNotFound) {
				return nil
			}
			if lockErr != nil {
				return lockErr
			}
			if strings.TrimSpace(order.TaskID) != "" {
				return nil
			}
			if order.Status != billingdto.BillingStatusReserved && order.Status != billingdto.BillingStatusRunning {
				return nil
			}
			if !directTextOrderStaleAt(order, cutoff) {
				return nil
			}
			if markErr := markLockedOrderUncertain(tx, order, staleDirectOrderUncertainReason(order.Scene)); markErr != nil {
				if errors.Is(markErr, billingrepository.ErrBillingStateConflict) {
					return nil
				}
				return markErr
			}
			changed = true
			return nil
		})
		if txErr != nil {
			return reconciled, txErr
		}
		if changed {
			reconciled++
		}
	}
	return reconciled, nil
}

// staleDirectOrderUncertainReason 按直连账单场景生成清晰的中文人工核对说明。
func staleDirectOrderUncertainReason(scene string) string {
	switch strings.TrimSpace(scene) {
	case billingdto.SceneAgentDirectText:
		return DirectTextStepStaleUncertainReason
	case "voice_design":
		return "音色设计同步调用超时未收口，待人工核对"
	case "voice_clone":
		return "音色克隆同步调用超时未收口，待人工核对"
	default:
		return "同步直连调用超时未收口，待人工核对"
	}
}

// directTextOrderStaleAt 校验订单最后活跃时间（优先 updated_at，缺省回退 created_at）是否已早于或等于 cutoff。
func directTextOrderStaleAt(order *billingdto.BillingOrder, cutoff time.Time) bool {
	if order == nil {
		return false
	}
	raw := firstNonBlankText(order.UpdatedAt, order.CreatedAt)
	if raw == "" {
		return false
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw <= cutoff.UTC().Format(time.RFC3339)
	}
	return !parsed.After(cutoff)
}

// ReconcileBillingOrder 管理员发起单条核查。未注入执行器时只读取已落库任务状态与结算证据。
func ReconcileBillingOrder(store *gorm.DB, actor usersdto.Actor, orderID string, req AdminReconcileBillingRequest, snapshots TaskSnapshotReader) (BillingReviewResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return ReconcileBillingOrderWithQuerier(ctx, store, actor, orderID, req, nil, snapshots)
}

// ReconcileBillingOrderWithQuerier 在事务外按任务执行器查单，再用返回状态/证据进入现有结算状态机。
// 查单失败、不支持或未决不猜测退款；核查不自动取消任务。
func ReconcileBillingOrderWithQuerier(ctx context.Context, store *gorm.DB, actor usersdto.Actor, orderID string, req AdminReconcileBillingRequest, querier TaskExecutorQuerier, snapshots TaskSnapshotReader) (BillingReviewResult, error) {
	return ReconcileBillingOrderWithQuerierMetrics(ctx, store, actor, orderID, req, querier, snapshots, nil)
}

func ReconcileBillingOrderWithQuerierMetrics(ctx context.Context, store *gorm.DB, actor usersdto.Actor, orderID string, req AdminReconcileBillingRequest, querier TaskExecutorQuerier, snapshots TaskSnapshotReader, metrics *observability.Metrics) (BillingReviewResult, error) {
	result, err := reconcileBillingOrderWithQuerier(ctx, store, actor, orderID, req, querier, snapshots)
	recordBillingReviewAction(metrics, BillingReviewActionReconcile, result, err)
	return result, err
}

func reconcileBillingOrderWithQuerier(ctx context.Context, store *gorm.DB, actor usersdto.Actor, orderID string, req AdminReconcileBillingRequest, querier TaskExecutorQuerier, snapshots TaskSnapshotReader) (BillingReviewResult, error) {
	if err := requireTaskSnapshots(snapshots); err != nil {
		return BillingReviewResult{}, err
	}
	if err := requireBillingAdmin(actor); err != nil {
		return BillingReviewResult{}, err
	}
	orderID = strings.TrimSpace(orderID)
	note := strings.TrimSpace(req.Note)
	if orderID == "" {
		return BillingReviewResult{}, kernel.BadRequest("账单 ID 无效")
	}
	if note == "" {
		return BillingReviewResult{}, kernel.BadRequest("请填写核对依据")
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
	}
	if store != nil {
		store = store.WithContext(ctx)
	}

	preview, err := billingrepository.NewStore(store).WithContext(ctx).GetBillingOrder(orderID)
	if err != nil {
		return BillingReviewResult{}, err
	}
	if preview == nil {
		return BillingReviewResult{}, kernel.NotFound("账单不存在")
	}
	previewTask, err := snapshots.Get(store, preview.TaskID)
	if err != nil {
		return BillingReviewResult{}, err
	}
	if err := requireReviewVersion(req.ReviewVersion, decideBillingReview(preview, previewTask).ReviewVersion); err != nil {
		return BillingReviewResult{}, err
	}

	query := TaskExecutorQueryResult{Kind: TaskQueryNoExecutor, Message: queryKindMessage(TaskQueryNoExecutor, "")}
	if previewTask != nil {
		if querier == nil {
			query = TaskExecutorQueryResult{Kind: TaskQueryNoExecutor, Message: queryKindMessage(TaskQueryNoExecutor, "")}
		} else {
			query, err = querier.QueryTask(ctx, TaskExecutorQueryRequest{
				TaskID: previewTask.ID, UserID: preview.UserID, ExecutionKind: previewTask.ExecutionKind,
				ProviderRequestID: firstNonBlankText(previewTask.ProviderRequestID, preview.ProviderRequestID),
				BillingOrderID:    preview.ID,
			})
			if err != nil {
				query = TaskExecutorQueryResult{Kind: TaskQueryFailed, Message: queryKindMessage(TaskQueryFailed, "")}
			} else if strings.TrimSpace(query.Kind) == "" {
				query.Kind = TaskQueryFailed
				query.Message = queryKindMessage(TaskQueryFailed, query.Message)
			} else {
				query.Message = queryKindMessage(query.Kind, query.Message)
			}
		}
	}

	var result BillingReviewResult
	err = store.Transaction(func(tx *gorm.DB) error {
		order, task, lockErr := lockBillingReviewTargets(tx, snapshots, orderID)
		if lockErr != nil {
			return lockErr
		}
		decision := decideBillingReview(order, task)
		if versionErr := requireReviewVersion(req.ReviewVersion, decision.ReviewVersion); versionErr != nil {
			return versionErr
		}
		applied, applyErr := applyReconcileLocked(tx, snapshots, actor, order, task, note, query)
		if applyErr != nil {
			return applyErr
		}
		result = applied
		return nil
	})
	return result, err
}

func applyReconcileLocked(tx *gorm.DB, snapshots TaskSnapshotReader, actor usersdto.Actor, order *billingdto.BillingOrder, task *taskreview.Snapshot, note string, query TaskExecutorQueryResult) (BillingReviewResult, error) {
	attach := func(result BillingReviewResult, err error) (BillingReviewResult, error) {
		result.QueryKind = query.Kind
		result.QueryMessage = query.Message
		return result, err
	}
	switch order.Status {
	case billingdto.BillingStatusSettled:
		result, err := reviewResultFromLocked(tx, snapshots, order, "unchanged", "already_settled", "账单已结算，无需重复处理")
		return attach(result, err)
	case billingdto.BillingStatusRefunded:
		result, err := reviewResultFromLocked(tx, snapshots, order, "unchanged", "already_refunded", "账单已退款，补扣须走 restore-refunded")
		return attach(result, err)
	case billingdto.BillingStatusUncertain:
		if err := recordReconcileAudit(tx, actor, order, note, "uncertain"); err != nil {
			return BillingReviewResult{}, err
		}
		result, err := reviewResultFromLocked(tx, snapshots, order, "review", "uncertain", firstNonBlankText(query.Message, "账单待人工核对，请按证据结算或退款"))
		return attach(result, err)
	}

	if query.Kind == TaskQueryUnsupported || query.Kind == TaskQueryUnauthorized || query.Kind == TaskQueryFailed || query.Kind == TaskQueryPending {
		if err := recordReconcileAudit(tx, actor, order, note, query.Kind); err != nil {
			return BillingReviewResult{}, err
		}
		result, err := reviewResultFromLocked(tx, snapshots, order, "processing", query.Kind, query.Message)
		return attach(result, err)
	}

	decision := decideBillingReview(order, task)
	if decision.TaskActive {
		if err := recordReconcileAudit(tx, actor, order, note, "active"); err != nil {
			return BillingReviewResult{}, err
		}
		result, err := reviewResultFromLocked(tx, snapshots, order, "processing", "task_active", firstNonBlankText(query.Message, "任务仍在执行，已记录核查，未改账"))
		return attach(result, err)
	}

	if queryResultTerminal(query) {
		if query.Status != billingdto.TaskOutcomeSucceeded && !queryFailureSafeToFinalize(query.Evidence) {
			reason := "查单终态但证据不足，已转人工核查，未猜测退款"
			if err := markLockedOrderUncertain(tx, order, reason); err != nil {
				return BillingReviewResult{}, err
			}
			if err := recordReconcileAudit(tx, actor, order, note, "query_evidence_missing"); err != nil {
				return BillingReviewResult{}, err
			}
			result, err := reviewResultFromLocked(tx, snapshots, order, "review", "query_evidence_missing", reason)
			return attach(result, err)
		}
		outcome := billingdto.TaskSettlementOutcome{
			Status:            query.Status,
			ProviderRequestID: firstNonBlankText(query.ProviderRequestID, order.ProviderRequestID),
			Evidence:          query.Evidence,
		}
		if err := (SettlementSources{}).FinalizeTaskOutcomeInTx(tx, order.ID, outcome); err != nil {
			return BillingReviewResult{}, err
		}
		return finishReconcileAfterFinalize(tx, snapshots, actor, order.ID, note, query)
	}

	if task != nil && taskIsTerminal(task.Status) {
		outcome := billingdto.TaskSettlementOutcome{
			Status:            task.Status,
			ProviderRequestID: firstNonBlankText(task.ProviderRequestID, order.ProviderRequestID),
			Evidence:          billingdto.DecodeSettlementEvidence(task.SettlementEvidenceJSON),
		}
		if err := (SettlementSources{}).FinalizeTaskOutcomeInTx(tx, order.ID, outcome); err != nil {
			return BillingReviewResult{}, err
		}
		return finishReconcileAfterFinalize(tx, snapshots, actor, order.ID, note, query)
	}

	if task == nil {
		reason := "账单缺少可核对任务，已转人工核查"
		if order.Status == billingdto.BillingStatusReserved || order.Status == billingdto.BillingStatusRunning {
			if err := markLockedOrderUncertain(tx, order, reason); err != nil {
				return BillingReviewResult{}, err
			}
		}
		if err := recordReconcileAudit(tx, actor, order, note, "missing_task"); err != nil {
			return BillingReviewResult{}, err
		}
		result, err := reviewResultFromLocked(tx, snapshots, order, "review", "missing_task", reason)
		return attach(result, err)
	}

	if err := recordReconcileAudit(tx, actor, order, note, "pending"); err != nil {
		return BillingReviewResult{}, err
	}
	result, err := reviewResultFromLocked(tx, snapshots, order, "processing", "task_pending", firstNonBlankText(query.Message, "任务状态尚未终结，已记录核查，未改账"))
	return attach(result, err)
}

func finishReconcileAfterFinalize(tx *gorm.DB, snapshots TaskSnapshotReader, actor usersdto.Actor, orderID, note string, query TaskExecutorQueryResult) (BillingReviewResult, error) {
	latest, loadErr := billingrepository.LockBillingOrder(tx, orderID)
	if loadErr != nil {
		return BillingReviewResult{}, loadErr
	}
	if err := recordReconcileAudit(tx, actor, latest, note, latest.Status); err != nil {
		return BillingReviewResult{}, err
	}
	msg := "已按任务终态证据收敛账单"
	if latest.Status == billingdto.BillingStatusUncertain {
		msg = "证据不足或结果未知，账单已转待核对"
	}
	result, err := reviewResultFromLocked(tx, snapshots, latest, latest.Status, "", msg)
	result.QueryKind = query.Kind
	result.QueryMessage = query.Message
	return result, err
}

func recordReconcileAudit(tx *gorm.DB, actor usersdto.Actor, order *billingdto.BillingOrder, note, stage string) error {
	if err := billingrepository.UpdateBillingOrderResolutionInTx(tx, order.ID, actor.ID, note); err != nil {
		return err
	}
	return audit.AppendAdminAudit(tx, actor.ID, "billing_order.reconcile", "billing_order", order.ID, "管理员核查计费订单", map[string]any{
		"orderId": order.ID, "status": order.Status, "stage": stage, "note": note,
	})
}
