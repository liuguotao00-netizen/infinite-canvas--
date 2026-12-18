package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

type WorkflowTaskResult struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"`
	Progress int      `json:"progress"`
	URLs     []string `json:"urls,omitempty"`
	Error    string   `json:"error,omitempty"`
}

const workflowTaskTimeout = time.Hour

var ErrWorkflowTaskNotFound = errors.New("工作流任务不存在")

// ExecuteChannelModelWorkflow 按 channel_models 上的工作流协议提交任务。计费由 CreateTask 预先冻结。
func ExecuteChannelModelWorkflow(ctx context.Context, actor model.AuthUser, channel model.ModelChannel, row model.ChannelModel, entry model.WorkflowEntry, input WorkflowRunInput, billingOrderID string, credits float64) (result WorkflowTaskResult, err error) {
	provider := workflowProviderFromProtocol(row.Protocol)
	if provider == "" {
		provider = strings.ToLower(strings.TrimSpace(entry.Provider))
	}
	entry.Provider = provider
	if provider != "runninghub" && provider != "comfyui" {
		return WorkflowTaskResult{}, BadAuthRequest("工作流协议无效")
	}
	if provider == "comfyui" && strings.ToLower(strings.TrimSpace(entry.Kind)) != "workflow" {
		return WorkflowTaskResult{}, BadAuthRequest("ComfyUI 只支持 Workflow 类型")
	}
	if input.ExpectedCapability != "" && input.ExpectedCapability != entry.Capability {
		return WorkflowTaskResult{}, safeMessageError{message: "工作流用途与当前生成入口不匹配"}
	}
	overrides, err := ResolveWorkflowFields(entry, input)
	if err != nil {
		return WorkflowTaskResult{}, safeMessageError{message: err.Error()}
	}
	modelKey := adminFirstNonEmpty(row.ModelKey, entry.WorkflowID)
	modelName := adminFirstNonEmpty(modelKey, entry.Title)
	taskID := workflowTaskID(actor.ID, entry.Capability, input.ClientTaskID)
	if prior, found, lookupErr := workflowTaskSnapshot(actor.ID, taskID); lookupErr != nil {
		return WorkflowTaskResult{}, lookupErr
	} else if found {
		if !storedWorkflowMatches(prior, channel.ID, modelName) {
			return WorkflowTaskResult{}, errors.New("任务 ID 已用于其他工作流")
		}
		if billingOrderID != "" && prior.billingOrderID != billingOrderID {
			_ = RefundBilling(billingOrderID, "工作流任务已存在")
		}
		return prior.result, nil
	}
	if err := createWorkflowTaskRecord(actor, taskID, channel, entry, input, billingOrderID, credits, modelKey); err != nil {
		if prior, found, lookupErr := workflowTaskSnapshot(actor.ID, taskID); lookupErr == nil && found && storedWorkflowMatches(prior, channel.ID, modelName) {
			if billingOrderID != "" && prior.billingOrderID != billingOrderID {
				_ = RefundBilling(billingOrderID, "工作流任务已存在")
			}
			return prior.result, nil
		}
		return WorkflowTaskResult{}, err
	}
	_ = MarkBillingRunning(billingOrderID, taskID)
	startedAt := time.Now()
	traceID, requestID, routeRun := "", "", 0
	if traceTask, traceErr := repository.GetTask(taskID); traceErr == nil && traceTask != nil {
		traceID, requestID, routeRun = traceTask.TraceID, traceTask.RequestID, traceTask.RouteRun
	}
	logInput := model.ApiCallLog{UserID: actor.ID, UserDisplayName: actor.Username, TaskID: taskID, TraceID: traceID, RequestID: requestID, RouteRun: routeRun, BillingOrderID: billingOrderID, Source: "workflow", Path: "/api/v1/tasks", Method: "POST", Model: modelKey, ChannelID: channel.ID, ChannelName: channel.Name, Capability: entry.Capability, Billable: false}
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
			response["responseBody"] = json.RawMessage(logInput.ResponseBody)
		}
		if err != nil {
			response["error"] = err.Error()
		}
		encoded, _ := json.Marshal(response)
		logInput.ResponseBody = string(encoded)
		logInput.TaskID = result.ID
		LogAPICall(ctx, logInput)
	}()
	if provider == "comfyui" {
		payload := comfyWorkflowPayload(entry, input, overrides)
		encoded, _ := json.Marshal(payload)
		logInput.RequestBody = string(workflowLogJSON(string(encoded), ""))
		request, queueErr := QueueComfyBridge("system", "system", channel.BridgeID, taskID, entry.Capability, payload)
		if queueErr != nil {
			return WorkflowTaskResult{}, errors.Join(queueErr, finishWorkflowTask(taskID, "failed", nil, queueErr.Error(), nil))
		}
		logInput.RequestBody = string(workflowLogJSON(request.PayloadJSON, ""))
		return WorkflowTaskResult{ID: taskID, Status: "queued", Progress: 0}, nil
	}
	upstreamID, err := SubmitRunningHubTask(ctx, channel, entry, input, overrides, &logInput)
	if err != nil {
		if finishErr := finishWorkflowTask(taskID, "failed", nil, err.Error(), nil); finishErr != nil {
			return WorkflowTaskResult{}, errors.Join(err, finishErr)
		}
		return WorkflowTaskResult{}, safeMessageError{message: err.Error()}
	}
	if err := markRunningHubTask(actor.ID, taskID, upstreamID); err != nil {
		return WorkflowTaskResult{}, errors.Join(err, finishWorkflowTask(taskID, "failed", nil, err.Error(), nil))
	}
	return WorkflowTaskResult{ID: taskID, Status: "running", Progress: 10}, nil
}

