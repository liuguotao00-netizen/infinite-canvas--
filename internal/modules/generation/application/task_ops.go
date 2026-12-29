package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	billingdto "mfncanvas/internal/modules/billing/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storagesvc "mfncanvas/internal/modules/storage/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// TaskSummaryForOutput 把一条任务投影成公开读模型，并带上关联账单。
func (svc Service) TaskSummaryForOutput(task *generationdto.Task) generationsvc.TaskSummary {
	if task == nil {
		return generationsvc.TaskSummary{}
	}
	var order *generationdto.BillingOrderView
	if id := strings.TrimSpace(task.BillingOrderID); id != "" && svc.deps.Billing.GetBillingOrder != nil {
		loaded, err := svc.deps.Billing.GetBillingOrder(svc.store, id)
		if err == nil {
			order = loaded
		}
	}
	return taskSummaryForOutput(*task, order)
}

// TaskSummariesForOutput 批量投影公开读模型。
func (svc Service) TaskSummariesForOutput(tasks []generationdto.Task) []generationsvc.TaskSummary {
	orderIDs := make([]string, 0, len(tasks))
	seen := make(map[string]struct{}, len(tasks))
	for i := range tasks {
		id := strings.TrimSpace(tasks[i].BillingOrderID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		orderIDs = append(orderIDs, id)
	}
	orders := map[string]*generationdto.BillingOrderView{}
	if len(orderIDs) > 0 {
		// 优先单次批量拉取全部关联账单，消除任务分页列表循环 N+1 查询；未注入时回退去重逐条读取。
		if svc.deps.Billing.BatchGetBillingOrders != nil {
			if loaded, err := svc.deps.Billing.BatchGetBillingOrders(svc.store, orderIDs); err == nil && loaded != nil {
				orders = loaded
			}
		} else if svc.deps.Billing.GetBillingOrder != nil {
			for _, id := range orderIDs {
				order, err := svc.deps.Billing.GetBillingOrder(svc.store, id)
				if err != nil || order == nil {
					continue
				}
				orders[id] = order
			}
		}
	}
	result := make([]generationsvc.TaskSummary, 0, len(tasks))
	for i := range tasks {
		order := orders[strings.TrimSpace(tasks[i].BillingOrderID)]
		result = append(result, taskSummaryForOutput(tasks[i], order))
	}
	return result
}

func taskSummaryForOutput(task generationdto.Task, order *generationdto.BillingOrderView) generationsvc.TaskSummary {
	input := generationsvc.ParseTaskInputMap(task.InputJSON)
	exec := generationsvc.ParseTaskExecEnvelope(task.InputJSON)
	result := generationsvc.PublicResultMap(task.ResultJSON)
	text := kernel.FirstNonBlankRaw(strings.TrimSpace(task.TextDraft), generationsvc.TaskResultString(result, "text"))
	outputs := taskOutputsFromResult(task.Type, result)
	summary := generationsvc.TaskSummary{
		ID:                        task.ID,
		ProjectID:                 task.ProjectID,
		Type:                      task.Type,
		Status:                    task.Status,
		Stage:                     task.Stage,
		MediaStage:                task.MediaStage,
		CanRecoverMedia:           strings.TrimSpace(task.MediaRecoveryJSON) != "" && task.Status == taskstate.TaskStatusFailed,
		Progress:                  task.Progress,
		Prompt:                    storagesvc.TruncateRunes(task.Prompt, generationsvc.TaskSummaryPromptRuneLimit),
		Operation:                 task.Operation,
		Provider:                  task.Provider,
		Model:                     task.Model,
		ProviderRequestID:         task.ProviderRequestID,
		ProviderCancelStatus:      task.ProviderCancelStatus,
		ProviderCancelError:       strings.TrimSpace(task.ProviderCancelError),
		ProviderCancelAttempts:    task.ProviderCancelAttempts,
		ProviderCancelRequestedAt: task.ProviderCancelRequestedAt,
		ProviderCancelledAt:       task.ProviderCancelledAt,
		Source:                    kernel.FirstNonBlankRaw(exec.Source, generationsvc.TaskInputString(input, "source")),
		SourceID:                  kernel.FirstNonBlankRaw(exec.SourceID, generationsvc.TaskInputString(input, "sourceId")),
		Text:                      text,
		ResultJSON:                generationsvc.MarshalPublicResult(result),
		ResultState:               generationsvc.TaskResultState(task.Status, task.Type, text, outputs),
		Outputs:                   outputs,
		Attempts:                  task.Attempts,
		StartedAt:                 task.StartedAt,
		CompletedAt:               task.CompletedAt,
		CreatedAt:                 task.CreatedAt,
		UpdatedAt:                 task.UpdatedAt,
		ClientContext:             taskClientContext(input, exec),
	}
	if task.Status == taskstate.TaskStatusFailed {
		if strings.TrimSpace(task.Error) != "" {
			summary.Error = generationsvc.SafeTaskErrorMessage(task.Error)
		}
	}
	if order != nil {
		summary.Billing = taskBillingSummary(*order)
		if summary.ProviderRequestID == "" {
			summary.ProviderRequestID = strings.TrimSpace(order.ProviderRequestID)
		}
	}
	summary.TaskFacts = taskFactsForOutput(task)
	return summary
}

func taskFactsForOutput(task generationdto.Task) *generationsvc.TaskFactsSummary {
	var diagnostic generationdto.TaskExecutionDiagnostic
	if strings.TrimSpace(task.ExecutionDiagnosticJSON) != "" {
		_ = json.Unmarshal([]byte(task.ExecutionDiagnosticJSON), &diagnostic)
	} else if task.Diagnostic != nil {
		diagnostic = *task.Diagnostic
	}
	if diagnostic.Code == "" && diagnostic.SubmissionOutcome == "" && diagnostic.DiagnosticID == "" {
		if task.Status != taskstate.TaskStatusFailed && task.Status != taskstate.TaskStatusCancelled {
			return nil
		}
	}
	canRetry := strings.TrimSpace(diagnostic.RetryClass) != "" && !strings.Contains(strings.ToLower(diagnostic.RetryClass), "reconcile") && !diagnostic.TaskSubmitted
	safeMessage := ""
	if raw := kernel.FirstNonBlankRaw(diagnostic.SafeMessage, task.Error); strings.TrimSpace(raw) != "" {
		safeMessage = generationsvc.SafeTaskErrorMessage(raw)
	}
	return &generationsvc.TaskFactsSummary{
		Code:              diagnostic.Code,
		SubmissionOutcome: diagnostic.SubmissionOutcome,
		RetryClass:        diagnostic.RetryClass,
		DiagnosticID:      kernel.FirstNonBlankRaw(diagnostic.DiagnosticID, task.ID),
		SafeMessage:       safeMessage,
		TaskSubmitted:     diagnostic.TaskSubmitted,
		CanRetry:          canRetry,
	}
}

func taskBillingSummary(order generationdto.BillingOrderView) *generationsvc.TaskBillingSummary {
	amount := order.AmountMicrocredits
	if amount == 0 {
		amount = order.ReservedAmountMicrocredits
	}
	reserved := order.ReservedAmountMicrocredits
	if reserved == 0 {
		reserved = amount
	}
	summary := &generationsvc.TaskBillingSummary{
		AmountMicrocredits:   amount,
		ReservedMicrocredits: reserved,
		RefundedMicrocredits: order.RefundedAmountMicrocredits,
		Status:               order.Status,
	}
	if order.Status == "settled" {
		charged := order.ActualAmountMicrocredits
		summary.ChargedMicrocredits = &charged
	}
	return summary
}

func taskClientContext(input map[string]any, exec generationsvc.TaskExecEnvelope) *generationsvc.TaskClientContext {
	nodeID := kernel.FirstNonBlankRaw(exec.NodeID, generationsvc.TaskInputString(input, "nodeId"))
	batchID, batchIndex, batchCount := generationsvc.TaskBatchFields(input)
	if nodeID == "" && batchID == "" {
		return nil
	}
	ctx := &generationsvc.TaskClientContext{NodeID: nodeID}
	if batchID != "" {
		ctx.BatchID = batchID
		ctx.BatchIndex = batchIndex
		ctx.BatchCount = batchCount
	}
	return ctx
}

func taskOutputsFromResult(taskType string, result map[string]any) []generationsvc.TaskOutputSummary {
	if len(result) == 0 {
		return nil
	}
	rawMedia, _ := result["media"].([]any)
	if len(rawMedia) == 0 {
		return nil
	}
	fallbackKind := generationsvc.TaskOutputMediaType(taskType)
	outputs := make([]generationsvc.TaskOutputSummary, 0, len(rawMedia))
	for index, entry := range rawMedia {
		item, _ := entry.(map[string]any)
		if item == nil {
			continue
		}
		kind := kernel.FirstNonBlankRaw(generationsvc.TaskResultString(item, "mediaType"), fallbackKind)
		if kind == "" {
			continue
		}
		outputs = append(outputs, generationsvc.TaskOutputSummary{
			OutputIndex:         index,
			MediaType:           kind,
			ProviderArtifactRef: generationsvc.TaskResultString(item, "storageKey"),
		})
	}
	return outputs
}

// GetTask 读取当前用户任务；工作流任务 ID 走注入的工作流查询端口。
func (svc Service) GetTask(ctx context.Context, actor Actor, id string) (*generationsvc.CreateTaskResult, error) {
	store := svc.store
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, kernel.BadRequest("缺少任务 ID")
	}
	resolved, resolveErr := svc.resolveOwnedTaskID(actor.ID, id)
	if resolveErr != nil {
		return nil, resolveErr
	}
	task, found, err := generationrepository.NewStore(store).GetOwnedTaskForUser(actor.ID, resolved)
	if err != nil {
		return nil, err
	}
	if !found || task == nil {
		return nil, kernel.BadRequest("任务不存在")
	}
	if task.ExecutionKind == "workflow" && svc.deps.Workflows.QueryWorkflow != nil {
		if _, err := svc.deps.Workflows.QueryWorkflow(store, ctx, actor, task.ID); err != nil {
			notFound := svc.deps.Workflows.WorkflowTaskNotFound != nil && svc.deps.Workflows.WorkflowTaskNotFound(err)
			if !notFound {
				return nil, err
			}
		}
		task, found, err = generationrepository.NewStore(store).GetOwnedTaskForUser(actor.ID, task.ID)
		if err != nil {
			return nil, err
		}
		if !found || task == nil {
			return nil, kernel.BadRequest("任务不存在")
		}
	}
	return &generationsvc.CreateTaskResult{Type: task.Type, Task: svc.TaskSummaryForOutput(task)}, nil
}

