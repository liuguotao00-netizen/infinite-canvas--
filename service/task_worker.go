package service

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"mfncanvas/generation"
	"mfncanvas/model"
	"mfncanvas/repository"
)

var (
	taskDispatcherWake     = make(chan struct{}, 1)
	taskWorkerOnce         sync.Once
	detachedProviderPollDelay = 15 * time.Second
)

// StartTaskWorker 启动统一 Task 领取与执行循环。
func StartTaskWorker() {
	taskWorkerOnce.Do(func() {
		go runUnifiedTaskWorker()
	})
}

func wakeTaskDispatcher() {
	select {
	case taskDispatcherWake <- struct{}{}:
	default:
	}
}

func runUnifiedTaskWorker() {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	dispatch := func() {
		owner := "task-worker:" + uuid.NewString()
		task, err := repository.ClaimNextTask(owner, repository.TaskLease)
		if err != nil || task == nil || strings.TrimSpace(task.ID) == "" {
			return
		}
		go func(claimed *model.Task, leaseOwner string) {
			if err := processClaimedUnifiedTask(claimed, leaseOwner); err != nil {
				log.Printf("unified task worker failed id=%s err=%v", claimed.ID, err)
			}
			wakeTaskDispatcher()
		}(task, owner)
	}
	dispatch()
	for {
		select {
		case <-ticker.C:
			dispatch()
		case <-taskDispatcherWake:
			dispatch()
		}
	}
}

func processClaimedUnifiedTask(task *model.Task, owner string) error {
	if task == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()

	leaseDone := make(chan struct{})
	defer close(leaseDone)
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := repository.RenewTaskLease(task.ID, owner, repository.TaskLease); err != nil {
					cancel()
					return
				}
			case <-leaseDone:
				return
			}
		}
	}()

	latest, err := repository.GetTask(task.ID)
	if err != nil {
		return err
	}
	if latest == nil {
		return nil
	}
	*task = *latest
	if task.Status == model.TaskStatusCancelled {
		_ = repository.ReleaseTaskLease(task.ID, owner)
		return nil
	}

	exec := parseTaskExecEnvelope(task.InputJSON)
	input := parseTaskInputMap(task.InputJSON)
	channel, row, err := resolveUnifiedTaskChannel(task.UserID, input, exec)
	if err != nil {
		return failUnifiedTask(task, owner, err)
	}

	mode := strings.TrimSpace(exec.Mode)
	if mode == "" {
		mode, _ = createTaskMode(task.Type)
	}

	if strings.TrimSpace(task.ProviderRequestID) != "" {
		return pollUnifiedTaskUpstream(ctx, task, owner, channel, exec, mode)
	}

	switch strings.TrimSpace(task.Type) {
	case "canvas_text":
		return executeUnifiedTextTask(ctx, task, owner, channel, row, exec)
	case "canvas_image", "canvas_audio", "canvas_video", "video":
		return submitUnifiedDeclarativeTask(ctx, task, owner, channel, exec, mode)
	default:
		return failUnifiedTask(task, owner, BadAuthRequest("不支持的任务类型"))
	}
}

func resolveUnifiedTaskChannel(userID string, input map[string]any, exec taskExecEnvelope) (model.ModelChannel, model.ChannelModel, error) {
	if exec.Custom {
		return customChannelModelFromInput(input, firstNonEmpty(exec.Mode, strings.TrimSpace(exec.Capability)))
	}
	if strings.TrimSpace(exec.UserChannelID) != "" {
		channel, err := SelectUserLocalModelChannelForModel(userID, exec.ModelKey, exec.UserChannelID)
		if err != nil {
			return model.ModelChannel{}, model.ChannelModel{}, err
		}
		row := model.ChannelModel{
			ID:         exec.ChannelModelID,
			ModelKey:   exec.ModelKey,
			Protocol:   exec.Protocol,
			Capability: exec.Capability,
			Enabled:    true,
		}
		if exec.ChannelModelID != "" {
			if found, ok, lookupErr := repository.GetChannelModelByID(exec.ChannelModelID); lookupErr == nil && ok {
				row = found
			}
		}
		return channel, row, nil
	}
	channel, err := SelectModelChannelForModel(exec.ModelKey, exec.ChannelID, false)
	if err != nil {
		return model.ModelChannel{}, model.ChannelModel{}, err
	}
	row, found, err := repository.GetChannelModel(channel.ID, exec.ModelKey)
	if err != nil {
		return model.ModelChannel{}, model.ChannelModel{}, err
	}
	if !found {
		if exec.ChannelModelID != "" {
			if byID, ok, lookupErr := repository.GetChannelModelByID(exec.ChannelModelID); lookupErr == nil && ok {
				return channel, byID, nil
			}
		}
		return model.ModelChannel{}, model.ChannelModel{}, BadAuthRequest("渠道模型不可用")
	}
	return channel, row, nil
}

