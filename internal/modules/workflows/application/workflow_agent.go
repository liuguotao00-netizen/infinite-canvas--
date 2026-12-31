package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"

	"github.com/google/uuid"
)

// DraftCreativeWorkflow 以受管内部任务同步生成工作流草稿；同键重试返回原状态，处理中不返回空草稿。
func (svc Service) DraftCreativeWorkflow(ctx context.Context, request workflowssvc.WorkflowAgentDraftRequest) (workflowssvc.WorkflowAgentDraftResponse, error) {
	store := svc.store
	user, ok := svc.currentUser(ctx)
	if !ok {
		return workflowssvc.WorkflowAgentDraftResponse{}, kernel.Unauthorized(kernel.MsgLoginRequired)
	}
	prompt := strings.TrimSpace(request.Prompt)
	if prompt == "" {
		return workflowssvc.WorkflowAgentDraftResponse{}, kernel.BadRequest("请输入工作流需求")
	}
	key, err := generationsvc.NormalizeIdempotencyKey(request.IdempotencyKey)
	if err != nil {
		return workflowssvc.WorkflowAgentDraftResponse{}, err
	}
	requestHash := generationsvc.DraftRequestHash(prompt, request.Model, request.ChannelID, request.References)
	if existing, found, lookupErr := generationsvc.GetTaskByIdempotency(store, user.ID, key); lookupErr != nil {
		return workflowssvc.WorkflowAgentDraftResponse{}, lookupErr
	} else if found && existing != nil {
		return svc.draftResponseFromTask(existing, requestHash, false)
	}

	// 前置内容合规审核：在建单、扣费与调用上游模型前校验提示词与参考图。
	if svc.deps.ModerateInput != nil {
		if modErr := svc.deps.ModerateInput(ctx, []string{prompt}, request.References); modErr != nil {
			return workflowssvc.WorkflowAgentDraftResponse{}, modErr
		}
	}

	modelName, err := svc.workflowDraftModel(store, request.Model)
	if err != nil {
		return workflowssvc.WorkflowAgentDraftResponse{}, err
	}
	if svc.deps.UserCanUseRemoteChannel == nil || !svc.deps.UserCanUseRemoteChannel(user) {
		return workflowssvc.WorkflowAgentDraftResponse{}, kernel.Unauthorized(kernel.MsgLoginRequired)
	}
	channel, err := svc.workflowDraftChannel(ctx, store, user.ID, request, modelName)
	if err != nil {
		return workflowssvc.WorkflowAgentDraftResponse{}, err
	}
	if svc.deps.FeatureEnabled == nil {
		return workflowssvc.WorkflowAgentDraftResponse{}, errors.New("功能开关读取未初始化")
	}
	creditsEnabled, featureErr := svc.deps.FeatureEnabled(store, "credits")
	if featureErr != nil {
		return workflowssvc.WorkflowAgentDraftResponse{}, featureErr
	}

	taskID := "draft_" + uuid.NewString()
	traceID, requestID := generationsvc.TaskTraceIDs(ctx)
	inputJSON, _ := json.Marshal(map[string]any{
		"prompt": prompt, "model": modelName, "channelId": channel.ID,
		"references": request.References, "creditsEnabled": creditsEnabled,
	})
	task := &generationdto.Task{
		ID: taskID, TraceID: traceID, RequestID: requestID, UserID: user.ID,
		IdempotencyKey: key, RequestHash: requestHash, ExecutionKind: generationdto.ExecutionKindAgentDraft,
		ProviderSubmitKey: uuid.NewString(), ProviderDispatchState: generationdto.ProviderDispatchPending,
		Source: "workflow", Type: "canvas_text", Status: taskstate.TaskStatusQueued,
		Prompt: prompt, Provider: strings.TrimSpace(channel.APIFormat), Model: modelName,
		ChannelKeyID: strings.TrimSpace(channel.SelectedKeyID),
		InputJSON:    string(inputJSON), RouteRun: 1,
	}
	var billingOrder *BillingOrder
	txErr := store.Transaction(func(tx *gorm.DB) error {
		if existing, found, lookupErr := generationsvc.GetTaskByIdempotency(tx, user.ID, key); lookupErr != nil {
			return lookupErr
		} else if found && existing != nil {
			task = existing
			return nil
		}
		var resolved map[string]any
		if creditsEnabled {
			if svc.deps.ResolveSystemChannelModelSelection == nil || svc.deps.ReserveBillingForModel == nil {
				return errors.New("工作流模型选择或计费未初始化")
			}
			var resolveErr error
			resolved, resolveErr = svc.deps.ResolveSystemChannelModelSelection(tx, svc.deps.IsDeclarativeProtocol, user, map[string]any{"config": map[string]any{"channelId": channel.ID, "model": modelName}}, "text", "")
			if resolveErr != nil {
				return resolveErr
			}
			decision := channelssvc.ChannelSelectionDecisionFromInput(resolved, nil)
			priceTierID := decision.PriceTierID
			if priceTierID == "" {
				return channelssvc.ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
			}
			order, reserveErr := svc.deps.ReserveBillingForModel(tx, ReserveBillingRequest{
				UserID: user.ID, IdempotencyKey: key, ModelKey: modelName, Capability: "text", ChannelID: channel.ID,
				Quantity: 1, TaskID: taskID, Scene: "workflow_agent", PriceTierID: priceTierID,
			})
			if reserveErr != nil {
				return reserveErr
			}
			billingOrder = order
			task.BillingOrderID = order.ID
			if svc.deps.MarkBillingRunning != nil {
				if err := svc.deps.MarkBillingRunning(tx, order.ID, ""); err != nil {
					return err
				}
			}
		} else {
			if svc.deps.ResolveSystemChannelModelSelection == nil {
				return errors.New("工作流模型选择未初始化")
			}
			var resolveErr error
			resolved, resolveErr = svc.deps.ResolveSystemChannelModelSelection(tx, svc.deps.IsDeclarativeProtocol, user, map[string]any{"config": map[string]any{"channelId": channel.ID, "model": modelName}}, "text", "")
			if resolveErr != nil {
				return resolveErr
			}
		}
		if bindingJSON := agentDraftProtocolBindingJSON(resolved, channel.ID, modelName); bindingJSON != "" {
			task.ProtocolBindingJSON = bindingJSON
		}
		return generationsvc.CreateTaskRecord(tx, task)
	})
	if txErr != nil {
		if generationsvc.IsTaskUniqueConstraintError(txErr) {
			if existing, found, lookupErr := generationsvc.GetTaskByIdempotency(store, user.ID, key); lookupErr != nil {
				return workflowssvc.WorkflowAgentDraftResponse{}, lookupErr
			} else if found && existing != nil {
				return svc.draftResponseFromTask(existing, requestHash, false)
			}
		}
		return workflowssvc.WorkflowAgentDraftResponse{}, txErr
	}
	if task.ID != taskID {
		return svc.draftResponseFromTask(task, requestHash, false)
	}
	if billingOrder != nil && svc.deps.UpdateBillingOrderTaskID != nil {
		if err := svc.deps.UpdateBillingOrderTaskID(store, billingOrder.ID, task.ID); err != nil {
			slog.Warn("update workflow agent billing order task id failed", "orderId", billingOrder.ID, "taskId", task.ID, "err", err)
			return workflowssvc.WorkflowAgentDraftResponse{}, err
		}
	}

	claimed, claimErr := generationsvc.ClaimAgentDraftExecution(store, task.ID, agentDraftLeaseOwner(task.ID), 2*time.Minute)
	if claimErr != nil {
		return workflowssvc.WorkflowAgentDraftResponse{}, claimErr
	}
	if !claimed {
		latest, _, _ := generationsvc.GetAgentDraftForUser(store, user.ID, task.ID)
		if latest != nil {
			return svc.draftResponseFromTask(latest, requestHash, true)
		}
		return workflowssvc.WorkflowAgentDraftResponse{DraftID: task.ID, Status: "processing", Model: modelName, Warnings: []string{}}, nil
	}
	return svc.executeAgentDraft(ctx, user, channel, modelName, prompt, request.References, task, billingOrder, creditsEnabled)
}