// ListTasksPublic 按类型/来源/状态列出当前用户统一任务。
func (svc Service) ListTasksPublic(query generationdto.TaskListQuery) ([]generationsvc.TaskSummary, error) {
	store := svc.store
	userID := strings.TrimSpace(query.UserID)
	cleanedTypes := generationsvc.CleanTaskQueryValues(query.Types)
	if len(cleanedTypes) == 0 {
		cleanedTypes = []string{"canvas_image", "canvas_video", "video", "canvas_audio", "canvas_text"}
	}
	statuses, matchNone, err := generationsvc.ResolveTaskListStatuses(query.ActiveOnly, query.Statuses)
	if err != nil {
		return nil, kernel.BadRequest(err.Error())
	}
	if matchNone {
		return []generationsvc.TaskSummary{}, nil
	}
	limit := query.PageSize
	if limit <= 0 {
		limit = query.Limit
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	page := query.Page
	if page <= 0 {
		page = 1
	}
	offset := (page - 1) * limit
	// projectId/source/status 过滤全部下推到 SQL，避免先截断再在内存过滤导致漏数据。
	rows, err := generationrepository.NewStore(store).ListUserTasksFiltered(userID, cleanedTypes, generationsvc.CleanTaskQueryValues(query.Sources), statuses, strings.TrimSpace(query.ProjectID), offset, limit)
	if err != nil {
		return nil, err
	}
	return svc.TaskSummariesForOutput(rows), nil
}

// GetUserTask 读取当前用户可见任务原始记录（文本事件流等公开用例使用）。
func (svc Service) GetUserTask(userID, id string) (*generationdto.Task, bool, error) {
	resolved, err := svc.resolveOwnedTaskID(userID, id)
	if err != nil {
		return nil, false, err
	}
	return generationrepository.NewStore(svc.store).GetOwnedTaskForUser(strings.TrimSpace(userID), resolved)
}

// resolveOwnedTaskID 先按服务器任务 ID 定位，找不到再按前端占位 client_task_id 映射。
func (svc Service) resolveOwnedTaskID(userID, id string) (string, error) {
	userID = strings.TrimSpace(userID)
	id = strings.TrimSpace(id)
	if id == "" {
		return "", nil
	}
	store := generationrepository.NewStore(svc.store)
	if task, found, err := store.GetTaskForUser(userID, id); err != nil {
		return "", err
	} else if found && task != nil {
		return task.ID, nil
	}
	if mapped, found, err := store.GetTaskByClientTaskID(userID, id); err != nil {
		return "", err
	} else if found && mapped != nil {
		return mapped.ID, nil
	}
	return id, nil
}

// ListTaskTextDeltas 返回 sequence 大于 after 的文本增量，最多 1000 条。
func (svc Service) ListTaskTextDeltas(userID, taskID string, after int64) ([]generationdto.TaskTextDelta, error) {
	return generationrepository.NewStore(svc.store).ListTaskTextDeltas(userID, taskID, after, 1000)
}

// BatchTasksPublic 按 ID 批量读取当前用户统一任务。
func (svc Service) BatchTasksPublic(query generationdto.TaskBatchQuery) ([]generationsvc.TaskSummary, error) {
	rows, err := generationrepository.NewStore(svc.store).BatchUserTasks(strings.TrimSpace(query.UserID), query.IDs)
	if err != nil {
		return nil, err
	}
	return svc.TaskSummariesForOutput(rows), nil
}

// DeleteTaskPublic 将当前用户任务从历史移除：写 user_hidden_at，不取消、不退款。
func (svc Service) DeleteTaskPublic(userID, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return kernel.BadRequest("缺少任务 ID")
	}
	resolved, resolveErr := svc.resolveOwnedTaskID(userID, id)
	if resolveErr != nil {
		return resolveErr
	}
	if err := generationrepository.NewStore(svc.store).HideTaskForUser(strings.TrimSpace(userID), resolved); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return kernel.BadRequest("任务不存在")
		}
		return err
	}
	return nil
}

