package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storageservice "mfncanvas/internal/modules/storage/service"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	kernel "mfncanvas/internal/platform/kernel"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// workflowMaxResultMediaBytes 与 Comfy Bridge 128MB 结果上限保持一致，突破 32MB 内存硬限。
const workflowMaxResultMediaBytes int64 = 128 << 20

// archtest:immutable 只读哨兵错误。
var errWorkflowMediaStore = errors.New("生成结果无法保存为存储引用")

func workflowURLsFromResultJSON(raw string) []string {
	urls, err := decodeWorkflowResultMediaURLs(raw)
	if err != nil {
		return nil
	}
	return urls
}

func decodeWorkflowResultMediaURLs(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, errors.New("Bridge 没有返回可用产物")
	}
	var result struct {
		Media []map[string]any `json:"media"`
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, errors.New("Bridge 产物格式无效")
	}
	out := make([]string, 0, len(result.Media))
	for _, entry := range result.Media {
		if entry == nil {
			continue
		}
		url := strings.TrimSpace(generationsvc.TaskResultString(entry, "dataUrl"))
		if url == "" {
			url = strings.TrimSpace(generationsvc.TaskResultString(entry, "url"))
		}
		storageKey := strings.TrimSpace(generationsvc.TaskResultString(entry, "storageKey"))
		if id := kernel.FirstNonBlankRaw(storageservice.ParseResourceID(storageKey), storageservice.ParseResourceID(url)); id != "" {
			if storageKey == "" {
				storageKey = storageservice.ResourceStorageKey(id)
			}
			if url == "" {
				url = storageservice.ResourceFileURL(id)
			}
		}
		if url == "" {
			url = storageKey
		}
		if url != "" {
			out = append(out, url)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("Bridge 没有返回可用产物")
	}
	return out, nil
}

func workflowTaskChannelID(inputJSON string) string {
	payload := generationsvc.ParseTaskInputMap(inputJSON)
	exec := generationsvc.ParseTaskExecEnvelope(inputJSON)
	if exec.ChannelID != "" {
		return strings.TrimSpace(exec.ChannelID)
	}
	if config, ok := payload["config"].(map[string]any); ok {
		return strings.TrimSpace(generationsvc.TaskConfigString(config, "channelId"))
	}
	return ""
}

func (svc Service) createWorkflowTaskRecord(store *gorm.DB, ctx context.Context, user Actor, id string, channel channelsdto.ChannelRuntime, entry WorkflowEntry, input workflowssvc.WorkflowRunInput, billingOrderID string, credits float64, modelKey string, planJSON string) error {
	_ = credits
	modelName := channelssvc.AdminFirstNonEmpty(modelKey, entry.Title)
	taskType := ""
	source := strings.TrimSpace(input.Source)
	switch entry.Capability {
	case "image":
		taskType = "canvas_image"
		if source == "" {
			source = "canvas"
		}
	case "video":
		taskType = "canvas_video"
		if source == "" {
			source = "video-workbench"
		}
	case "audio":
		taskType = "canvas_audio"
		if source == "" {
			source = "canvas"
		}
	default:
		return errors.New("工作流用途无效")
	}
	exec := generationsvc.TaskExecEnvelope{
		ChannelID:    channel.ID,
		ChannelName:  channel.Name,
		ModelKey:     modelName,
		Source:       source,
		SourceID:     strings.TrimSpace(input.SourceID),
		NodeID:       strings.TrimSpace(input.NodeID),
		ClientTaskID: strings.TrimSpace(input.ClientTaskID),
		Capability:   entry.Capability,
		Protocol:     entry.Provider,
		Mode:         entry.Capability,
		VideoSeconds: strings.TrimSpace(input.VideoSeconds),
		Size:         strings.TrimSpace(input.Size),
	}
	inputJSON, err := generationsvc.WithTaskExecEnvelope(map[string]any{
		"workflow": true,
		"prompt":   input.Prompt,
		"config":   map[string]any{"channelId": channel.ID, "model": modelName},
	}, exec)
	if err != nil {
		return err
	}
	traceID, requestID := generationsvc.TaskTraceIDs(ctx)
	submitKey := strings.TrimSpace(id)
	record := generationdto.Task{
		ID:                id,
		TraceID:           traceID,
		RequestID:         requestID,
		UserID:            user.ID,
		IdempotencyKey:    strings.TrimSpace(input.IdempotencyKey),
		RequestHash:       strings.TrimSpace(input.RequestHash),
		ClientTaskID:      strings.TrimSpace(input.ClientTaskID),
		ExecutionKind:     "workflow",
		ProviderSubmitKey: submitKey,
		ProjectID:         strings.TrimSpace(input.SourceID),
		Type:              taskType,
		Status:            taskstate.TaskStatusQueued,
		Prompt:            input.Prompt,
		Provider:          entry.Provider,
		Model:             modelName,
		ChannelKeyID:      strings.TrimSpace(channel.SelectedKeyID),
		BillingOrderID:    billingOrderID,
		InputJSON:         inputJSON,
		WorkflowPlanJSON:  planJSON,
		RouteRun:          1,
		CreatedAt:         time.Now(),
	}
	if err := generationsvc.CreateTaskRecord(store, &record); err != nil {
		return err
	}
	if strings.TrimSpace(billingOrderID) != "" {
		if err := svc.linkBillingOrderTaskID(store, billingOrderID, record.ID); err != nil {
			return err
		}
	}
	return nil
}