// agentDraftMaxResponseBytes 是 Agent 草稿上游响应体读取上限。
const agentDraftMaxResponseBytes = 8 << 20

func agentDraftLeaseOwner(taskID string) string { return "agent-draft:" + taskID }

func (svc Service) executeAgentDraft(ctx context.Context, user Actor, channel channelsdto.ChannelRuntime, modelName, prompt string, references []string, task *generationdto.Task, billingOrder *BillingOrder, creditsEnabled bool) (workflowssvc.WorkflowAgentDraftResponse, error) {
	store := svc.store
	startedAt := time.Now()
	failDraft := func(cause error, review bool, dispatchState string) (workflowssvc.WorkflowAgentDraftResponse, error) {
		_ = svc.finishAgentDraft(store, task, billingOrder, "failed", "", cause.Error(), review, dispatchState, nil)
		return workflowssvc.WorkflowAgentDraftResponse{DraftID: task.ID, Status: "failed", Model: modelName, Warnings: []string{}}, cause
	}
	// 本地校验/发送前失败确认未受理：记录 pending；上游结果未知：记录 unknown。
	preSendFailure := taskstate.DispatchPending
	unknownFailure := taskstate.DispatchUnknown
	messages := svc.workflowAgentMessages(store, prompt, references)
	body, _ := json.Marshal(map[string]any{"model": modelName, "messages": messages, "temperature": 0.2})
	upstreamPath := "/chat/completions"
	if svc.deps.IsGeminiChannel != nil && svc.deps.IsGeminiChannel(channel) {
		body = generationsvc.GeminiMessagesRequestBody(modelName, messages)
		body, _ = generationsvc.StripGeminiModelField(body, "application/json")
		upstreamPath = generationsvc.GeminiModelActionPath(modelName, "generateContent")
	}
	requestLogBody := string(body)
	if svc.deps.IsGeminiChannel != nil && svc.deps.IsGeminiChannel(channel) && len(references) > 0 {
		requestLogBody = "[redacted Gemini workflow request]"
	}
	if err := generationsvc.PersistProviderSubmitKey(store, task.ID, task.ProviderSubmitKey); err != nil {
		return failDraft(err, false, preSendFailure)
	}
	upstreamURL := svc.deps.BuildModelChannelURL(channel, upstreamPath)
	protocolPluginID, protocolPluginName, protocolPluginVersion, protocolProviderID := svc.agentDraftLogProtocol(channel, task)
	httpRequest, err := http.NewRequest(http.MethodPost, upstreamURL, bytes.NewReader(body))
	if err != nil {
		return failDraft(err, false, preSendFailure)
	}
	if svc.deps.SetModelChannelAuthHeader != nil {
		svc.deps.SetModelChannelAuthHeader(httpRequest, channel)
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	traceCtx := svc.withWorkflowAgentLogMeta(ctx, user, channel, modelName, billingOrder, protocolPluginID, protocolPluginName, protocolPluginVersion, protocolProviderID)
	if svc.deps.Pool == nil {
		return failDraft(errors.New("出站连接池未初始化"), false, preSendFailure)
	}
	client := svc.deps.Pool.OutboundHTTPClient(time.Duration(workflowssvc.MaxInt(channel.Timeout, 600)) * time.Second)
	response, err := client.Do(httpRequest.WithContext(traceCtx))
	if err != nil {
		svc.logAgentCall(traceCtx, LogEntry{
			UserID: user.ID, UserDisplayName: user.Username, TaskID: task.ID, Source: "workflow", Path: "/workflows/agent-draft",
			Method: http.MethodPost, UpstreamURL: upstreamURL, Model: modelName, ChannelID: channel.ID, ChannelName: channel.Name,
			ChannelKeyID: channel.SelectedKeyID, ChannelKeyMasked: channel.SelectedKeyMasked,
			Capability: "text", RequestKind: "create", StatusCode: 0, DurationMs: time.Since(startedAt).Milliseconds(),
			RequestBody: requestLogBody, Error: err.Error(), Billable: false,
			ProtocolPluginID: protocolPluginID, ProtocolPluginName: protocolPluginName,
			ProtocolPluginVersion: protocolPluginVersion, ProtocolProviderID: protocolProviderID,
		})
		return failDraft(err, true, unknownFailure)
	}
	defer response.Body.Close()
	// 响应体有界读取：超限或读取失败时上游结果未知，转待核对。
	responseBody, readErr := io.ReadAll(io.LimitReader(response.Body, agentDraftMaxResponseBytes+1))
	if readErr != nil || len(responseBody) > agentDraftMaxResponseBytes {
		return failDraft(errors.New("工作流 Agent 上游响应过大或读取失败"), true, unknownFailure)
	}
	if response.StatusCode >= http.StatusBadRequest {
		svc.logAgentCall(traceCtx, LogEntry{
			UserID: user.ID, UserDisplayName: user.Username, TaskID: task.ID, Source: "workflow", Path: "/workflows/agent-draft",
			Method: http.MethodPost, UpstreamURL: upstreamURL, Model: modelName, ChannelID: channel.ID, ChannelName: channel.Name,
			ChannelKeyID: channel.SelectedKeyID, ChannelKeyMasked: channel.SelectedKeyMasked,
			Capability: "text", RequestKind: "create", StatusCode: response.StatusCode,
			DurationMs: time.Since(startedAt).Milliseconds(), RequestBody: requestLogBody,
			ResponseBody: string(responseBody), Error: string(responseBody), Billable: false,
			ProtocolPluginID: protocolPluginID, ProtocolPluginName: protocolPluginName,
			ProtocolPluginVersion: protocolPluginVersion, ProtocolProviderID: protocolProviderID,
		})
		// 与 generation/provider_dispatch 共用唯一状态规则：408/409/425、5xx 与未知状态上游可能已处理，
		// 转待核对且不自动退款/重发；只有其余 4xx 业务拒绝（含 429 限流）才确认未受理按失败退款。
		if taskstate.IsDefinitiveRejectionStatus(response.StatusCode) {
			return failDraft(readChannelError(string(responseBody), "工作流 Agent 请求失败"), false, preSendFailure)
		}
		return failDraft(readChannelError(string(responseBody), "工作流 Agent 请求失败"), true, unknownFailure)
	}
	content := workflowssvc.ExtractChatMessage(string(responseBody))
	if svc.deps.IsGeminiChannel != nil && svc.deps.IsGeminiChannel(channel) {
		content = generationsvc.GeminiResponseText(responseBody)
	}
	draft, warnings, parseErr := normalizeWorkflowDraft(content)
	if parseErr != nil {
		svc.logAgentCall(traceCtx, LogEntry{
			UserID: user.ID, UserDisplayName: user.Username, TaskID: task.ID, Source: "workflow", Path: "/workflows/agent-draft",
			Method: http.MethodPost, UpstreamURL: upstreamURL, Model: modelName, ChannelID: channel.ID, ChannelName: channel.Name,
			ChannelKeyID: channel.SelectedKeyID, ChannelKeyMasked: channel.SelectedKeyMasked,
			Capability: "text", RequestKind: "create", StatusCode: response.StatusCode,
			DurationMs: time.Since(startedAt).Milliseconds(), RequestBody: requestLogBody,
			ResponseBody: string(responseBody), Error: parseErr.Error(), Billable: false,
			ProtocolPluginID: protocolPluginID, ProtocolPluginName: protocolPluginName,
			ProtocolPluginVersion: protocolPluginVersion, ProtocolProviderID: protocolProviderID,
		})
		return failDraft(parseErr, true, unknownFailure)
	}
	encoded, _ := json.Marshal(map[string]any{"draft": draft, "warnings": warnings, "model": modelName})
	if upstreamID := upstreamRequestIDFromDraftResponse(responseBody); upstreamID != "" {
		if err := generationsvc.BindAcceptedProviderRequest(store, task.ID, upstreamID); err != nil {
			return workflowssvc.WorkflowAgentDraftResponse{}, err
		}
		task.ProviderRequestID = upstreamID
	}
	if err := svc.finishAgentDraft(store, task, billingOrder, "succeeded", string(encoded), "", false, "", responseBody); err != nil {
		return workflowssvc.WorkflowAgentDraftResponse{}, err
	}
	svc.logAgentCall(traceCtx, LogEntry{
		UserID: user.ID, UserDisplayName: user.Username, TaskID: task.ID, Source: "workflow", Path: "/workflows/agent-draft",
		Method: http.MethodPost, UpstreamURL: upstreamURL, Model: modelName, ChannelID: channel.ID, ChannelName: channel.Name,
		ChannelKeyID: channel.SelectedKeyID, ChannelKeyMasked: channel.SelectedKeyMasked,
		Capability: "text", RequestKind: "create", StatusCode: response.StatusCode,
		DurationMs: time.Since(startedAt).Milliseconds(), RequestBody: requestLogBody,
		ResponseBody: "[redacted draft]", Billable: creditsEnabled,
		ProtocolPluginID: protocolPluginID, ProtocolPluginName: protocolPluginName,
		ProtocolPluginVersion: protocolPluginVersion, ProtocolProviderID: protocolProviderID,
	})
	latest, _, _ := generationsvc.GetAgentDraftForUser(store, user.ID, task.ID)
	if latest == nil {
		latest = task
	}
	return svc.draftResponseFromTask(latest, task.RequestHash, false)
}

func (svc Service) finishAgentDraft(store *gorm.DB, task *generationdto.Task, order *BillingOrder, status, resultJSON, failure string, review bool, dispatchState string, responseBody []byte) error {
	now := time.Now()
	lockOrderID := ""
	if order != nil && strings.TrimSpace(order.ID) != "" {
		lockOrderID = strings.TrimSpace(order.ID)
	} else if task != nil && strings.TrimSpace(task.BillingOrderID) != "" {
		lockOrderID = strings.TrimSpace(task.BillingOrderID)
	}
	txErr := store.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：先锁账单归属的算力账户，再以 CAS 更新 tasks 终态，最后收敛账单终态。
		if err := svc.lockTaskSettlementAccountTx(tx, lockOrderID); err != nil {
			return err
		}
		fields := map[string]any{
			"status": status, "result_json": resultJSON, "error": failure, "progress": 100,
			"completed_at": now, "lease_owner": "", "lease_expires_at": nil,
		}
		if strings.TrimSpace(dispatchState) != "" {
			fields["provider_dispatch_state"] = strings.TrimSpace(dispatchState)
		}
		if status == "succeeded" {
			expires := now.Add(generationdto.AgentDraftRetention)
			fields["content_expires_at"] = expires
			fields["text_draft"] = resultJSON
		}
		evidence := WorkflowSettlementEvidence{
			TaskType: "canvas_text", ModelKey: task.Model, Capability: "text",
			SubmissionOutcome: "accepted", UpstreamSucceeded: status == "succeeded", Delivered: status == "succeeded",
			Summary: "workflow agent draft", RecordedAt: now.UTC().Format(time.RFC3339),
		}
		if status != "succeeded" {
			evidence.UpstreamFailed = !review
			if review {
				evidence.SubmissionOutcome = "unknown"
			} else {
				evidence.SubmissionOutcome = "not_submitted"
			}
		}
		fields["settlement_evidence_json"] = encodeWorkflowEvidence(evidence)
		// CAS：仅允许仍持有执行租约的 queued/running 草稿落终态，避免覆盖清理 worker 已写入的终态。
		if err := generationsvc.CompleteAgentDraftCAS(tx, task.ID, agentDraftLeaseOwner(task.ID), fields); err != nil {
			return err
		}
		if order == nil || strings.TrimSpace(order.ID) == "" || svc.deps.FinalizeTaskOutcomeInTx == nil {
			return nil
		}
		if order.BillingMode == "token" && len(responseBody) > 0 && svc.deps.RecordBillingTokenUsage != nil {
			_ = svc.deps.RecordBillingTokenUsage(tx, order.ID, responseBody)
		}
		outcomeStatus := status
		if status == "succeeded" {
			outcomeStatus = "succeeded"
		}
		return svc.deps.FinalizeTaskOutcomeInTx(tx, order.ID, WorkflowBillingOutcome{
			Status: outcomeStatus, Reason: failure, Review: review, Evidence: evidence,
		})
	})
	if txErr != nil {
		return txErr
	}
	svc.notifyTaskTerminal(task.ID, taskstate.TaskStatus(status))
	return nil
}