func GetWorkflowTask(ctx context.Context, user model.AuthUser, taskID string) (WorkflowTaskResult, error) {
	switch {
	case strings.HasPrefix(taskID, "client_image_task_"):
		taskID = workflowTaskID(user.ID, "image", taskID)
	case strings.HasPrefix(taskID, "client_video_task_"):
		taskID = workflowTaskID(user.ID, "video", taskID)
	case strings.HasPrefix(taskID, "client_audio_task_"):
		taskID = workflowTaskID(user.ID, "audio", taskID)
	}
	snapshot, found, err := workflowTaskSnapshot(user.ID, taskID)
	if err != nil {
		return WorkflowTaskResult{}, err
	}
	if !found {
		return WorkflowTaskResult{}, ErrWorkflowTaskNotFound
	}
	bridgeRequest, hasBridge, err := repository.GetComfyBridgeRequestByTaskID(taskID)
	if err != nil {
		return WorkflowTaskResult{}, err
	}
	if snapshot.result.Status == "failed" {
		return snapshot.result, nil
	}
	if !hasBridge && snapshot.upstreamID != "" && snapshot.result.Status != "succeeded" {
		if err := refreshRunningHubWorkflowTask(ctx, taskID, snapshot); err != nil {
			return WorkflowTaskResult{}, err
		}
		snapshot, found, err = workflowTaskSnapshot(user.ID, taskID)
		if err != nil {
			return WorkflowTaskResult{}, err
		}
		if !found {
			return WorkflowTaskResult{}, ErrWorkflowTaskNotFound
		}
		if snapshot.result.Status == "failed" || snapshot.result.Status == "succeeded" {
			return snapshot.result, nil
		}
	}
	if !hasBridge && snapshot.result.Status != "succeeded" && snapshot.upstreamID == "" {
		if started, parseErr := time.Parse(time.RFC3339, snapshot.createdAt); parseErr == nil && time.Since(started) > workflowTaskTimeout {
			if err := finishWorkflowTask(taskID, "failed", nil, "工作流任务超过 1 小时仍未完成"); err != nil {
				return WorkflowTaskResult{}, err
			}
			latest, _, err := workflowTaskSnapshot(user.ID, taskID)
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
		if _, err := expireComfyBridgeRequests(bridgeRequest.BridgeID); err != nil {
			return WorkflowTaskResult{}, err
		}
		bridgeRequest, err = repository.GetComfyBridgeRequest(bridgeRequest.ID)
		if err != nil {
			return WorkflowTaskResult{}, err
		}
		switch bridgeRequest.Status {
		case "failed":
			if err := finishWorkflowTask(taskID, "failed", nil, bridgeRequest.Error); err != nil {
				return WorkflowTaskResult{}, err
			}
		case "succeeded":
			urls, err := workflowResultURLs(bridgeRequest.ResultJSON)
			if err != nil {
				if finishErr := finishWorkflowTask(taskID, "failed", nil, err.Error()); finishErr != nil {
					return WorkflowTaskResult{}, errors.Join(err, finishErr)
				}
			} else {
				if err := finishWorkflowTask(taskID, "completed", urls, ""); err != nil {
					return WorkflowTaskResult{}, err
				}
			}
		case "claimed":
			return WorkflowTaskResult{ID: taskID, Status: "running", Progress: 30}, nil
		}
	}
	latest, _, err := workflowTaskSnapshot(user.ID, taskID)
	if err == nil && hasBridge && latest.result.Status == "succeeded" && len(latest.result.URLs) == 0 {
		if urls, parseErr := workflowResultURLs(bridgeRequest.ResultJSON); parseErr == nil {
			latest.result.URLs = urls
		}
	}
	return latest.result, err
}

type workflowSnapshot struct {
	result         WorkflowTaskResult
	upstreamID     string
	billingOrderID string
	createdAt      string
	log            model.ApiCallLog
}

func refreshRunningHubWorkflowTask(ctx context.Context, taskID string, snapshot workflowSnapshot) error {
	if snapshot.upstreamID == "" || snapshot.result.Status == "succeeded" || snapshot.result.Status == "failed" {
		return nil
	}
	channelID := strings.TrimSpace(snapshot.log.ChannelID)
	if channelID == "" {
		return nil
	}
	channels, err := LoadSystemChannels()
	if err != nil {
		return err
	}
	var channel model.ModelChannel
	found := false
	for _, item := range channels {
		if item.ID == channelID {
			channel = item
			found = true
			break
		}
	}
	if !found || strings.TrimSpace(channel.APIKey) == "" {
		return nil
	}
	urls, done, err := PollRunningHubTask(ctx, channel, snapshot.upstreamID, nil)
	if err != nil {
		if errors.Is(err, errRunningHubTaskTerminal) {
			return finishWorkflowTask(taskID, "failed", nil, err.Error(), nil)
		}
		return nil
	}
	if !done {
		return nil
	}
	return finishWorkflowTask(taskID, "completed", urls, "", nil)
}

func workflowTaskSnapshot(userID, taskID string) (workflowSnapshot, bool, error) {
	task, found, err := repository.GetTaskForUser(userID, taskID)
	if err != nil {
		return workflowSnapshot{}, false, err
	}
	if !found || task == nil {
		return workflowSnapshot{}, false, nil
	}
	exec := parseTaskExecEnvelope(task.InputJSON)
	urls := workflowURLsFromResultJSON(task.ResultJSON)
	createdAt := ""
	if !task.CreatedAt.IsZero() {
		createdAt = task.CreatedAt.UTC().Format(time.RFC3339Nano)
	}
	return workflowSnapshot{
		result: WorkflowTaskResult{
			ID:       task.ID,
			Status:   workflowPublicStatus(string(task.Status)),
			Progress: task.Progress,
			URLs:     urls,
			Error:    task.Error,
		},
		upstreamID:     task.ProviderRequestID,
		billingOrderID: task.BillingOrderID,
		createdAt:      createdAt,
		log: model.ApiCallLog{
			UserID:         task.UserID,
			TraceID:        task.TraceID,
			RequestID:      task.RequestID,
			RouteRun:       task.RouteRun,
			BillingOrderID: task.BillingOrderID,
			Model:          task.Model,
			ChannelID:      firstNonEmpty(exec.ChannelID, exec.UserChannelID),
			ChannelName:    exec.ChannelName,
			Capability:     capabilityFromTaskType(task.Type),
		},
	}, true, nil
}

func workflowURLsFromResultJSON(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var payload map[string]any
	if json.Unmarshal([]byte(raw), &payload) != nil || payload == nil {
		return nil
	}
	items, _ := payload["media"].([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		entry, _ := item.(map[string]any)
		if entry == nil {
			continue
		}
		url := strings.TrimSpace(taskResultString(entry, "dataUrl"))
		if url == "" {
			if key := strings.TrimSpace(taskResultString(entry, "storageKey")); key != "" {
				if id := ParseResourceID(key); id != "" {
					url = ResourceFileURL(id)
				}
			}
		}
		if url != "" {
			out = append(out, url)
		}
	}
	return out
}

func workflowPublicStatus(status string) string {
	if status == "completed" || status == "succeeded" {
		return "succeeded"
	}
	if status == "failed" || status == "cancelled" {
		return "failed"
	}
	if status == "running" || status == "processing" {
		return "running"
	}
	return "queued"
}

func workflowTaskID(userID, capability, clientID string) string {
	if strings.TrimSpace(clientID) != "" {
		return "wf-" + capability + "-" + uuid.NewSHA1(uuid.NameSpaceOID, []byte(userID+":"+clientID)).String()
	}
	return "wf-" + capability + "-" + uuid.NewString()
}

func storedWorkflowMatches(prior workflowSnapshot, channelID, modelName string) bool {
	return strings.TrimSpace(prior.log.ChannelID) == strings.TrimSpace(channelID) && strings.TrimSpace(prior.log.Model) == strings.TrimSpace(modelName)
}

func createWorkflowTaskRecord(user model.AuthUser, id string, channel model.ModelChannel, entry model.WorkflowEntry, input WorkflowRunInput, billingOrderID string, credits float64, modelKey string) error {
	_ = credits
	modelName := adminFirstNonEmpty(modelKey, entry.Title)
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
	exec := taskExecEnvelope{
		ChannelID:    channel.ID,
		ChannelName:  channel.Name,
		ModelKey:     modelName,
		Source:       source,
		SourceID:     strings.TrimSpace(input.SourceID),
		NodeID:       strings.TrimSpace(input.NodeID),
		ClientTaskID: strings.TrimSpace(id),
		Capability:   entry.Capability,
		Protocol:     entry.Provider,
		Mode:         entry.Capability,
		VideoSeconds: strings.TrimSpace(input.VideoSeconds),
		Size:         strings.TrimSpace(input.Size),
	}
	inputJSON, err := withTaskExecEnvelope(map[string]any{
		"workflow": true,
		"prompt":   input.Prompt,
		"config":   map[string]any{"channelId": channel.ID, "model": modelName},
	}, exec)
	if err != nil {
		return err
	}
	task := &model.Task{
		ID:             id,
		TraceID:        uuid.NewString(),
		RequestID:      uuid.NewString(),
		UserID:         user.ID,
		ProjectID:      strings.TrimSpace(input.SourceID),
		Type:           taskType,
		Status:         model.TaskStatusQueued,
		Prompt:         input.Prompt,
		Provider:       entry.Provider,
		Model:          modelName,
		BillingOrderID: billingOrderID,
		InputJSON:      inputJSON,
		RouteRun:       1,
	}
	if err := repository.CreateTask(task); err != nil {
		return err
	}
	if strings.TrimSpace(billingOrderID) != "" {
		linkBillingOrderTaskID(billingOrderID, task.ID)
	}
	return nil
}

func markRunningHubTask(userID, taskID, upstreamID string) error {
	task, found, err := repository.GetTaskForUser(userID, taskID)
	if err != nil {
		return err
	}
	if !found || task == nil {
		return errors.New("工作流任务不存在")
	}
	task.Status = model.TaskStatusRunning
	task.Progress = 10
	task.Stage = "工作流执行中"
	task.ProviderRequestID = strings.TrimSpace(upstreamID)
	task.PollStage = "poll"
	now := time.Now()
	if task.StartedAt == nil {
		task.StartedAt = &now
	}
	return repository.SaveTask(task)
}

func finishWorkflowTask(taskID, status string, urls []string, failure string, captures ...*model.ApiCallLog) error {
	resultJSON := ""
	normalized := strings.TrimSpace(status)
	if normalized == "completed" || normalized == "succeeded" {
		task, lookupErr := repository.GetTask(taskID)
		if lookupErr != nil {
			return lookupErr
		}
		if task == nil {
			return ErrWorkflowTaskNotFound
		}
		result := map[string]any{}
		_ = json.Unmarshal([]byte(strings.TrimSpace(task.ResultJSON)), &result)
		if result == nil {
			result = map[string]any{}
		}
		if len(urls) > 0 {
			result["url"] = urls[0]
			result["urls"] = urls
		}
		durable, persistErr := taskResultReferencesOnly(task, result, storeTaskResultMedia)
		if persistErr != nil {
			return finishWorkflowTask(taskID, "failed", nil, persistErr.Error(), captures...)
		}
		durable, persistErr = normalizeGenerationResult(task, durable)
		if persistErr != nil {
			return finishWorkflowTask(taskID, "failed", nil, persistErr.Error(), captures...)
		}
		raw, marshalErr := json.Marshal(durable)
		if marshalErr != nil {
			return marshalErr
		}
		resultJSON = string(raw)
	}
	changed, billingOrderID, channelID, userID, err := repository.CompleteWorkflowTask(taskID, status, resultJSON, failure)
	finishedAt := time.Now()
	if err != nil || !changed {
		return err
	}
	if billingOrderID != "" {
		if status == "failed" {
			if refundErr := RefundBilling(billingOrderID, firstNonEmpty(failure, "工作流任务失败退款")); refundErr != nil {
				return refundErr
			}
		} else if status == "completed" {
			if settleErr := settleWorkflowBilling(userID, taskID, billingOrderID, ""); settleErr != nil {
				return settleErr
			}
		}
	}
	if len(captures) > 0 && captures[0] == nil {
		return nil
	}
	logInput := model.ApiCallLog{UserID: userID, TaskID: taskID, BillingOrderID: billingOrderID, Source: "workflow", Path: "/api/v1/tasks/" + taskID, Method: "TASK", ChannelID: channelID, RequestKind: model.ApiCallRequestKindCreate, StatusCode: 200, Billable: false}
	if status == "failed" {
		logInput.StatusCode, logInput.Error = 0, failure
	}
	if snapshot, found, lookupErr := workflowTaskSnapshot(userID, taskID); lookupErr == nil && found {
		logInput.UserDisplayName, logInput.Model, logInput.ChannelName = snapshot.log.UserDisplayName, snapshot.log.Model, snapshot.log.ChannelName
		logInput.TraceID, logInput.RequestID, logInput.RouteRun = snapshot.log.TraceID, snapshot.log.RequestID, snapshot.log.RouteRun
		logInput.Capability = snapshot.log.Capability
		logInput.BillingOrderID = firstNonEmpty(snapshot.log.BillingOrderID, billingOrderID)
		if strings.TrimSpace(snapshot.log.ChannelID) != "" {
			logInput.ChannelID = snapshot.log.ChannelID
		}
		if createdAt, parseErr := time.Parse(time.RFC3339Nano, snapshot.createdAt); parseErr == nil {
			logInput.DurationMs = max(0, finishedAt.Sub(createdAt).Milliseconds())
		}
	}
	response := map[string]any{"id": taskID, "status": workflowPublicStatus(status)}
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
	} else if request, found, lookupErr := repository.GetComfyBridgeRequestByTaskID(taskID); lookupErr == nil && found {
		logInput.RequestBody = string(workflowLogJSON(request.PayloadJSON, ""))
		if request.ResultJSON != "" {
			response["responseBody"] = workflowLogJSON(request.ResultJSON, "")
		}
	}
	encoded, _ := json.Marshal(response)
	logInput.ResponseBody = string(encoded)
	LogAPICall(context.Background(), logInput)
	return nil
}

func workflowLogJSON(raw, secret string) json.RawMessage {
	var payload any
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&payload); err != nil {
		if secret != "" {
			raw = strings.ReplaceAll(raw, secret, "[redacted]")
		}
		lower := strings.ToLower(strings.TrimSpace(raw))
		if strings.HasPrefix(lower, "data:") || strings.Contains(lower, "data:") && strings.Contains(lower, ";base64,") {
			raw = "[redacted media data]"
		} else {
			raw = redactLargePlainLogText(raw)
		}
		encoded, _ := json.Marshal(raw)
		return encoded
	}
	var redact func(any) any
	redact = func(value any) any {
		switch item := value.(type) {
		case string:
			if secret != "" {
				item = strings.ReplaceAll(item, secret, "[redacted]")
			}
			lower := strings.ToLower(strings.TrimSpace(item))
			if strings.HasPrefix(lower, "data:") || strings.Contains(lower, "data:") && strings.Contains(lower, ";base64,") {
				return "[redacted media data]"
			}
			if isLargeLogString(item) {
				return fmt.Sprintf("[redacted large string len=%d]", len(item))
			}
			return item
		case map[string]any:
			for key, child := range item {
				item[key] = redact(child)
			}
		case []any:
			for index, child := range item {
				item[index] = redact(child)
			}
		}
		return value
	}
	encoded, _ := json.Marshal(redact(payload))
	return encoded
}

func comfyWorkflowPayload(entry model.WorkflowEntry, input WorkflowRunInput, overrides []WorkflowOverride) map[string]any {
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
	var result struct {
		Images []struct {
			URL string `json:"url"`
		} `json:"images"`
		Video struct {
			URL string `json:"url"`
		} `json:"video"`
		Audio struct {
			URL string `json:"url"`
		} `json:"audio"`
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, errors.New("Bridge 产物格式无效")
	}
	urls := make([]string, 0, len(result.Images)+2)
	for _, image := range result.Images {
		if image.URL != "" {
			urls = append(urls, image.URL)
		}
	}
	if result.Video.URL != "" {
		urls = append(urls, result.Video.URL)
	}
	if result.Audio.URL != "" {
		urls = append(urls, result.Audio.URL)
	}
	if len(urls) == 0 {
		return nil, errors.New("Bridge 没有返回可用产物")
	}
	return urls, nil
}