func (svc Service) markRunningHubTask(store *gorm.DB, userID, taskID, upstreamID string) error {
	return store.Transaction(func(tx *gorm.DB) error {
		if err := generationsvc.MarkWorkflowTaskRunning(tx, taskID, userID, upstreamID); err != nil {
			return err
		}
		return generationsvc.BindAcceptedProviderRequest(tx, taskID, upstreamID)
	})
}

func (svc Service) finishWorkflowTask(ctx context.Context, store *gorm.DB, taskID, status string, urls []string, failure string, captures ...*LogEntry) error {
	return svc.finishWorkflowTaskWithReview(ctx, store, taskID, status, urls, failure, failureDerived, captures...)
}

// workflowFailure 描述失败终态的计费判定输入。是否直接退款只由 taskstate.DirectRefundAllowed 决定：
// 未提交可退；已提交/结果未知仅在 Confirmed（上游明确拒绝/失败，或确认请求未送达）时可退；Review 强制待核对。
// DispatchState 非空时与失败终态同事务写入 tasks.provider_dispatch_state：
// unknown=提交结果未知（不自动退款/不换键重发），pending=确认未受理（允许退款或后续重试）。
type workflowFailure struct {
	Confirmed               bool
	Review                  bool
	ResultPersistenceFailed bool
	UpstreamID              string // 已拿到但未能落库的上游任务 ID，写入证据供人工核对
	DispatchState           string
}

var (
	// failureDerived 不带任何确认事实：完全由任务提交分类决定。
	failureDerived = workflowFailure{}
	// failureConfirmed 上游明确拒绝/失败，或确认请求从未送达上游。
	failureConfirmed = workflowFailure{Confirmed: true}
	// failureReview 强制转待核对。
	failureReview = workflowFailure{Review: true}
	// failureResultPersistence 上游已执行成功但产物无法解析、超限或结果保存失败：
	// 任务 failed 且落库 resultPersistenceFailed + upstreamSucceeded 证据，账单强制 uncertain，绝不静默退款。
	failureResultPersistence = workflowFailure{Review: true, ResultPersistenceFailed: true}
	// failureUnknownSubmission 上游提交结果未知（如 Comfy Bridge 提交中断、5xx/408/409/425/网络断连）：
	// 任务 failed + provider_dispatch_state=unknown、证据 unknown，账单强制待核对，绝不自动退款或换键重发。
	failureUnknownSubmission = workflowFailure{Review: true, DispatchState: taskstate.DispatchUnknown}
	// failureRejected 上游明确未受理（含 429 限流在内的非 408/409/425 的 4xx 业务拒绝）：任务 failed + dispatch=pending，可安全退款。
	failureRejected = workflowFailure{Confirmed: true, DispatchState: taskstate.DispatchPending}
)

func workflowUpstreamBodyFromRaw(raw string) string {
	var payload map[string]any
	if json.Unmarshal([]byte(raw), &payload) != nil || payload == nil {
		return raw
	}
	if resp, ok := payload["response"]; ok && resp != nil {
		switch typed := resp.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				return strings.TrimSpace(typed)
			}
		default:
			if encoded, err := json.Marshal(typed); err == nil && len(encoded) > 0 && string(encoded) != "null" {
				return string(encoded)
			}
		}
	}
	return raw
}