func (svc Service) draftResponseFromTask(task *generationdto.Task, requestHash string, allowProcessing bool) (workflowssvc.WorkflowAgentDraftResponse, error) {
	if task == nil {
		return workflowssvc.WorkflowAgentDraftResponse{}, kernel.BadRequest("草稿不存在")
	}
	if strings.TrimSpace(requestHash) != "" && strings.TrimSpace(task.RequestHash) != strings.TrimSpace(requestHash) {
		return workflowssvc.WorkflowAgentDraftResponse{}, generationsvc.IdempotencyKeyConflict()
	}
	if task.ExecutionKind != generationdto.ExecutionKindAgentDraft {
		return workflowssvc.WorkflowAgentDraftResponse{}, kernel.BadRequest("该操作键已用于其他任务")
	}
	now := time.Now()
	if task.ContentPurgedAt != nil || (task.ContentExpiresAt != nil && !now.Before(*task.ContentExpiresAt)) {
		return workflowssvc.WorkflowAgentDraftResponse{}, kernel.BadRequest("草稿已过期")
	}
	billingStatus := ""
	if strings.TrimSpace(task.BillingOrderID) != "" && svc.deps.GetBillingOrder != nil {
		if order, err := svc.deps.GetBillingOrder(svc.store, task.BillingOrderID); err == nil && order != nil {
			billingStatus = strings.TrimSpace(order.Status)
			if billingStatus == "" {
				billingStatus = "reserved"
			}
		}
	} else if strings.TrimSpace(task.BillingOrderID) == "" {
		billingStatus = "unbilled"
	}
	resp := workflowssvc.WorkflowAgentDraftResponse{
		DraftID: task.ID, Status: string(task.Status), Model: task.Model, Warnings: []string{},
		CompletedAt: task.CompletedAt, ExpiresAt: task.ContentExpiresAt, BillingStatus: billingStatus,
	}
	switch task.Status {
	case taskstate.TaskStatusQueued, taskstate.TaskStatusRunning:
		resp.Status = "processing"
		if !allowProcessing {
			return resp, nil
		}
		return resp, nil
	case taskstate.TaskStatusSucceeded:
		resp.Status = "succeeded"
		var payload struct {
			Draft    any      `json:"draft"`
			Warnings []string `json:"warnings"`
			Model    string   `json:"model"`
		}
		raw := strings.TrimSpace(task.ResultJSON)
		if raw == "" {
			raw = strings.TrimSpace(task.TextDraft)
		}
		if err := json.Unmarshal([]byte(raw), &payload); err != nil || payload.Draft == nil {
			return workflowssvc.WorkflowAgentDraftResponse{}, kernel.BadRequest("草稿内容不可用")
		}
		resp.Draft = payload.Draft
		resp.Warnings = payload.Warnings
		if payload.Model != "" {
			resp.Model = payload.Model
		}
		return resp, nil
	default:
		msg := strings.TrimSpace(task.Error)
		if msg == "" {
			msg = "工作流草稿生成失败"
		}
		return resp, kernel.BadRequest(msg)
	}
}

