package application

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	taskstate "mfncanvas/internal/shared/taskstate"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	"mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"
)

// PreparedWorkflow 是工作流任务预建阶段的结果：任务记录与计费预占已同事务提交，尚未发起任何上游网络调用。
type PreparedWorkflow struct {
	TaskID   string
	Existing bool
	Result   workflowssvc.WorkflowTaskResult
}

type resolvedWorkflowExecution struct {
	provider  string
	modelKey  string
	modelName string
	overrides []workflowssvc.WorkflowOverride
}

func resolveWorkflowExecution(entry WorkflowEntry, row ChannelModel, input workflowssvc.WorkflowRunInput) (resolvedWorkflowExecution, error) {
	provider := workflowssvc.WorkflowProviderFromProtocol(row.Protocol)
	if provider == "" {
		provider = strings.ToLower(strings.TrimSpace(entry.Provider))
	}
	if provider != "runninghub" && provider != "comfyui" {
		return resolvedWorkflowExecution{}, settingsBadRequest("工作流协议无效")
	}
	if provider == "comfyui" && strings.ToLower(strings.TrimSpace(entry.Kind)) != "workflow" {
		return resolvedWorkflowExecution{}, settingsBadRequest("ComfyUI 只支持 Workflow 类型")
	}
	if input.ExpectedCapability != "" && input.ExpectedCapability != entry.Capability {
		return resolvedWorkflowExecution{}, settingsSafeMessage("工作流用途与当前生成入口不匹配")
	}
	overrides, err := ResolveWorkflowFields(entry, input)
	if err != nil {
		return resolvedWorkflowExecution{}, settingsSafeMessage(err.Error())
	}
	modelKey := channelssvc.AdminFirstNonEmpty(row.ModelKey, entry.WorkflowID)
	modelName := channelssvc.AdminFirstNonEmpty(modelKey, entry.Title)
	return resolvedWorkflowExecution{provider: provider, modelKey: modelKey, modelName: modelName, overrides: overrides}, nil
}

// PrepareChannelModelWorkflow 在调用方事务内预建任务记录并完成计费关联，不执行任何上游网络请求。
// 同时持久化不可变 WorkflowPlan（provider/模型/协议版本/渠道与 BridgeID/工作流参数/随机默认值），Submit 只读取该计划。
func (svc Service) PrepareChannelModelWorkflow(store *gorm.DB, ctx context.Context, actor Actor, channel channelsdto.ChannelRuntime, row ChannelModel, entry WorkflowEntry, input workflowssvc.WorkflowRunInput, billingOrderID string, credits float64) (PreparedWorkflow, error) {
	resolved, err := resolveWorkflowExecution(entry, row, input)
	if err != nil {
		return PreparedWorkflow{}, err
	}
	entry.Provider = resolved.provider
	planJSON, planErr := encodeWorkflowPlan(WorkflowPlan{
		Version: workflowPlanVersion, Provider: resolved.provider,
		Protocol: row.Protocol, ProtocolRelease: row.ProtocolRelease,
		ModelKey: resolved.modelKey, ModelName: resolved.modelName,
		ChannelID: channel.ID, ChannelName: channel.Name,
		ChannelKeyID: strings.TrimSpace(channel.SelectedKeyID), ChannelKeyMasked: strings.TrimSpace(channel.SelectedKeyMasked),
		ChannelBaseURL: channel.BaseURL, ChannelAPIFormat: channel.APIFormat,
		BridgeID: channel.BridgeID, Kind: entry.Kind, Capability: entry.Capability,
		Entry: entry, Input: input, Overrides: resolved.overrides,
	})
	if planErr != nil {
		return PreparedWorkflow{}, planErr
	}
	if key := strings.TrimSpace(input.IdempotencyKey); key != "" {
		if prior, found, lookupErr := generationsvc.GetTaskByIdempotency(store, actor.ID, key); lookupErr != nil {
			return PreparedWorkflow{}, lookupErr
		} else if found && prior != nil {
			if strings.TrimSpace(input.RequestHash) != "" && strings.TrimSpace(prior.RequestHash) != strings.TrimSpace(input.RequestHash) {
				return PreparedWorkflow{}, generationsvc.IdempotencyKeyConflict()
			}
			snapshot, _, snapErr := svc.workflowTaskSnapshot(store, actor.ID, prior.ID)
			if snapErr != nil {
				return PreparedWorkflow{}, snapErr
			}
			return PreparedWorkflow{TaskID: prior.ID, Existing: true, Result: snapshot.result}, nil
		}
	}
	taskID := workflowssvc.WorkflowTaskID(actor.ID, entry.Capability, "")
	if err := svc.createWorkflowTaskRecord(store, ctx, actor, taskID, channel, entry, input, billingOrderID, credits, resolved.modelKey, planJSON); err != nil {
		if key := strings.TrimSpace(input.IdempotencyKey); key != "" && generationsvc.IsTaskUniqueConstraintError(err) {
			if prior, found, lookupErr := generationsvc.GetTaskByIdempotency(store, actor.ID, key); lookupErr == nil && found && prior != nil {
				snapshot, _, snapErr := svc.workflowTaskSnapshot(store, actor.ID, prior.ID)
				if snapErr != nil {
					return PreparedWorkflow{}, snapErr
				}
				return PreparedWorkflow{TaskID: prior.ID, Existing: true, Result: snapshot.result}, nil
			}
		}
		return PreparedWorkflow{}, err
	}
	if strings.TrimSpace(billingOrderID) != "" && svc.deps.MarkBillingRunning != nil {
		// 预建阶段只推进账单 running，真实上游任务号等 RunningHub/Comfy 受理后再绑定。
		if err := svc.deps.MarkBillingRunning(store, billingOrderID, ""); err != nil {
			return PreparedWorkflow{}, err
		}
	}
	return PreparedWorkflow{
		TaskID: taskID,
		Result: workflowssvc.WorkflowTaskResult{ID: taskID, Status: "queued", Progress: 0},
	}, nil
}