// CancelTask 取消当前用户任务：任务取消终态与账单终态同事务收敛；
// 已提交上游的任务进入上游取消对账，绝不立即退款或转待核对之外的状态。
func (svc Service) CancelTask(actor Actor, id string) error {
	return svc.cancelTaskWithBilling(actor.ID, id, actor.ID)
}

func (svc Service) cancelTaskWithBilling(userID, id, actorID string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return kernel.BadRequest("缺少任务 ID")
	}
	resolved, resolveErr := svc.resolveOwnedTaskID(userID, id)
	if resolveErr != nil {
		return resolveErr
	}
	id = resolved
	store := svc.store
	var task *generationdto.Task
	var previousStatus taskstate.TaskStatus
	var class taskstate.Submission
	changed := false
	orderID := ""
	if existing, found, readErr := generationrepository.NewStore(store).GetTaskForUser(userID, id); readErr != nil {
		return readErr
	} else if found && existing != nil {
		orderID = existing.BillingOrderID
	}
	txErr := store.Transaction(func(tx *gorm.DB) error {
		if lockErr := svc.lockTaskSettlementAccountTx(tx, orderID); lockErr != nil {
			return lockErr
		}
		cancelled, prior, didChange, err := generationrepository.NewStore(tx).CancelTaskForUser(userID, id, actorID)
		if err != nil {
			return err
		}
		task, previousStatus, changed = cancelled, prior, didChange
		if task == nil || !changed {
			return nil
		}
		class = taskstate.ClassifySubmission(previousStatus, task.ProviderDispatchState, task.ProviderRequestID)
		evidence := svc.baseSettlementEvidence(tx, task)
		evidence.SubmissionOutcome = string(class)
		evidence.ProviderSubmitted = class == taskstate.SubmissionSubmitted
		task.SettlementEvidenceJSON = billingdto.EncodeSettlementEvidence(evidence)
		if err := generationrepository.UpdateTaskSettlementEvidenceInTx(tx, task.ID, task.SettlementEvidenceJSON); err != nil {
			return err
		}
		if class == taskstate.SubmissionSubmitted {
			// 已提交上游：等待 provider-cancellation worker 对账后确认退款或待核对。
			return nil
		}
		// 未提交直接退款；结果未知（同步请求在途、运行中无上游 ID）一律待核对，绝不静默退款。
		return svc.finalizeTaskOutcomeInTx(tx, task.BillingOrderID, billingdto.TaskSettlementOutcome{
			Status: billingdto.TaskOutcomeCancelled, Reason: "任务已取消", ProviderRequestID: task.ProviderRequestID, Evidence: evidence,
			Review: !taskstate.DirectRefundAllowed(class, false),
		})
	})
	if txErr != nil {
		return txErr
	}
	if task == nil {
		return kernel.BadRequest("任务不存在")
	}
	if changed {
		svc.afterTaskTerminalCommit(task.ID, task.Type, previousStatus, taskstate.TaskStatusCancelled)
		if class == taskstate.SubmissionSubmitted {
			cancelCtx, cancel := kernel.BoundedContext(20 * time.Second)
			defer cancel()
			if err := svc.requestProviderCancellation(store, cancelCtx, task); err != nil {
				return err
			}
		}
		if task.Type == "canvas_text" && svc.deps.Runtime.NotifyTerminal != nil {
			svc.deps.Runtime.NotifyTerminal(task.ID, true)
		}
	}
	return nil
}