// ListAgentDrafts 列出当前用户处理中或未过期成功草稿。
func (svc Service) ListAgentDrafts(ctx context.Context, page, pageSize int) (workflowssvc.WorkflowAgentDraftList, error) {
	user, ok := svc.currentUser(ctx)
	if !ok {
		return workflowssvc.WorkflowAgentDraftList{}, kernel.Unauthorized(kernel.MsgLoginRequired)
	}
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 || pageSize > 100 {
		pageSize = 20
	}
	rows, err := generationsvc.ListAgentDrafts(svc.store, user.ID, time.Now(), (page-1)*pageSize, pageSize)
	if err != nil {
		return workflowssvc.WorkflowAgentDraftList{}, err
	}
	items := make([]workflowssvc.WorkflowAgentDraftSummary, 0, len(rows))
	for i := range rows {
		row := rows[i]
		status := string(row.Status)
		if row.Status == taskstate.TaskStatusQueued || row.Status == taskstate.TaskStatusRunning {
			status = "processing"
		}
		items = append(items, workflowssvc.WorkflowAgentDraftSummary{
			DraftID: row.ID, Status: status, Model: row.Model, Prompt: row.Prompt,
			CompletedAt: row.CompletedAt, ExpiresAt: row.ContentExpiresAt, CreatedAt: row.CreatedAt,
		})
	}
	return workflowssvc.WorkflowAgentDraftList{Items: items}, nil
}