func executeUnifiedTextTask(ctx context.Context, task *model.Task, owner string, channel model.ModelChannel, row model.ChannelModel, exec taskExecEnvelope) error {
	_ = repository.UpdateTaskProgressForLease(task.ID, owner, "调用生成模型", 20)
	identity := adminFirstNonEmpty(row.ProviderModelKey, row.ModelKey, exec.ModelKey)
	capJSON := []byte(row.CapabilityConfigJSON)
	if exec.Custom && len(capJSON) == 0 {
		if raw := customCapabilityConfigJSON(parseTaskInputMap(task.InputJSON)); len(raw) > 0 {
			capJSON = raw
		}
	}
	protocol := firstNonEmpty(row.Protocol, exec.Protocol)
	profile, err := generation.ResolveModelCapabilityConfigForProtocol(protocol, firstNonEmpty(row.Capability, "text"), capJSON, identity)
	if err != nil {
		return failUnifiedTask(task, owner, BadAuthRequest(err.Error()))
	}
	var stream *CanvasTextStream
	if exec.Stream {
		stream = &CanvasTextStream{UserID: task.UserID, TaskID: task.ID}
	}
	out, raw, runErr := ExecuteCanvasText(ctx, channel, row, profile, []byte(exec.RequestBody), exec.ContentType, stream)
	if runErr != nil {
		PublishCanvasTextTerminal(task.UserID, task.ID)
		return failUnifiedTask(task, owner, runErr)
	}
	if err := completeUnifiedTextTask(task, owner, out, raw); err != nil {
		PublishCanvasTextTerminal(task.UserID, task.ID)
		return failUnifiedTask(task, owner, err)
	}
	PublishCanvasTextTerminal(task.UserID, task.ID)
	return nil
}

func submitUnifiedDeclarativeTask(ctx context.Context, task *model.Task, owner string, channel model.ModelChannel, exec taskExecEnvelope, mode string) error {
	_ = repository.UpdateTaskProgressForLease(task.ID, owner, "调用生成模型", 15)
	out, handled, submitErr := SubmitDeclarativeGeneration(ctx, mode, channel, exec.ModelKey, []byte(exec.RequestBody), exec.ContentType)
	if !handled {
		return failUnifiedTask(task, owner, BadAuthRequest("模型协议不可执行"))
	}
	if mode == "video" {
		return finishUnifiedVideoSubmit(task, owner, out, submitErr)
	}
	hold, err := classifyDeclarativeSubmit(out, submitErr, mode)
	if err != nil {
		return failUnifiedTask(task, owner, err)
	}
	if hold.Hold {
		return deferUnifiedProviderPoll(task, owner, hold)
	}
	return completeUnifiedDeclarativeResult(task, owner, mode, out, hold.UpstreamTaskID)
}

func finishUnifiedVideoSubmit(task *model.Task, owner string, out map[string]interface{}, submitErr error) error {
	if submitErr != nil {
		var pending ProviderStatePendingError
		if errors.As(submitErr, &pending) && strings.TrimSpace(pending.TaskID) != "" {
			return deferUnifiedProviderPoll(task, owner, declarativeSubmitHold{
				UpstreamTaskID: pending.TaskID,
				Stage:          firstNonEmpty(pending.Stage, "等待上游任务同步"),
				PollDelay:      declarativePendingDelay(pending),
				Hold:           true,
			})
		}
		return failUnifiedTask(task, owner, submitErr)
	}
	upstreamTaskID, status, videoURL, _ := VideoTaskCreateFromDeclarativeSubmit(out, task.Model)
	if upstreamTaskID == "" && videoURL == "" {
		return failUnifiedTask(task, owner, BadAuthRequest("视频接口没有返回任务 ID"))
	}
	if videoURL != "" || IsCompletedVideoTaskStatus(status) {
		raw, _ := json.Marshal(out)
		result := map[string]any{"url": videoURL, "video_url": videoURL, "data": []map[string]any{{"url": videoURL}}, "response": json.RawMessage(raw)}
		return succeedUnifiedTask(task, owner, result, 100)
	}
	return deferUnifiedProviderPoll(task, owner, declarativeSubmitHold{
		UpstreamTaskID: upstreamTaskID,
		Stage:          "后台仍在生成",
		PollDelay:      detachedProviderPollDelay,
		Hold:           true,
	})
}

func pollUnifiedTaskUpstream(ctx context.Context, task *model.Task, owner string, channel model.ModelChannel, exec taskExecEnvelope, mode string) error {
	body, contentType := canvasDeclarativePollBody(exec.RequestBody, exec.ContentType)
	out, handled, err := PollDeclarativeGenerationOnce(ctx, mode, channel, exec.ModelKey, body, contentType, task.ProviderRequestID)
	if ctx.Err() != nil {
		_ = repository.DeferRunningTaskForProviderPoll(task.ID, owner, "等待继续回查", detachedProviderPollDelay)
		return nil
	}
	if !handled {
		return failUnifiedTask(task, owner, BadAuthRequest("声明式协议未绑定，无法继续查询"))
	}
	if err != nil {
		var pending ProviderStatePendingError
		if errors.As(err, &pending) {
			delay := declarativePendingDelay(pending)
			if delay <= 0 {
				delay = detachedProviderPollDelay
			}
			stage := firstNonEmpty(pending.Stage, "等待上游任务同步")
			_ = repository.UpdateTaskProgressForLease(task.ID, owner, stage, bumpCanvasPollProgress(task.Progress))
			return repository.DeferRunningTaskForProviderPoll(task.ID, owner, stage, delay)
		}
		return failUnifiedTask(task, owner, err)
	}
	if mode == "video" {
		url, urlErr := videoURLFromDeclarativeResult(out)
		if urlErr != nil {
			return failUnifiedTask(task, owner, urlErr)
		}
		raw, _ := json.Marshal(out)
		result := map[string]any{"url": url, "video_url": url, "data": []map[string]any{{"url": url}}, "response": json.RawMessage(raw)}
		return succeedUnifiedTask(task, owner, result, 100)
	}
	return completeUnifiedDeclarativeResult(task, owner, mode, out, task.ProviderRequestID)
}

