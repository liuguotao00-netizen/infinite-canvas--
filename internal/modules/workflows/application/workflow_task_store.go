package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	storageservice "mfncanvas/internal/modules/storage/service"
	workflowsrepository "mfncanvas/internal/modules/workflows/repository"
	workflowssvc "mfncanvas/internal/modules/workflows/service"
	kernel "mfncanvas/internal/platform/kernel"
)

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

func storedWorkflowMatches(prior workflowSnapshot, channelID, modelName string) bool {
	return strings.TrimSpace(prior.log.ChannelID) == strings.TrimSpace(channelID) && strings.TrimSpace(prior.log.Model) == strings.TrimSpace(modelName)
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
	record := generationsvc.WorkflowTaskRecord{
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
		Status:            "queued",
		Prompt:            input.Prompt,
		Provider:          entry.Provider,
		Model:             modelName,
		BillingOrderID:    billingOrderID,
		InputJSON:         inputJSON,
		WorkflowPlanJSON:  planJSON,
		RouteRun:          1,
		CreatedAt:         time.Now(),
	}
	if err := generationsvc.CreateWorkflowTaskRecord(store, record); err != nil {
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
	return svc.finishWorkflowTaskWithReview(ctx, store, taskID, status, urls, failure, false, captures...)
}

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
func (svc Service) finishWorkflowTaskWithReview(ctx context.Context, store *gorm.DB, taskID, status string, urls []string, failure string, review bool, captures ...*LogEntry) error {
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
	if strings.TrimSpace(record.ProviderRequestID) != "" {
		evidence.SubmissionOutcome = "accepted"
		evidence.ProviderSubmitted = true
	} else {
		evidence.SubmissionOutcome = "not_submitted"
	}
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
		if svc.deps.StoreTaskResultMedia == nil {
			persistFailure = "任务结果存储未初始化"
		} else {
			durable, persistErr := TaskResultReferencesOnly(ctx, record, result, func(ctx context.Context, task *generationsvc.WorkflowTaskRecord, mime string, data []byte, meta generationsvc.ResultMediaMeta) (generationsvc.StoredResultRef, error) {
				if strings.TrimSpace(task.UserID) == "" || len(data) == 0 || int64(len(data)) > generationsvc.MaxProtocolResponseBytes {
					return generationsvc.StoredResultRef{}, errWorkflowMediaStore
				}
				mime = strings.TrimSpace(strings.Split(mime, ";")[0])
				if mime == "" {
					mime = http.DetectContentType(data)
				}
				stored, err := svc.deps.StoreTaskResultMedia(ctx, store, *task, mime, data, meta)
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
		var completeErr error
		if succeeded {
			completion, changed, completeErr = generationsvc.CompleteWorkflowTaskInTx(tx, taskID, "completed", resultJSON, "", evidenceJSON)
		} else {
			completion, changed, completeErr = generationsvc.CompleteWorkflowTaskInTx(tx, taskID, "failed", "", failure, evidenceJSON)
		}
		if completeErr != nil || !changed || completion == nil {
			return completeErr
		}
		if strings.TrimSpace(completion.BillingOrderID) == "" {
			return nil
		}
		outcome := WorkflowBillingOutcome{
			Status: "failed", Reason: failure, Review: review,
			ProviderRequestID: completion.ProviderRequestID, Evidence: evidence,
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
	if !changed || completion == nil || len(captures) > 0 && captures[0] == nil {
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
	if snapshot, found, lookupErr := svc.workflowTaskSnapshot(store, completion.UserID, taskID); lookupErr == nil && found {
		logInput.UserDisplayName, logInput.Model, logInput.ChannelName = snapshot.log.UserDisplayName, snapshot.log.Model, snapshot.log.ChannelName
		logInput.TraceID, logInput.RequestID, logInput.RouteRun = snapshot.log.TraceID, snapshot.log.RequestID, snapshot.log.RouteRun
		logInput.Capability = snapshot.log.Capability
		logInput.BillingOrderID = kernel.FirstNonBlankRaw(snapshot.log.BillingOrderID, completion.BillingOrderID)
		if strings.TrimSpace(snapshot.log.ChannelID) != "" {
			logInput.ChannelID = snapshot.log.ChannelID
		}
		if createdAt, parseErr := time.Parse(time.RFC3339Nano, snapshot.createdAt); parseErr == nil {
			logInput.DurationMs = max(0, finishedAt.Sub(createdAt).Milliseconds())
		}
	}
	response := map[string]any{"id": taskID, "status": workflowssvc.WorkflowPublicStatus(finalStatus)}
	if failure != "" {
		response["error"] = failure
	}
	if len(captures) > 0 && captures[0] != nil {
		capture := captures[0]
		if capture.Path != "" {
			logInput.Path, logInput.Method = capture.Path, capture.Method
		}
		if capture.RequestBody != "" {
			logInput.RequestBody = capture.RequestBody
		}
		if capture.ResponseBody != "" {
			response["responseBody"] = json.RawMessage(capture.ResponseBody)
		}
		if capture.StatusCode != 0 {
			response["upstreamHttpStatus"] = capture.StatusCode
		}
	} else if request, found, lookupErr := workflowsrepository.NewStore(store).GetComfyBridgeRequestByTaskID(taskID); lookupErr == nil && found {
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