// StopCanvasTask 取消统一任务：按服务器 ID 或 client_task_id 定位，再按执行归属取消。
func (svc Service) StopCanvasTask(input generationdto.CanvasTaskStopInput) (bool, error) {
	source := strings.TrimSpace(input.Source)
	if source == "" {
		source = "canvas"
	}
	if source != "canvas" && (input.Kind != "video" || source != "video-workbench") {
		return false, errors.New("不支持的任务来源")
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		return false, errors.New("缺少任务 ID")
	}
	resolved, mapErr := svc.resolveOwnedTaskID(input.UserID, id)
	if mapErr != nil {
		return false, mapErr
	}
	id = resolved
	if err := svc.cancelTaskWithBilling(input.UserID, id, input.UserID); err != nil {
		return false, err
	}
	latest, found, err := generationrepository.NewStore(svc.store).GetTaskForUser(input.UserID, id)
	if err != nil {
		return false, err
	}
	if !found || latest == nil {
		return false, nil
	}
	return latest.Status == taskstate.TaskStatusCancelled, nil
}

// RecoverTaskMedia 把保存失败且仍有地址检查点的任务重新排队下载。
func (svc Service) RecoverTaskMedia(input generationdto.MediaRecoveryInput) (*generationdto.Task, error) {
	task, found, err := generationrepository.NewStore(svc.store).GetTaskForUser(strings.TrimSpace(input.UserID), strings.TrimSpace(input.TaskID))
	if err != nil {
		return nil, err
	}
	if !found || task == nil {
		return nil, kernel.BadRequest("任务不存在")
	}
	if strings.TrimSpace(task.MediaRecoveryJSON) == "" {
		return nil, kernel.BadRequest("该任务没有可恢复的作品，请先核对上游结果")
	}
	switch task.Status {
	case taskstate.TaskStatusRunning, taskstate.TaskStatusQueued, taskstate.TaskStatusSucceeded:
		return task, nil
	case taskstate.TaskStatusFailed:
	default:
		return nil, kernel.BadRequest("仅保存失败的作品可以恢复")
	}
	if strings.TrimSpace(task.BillingOrderID) != "" && svc.deps.Billing.GetBillingOrder != nil {
		order, orderErr := svc.deps.Billing.GetBillingOrder(svc.store, task.BillingOrderID)
		if orderErr != nil {
			return nil, orderErr
		}
		if order == nil || order.UserID != task.UserID || (order.TaskID != "" && order.TaskID != task.ID) {
			return nil, kernel.BadRequest("任务与计费订单归属不一致")
		}
		if order.Status == "refunded" {
			return nil, kernel.BadRequest("原任务已退款，不会自动重新扣费")
		}
	}
	checkpoint, err := generationsvc.DecodeMediaCheckpoint(task)
	if err != nil {
		return nil, err
	}
	if checkpoint.ManualAttempts >= 3 {
		return nil, kernel.BadRequest("已达到重试保存上限，请联系管理员核对渠道结果")
	}
	if !checkpoint.LastManualAt.IsZero() && time.Since(checkpoint.LastManualAt) < time.Minute {
		return nil, kernel.BadRequest("请稍后再试，重试保存间隔至少一分钟")
	}
	checkpoint.ManualAttempts++
	checkpoint.LastManualAt = time.Now()
	checkpoint.Attempts = len(generationsvc.MediaRecoveryDelays())
	encoded, err := generationsvc.EncodeMediaCheckpoint(checkpoint)
	if err != nil {
		return nil, err
	}
	if err := generationrepository.NewStore(svc.store).RequeueTaskMediaRecovery(task, encoded); err != nil {
		if errors.Is(err, generationrepository.ErrTaskStateConflict) {
			if latest, ok, readErr := generationrepository.NewStore(svc.store).GetTaskForUser(task.UserID, task.ID); readErr == nil && ok && latest != nil && (latest.Status == taskstate.TaskStatusQueued || latest.Status == taskstate.TaskStatusRunning || latest.Status == taskstate.TaskStatusSucceeded) {
				return latest, nil
			}
		}
		return nil, err
	}
	if svc.deps.Runtime.Wake != nil {
		svc.deps.Runtime.Wake()
	}
	next, ok, err := generationrepository.NewStore(svc.store).GetTaskForUser(task.UserID, task.ID)
	if err != nil {
		return nil, err
	}
	if !ok || next == nil {
		return nil, kernel.BadRequest("任务不存在")
	}
	return next, nil
}