// GetAgentDraft 读取当前用户未过期草稿详情；读取不续期。
func (svc Service) GetAgentDraft(ctx context.Context, id string) (workflowssvc.WorkflowAgentDraftResponse, error) {
	user, ok := svc.currentUser(ctx)
	if !ok {
		return workflowssvc.WorkflowAgentDraftResponse{}, kernel.Unauthorized(kernel.MsgLoginRequired)
	}
	task, found, err := generationsvc.GetAgentDraftForUser(svc.store, user.ID, strings.TrimSpace(id))
	if err != nil {
		return workflowssvc.WorkflowAgentDraftResponse{}, err
	}
	if !found || task == nil {
		return workflowssvc.WorkflowAgentDraftResponse{}, kernel.NotFound("草稿不存在")
	}
	return svc.draftResponseFromTask(task, "", true)
}

func (svc Service) logAgentCall(ctx context.Context, entry LogEntry) {
	if svc.deps.LogUpstreamCall != nil {
		svc.deps.LogUpstreamCall(ctx, entry)
	}
}

func (svc Service) withWorkflowAgentLogMeta(ctx context.Context, user Actor, channel channelsdto.ChannelRuntime, modelName string, order *BillingOrder, protocolPluginID, protocolPluginName, protocolPluginVersion, protocolProviderID string) context.Context {
	if svc.deps.WithProviderAnalytics == nil {
		return ctx
	}
	meta := ProviderLogMeta{
		UserID: user.ID, UserDisplayName: user.Username,
		ChannelID: channel.ID, ChannelName: channel.Name,
		ChannelKeyID: channel.SelectedKeyID, ChannelKeyMasked: channel.SelectedKeyMasked,
		Model: modelName, Capability: "text",
		ProtocolPluginID: protocolPluginID, ProtocolPluginName: protocolPluginName,
		ProtocolPluginVersion: protocolPluginVersion, ProtocolProviderID: protocolProviderID,
	}
	if order != nil {
		meta.BillingOrderID = order.ID
	}
	return svc.deps.WithProviderAnalytics(ctx, meta)
}