// SubmitPreparedChannelModelWorkflow 在预建任务与计费事务提交后读取不可变计划执行上游提交；
// 无计划/计划损坏返回明确错误并使任务失败（未提交上游，走正常退款/待核对终态流程）。
func (svc Service) SubmitPreparedChannelModelWorkflow(store *gorm.DB, ctx context.Context, actor Actor, channel channelsdto.ChannelRuntime, row ChannelModel, entryArg WorkflowEntry, inputArg workflowssvc.WorkflowRunInput, taskID, billingOrderID string, credits float64) (result workflowssvc.WorkflowTaskResult, err error) {
	_ = row
	_ = credits
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return workflowssvc.WorkflowTaskResult{}, errors.New("工作流任务 ID 无效")
	}
	snapshot, found, lookupErr := svc.workflowTaskSnapshot(store, actor.ID, taskID)
	if lookupErr != nil {
		return workflowssvc.WorkflowTaskResult{}, lookupErr
	}
	if !found {
		return workflowssvc.WorkflowTaskResult{}, workflowssvc.ErrWorkflowTaskNotFound
	}
	plan, planErr := decodeWorkflowPlan(snapshot.planJSON)
	if planErr != nil {
		return workflowssvc.WorkflowTaskResult{}, errors.Join(planErr, svc.finishWorkflowTask(ctx, store, taskID, "failed", nil, planErr.Error()))
	}
	// 已发起或已终态的任务直接返回当前状态，保证重试幂等且不重复提交上游。
	if snapshot.result.Status != "queued" || strings.TrimSpace(snapshot.upstreamID) != "" || snapshot.dispatchState == taskstate.DispatchAccepted {
		return snapshot.result, nil
	}
	submitKey := strings.TrimSpace(taskID)
	if record, recErr := generationsvc.GetWorkflowTaskRecordByID(store, taskID); recErr == nil && record != nil && strings.TrimSpace(record.ProviderSubmitKey) != "" {
		submitKey = record.ProviderSubmitKey
	}
	entry := plan.Entry
	entry.Provider = plan.Provider
	input := plan.Input
	if input.ClientTaskID == "" {
		input.ClientTaskID = inputArg.ClientTaskID
	}
	channel.ID = plan.ChannelID
	channel.Name = plan.ChannelName
	channel.BridgeID = plan.BridgeID
	if strings.TrimSpace(plan.ChannelBaseURL) != "" {
		channel.BaseURL = plan.ChannelBaseURL
	}
	if strings.TrimSpace(plan.ChannelAPIFormat) != "" {
		channel.APIFormat = plan.ChannelAPIFormat
	}
	pinnedKeyID := kernel.FirstNonBlankRaw(strings.TrimSpace(snapshot.channelKeyID), strings.TrimSpace(plan.ChannelKeyID), strings.TrimSpace(channel.SelectedKeyID))
	if plan.Provider == "runninghub" && strings.TrimSpace(channel.APIKey) == "" && svc.deps.AcquireChannelRuntime != nil {
		if acquired, ok, acqErr := svc.deps.AcquireChannelRuntime(ctx, store, plan.ChannelID, channelssvc.KeySelectOptions{PinnedKeyID: pinnedKeyID}); acqErr == nil && ok {
			channel.APIKey = acquired.APIKey
			channel.SelectedKeyID = acquired.SelectedKeyID
			channel.SelectedKeyMasked = acquired.SelectedKeyMasked
			if strings.TrimSpace(channel.UploadAPIKey) == "" {
				channel.UploadAPIKey = acquired.UploadAPIKey
			}
		}
	}
	if strings.TrimSpace(channel.SelectedKeyID) == "" {
		channel.SelectedKeyID = pinnedKeyID
	}
	if strings.TrimSpace(channel.SelectedKeyMasked) == "" {
		channel.SelectedKeyMasked = kernel.FirstNonBlankRaw(strings.TrimSpace(snapshot.channelKeyMasked), strings.TrimSpace(plan.ChannelKeyMasked))
	}
	if billingOrderID == "" {
		billingOrderID = snapshot.billingOrderID
	}
	startedAt := time.Now()
	traceID, requestID, routeRun := "", "", 0
	if traceTask, traceErr := generationsvc.GetWorkflowTaskRecordByID(store, taskID); traceErr == nil && traceTask != nil {
		traceID, requestID, routeRun = traceTask.TraceID, traceTask.RequestID, traceTask.RouteRun
	}
	protocolPluginID, protocolPluginName, protocolPluginVersion, protocolProviderID := workflowLogProtocol(plan.Provider, plan.Protocol, plan.Capability, plan.ProtocolRelease)
	logInput := LogEntry{
		UserID: actor.ID, UserDisplayName: actor.Username, TaskID: taskID, TraceID: traceID, RequestID: requestID,
		RouteRun: routeRun, BillingOrderID: billingOrderID, Source: "workflow", Path: "/api/v1/tasks", Method: "POST",
		Model: plan.ModelKey, ChannelID: plan.ChannelID, ChannelName: plan.ChannelName,
		ChannelKeyID: channel.SelectedKeyID, ChannelKeyMasked: channel.SelectedKeyMasked,
		Capability: plan.Capability,
		Billable:   false, ProtocolPluginID: protocolPluginID, ProtocolPluginName: protocolPluginName,
		ProtocolPluginVersion: protocolPluginVersion, ProtocolProviderID: protocolProviderID,
	}
	defer func() {
		upstreamStatus := logInput.StatusCode
		logInput.DurationMs = time.Since(startedAt).Milliseconds()
		if err != nil {
			logInput.StatusCode, logInput.Error = 0, err.Error()
		} else {
			logInput.StatusCode = 200
		}
		response := map[string]any{"task": result}
		if upstreamStatus != 0 {
			response["upstreamHttpStatus"] = upstreamStatus
		}
		if logInput.ResponseBody != "" {
			response["responseBody"] = jsonOrString(logInput.ResponseBody)
		}
		if err != nil {
			response["error"] = err.Error()
		}
		encoded, _ := json.Marshal(response)
		logInput.ResponseBody = string(encoded)
		if id := strings.TrimSpace(result.ID); id != "" {
			logInput.TaskID = id
		}
		if svc.deps.LogAPICall != nil {
			logCtx, cancelLog := kernel.BoundedContext(10 * time.Second)
			_ = svc.deps.LogAPICall(store, logCtx, logInput)
			cancelLog()
		}
	}()
	if plan.Provider == "comfyui" {
		if baseURL := strings.TrimSpace(channel.BaseURL); baseURL != "" {
			logInput.UpstreamURL = baseURL
		} else if bridgeID := strings.TrimSpace(channel.BridgeID); bridgeID != "" {
			logInput.UpstreamURL = "comfyui-bridge://" + bridgeID
		}
		payload := comfyWorkflowPayload(entry, input, plan.Overrides)
		encoded, _ := json.Marshal(payload)
		logInput.RequestBody = string(workflowssvc.WorkflowLogJSON(string(encoded), ""))
		request, queueErr := svc.QueueComfyBridge(store, "system", "system", channel.BridgeID, taskID, plan.Capability, payload)
		if queueErr != nil {
			return workflowssvc.WorkflowTaskResult{}, errors.Join(queueErr, svc.finishWorkflowTaskWithReview(ctx, store, taskID, "failed", nil, queueErr.Error(), failureRejected))
		}
		logInput.RequestBody = string(workflowssvc.WorkflowLogJSON(request.PayloadJSON, ""))
		return workflowssvc.WorkflowTaskResult{ID: taskID, Status: "queued", Progress: 0}, nil
	}
	// RunningHub 先完成参考素材上传，仅在真正提交上游前一行才 CAS 写 sending；
	// 上传阶段失败或崩溃时任务保持未发送（pending），可安全自动退款，避免误落 uncertain。
	upstreamID, submitErr := svc.submitRunningHubTask(ctx, channel, entry, input, plan.Overrides, &logInput, func() error {
		return generationsvc.BeginWorkflowProviderDispatch(store, taskID, submitKey)
	})
	if submitErr != nil {
		if generationsvc.IsWorkflowTaskStateConflict(submitErr) {
			return workflowssvc.WorkflowTaskResult{}, submitErr
		}
		// 仅创建请求的传输层错误/5xx/408/409/425/断连/响应不可解析视为结果未知
		// （任务 failed + dispatch=unknown → 待核对，绝不重发）；素材上传失败、本地校验失败与其余 4xx 业务拒绝（含 429 限流）为确认未受理。
		kind := failureRejected
		if isRunningHubSubmitAmbiguous(submitErr) {
			kind = failureUnknownSubmission
		}
		if finishErr := svc.finishWorkflowTaskWithReview(ctx, store, taskID, "failed", nil, submitErr.Error(), kind); finishErr != nil {
			return workflowssvc.WorkflowTaskResult{}, errors.Join(submitErr, finishErr)
		}
		return workflowssvc.WorkflowTaskResult{}, settingsSafeMessage(submitErr.Error())
	}
	if err := svc.markRunningHubTask(store, actor.ID, taskID, upstreamID); err != nil {
		if generationsvc.IsWorkflowTaskStateConflict(err) {
			if latest, _, readErr := svc.workflowTaskSnapshot(store, actor.ID, taskID); readErr == nil && latest.upstreamID == upstreamID && latest.result.Status == "running" {
				return workflowssvc.WorkflowTaskResult{ID: taskID, Status: "running", Progress: 10}, nil
			}
		}
		// 上游已受理但本地落库失败：绝不静默退款，带上 upstreamID 转待核对。
		review := workflowFailure{Review: true, UpstreamID: upstreamID}
		return workflowssvc.WorkflowTaskResult{}, errors.Join(err, svc.finishWorkflowTaskWithReview(ctx, store, taskID, "failed", nil, err.Error(), review))
	}
	return workflowssvc.WorkflowTaskResult{ID: taskID, Status: "running", Progress: 10}, nil
}