// AdminRecoverTaskMedia 由管理员把“作品已生成但保存失败”的任务重新排队保存。
// 与用户重试不同：不受手动次数限制，重新给满自动重试窗口，并且可以处理已退款订单。
// 订单已退款时必须明确选择补扣（charge）或免除（waive）。用户恢复不会重新扣费。
func (svc Service) AdminRecoverTaskMedia(actor Actor, logID, refundedBilling string) (*generationdto.Task, error) {
	if err := svc.requireAdmin(actor); err != nil {
		return nil, err
	}
	if svc.deps.Logs.LookupLogTask == nil {
		return nil, kernel.BadRequest("日志查询能力未配置")
	}
	taskID, logUserID, found, err := svc.deps.Logs.LookupLogTask(svc.store, strings.TrimSpace(logID))
	if err != nil {
		return nil, err
	}
	if !found || strings.TrimSpace(taskID) == "" {
		return nil, kernel.BadRequest("该请求没有关联任务")
	}
	task, err := generationrepository.NewStore(svc.store).GetTask(taskID)
	if err != nil {
		return nil, err
	}
	if task == nil {
		return nil, kernel.BadRequest("任务不存在")
	}
	if task.UserID != logUserID {
		return nil, kernel.BadRequest("请求与任务归属不一致")
	}
	if strings.TrimSpace(task.MediaRecoveryJSON) == "" {
		return nil, kernel.BadRequest("该任务没有作品恢复信息，请改用查询上游或 URL 转存")
	}
	switch task.Status {
	case taskstate.TaskStatusQueued, taskstate.TaskStatusRunning, taskstate.TaskStatusSucceeded:
		return task, nil
	case taskstate.TaskStatusFailed:
	default:
		return nil, kernel.BadRequest("仅保存失败的作品可以恢复")
	}
	refundedBilling = strings.TrimSpace(refundedBilling)
	if strings.TrimSpace(task.BillingOrderID) != "" && svc.deps.Billing.GetBillingOrder != nil {
		order, orderErr := svc.deps.Billing.GetBillingOrder(svc.store, task.BillingOrderID)
		if orderErr != nil {
			return nil, orderErr
		}
		if order == nil || order.UserID != task.UserID || (order.TaskID != "" && order.TaskID != task.ID) {
			return nil, kernel.BadRequest("任务与计费订单归属不一致")
		}
		action, actionErr := adminRefundedBillingAction(order.Status, refundedBilling)
		if actionErr != nil {
			return nil, actionErr
		}
		refundedBilling = action
	} else {
		refundedBilling = ""
	}
	checkpoint, err := generationsvc.DecodeMediaCheckpoint(task)
	if err != nil {
		return nil, err
	}
	checkpoint.Attempts = 0
	checkpoint.StartedAt = time.Now()
	checkpoint.RefundedBilling = refundedBilling
	if refundedBilling == generationsvc.RefundedBillingCharge {
		checkpoint.ActorID = strings.TrimSpace(actor.ID)
		checkpoint.ActorRole = strings.TrimSpace(actor.Role)
	} else {
		checkpoint.ActorID = ""
		checkpoint.ActorRole = ""
	}
	encoded, err := generationsvc.EncodeMediaCheckpoint(checkpoint)
	if err != nil {
		return nil, err
	}
	if err := generationrepository.NewStore(svc.store).RequeueTaskMediaRecovery(task, encoded); err != nil {
		if errors.Is(err, generationrepository.ErrTaskStateConflict) {
			if latest, readErr := generationrepository.NewStore(svc.store).GetTask(task.ID); readErr == nil && latest != nil && (latest.Status == taskstate.TaskStatusQueued || latest.Status == taskstate.TaskStatusRunning || latest.Status == taskstate.TaskStatusSucceeded) {
				return latest, nil
			}
			return nil, kernel.BadRequest("任务状态已变化，请刷新后重试")
		}
		return nil, err
	}
	next, err := generationrepository.NewStore(svc.store).GetTask(task.ID)
	if err != nil {
		return nil, err
	}
	if next == nil {
		return nil, kernel.BadRequest("任务不存在")
	}
	if svc.deps.Runtime.Wake != nil {
		svc.deps.Runtime.Wake()
	}
	return next, nil
}

func adminRefundedBillingAction(orderStatus, requested string) (string, error) {
	if orderStatus != "refunded" {
		return "", nil
	}
	switch strings.TrimSpace(requested) {
	case generationsvc.RefundedBillingCharge, generationsvc.RefundedBillingWaive:
		return strings.TrimSpace(requested), nil
	default:
		return "", kernel.BadRequest("原订单已退款，请选择恢复后补扣或免除扣费")
	}
}