func agentDraftProtocolBindingJSON(resolved map[string]any, channelID, modelName string) string {
	cfg, _ := resolved["config"].(map[string]any)
	if cfg == nil {
		return ""
	}
	providerID, _ := cfg["interfaceType"].(string)
	release, _ := cfg["protocolRelease"].(string)
	providerID = strings.TrimSpace(providerID)
	release = strings.TrimSpace(release)
	if providerID == "" {
		return ""
	}
	raw, err := json.Marshal(generationsvc.TaskProtocolBinding{
		ProviderID:    providerID,
		Version:       release,
		ChannelID:     strings.TrimSpace(channelID),
		UpstreamModel: strings.TrimSpace(modelName),
		Capability:    "text",
	})
	if err != nil {
		return ""
	}
	return string(raw)
}

func (svc Service) agentDraftLogProtocol(channel channelsdto.ChannelRuntime, task *generationdto.Task) (pluginID, pluginName, pluginVersion, providerID string) {
	if task != nil && strings.TrimSpace(task.ProtocolBindingJSON) != "" {
		var binding struct {
			PluginID   string `json:"pluginId"`
			PluginName string `json:"pluginName"`
			Version    string `json:"version"`
			ProviderID string `json:"providerId"`
		}
		if err := json.Unmarshal([]byte(task.ProtocolBindingJSON), &binding); err == nil {
			pluginID = strings.TrimSpace(binding.PluginID)
			pluginName = strings.TrimSpace(binding.PluginName)
			pluginVersion = strings.TrimSpace(binding.Version)
			providerID = strings.TrimSpace(binding.ProviderID)
		}
	}
	if providerID == "" {
		if svc.deps.IsGeminiChannel != nil && svc.deps.IsGeminiChannel(channel) {
			providerID = "google-gemini-generate-content"
		} else {
			apiFormat := strings.ToLower(strings.TrimSpace(channel.APIFormat))
			switch apiFormat {
			case "", "openai":
				providerID = "openai-chat-completions"
			case "gemini":
				providerID = "google-gemini-generate-content"
			default:
				providerID = strings.TrimSpace(channel.APIFormat)
			}
		}
	}
	return pluginID, pluginName, pluginVersion, providerID
}