// finishWorkflowTaskWithReview 将工作流任务终态与账单终态放进同一事务：
// 结果保存失败时任务 failed + 账单 uncertain；成功结果先交付，账单结算业务失败由 Finalize 置 uncertain。
func (svc Service) finishWorkflowTaskWithReview(ctx context.Context, store *gorm.DB, taskID, status string, urls []string, failure string, kind workflowFailure, captures ...*LogEntry) error {
	record, lookupErr := generationsvc.GetWorkflowTaskRecordByID(store, taskID)
	if lookupErr != nil {
		return lookupErr
	}
	if record == nil {
		return workflowssvc.ErrWorkflowTaskNotFound
	}
	evidence := WorkflowSettlementEvidence{
		TaskType: record.Type, ModelKey: record.Model, Capability: channelssvc.CapabilityFromTaskType(record.Type),
		ChannelID: workflowTaskChannelID(record.InputJSON), ProviderRequestID: record.ProviderRequestID,
		RecordedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if exec := generationsvc.ParseTaskExecEnvelope(record.InputJSON); strings.TrimSpace(exec.VideoSeconds) != "" {
		if seconds, err := strconv.ParseInt(strings.TrimSpace(exec.VideoSeconds), 10, 64); err == nil && seconds > 0 {
			evidence.VideoSeconds = seconds
		}
	}
	// 提交分类唯一来源：taskstate.ClassifySubmission；已拿到上游 ID 但未落库（kind.UpstreamID）同样视为已提交。
	upstreamID := kernel.FirstNonBlankRaw(strings.TrimSpace(record.ProviderRequestID), strings.TrimSpace(kind.UpstreamID))
	class := taskstate.ClassifySubmission(taskstate.TaskStatus(record.Status), record.ProviderDispatchState, upstreamID)
	dispatchState := strings.TrimSpace(kind.DispatchState)
	if dispatchState == taskstate.DispatchUnknown {
		// 提交结果未知：即使任务尚未绑定上游 ID 也不得按未提交退款。
		class = taskstate.SubmissionUnknown
	} else if dispatchState == taskstate.DispatchPending && kind.Confirmed {
		// 上游明确业务拒绝：确认未受理，允许按失败退款或后续重试。
		class = taskstate.SubmissionNotSubmitted
	}
	evidence.ProviderRequestID = upstreamID
	evidence.SubmissionOutcome = string(class)
	evidence.ProviderSubmitted = class == taskstate.SubmissionSubmitted
	review := kind.Review || !taskstate.DirectRefundAllowed(class, kind.Confirmed)
	normalized := strings.TrimSpace(status)
	succeeded := normalized == "completed" || normalized == "succeeded"
	resultJSON := ""
	persistFailure := ""
	if succeeded {
		result := map[string]any{}
		_ = json.Unmarshal([]byte(strings.TrimSpace(record.ResultJSON)), &result)
		if result == nil {
			result = map[string]any{}
		}
		if len(urls) > 0 {
			mediaType := channelssvc.CapabilityFromTaskType(record.Type)
			if mediaType == "" || mediaType == "text" || mediaType == "workflow" {
				mediaType = "image"
			}
			existing, _ := result["media"].([]any)
			if len(existing) == 0 {
				items := make([]any, 0, len(urls))
				for _, url := range urls {
					item := map[string]any{"mediaType": mediaType, "dataUrl": url, "url": url}
					if id := storageservice.ParseResourceID(url); id != "" {
						item["storageKey"] = storageservice.ResourceStorageKey(id)
					}
					items = append(items, item)
				}
				result["media"] = items
			}
			delete(result, "url")
			delete(result, "urls")
			delete(result, "image_urls")
		}
		if svc.deps.StoreTaskResultMediaFile == nil && svc.deps.StoreTaskResultMedia == nil {
			persistFailure = "任务结果存储未初始化"
		} else {
			durable, persistErr := TaskResultReferencesOnlyStreaming(ctx, record, result, workflowMaxResultMediaBytes, func(ctx context.Context, task *generationsvc.WorkflowTaskRecord, mime string, stream *storageservice.MediaStreamFile, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
				if strings.TrimSpace(task.UserID) == "" || stream == nil || stream.Size <= 0 || stream.Size > workflowMaxResultMediaBytes {
					return generationsvc.StoredResultRef{}, errWorkflowMediaStore
				}
				mime = strings.TrimSpace(strings.Split(mime, ";")[0])
				if mime == "" {
					mime = http.DetectContentType(stream.Head)
				}
				var stored generationsvc.StoredResultRef
				var err error
				if svc.deps.StoreTaskResultMediaFile != nil {
					stored, err = svc.deps.StoreTaskResultMediaFile(ctx, store, *task, mime, stream.Path, stream.Size, meta)
				} else {
					data, readErr := io.ReadAll(stream.File)
					if readErr != nil {
						return generationsvc.StoredResultRef{}, readErr
					}
					stored, err = svc.deps.StoreTaskResultMedia(ctx, store, *task, mime, data, meta)
				}
				if err != nil {
					return generationsvc.StoredResultRef{}, err
				}
				if !generationsvc.DurableResultReference(stored.Url) && !generationsvc.DurableResultReference(stored.StorageKey) {
					return generationsvc.StoredResultRef{}, errWorkflowMediaStore
				}
				return stored, nil
			})
			if persistErr != nil {
				persistFailure = persistErr.Error()
			} else if durable, persistErr = svc.normalizeGenerationResult(store, record, durable); persistErr != nil {
				persistFailure = persistErr.Error()
			} else if raw, marshalErr := json.Marshal(durable); marshalErr != nil {
				return marshalErr
			} else {
				resultJSON = string(raw)
			}
		}
	}
	if persistFailure != "" {
		succeeded = false
		normalized = "failed"
		failure = "上游已成功但结果保存失败：" + persistFailure
		review = true
		resultJSON = ""
		evidence.ResultPersistenceFailed = true
		evidence.UpstreamSucceeded = true
		evidence.Summary = "上游已成功但本地结果保存失败"
	}
	if succeeded && (evidence.Capability == "audio" || record.Type == "canvas_audio") {
		upstreamBody := workflowUpstreamBodyFromRaw(resultJSON)
		if ms := workflowssvc.ParseAudioDurationMs(upstreamBody); ms > 0 {
			evidence.AudioDurationMs, evidence.AudioEvidenceSource, evidence.AudioEvidenceError = ms, "metadata", ""
		} else {
			evidence.AudioEvidenceSource, evidence.AudioEvidenceError = "unavailable", "工作流音频结果缺少时长证据"
		}
	}
	if !succeeded {
		if kind.ResultPersistenceFailed {
			evidence.ResultPersistenceFailed = true
			evidence.UpstreamSucceeded = true
		}
		if !review {
			evidence.UpstreamFailed = true
		}
		if evidence.Summary == "" && review {
			evidence.Summary = failure
		}
	}
	evidenceJSON := encodeWorkflowEvidence(evidence)
	var completion *generationsvc.WorkflowTaskRecord
	changed := false
	txErr := store.Transaction(func(tx *gorm.DB) error {
		// 统一锁序：先锁账单归属的算力账户，再锁 tasks 写终态，最后调用 FinalizeTaskOutcomeInTx 锁 billing_orders。
		if err := svc.lockTaskSettlementAccountTx(tx, record.BillingOrderID); err != nil {
			return err
		}
		var completeErr error
		if succeeded {
			completion, changed, completeErr = generationsvc.CompleteWorkflowTaskInTx(tx, taskID, "completed", resultJSON, "", evidenceJSON, "")
		} else {
			completion, changed, completeErr = generationsvc.CompleteWorkflowTaskInTx(tx, taskID, "failed", "", failure, evidenceJSON, dispatchState)
		}
		if completeErr != nil || !changed || completion == nil {
			return completeErr
		}
		if strings.TrimSpace(completion.BillingOrderID) == "" {
			return nil
		}
		outcome := WorkflowBillingOutcome{
			Status: "failed", Reason: failure, Review: review,
			ProviderRequestID: kernel.FirstNonBlankRaw(completion.ProviderRequestID, evidence.ProviderRequestID), Evidence: evidence,
		}
		if succeeded {
			outcome.Status, outcome.Reason, outcome.Review = "succeeded", "", false
			if prepErr := svc.PrepareWorkflowBillingSettlement(tx, completion.UserID, taskID, completion.BillingOrderID); prepErr != nil {
				outcome.Review = true
				outcome.Reason = "工作流完成但计费证据准备失败：" + prepErr.Error()
			}
		}
		if svc.deps.FinalizeTaskOutcomeInTx == nil {
			return nil
		}
		return svc.deps.FinalizeTaskOutcomeInTx(tx, completion.BillingOrderID, outcome)
	})
	if txErr != nil {
		return txErr
	}
	if !changed || completion == nil {
		return nil
	}
	terminalStatus := taskstate.TaskStatusFailed
	if succeeded {
		terminalStatus = taskstate.TaskStatusSucceeded
	}
	svc.notifyTaskTerminal(taskID, terminalStatus)
	if len(captures) > 0 && captures[0] == nil {
		return nil
	}
	finishedAt := time.Now()
	finalStatus := "failed"
	if succeeded {
		finalStatus = "completed"
	}
	logInput := LogEntry{UserID: completion.UserID, TaskID: taskID, BillingOrderID: completion.BillingOrderID, Source: "workflow", Path: "/api/v1/tasks/" + taskID, Method: "TASK", ChannelID: evidence.ChannelID, RequestKind: "create", StatusCode: 200, Billable: false}
	if finalStatus == "failed" {
		logInput.StatusCode, logInput.Error = 0, failure
	}
	planProtocol, planRelease := "", ""
	if snapshot, found, lookupErr := svc.workflowTaskSnapshot(store, completion.UserID, taskID); lookupErr == nil && found {
		logInput.UserDisplayName, logInput.Model, logInput.ChannelName = snapshot.log.UserDisplayName, snapshot.log.Model, snapshot.log.ChannelName
		logInput.ChannelKeyID, logInput.ChannelKeyMasked = snapshot.log.ChannelKeyID, snapshot.log.ChannelKeyMasked
		logInput.TraceID, logInput.RequestID, logInput.RouteRun = snapshot.log.TraceID, snapshot.log.RequestID, snapshot.log.RouteRun
		logInput.Capability = snapshot.log.Capability
		logInput.BillingOrderID = kernel.FirstNonBlankRaw(snapshot.log.BillingOrderID, completion.BillingOrderID)
		if strings.TrimSpace(snapshot.log.ChannelID) != "" {
			logInput.ChannelID = snapshot.log.ChannelID
		}
		if createdAt, parseErr := time.Parse(time.RFC3339Nano, snapshot.createdAt); parseErr == nil {
			logInput.DurationMs = max(0, finishedAt.Sub(createdAt).Milliseconds())
		}
		if decodedPlan, planErr := decodeWorkflowPlan(snapshot.planJSON); planErr == nil {
			planProtocol = decodedPlan.Protocol
			planRelease = decodedPlan.ProtocolRelease
			if strings.TrimSpace(logInput.ChannelKeyID) == "" {
				logInput.ChannelKeyID = strings.TrimSpace(decodedPlan.ChannelKeyID)
			}
			if strings.TrimSpace(logInput.ChannelKeyMasked) == "" {
				logInput.ChannelKeyMasked = strings.TrimSpace(decodedPlan.ChannelKeyMasked)
			}
		}
	}
	logInput.ProtocolPluginID, logInput.ProtocolPluginName, logInput.ProtocolPluginVersion, logInput.ProtocolProviderID = workflowLogProtocol(
		record.Provider, planProtocol, kernel.FirstNonBlankRaw(logInput.Capability, evidence.Capability), planRelease,
	)
	response := map[string]any{"id": taskID, "status": workflowssvc.WorkflowPublicStatus(finalStatus)}
	if failure != "" {
		response["error"] = failure
	}
	if len(captures) > 0 && captures[0] != nil {
		capture := captures[0]
		if capture.Path != "" {
			logInput.Path, logInput.Method = capture.Path, capture.Method
		}
		if capture.UpstreamURL != "" {
			logInput.UpstreamURL = capture.UpstreamURL
		}
		if capture.RequestBody != "" {
			logInput.RequestBody = capture.RequestBody
		}
		if capture.ResponseBody != "" {
			response["responseBody"] = jsonOrString(capture.ResponseBody)
		}
		if capture.StatusCode != 0 {
			response["upstreamHttpStatus"] = capture.StatusCode
		}
	} else if request, found, lookupErr := workflowsrepository.NewStore(store).GetComfyBridgeRequestByTaskID(taskID); lookupErr == nil && found {
		if bridgeID := strings.TrimSpace(request.BridgeID); bridgeID != "" && logInput.UpstreamURL == "" {
			logInput.UpstreamURL = "comfyui-bridge://" + bridgeID
		}
		logInput.RequestBody = string(workflowssvc.WorkflowLogJSON(request.PayloadJSON, ""))
		if request.ResultJSON != "" {
			response["responseBody"] = workflowssvc.WorkflowLogJSON(request.ResultJSON, "")
		}
	}
	encoded, _ := json.Marshal(response)
	logInput.ResponseBody = string(encoded)
	if svc.deps.LogAPICall != nil {
		logCtx, cancelLog := kernel.BoundedContext(10 * time.Second)
		_ = svc.deps.LogAPICall(store, logCtx, logInput)
		cancelLog()
	}
	return nil
}

// jsonOrString 先检查原始文本是否为合法 JSON；非 JSON（例如上游 502 HTML 错误页）按普通字符串写入，
// 避免强转 json.RawMessage 导致外层 json.Marshal 失败丢失响应体。
func jsonOrString(raw string) any {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" && json.Valid([]byte(trimmed)) {
		return json.RawMessage(trimmed)
	}
	return raw
}

