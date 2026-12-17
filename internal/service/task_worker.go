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
	return processCanvasGenerationTask(ctx, task, owner)
}

// processCanvasGenerationTask 是画布统一任务的执行壳：还原类型化输入、钉扎协议发行包，再提交或回查。
func processCanvasGenerationTask(ctx context.Context, task *model.Task, owner string) error {
	if task == nil {
		return nil
	}
	switch strings.TrimSpace(task.Type) {
	case "canvas_text", "canvas_image", "canvas_audio", "canvas_video", "video":
	default:
		return failUnifiedTask(task, owner, BadAuthRequest("不支持的任务类型"))
	}
	exec := parseTaskExecEnvelope(task.InputJSON)
	mode := strings.TrimSpace(exec.Mode)
	if mode == "" {
		var modeErr error
		mode, modeErr = createTaskMode(task.Type)
		if modeErr != nil {
			return failUnifiedTask(task, owner, modeErr)
		}
	}
	// 声明式适配器缺失时：官方视频失败关闭；其余 image/audio/非官方视频走手写协议。
	// 不在此移植 drama 参考计划、agent 工具循环、Gemini cache。文本仍走 ExecuteCanvasText。
	channel, row, err := resolveUnifiedTaskChannel(task.UserID, parseTaskInputMap(task.InputJSON), exec)
	if err != nil {
		return failUnifiedTask(task, owner, err)
	}
	meta := taskAICallLogMeta(task, channel, exec.ModelKey, firstNonEmpty(exec.Mode, exec.Capability), 0)
	ctx = withAICallLogMeta(ctx, meta)
	ctx = withCanvasPromptPrecreate(ctx)
	ctx, input, row, err := preparePinnedCanvasInput(ctx, task, channel, row, mode)
	if err != nil {
		return failUnifiedTask(task, owner, err)
	}
	ctx = withAICallLogMeta(ctx, AICallLogMeta{
		ChannelID:   firstNonEmpty(input.Config.ChannelID, meta.ChannelID),
		ChannelName: firstNonEmpty(channel.Name, meta.ChannelName),
		Model:       firstNonEmpty(exec.ModelKey, input.Config.Model, meta.Model),
		Capability:  firstNonEmpty(mode, meta.Capability),
	})
	if strings.TrimSpace(channel.Name) == "" && strings.TrimSpace(row.ChannelLabel) != "" {
		ctx = withAICallLogMeta(ctx, AICallLogMeta{ChannelName: row.ChannelLabel})
	}
	if IsWorkflowProviderProtocol(firstNonEmpty(input.Config.InterfaceType, row.Protocol)) {
		workflowConfig := input.Config
		if strings.TrimSpace(workflowConfig.InterfaceType) == "" {
			workflowConfig.InterfaceType = row.Protocol
		}
		if err := validateWorkflowProviderConfig(mode, workflowConfig); err != nil {
			return failUnifiedTask(task, owner, err)
		}
		// 工作流在 CreateTask 里同步走 ExecuteChannelModelWorkflow，不进入统一生成队列。
		return failUnifiedTask(task, owner, BadAuthRequest("工作流协议不在统一生成队列执行"))
	}
	if input.ReleaseWithdrawn && strings.TrimSpace(task.ProviderRequestID) == "" {
		return failUnifiedTask(task, owner, errors.New("原任务的插件已撤下，无法创建新的上游任务"))
	}
	if strings.TrimSpace(task.ProviderRequestID) != "" {
		return pollUnifiedTaskUpstream(ctx, task, owner, channel, exec, mode, input)
	}
	if err := applyGenerationStyleProfile(&input); err != nil {
		return failUnifiedTask(task, owner, err)
	}
	if err := prepareCanvasGenerationMedia(ctx, task.UserID, &input); err != nil {
		return failUnifiedTask(task, owner, err)
	}
	switch strings.TrimSpace(task.Type) {
	case "canvas_text":
		return executeUnifiedTextTask(ctx, task, owner, row, input, exec)
	case "canvas_image", "canvas_audio", "canvas_video", "video":
		return submitUnifiedDeclarativeTask(ctx, task, owner, exec, mode, input)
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

func executeUnifiedTextTask(ctx context.Context, task *model.Task, owner string, row model.ChannelModel, input generation.Input, exec taskExecEnvelope) error {
	_ = repository.UpdateTaskProgressForLease(task.ID, owner, "调用生成模型", 20)
	var stream *CanvasTextStream
	if exec.Stream {
		stream = &CanvasTextStream{UserID: task.UserID, TaskID: task.ID}
	}
	if strings.TrimSpace(row.Protocol) == "" {
		row.Protocol = firstNonEmpty(input.Config.InterfaceType, exec.Protocol)
	}
	out, raw, runErr := ExecuteCanvasText(ctx, row, input, stream)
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

func submitUnifiedDeclarativeTask(ctx context.Context, task *model.Task, owner string, exec taskExecEnvelope, mode string, input generation.Input) error {
	_ = repository.UpdateTaskProgressForLease(task.ID, owner, "调用生成模型", 15)
	channel := model.ModelChannel{ID: input.Config.ChannelID, BaseURL: input.Config.BaseURL, APIKey: input.Config.APIKey, APIFormat: input.Config.APIFormat}
	out, handled, submitErr := SubmitDeclarativeGenerationFromInput(ctx, mode, channel, exec.ModelKey, input)
	if !handled || isDeclarativeAdapterMissing(submitErr) {
		handwrittenOut, handwrittenErr := submitHandwrittenGeneration(ctx, mode, input)
		if handwrittenErr != nil {
			var pending ProviderStatePendingError
			if errors.As(handwrittenErr, &pending) && strings.TrimSpace(pending.TaskID) != "" {
				return deferUnifiedProviderPoll(task, owner, declarativeSubmitHold{
					UpstreamTaskID: pending.TaskID,
					Stage:          firstNonEmpty(pending.Stage, "等待上游任务同步"),
					PollDelay:      declarativePendingDelay(pending),
					Hold:           true,
				})
			}
			return failUnifiedTask(task, owner, handwrittenErr)
		}
		out = handwrittenOut
		submitErr = nil
		if mode == "video" {
			return finishUnifiedVideoSubmit(task, owner, out, nil)
		}
		if upstreamID := handwrittenUpstreamTaskID(out); upstreamID != "" && !handwrittenResultReady(mode, out) {
			return deferUnifiedProviderPoll(task, owner, declarativeSubmitHold{
				UpstreamTaskID: upstreamID,
				Stage:          "后台仍在生成",
				PollDelay:      detachedProviderPollDelay,
				Hold:           true,
			})
		}
		return completeUnifiedDeclarativeResult(task, owner, mode, out)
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
	return completeUnifiedDeclarativeResult(task, owner, mode, out)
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
	upstreamTaskID, status, videoURL, _ := VideoTaskCreateFromDeclarativeSubmit(out)
	if upstreamTaskID == "" && videoURL == "" {
		return failUnifiedTask(task, owner, BadAuthRequest("视频接口没有返回任务 ID"))
	}
	if videoURL != "" || IsCompletedVideoTaskStatus(status) {
		raw, _ := json.Marshal(out)
		result := map[string]any{"url": videoURL, "response": json.RawMessage(raw)}
		return succeedUnifiedTask(task, owner, result, 100)
	}
	return deferUnifiedProviderPoll(task, owner, declarativeSubmitHold{
		UpstreamTaskID: upstreamTaskID,
		Stage:          "后台仍在生成",
		PollDelay:      detachedProviderPollDelay,
		Hold:           true,
	})
}

func pollUnifiedTaskUpstream(ctx context.Context, task *model.Task, owner string, channel model.ModelChannel, exec taskExecEnvelope, mode string, input generation.Input) error {
	if strings.TrimSpace(channel.ID) == "" {
		channel.ID = input.Config.ChannelID
	}
	if strings.TrimSpace(channel.BaseURL) == "" {
		channel.BaseURL = input.Config.BaseURL
	}
	if strings.TrimSpace(channel.APIKey) == "" {
		channel.APIKey = input.Config.APIKey
	}
	out, handled, err := PollDeclarativeGenerationFromInput(ctx, mode, channel, exec.ModelKey, input, task.ProviderRequestID)
	if ctx.Err() != nil {
		_ = repository.DeferRunningTaskForProviderPoll(task.ID, owner, "等待继续回查", detachedProviderPollDelay)
		return nil
	}
	if !handled || isDeclarativeAdapterMissing(err) {
		resumeCtx := withHandwrittenResumeID(ctx, task.ProviderRequestID)
		handwrittenOut, handwrittenErr := submitHandwrittenGeneration(resumeCtx, mode, input)
		if handwrittenErr != nil {
			var pending ProviderStatePendingError
			if errors.As(handwrittenErr, &pending) {
				delay := declarativePendingDelay(pending)
				if delay <= 0 {
					delay = detachedProviderPollDelay
				}
				stage := firstNonEmpty(pending.Stage, "等待上游任务同步")
				_ = repository.UpdateTaskProgressForLease(task.ID, owner, stage, bumpCanvasPollProgress(task.Progress))
				return repository.DeferRunningTaskForProviderPoll(task.ID, owner, stage, delay)
			}
			return failUnifiedTask(task, owner, handwrittenErr)
		}
		if mode == "video" {
			return finishUnifiedVideoSubmit(task, owner, handwrittenOut, nil)
		}
		if !handwrittenResultReady(mode, handwrittenOut) {
			stage := "等待上游任务同步"
			_ = repository.UpdateTaskProgressForLease(task.ID, owner, stage, bumpCanvasPollProgress(task.Progress))
			return repository.DeferRunningTaskForProviderPoll(task.ID, owner, stage, detachedProviderPollDelay)
		}
		return completeUnifiedDeclarativeResult(task, owner, mode, handwrittenOut)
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
		result := map[string]any{"url": url, "response": json.RawMessage(raw)}
		return succeedUnifiedTask(task, owner, result, 100)
	}
	return completeUnifiedDeclarativeResult(task, owner, mode, out)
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

func completeUnifiedDeclarativeResult(task *model.Task, owner, mode string, out map[string]interface{}) error {
	result, err := declarativeTaskResult(mode, out)
	if err != nil {
		return failUnifiedTask(task, owner, err)
	}
	return succeedUnifiedTask(task, owner, result, 100)
}

func declarativeTaskResult(mode string, out map[string]any) (map[string]any, error) {
	result := map[string]any{"mode": mode}
	raw, _ := json.Marshal(out)
	result["response"] = json.RawMessage(raw)
	switch mode {
	case "image":
		urls, mimeType, size, err := imageURLsFromDeclarativeResult(out)
		if err != nil {
			return nil, err
		}
		media := make([]any, 0, len(urls))
		for _, url := range urls {
			item := map[string]any{"mediaType": "image", "dataUrl": url}
			if mimeType != "" {
				item["mimeType"] = mimeType
			}
			if size > 0 {
				item["bytes"] = size
			}
			media = append(media, item)
		}
		result["media"] = media
	case "audio":
		url, mimeType, size, err := audioURLFromDeclarativeResult(out)
		if err != nil {
			return nil, err
		}
		item := map[string]any{"mediaType": "audio", "dataUrl": url}
		if mimeType != "" {
			item["mimeType"] = mimeType
		}
		if size > 0 {
			item["bytes"] = size
		}
		result["media"] = []any{item}
	case "video":
		url, err := videoURLFromDeclarativeResult(out)
		if err != nil {
			return nil, err
		}
		result["media"] = []any{map[string]any{"mediaType": "video", "dataUrl": url}}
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
	return finishUnifiedTask(task, owner, result, progress, false)
}

func succeedUnifiedTaskWithAssetRecovery(task *model.Task, owner string, result map[string]any, progress int) error {
	return finishUnifiedTask(task, owner, result, progress, true)
}

func finishUnifiedTask(task *model.Task, owner string, result map[string]any, progress int, recoverAssets bool) error {
	durable, err := taskResultReferencesOnly(task, result, storeTaskResultMedia)
	if err != nil {
		return failUnifiedTask(task, owner, err)
	}
	durable, err = normalizeGenerationResult(task, durable)
	if err != nil {
		return failUnifiedTask(task, owner, err)
	}
	if recoverAssets {
		if err := registerGenerationAssets(task, durable); err != nil {
			return failUnifiedTask(task, owner, err)
		}
	}
	raw, err := json.Marshal(durable)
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
