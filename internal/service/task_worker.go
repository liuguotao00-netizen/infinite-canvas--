package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

var (
	taskDispatcherWake        = make(chan struct{}, 1)
	taskWorkerOnce            sync.Once
	detachedProviderPollDelay = 15 * time.Second
)

// StartTaskWorker 启动统一 Task 领取与执行循环。
func StartTaskWorker() {
	taskWorkerOnce.Do(func() {
		go runUnifiedTaskWorker()
		StartProviderCancellationWorker()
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
	ctx = context.WithValue(ctx, mediaExecutionTaskKey{}, task)
	if strings.TrimSpace(task.MediaRecoveryJSON) != "" {
		return resumeUnifiedTaskMedia(ctx, task, owner)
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
	result, err := declarativeTaskResult(mode, out, upstreamID)
	if err != nil {
		return failUnifiedTask(task, owner, err)
	}
	return succeedUnifiedTask(task, owner, result, 100)
}

func declarativeTaskResult(mode string, out map[string]any, upstreamID string) (map[string]any, error) {
	result := map[string]any{}
	raw, _ := json.Marshal(out)
	result["response"] = json.RawMessage(raw)
	if upstreamID != "" {
		result["upstreamTaskId"] = upstreamID
	}
	switch mode {
	case "image":
		urls, mimeType, size, err := imageURLsFromDeclarativeResult(out)
		if err != nil {
			return nil, err
		}
		result["url"] = urls[0]
		result["image_url"] = urls[0]
		if len(urls) > 1 {
			result["image_urls"] = urls
		}
		if mimeType != "" {
			result["mimeType"] = mimeType
		}
		if size > 0 {
			result["bytes"] = size
		}
	case "audio":
		url, mimeType, size, err := audioURLFromDeclarativeResult(out)
		if err != nil {
			return nil, err
		}
		result["url"] = url
		result["audio_url"] = url
		if mimeType != "" {
			result["mimeType"] = mimeType
		}
		if size > 0 {
			result["bytes"] = size
		}
	case "video":
		url, err := videoURLFromDeclarativeResult(out)
		if err != nil {
			return nil, err
		}
		result["url"] = url
		result["video_url"] = url
		result["data"] = []map[string]any{{"url": url}}
	default:
		return nil, BadAuthRequest("不支持的回查类型")
	}
	return result, nil
}

func completeUnifiedTextTask(task *model.Task, owner string, out map[string]interface{}, usageBody []byte) error {
	// 影策硬切：result 只存结构化 delivered；usageBody 已是抽好的 {"usage":...}，不再接收上游 SSE。
	result := canvasTextResultPayload(out)
	if text, ok := result["text"].(string); ok {
		task.TextDraft = text
	}
	if err := succeedUnifiedTask(task, owner, result, 100); err != nil {
		return err
	}
	if orderID := strings.TrimSpace(task.BillingOrderID); orderID != "" {
		if len(usageBody) == 0 {
			usageBody = textUsageBody(out)
		}
		if len(usageBody) > 0 {
			_ = RecordBillingTokenUsage(orderID, usageBody)
		}
	}
	return handleSuccess(task)
}

func succeedUnifiedTask(task *model.Task, owner string, result map[string]any, progress int) error {
	raw, err := json.Marshal(result)
	if err != nil {
		return err
	}
	if err := repository.MarkTaskSucceeded(task.ID, owner, string(raw), progress); err != nil {
		if errors.Is(err, repository.ErrTaskStateConflict) {
			if latest, readErr := repository.GetTask(task.ID); readErr == nil && latest != nil && latest.Status == model.TaskStatusCancelled {
				return handleCancelledResult(*latest)
			}
		}
		return err
	}
	task.Status = model.TaskStatusSucceeded
	task.ResultJSON = string(raw)
	task.Progress = progress
	if task.Type == "canvas_text" {
		return nil
	}
	return handleSuccess(task)
}

func failUnifiedTask(task *model.Task, owner string, cause error) error {
	var recovery *mediaRecoveryError
	if errors.As(cause, &recovery) {
		return handleMediaRecoveryFailure(task, owner, cause)
	}
	if errors.Is(cause, context.Canceled) {
		task.LeaseOwner = owner
		return handleExecutionFailure(task, cause, false, false)
	}
	if trySwitchUnifiedTaskRoute(task, owner, cause) {
		return nil
	}
	message := "任务失败"
	if cause != nil && strings.TrimSpace(cause.Error()) != "" {
		message = cause.Error()
	}
	task.LeaseOwner = owner
	task.Error = message
	task.Status = model.TaskStatusFailed
	task.Stage = "失败"
	failure := cause
	recordTaskDiagnostic(task, "execution", "provider_execution_failed", taskSubmissionOutcome(task, false), failureRetryClass(task), failure)
	if err := repository.MarkTaskFailed(task.ID, owner, message); err != nil {
		return errors.Join(failure, err)
	}
	if strings.TrimSpace(task.ExecutionDiagnosticJSON) != "" {
		if err := repository.UpdateTaskExecutionDiagnostic(task.ID, task.ExecutionDiagnosticJSON); err != nil {
			cause = errors.Join(failure, err)
		}
	}
	uncertain := taskBilling().BillingFailureRequiresReview(task.BillingOrderID, task.ID, failure)
	if err := settleFailedTaskBilling(task, cause, uncertain); err != nil {
		return errors.Join(cause, fmt.Errorf("任务计费收尾失败：%w", err))
	}
	return cause
}

func failureRetryClass(task *model.Task) string {
	if taskSubmissionOutcome(task, false) == "unknown" {
		return "reconcile_submission"
	}
	return "new_generation_authorization"
}