func (svc Service) workflowDraftModel(store *gorm.DB, modelName string) (string, error) {
	modelName = strings.TrimSpace(modelName)
	if modelName != "" {
		return modelName, nil
	}
	if svc.deps.ListEnabledModels != nil {
		models, err := svc.deps.ListEnabledModels(store, "text")
		if err != nil {
			return "", err
		}
		for _, model := range models {
			if model = strings.TrimSpace(model); model != "" {
				return model, nil
			}
		}
		return "", kernel.BadRequest("请先配置文本模型")
	}
	if svc.deps.LoadSystemChannels == nil {
		return "", kernel.BadRequest("请先配置文本模型")
	}
	channels, err := svc.deps.LoadSystemChannels(store)
	if err != nil {
		return "", err
	}
	if svc.deps.HydrateChannels != nil {
		channels, err = svc.deps.HydrateChannels(store, channels)
		if err != nil {
			return "", err
		}
	}
	for _, channel := range channels {
		for _, model := range channel.Models {
			if strings.TrimSpace(model) != "" {
				return strings.TrimSpace(model), nil
			}
		}
	}
	return "", kernel.BadRequest("请先配置文本模型")
}

func (svc Service) workflowDraftChannel(ctx context.Context, store *gorm.DB, userID string, request workflowssvc.WorkflowAgentDraftRequest, modelName string) (channelsdto.ChannelRuntime, error) {
	if svc.deps.SelectModelChannel == nil {
		return channelsdto.ChannelRuntime{}, errors.New("模型渠道选择未初始化")
	}
	channel, err := svc.deps.SelectModelChannel(store, modelName)
	if err != nil {
		return channelsdto.ChannelRuntime{}, err
	}
	if svc.deps.AcquireChannelRuntime != nil && strings.TrimSpace(channel.ID) != "" {
		rt, found, acqErr := svc.deps.AcquireChannelRuntime(ctx, store, channel.ID, channelssvc.KeySelectOptions{})
		if acqErr != nil {
			return channelsdto.ChannelRuntime{}, acqErr
		}
		if found {
			channel.APIKey = rt.APIKey
			channel.SelectedKeyID = rt.SelectedKeyID
			channel.SelectedKeyMasked = rt.SelectedKeyMasked
		}
	}
	return channel, nil
}