const preparedWorkflowTimeout = 5 * time.Minute

// RecoverStalePreparedWorkflowTasks 对预建后超过超时窗口仍未提交成功的 workflow 任务执行失败+退款补偿。
// 查询在 SQL 中以 NOT EXISTS 排除已有 Comfy Bridge 请求的任务，按 (created_at,id) 游标遍历全部批次，单条失败记录后继续。
func (svc Service) RecoverStalePreparedWorkflowTasks(ctx context.Context, createdBefore time.Time) (int, error) {
	recovered := 0
	var cursor *generationsvc.PreparedWorkflowCursor
	for {
		rows, err := generationsvc.ListRecoverablePreparedWorkflowTasks(svc.store, workflowssvc.ActiveComfyBridgeRequestTaskIDsSubquery(svc.store), createdBefore, cursor, 100)
		if err != nil {
			return recovered, err
		}
		if len(rows) == 0 {
			break
		}
		for i := range rows {
			row := rows[i]
			if ctx.Err() != nil {
				return recovered, ctx.Err()
			}
			cursor = &generationsvc.PreparedWorkflowCursor{CreatedAt: row.CreatedAt, ID: row.ID}
			changed := false
			txErr := svc.store.Transaction(func(tx *gorm.DB) error {
				// 统一锁序：先锁账单归属的算力账户，再锁 tasks 写终态，最后调用 FinalizeTaskOutcomeInTx。
				if err := svc.lockTaskSettlementAccountTx(tx, row.BillingOrderID); err != nil {
					return err
				}
				var evidence WorkflowSettlementEvidence
				var outcome WorkflowBillingOutcome
				// 锁行后依据最新 dispatch state 走唯一提交分类：仅未提交可退款，sending/unknown/accepted 一律待核对。
				completion, didChange, completeErr := generationsvc.CompletePreparedWorkflowTaskFailedInTx(tx, row.ID, func(locked generationsvc.WorkflowTaskRecord) (string, string) {
					class := taskstate.ClassifySubmission(taskstate.TaskStatus(locked.Status), locked.ProviderDispatchState, locked.ProviderRequestID)
					review := !taskstate.DirectRefundAllowed(class, false)
					evidence = WorkflowSettlementEvidence{
						TaskType: locked.Type, ModelKey: locked.Model, Capability: channelssvc.CapabilityFromTaskType(locked.Type),
						ChannelID: workflowTaskChannelID(locked.InputJSON), SubmissionOutcome: string(class),
						ProviderSubmitted: class == taskstate.SubmissionSubmitted, RecordedAt: time.Now().UTC().Format(time.RFC3339),
					}
					reason := "工作流提交中断，已自动退款"
					evidence.Summary = "工作流提交中断，上游请求未发出，自动退款"
					if review {
						reason = "工作流提交中断，上游结果未知，费用待核对"
						evidence.Summary = reason
					} else {
						evidence.UpstreamFailed = true
					}
					outcome = WorkflowBillingOutcome{Status: "failed", Reason: reason, Review: review, Evidence: evidence}
					return reason, encodeWorkflowEvidence(evidence)
				})
				if completeErr != nil {
					return completeErr
				}
				if !didChange || completion == nil {
					return nil
				}
				changed = true
				if completion.BillingOrderID == "" || svc.deps.FinalizeTaskOutcomeInTx == nil {
					return nil
				}
				outcome.ProviderRequestID = completion.ProviderRequestID
				return svc.deps.FinalizeTaskOutcomeInTx(tx, completion.BillingOrderID, outcome)
			})
			if txErr != nil {
				if generationsvc.IsWorkflowTaskStateConflict(txErr) {
					continue
				}
				slog.Warn("recover stale prepared workflow task failed", "task", row.ID, "err", txErr)
				continue
			}
			if changed {
				recovered++
				svc.notifyTaskTerminal(row.ID, taskstate.TaskStatusFailed)
			}
		}
		if len(rows) < 100 {
			break
		}
	}
	return recovered, nil
}