// workflowLogProtocol 按工作流提供方、协议 ID、能力与发布版本解析 api_call_logs 协议元数据。
func workflowLogProtocol(provider, protocolID, capability, release string) (pluginID, pluginName, pluginVersion, providerID string) {
	provider = strings.ToLower(strings.TrimSpace(provider))
	providerID = strings.TrimSpace(protocolID)
	if providerID == "" {
		providerID = workflowssvc.WorkflowProviderProtocolForCapability(provider, capability)
	}
	if providerID == "" {
		providerID = provider
	}
	lowerProviderID := strings.ToLower(providerID)
	switch {
	case provider == "runninghub" || strings.HasPrefix(lowerProviderID, "runninghub-workflow"):
		pluginID = workflowPluginRunningHub
		pluginName = "RunningHub 工作流"
		pluginVersion = strings.TrimSpace(release)
	case provider == "comfyui" || strings.HasPrefix(lowerProviderID, "comfyui-workflow"):
		pluginID = "comfyui-bridge"
		pluginName = "ComfyUI 工作流"
		pluginVersion = kernel.FirstNonBlankRaw(strings.TrimSpace(release), "1.0.0")
	default:
		pluginVersion = strings.TrimSpace(release)
	}
	return pluginID, pluginName, pluginVersion, providerID
}