func (svc Service) workflowAgentMessages(store *gorm.DB, prompt string, references []string) []map[string]any {
	systemPrompt := ""
	if svc.deps.WorkflowAgentSettings != nil {
		if settings, err := svc.deps.WorkflowAgentSettings(store); err == nil {
			systemPrompt = strings.TrimSpace(settings.SystemPrompt)
		}
	}
	if systemPrompt == "" {
		systemPrompt = "你是一个创意工作流设计助手。根据用户描述生成一个JSON格式的工作流模板。"
	}
	messages := []map[string]any{{"role": "system", "content": systemPrompt}}
	var content []map[string]any
	content = append(content, map[string]any{"type": "text", "text": prompt})
	for _, dataURL := range references {
		dataURL = strings.TrimSpace(dataURL)
		if strings.HasPrefix(dataURL, "data:image/") {
			content = append(content, map[string]any{
				"type":      "image_url",
				"image_url": map[string]string{"url": dataURL},
			})
		}
	}
	if len(content) == 1 {
		messages = append(messages, map[string]any{"role": "user", "content": prompt})
	} else {
		messages = append(messages, map[string]any{"role": "user", "content": content})
	}
	return messages
}

func normalizeWorkflowDraft(content string) (any, []string, error) {
	content = strings.TrimSpace(content)
	jsonStart := strings.Index(content, "{")
	if jsonStart < 0 {
		jsonStart = strings.Index(content, "[")
	}
	if jsonStart >= 0 {
		content = content[jsonStart:]
	}
	jsonEnd := strings.LastIndex(content, "}")
	if bracketEnd := strings.LastIndex(content, "]"); bracketEnd > jsonEnd {
		jsonEnd = bracketEnd
	}
	if jsonEnd >= 0 {
		content = content[:jsonEnd+1]
	}
	var draft map[string]any
	if err := json.Unmarshal([]byte(content), &draft); err != nil {
		return nil, nil, kernel.BadRequest("工作流 Agent 返回内容格式异常，请重试")
	}
	warnings := []string{}
	draft["catalog"] = workflowsmodel.WorkflowCatalogPersonal
	if variables, ok := draft["variables"].([]any); ok {
		for i, v := range variables {
			if vmap, ok := v.(map[string]any); ok {
				if key, ok := vmap["key"].(string); ok {
					vmap["key"] = workflowssvc.SanitizeVariableKey(key)
				}
				variables[i] = vmap
			}
		}
		draft["variables"] = variables
	}
	return draft, warnings, nil
}

// upstreamRequestIDFromDraftResponse 只提取上游响应里的真实请求号，缺失时返回空串。
func upstreamRequestIDFromDraftResponse(body []byte) string {
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		return ""
	}
	for _, key := range []string{"id", "responseId", "response_id"} {
		if value, ok := payload[key].(string); ok {
			if id := strings.TrimSpace(value); id != "" {
				return id
			}
		}
	}
	return ""
}

func readChannelError(body string, fallback string) error {
	var payload struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err == nil {
		if strings.TrimSpace(payload.Error.Message) != "" {
			return kernel.BadRequest(payload.Error.Message)
		}
		if strings.TrimSpace(payload.Msg) != "" {
			return kernel.BadRequest(payload.Msg)
		}
	}
	return kernel.BadRequest(fallback)
}