// RunPreparedWorkflowRecovery 周期执行工作流预建中断补偿，跟随 lifecycle ctx 退出；
// 多实例下通过 PG 独占连接咨询锁互斥，避免并发重复扫表。
func (svc Service) RunPreparedWorkflowRecovery(ctx context.Context) error {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if svc.store != nil {
			if _, err := database.TryWithAdvisoryLock(ctx, svc.store, "workflow-prepared-recovery", func(lockCtx context.Context) error {
				_, recoverErr := svc.RecoverStalePreparedWorkflowTasks(lockCtx, time.Now().Add(-preparedWorkflowTimeout))
				return recoverErr
			}); err != nil && ctx.Err() == nil {
				slog.Warn("recover stale prepared workflow tasks failed", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// GetWorkflowTask 查询用户工作流任务并刷新 RunningHub/Comfy 状态。
func (svc Service) GetWorkflowTask(store *gorm.DB, ctx context.Context, user Actor, taskID string) (workflowssvc.WorkflowTaskResult, error) {
	if mapped, found, mapErr := generationsvc.GetTaskByClientTaskID(store, user.ID, taskID); mapErr != nil {
		return workflowssvc.WorkflowTaskResult{}, mapErr
	} else if found && mapped != nil {
		taskID = mapped.ID
	}
	snapshot, found, err := svc.workflowTaskSnapshot(store, user.ID, taskID)
	if err != nil {
		return workflowssvc.WorkflowTaskResult{}, err
	}
	if !found {
		return workflowssvc.WorkflowTaskResult{}, workflowssvc.ErrWorkflowTaskNotFound
	}
	bridgeRequest, hasBridge, err := workflowsrepository.NewStore(store).GetComfyBridgeRequestByTaskID(taskID)
	if err != nil {
		return workflowssvc.WorkflowTaskResult{}, err
	}
	if snapshot.result.Status == "failed" {
		return snapshot.result, nil
	}
	if !hasBridge && snapshot.upstreamID != "" && snapshot.result.Status != "succeeded" {
		if err := svc.refreshRunningHubWorkflowTask(store, ctx, taskID, snapshot); err != nil {
			return workflowssvc.WorkflowTaskResult{}, err
		}
		snapshot, found, err = svc.workflowTaskSnapshot(store, user.ID, taskID)
		if err != nil {
			return workflowssvc.WorkflowTaskResult{}, err
		}
		if !found {
			return workflowssvc.WorkflowTaskResult{}, workflowssvc.ErrWorkflowTaskNotFound
		}
		if snapshot.result.Status == "failed" || snapshot.result.Status == "succeeded" {
			return snapshot.result, nil
		}
		if started, parseErr := time.Parse(time.RFC3339Nano, snapshot.createdAt); parseErr == nil && time.Since(started) > svc.runningHubTaskMaxDuration() {
			if err := svc.finishWorkflowTaskWithReview(ctx, store, taskID, "failed", nil, "RunningHub 工作流任务超过最大执行时长仍未完成，费用待核对", failureUnknownSubmission); err != nil {
				return workflowssvc.WorkflowTaskResult{}, err
			}
			latest, _, err := svc.workflowTaskSnapshot(store, user.ID, taskID)
			return latest.result, err
		}
	}
	if !hasBridge && snapshot.result.Status != "succeeded" && snapshot.upstreamID == "" {
		if started, parseErr := time.Parse(time.RFC3339, snapshot.createdAt); parseErr == nil && time.Since(started) > workflowssvc.WorkflowTaskTimeout {
			if err := svc.finishWorkflowTask(ctx, store, taskID, "failed", nil, "工作流任务超过 1 小时仍未完成"); err != nil {
				return workflowssvc.WorkflowTaskResult{}, err
			}
			latest, _, err := svc.workflowTaskSnapshot(store, user.ID, taskID)
			return latest.result, err
		}
	}
	if snapshot.result.Status == "succeeded" {
		if hasBridge && len(snapshot.result.URLs) == 0 {
			if urls, err := workflowResultURLs(bridgeRequest.ResultJSON); err == nil {
				snapshot.result.URLs = urls
			}
		}
		return snapshot.result, nil
	}
	if hasBridge {
		if _, err := svc.ExpireComfyBridgeRequests(ctx, store, bridgeRequest.BridgeID); err != nil {
			return workflowssvc.WorkflowTaskResult{}, err
		}
		bridgeRequest, err = workflowsrepository.NewStore(store).GetComfyBridgeRequest(bridgeRequest.ID)
		if err != nil {
			return workflowssvc.WorkflowTaskResult{}, err
		}
		switch bridgeRequest.Status {
		case "failed":
			// Bridge 提交结果未知、已拿到 promptID 或已认领/sending 但缺明确上游失败/拒绝标记、
			// 或上游成功但产物持久化失败时，均不得按确认失败退款：统一收敛账单 uncertain。
			kind := failureDerived
			switch {
			case workflowsrepository.ComfyBridgeCheckpointResultPersistenceFailed(bridgeRequest.CheckpointJSON):
				kind = failureResultPersistence
			case workflowsrepository.ComfyBridgeCheckpointSubmissionUnknown(bridgeRequest.CheckpointJSON):
				kind = failureUnknownSubmission
			case workflowsrepository.ComfyBridgeCheckpointSubmitted(bridgeRequest.CheckpointJSON) && !workflowsrepository.ComfyBridgeCheckpointUpstreamFailed(bridgeRequest.CheckpointJSON):
				kind = failureUnknownSubmission
			case workflowsrepository.ComfyBridgeCheckpointUpstreamFailed(bridgeRequest.CheckpointJSON):
				kind = failureConfirmed
			case workflowsrepository.ComfyBridgeCheckpointRejected(bridgeRequest.CheckpointJSON):
				kind = failureRejected
			case snapshot.dispatchState == taskstate.DispatchSending ||
				snapshot.dispatchState == taskstate.DispatchUnknown ||
				snapshot.dispatchState == taskstate.DispatchAccepted ||
				bridgeRequest.ClaimedAt != nil:
				kind = failureUnknownSubmission
			}
			if err := svc.finishWorkflowTaskWithReview(ctx, store, taskID, "failed", nil, bridgeRequest.Error, kind); err != nil {
				return workflowssvc.WorkflowTaskResult{}, err
			}
		case "succeeded":
			urls, err := workflowResultURLs(bridgeRequest.ResultJSON)
			if err != nil {
				if finishErr := svc.finishWorkflowTaskWithReview(ctx, store, taskID, "failed", nil, "上游已成功但结果无法解析："+err.Error(), failureResultPersistence); finishErr != nil {
					return workflowssvc.WorkflowTaskResult{}, errors.Join(err, finishErr)
				}
			} else {
				if err := svc.finishWorkflowTask(ctx, store, taskID, "completed", urls, ""); err != nil {
					return workflowssvc.WorkflowTaskResult{}, err
				}
			}
		case "claimed":
			return workflowssvc.WorkflowTaskResult{ID: taskID, Status: "running", Progress: 30}, nil
		}
	}
	latest, _, err := svc.workflowTaskSnapshot(store, user.ID, taskID)
	if err == nil && hasBridge && latest.result.Status == "succeeded" && len(latest.result.URLs) == 0 {
		if urls, parseErr := workflowResultURLs(bridgeRequest.ResultJSON); parseErr == nil {
			latest.result.URLs = urls
		}
	}
	return latest.result, err
}

func (svc Service) runningHubTaskMaxDuration() time.Duration {
	if svc.deps.RunningHubTaskMaxDuration > 0 {
		return svc.deps.RunningHubTaskMaxDuration
	}
	return workflowssvc.RunningHubTaskMaxDuration
}

type workflowSnapshot struct {
	result           workflowssvc.WorkflowTaskResult
	upstreamID       string
	dispatchState    string
	billingOrderID   string
	channelKeyID     string
	channelKeyMasked string
	createdAt        string
	planJSON         string
	log              LogEntry
}

func (svc Service) refreshRunningHubWorkflowTask(store *gorm.DB, ctx context.Context, taskID string, snapshot workflowSnapshot) error {
	if snapshot.upstreamID == "" || snapshot.result.Status == "succeeded" || snapshot.result.Status == "failed" {
		return nil
	}
	channelID := strings.TrimSpace(snapshot.log.ChannelID)
	if channelID == "" {
		return nil
	}
	var (
		channel channelsdto.ChannelRuntime
		found   bool
		err     error
	)
	if svc.deps.AcquireChannelRuntime != nil {
		// 严格按任务建单时绑定的 channel_key_id（PinnedKeyID）单把解密轮询，防止多 Key 轮询查不到原账号任务。
		channel, found, err = svc.deps.AcquireChannelRuntime(ctx, store, channelID, channelssvc.KeySelectOptions{
			PinnedKeyID: strings.TrimSpace(snapshot.channelKeyID),
		})
		if err != nil {
			return err
		}
	} else if svc.deps.LoadSystemChannels != nil {
		channels, loadErr := svc.deps.LoadSystemChannels(store)
		if loadErr != nil {
			return loadErr
		}
		for _, item := range channels {
			if item.ID == channelID {
				channel = item
				found = true
				break
			}
		}
	} else {
		return nil
	}
	if !found || strings.TrimSpace(channel.APIKey) == "" {
		return nil
	}
	urls, done, err := svc.PollRunningHubTask(ctx, channel, snapshot.upstreamID, nil)
	if err != nil {
		if errors.Is(err, workflowssvc.ErrRunningHubResultUncertain) {
			// 上游已返回 code == 0 但产物缺失或 URL 非法：按 unknown 收敛账单 uncertain，绝不静默全额退款。
			return svc.finishWorkflowTaskWithReview(ctx, store, taskID, "failed", nil, err.Error(), failureUnknownSubmission, nil)
		}
		if errors.Is(err, workflowssvc.ErrRunningHubTaskTerminal) {
			return svc.finishWorkflowTaskWithReview(ctx, store, taskID, "failed", nil, err.Error(), failureConfirmed, nil)
		}
		return nil
	}
	if !done {
		return nil
	}
	return svc.finishWorkflowTask(ctx, store, taskID, "completed", urls, "", nil)
}

func (svc Service) workflowTaskSnapshot(store *gorm.DB, userID, taskID string) (workflowSnapshot, bool, error) {
	record, found, err := generationsvc.GetWorkflowTaskRecordForUser(store, userID, taskID)
	if err != nil {
		return workflowSnapshot{}, false, err
	}
	if !found || record == nil {
		return workflowSnapshot{}, false, nil
	}
	channelKeyID := ""
	channelKeyMasked := ""
	if fullTask, ok, taskErr := generationsvc.GetTaskForUser(store, userID, taskID); taskErr == nil && ok && fullTask != nil {
		channelKeyID = strings.TrimSpace(fullTask.ChannelKeyID)
	}
	if decodedPlan, planErr := decodeWorkflowPlan(record.WorkflowPlanJSON); planErr == nil {
		if channelKeyID == "" {
			channelKeyID = strings.TrimSpace(decodedPlan.ChannelKeyID)
		}
		channelKeyMasked = strings.TrimSpace(decodedPlan.ChannelKeyMasked)
	}
	exec := generationsvc.ParseTaskExecEnvelope(record.InputJSON)
	urls := workflowURLsFromResultJSON(record.ResultJSON)
	createdAt := ""
	if !record.CreatedAt.IsZero() {
		createdAt = record.CreatedAt.UTC().Format(time.RFC3339Nano)
	}
	return workflowSnapshot{
		result: workflowssvc.WorkflowTaskResult{
			ID:       record.ID,
			Status:   workflowssvc.WorkflowPublicStatus(record.Status),
			Progress: record.Progress,
			URLs:     urls,
			Error:    record.Error,
		},
		upstreamID:       record.ProviderRequestID,
		dispatchState:    strings.TrimSpace(record.ProviderDispatchState),
		billingOrderID:   record.BillingOrderID,
		channelKeyID:     channelKeyID,
		channelKeyMasked: channelKeyMasked,
		createdAt:        createdAt,
		planJSON:         record.WorkflowPlanJSON,
		log: LogEntry{
			UserID:           record.UserID,
			TraceID:          record.TraceID,
			RequestID:        record.RequestID,
			RouteRun:         record.RouteRun,
			BillingOrderID:   record.BillingOrderID,
			Model:            record.Model,
			ChannelID:        strings.TrimSpace(exec.ChannelID),
			ChannelName:      exec.ChannelName,
			ChannelKeyID:     channelKeyID,
			ChannelKeyMasked: channelKeyMasked,
			Capability:       channelssvc.CapabilityFromTaskType(record.Type),
		},
	}, true, nil
}