func deferUnifiedProviderPoll(task *model.Task, owner string, hold declarativeSubmitHold) error {
	stage := firstNonEmpty(hold.Stage, "后台仍在生成")
	delay := hold.PollDelay
	if delay <= 0 {
		delay = detachedProviderPollDelay
	}
	if err := repository.UpdateTaskProviderState(task.ID, hold.UpstreamTaskID, "poll", nil); err != nil {
		return err
	}
	progress := task.Progress
	if progress < 10 {
		progress = 10
	}
	_ = repository.UpdateTaskProgressForLease(task.ID, owner, stage, progress)
	if err := repository.DeferRunningTaskForProviderPoll(task.ID, owner, stage, delay); err != nil {
		return err
	}
	wakeTaskDispatcher()
	return nil
}

func completeUnifiedDeclarativeResult(task *model.Task, owner, mode string, out map[string]interface{}, upstreamID string) error {
	result := map[string]any{}
	raw, _ := json.Marshal(out)
	result["response"] = json.RawMessage(raw)
	if upstreamID != "" {
		result["upstreamTaskId"] = upstreamID
	}
	switch mode {
	case "image":
		urls, mimeType, bytes, err := imageURLsFromDeclarativeResult(out)
		if err != nil {
			return failUnifiedTask(task, owner, err)
		}
		result["url"] = urls[0]
		result["image_url"] = urls[0]
		if len(urls) > 1 {
			result["image_urls"] = urls
		}
		if mimeType != "" {
			result["mimeType"] = mimeType
		}
		if bytes > 0 {
			result["bytes"] = bytes
		}
	case "audio":
		url, mimeType, bytes, err := audioURLFromDeclarativeResult(out)
		if err != nil {
			return failUnifiedTask(task, owner, err)
		}
		result["url"] = url
		result["audio_url"] = url
		if mimeType != "" {
			result["mimeType"] = mimeType
		}
		if bytes > 0 {
			result["bytes"] = bytes
		}
	default:
		return failUnifiedTask(task, owner, BadAuthRequest("不支持的回查类型"))
	}
	return succeedUnifiedTask(task, owner, result, 100)
}

func completeUnifiedTextTask(task *model.Task, owner string, out map[string]interface{}, raw []byte) error {
	result := map[string]any{}
	if text, ok := out["text"].(string); ok {
		result["text"] = text
		task.TextDraft = text
	}
	if reasoning, ok := out["reasoning"].(string); ok && strings.TrimSpace(reasoning) != "" {
		result["reasoning"] = reasoning
	}
	if calls, ok := out["toolCalls"]; ok && calls != nil {
		result["toolCalls"] = calls
	}
	if len(raw) > 0 {
		result["response"] = json.RawMessage(append([]byte(nil), raw...))
	}
	if err := succeedUnifiedTask(task, owner, result, 100); err != nil {
		return err
	}
	if orderID := strings.TrimSpace(task.BillingOrderID); orderID != "" {
		usage := raw
		if len(usage) == 0 {
			usage = textUsageBody(out)
		}
		if len(usage) > 0 {
			_ = RecordBillingTokenUsage(orderID, usage)
		}
		_ = SettleBillingOrder(orderID)
	}
	return nil
}

func succeedUnifiedTask(task *model.Task, owner string, result map[string]any, progress int) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	if err := repository.MarkTaskSucceeded(task.ID, owner, string(raw), progress); err != nil {
		return err
	}
	if orderID := strings.TrimSpace(task.BillingOrderID); orderID != "" && task.Type != "canvas_text" {
		_ = SettleBilling(orderID, task.ID)
	}
	task.Status = model.TaskStatusSucceeded
	task.ResultJSON = string(raw)
	task.Progress = progress
	return nil
}

func failUnifiedTask(task *model.Task, owner string, cause error) error {
	if trySwitchUnifiedTaskRoute(task, owner, cause) {
		return nil
	}
	message := "任务失败"
	if cause != nil && strings.TrimSpace(cause.Error()) != "" {
		message = cause.Error()
	}
	_ = repository.MarkTaskFailed(task.ID, owner, message)
	if orderID := strings.TrimSpace(task.BillingOrderID); orderID != "" {
		_ = RefundBilling(orderID, message)
	}
	task.Status = model.TaskStatusFailed
	task.Error = message
	return cause
}