func comfyWorkflowPayload(entry WorkflowEntry, input workflowssvc.WorkflowRunInput, overrides []workflowssvc.WorkflowOverride) map[string]any {
	media := func(prefix string, values []string) []map[string]any {
		items := make([]map[string]any, 0, len(values))
		for index, value := range values {
			item := map[string]any{"id": fmt.Sprintf("%s:%d", prefix, index)}
			if prefix == "video" && strings.HasPrefix(value, "comfy:") {
				item["filename"] = strings.TrimPrefix(value, "comfy:")
			} else if strings.HasPrefix(value, "data:") {
				item["dataUrl"] = value
			} else {
				item["url"] = value
			}
			items = append(items, item)
		}
		return items
	}
	payload := map[string]any{
		"mode": entry.Capability, "workflowId": entry.WorkflowID, "workflowJson": entry.WorkflowJSON, "workflowFields": entry.Fields, "workflowOverrides": overrides,
		"referenceImages": media("image", input.ReferenceImages), "referenceVideos": media("video", input.ReferenceVideos), "referenceAudios": media("audio", input.ReferenceAudios),
	}
	if input.Mask != "" {
		mask := media("mask", []string{input.Mask})[0]
		mask["id"] = "mask"
		payload["mask"] = mask
	}
	return payload
}

func workflowResultURLs(raw string) ([]string, error) {
	return decodeWorkflowResultMediaURLs(raw)
}
