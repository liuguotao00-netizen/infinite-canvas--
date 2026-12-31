package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	billingdto "mfncanvas/internal/modules/billing/dto"
	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"

	"github.com/google/uuid"
)

// RunTaskWorker 运行统一 Task 领取与执行循环。ctx 取消后停止领取并等待在途任务退出。
func (svc Service) RunTaskWorker(ctx context.Context) error {
	claim := func() func() {
		owner := "task-worker:" + uuid.NewString()
		task, err := generationrepository.NewStore(svc.store).ClaimNextTask(owner, generationrepository.TaskLease)
		if err != nil {
			// 领取错误不得吞掉：记录并留待下一次唤醒/定时重试。
			slog.Warn("claim unified task failed", "err", err)
			return nil
		}
		if task == nil || strings.TrimSpace(task.ID) == "" {
			return nil
		}
		svc.recordTaskTransition(task.Type, taskstate.TaskStatusQueued, taskstate.TaskStatusRunning)
		return func() {
			claimed, leaseOwner := task, owner
			// 任务执行 context 继承 worker context，关停时中止 HTTP/任务执行；终态处理区分业务取消与关停。
			if err := svc.processClaimedUnifiedTask(ctx, claimed, leaseOwner); err != nil && ctx.Err() == nil {
				slog.Warn(fmt.Sprintf("unified task worker failed id=%s err=%v", claimed.ID, err))
			}
		}
	}
	if svc.deps.Runtime.RunWorker != nil {
		return svc.deps.Runtime.RunWorker(ctx, claim)
	}
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if run := claim(); run != nil {
			run()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
	return nil
}

func (svc Service) processClaimedUnifiedTask(parent context.Context, task *generationdto.Task, owner string) error {
	if task == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(parent, 12*time.Minute)
	defer cancel()

	leaseDone := make(chan struct{})
	renewed := make(chan struct{})
	defer func() { close(leaseDone); <-renewed }()
	go func() {
		defer close(renewed)
		defer observability.RecoverGoroutine("generation_runtime", func(recovered any) {
			slog.Error("task lease renewer panicked", "taskId", task.ID, "panic", observability.RedactString(fmt.Sprint(recovered)))
			cancel()
		})
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if err := generationrepository.NewStore(svc.store).RenewTaskLease(task.ID, owner, generationrepository.TaskLease); err != nil {
					cancel()
					return
				}
			case <-leaseDone:
				return
			}
		}
	}()

	latest, err := generationrepository.NewStore(svc.store).GetTask(task.ID)
	if err != nil {
		return err
	}
	if latest == nil {
		return nil
	}
	*task = *latest
	if task.Status == taskstate.TaskStatusCancelled {
		_ = generationrepository.NewStore(svc.store).ReleaseTaskLease(task.ID, owner)
		return nil
	}
	ctx = context.WithValue(ctx, generationsvc.MediaExecutionTaskKey{}, generationsvc.MediaExecution{Task: task, LeaseOwner: owner, Try: svc.deps.Runtime.TryMedia})
	if strings.TrimSpace(task.MediaRecoveryJSON) != "" {
		return svc.resumeUnifiedTaskMedia(ctx, task, owner)
	}
	return svc.processCanvasGenerationTask(ctx, task, owner)
}

// processCanvasGenerationTask 是画布统一任务的执行壳：
// 在同一次 worker 租约内执行还原输入、钉扎协议发行包、提交或回查；若明确未提交上游且有可用备用线路，
// 触发分布式熔断并原地同步切换至下一候选线路继续执行，最多尝试 maxRouteSwitchAttempts 次；
// 无法切线、超原授权上限或余额不足时保留原始失败原因并收敛终态退款，绝不进入暂停确认态。
func (svc Service) processCanvasGenerationTask(ctx context.Context, task *generationdto.Task, owner string) error {
	if task == nil {
		return nil
	}
	switch strings.TrimSpace(task.Type) {
	case "canvas_text", "canvas_image", "canvas_audio", "canvas_video", "video":
	default:
		return svc.failUnifiedTask(ctx, task, owner, kernel.BadRequest("不支持的任务类型"))
	}
	maxAttempts := svc.maxFailoverAttempts()
	excludedKeys := map[string]bool{}
	for attempt := 0; attempt < maxAttempts; attempt++ {
		done, attemptErr := svc.executeCanvasGenerationAttempt(ctx, task, owner)
		if done || attemptErr == nil {
			if attemptErr == nil {
				execEnv := generationsvc.ParseTaskExecEnvelope(task.InputJSON)
				affinityKey := channelsvc.ExtractTaskAffinityKey(execEnv.InputMap)
				if affinityKey != "" {
					if strings.TrimSpace(task.LogicalModelID) != "" && strings.TrimSpace(task.RouteID) != "" {
						svc.recordLogicalRouteSuccess(ctx, task.LogicalModelID, affinityKey, task.RouteID, attempt > 0)
					}
					if svc.deps.Channels.RecordChannelKeySuccess != nil && strings.TrimSpace(task.ChannelKeyID) != "" {
						if chID := strings.TrimSpace(execEnv.ChannelID); chID != "" {
							svc.deps.Channels.RecordChannelKeySuccess(ctx, chID, affinityKey, task.ChannelKeyID, attempt > 0)
						}
					}
				}
			}
			return attemptErr
		}
		if errors.Is(attemptErr, generationrepository.ErrTaskStateConflict) {
			return attemptErr
		}
		var recovery *generationsvc.MediaRecoveryError
		if errors.As(attemptErr, &recovery) || errors.Is(attemptErr, context.Canceled) {
			return svc.failUnifiedTask(ctx, task, owner, attemptErr)
		}
		if usedKeyID := strings.TrimSpace(task.ChannelKeyID); usedKeyID != "" {
			excludedKeys[usedKeyID] = true
		}
		svc.recordTaskRouteUpstreamFailure(ctx, task, attemptErr)
		if attempt+1 < maxAttempts && canAttemptTaskChannelKeySwitch(task) {
			// 无论直连系统渠道还是逻辑模型任务，优先尝试同渠道内无感换下一把健康 API Key（零差价、零账单事务变更）。
			if svc.trySwitchTaskChannelKey(ctx, task, owner, excludedKeys) {
				slog.Warn("channel api key switched synchronously", "taskId", task.ID, "channelKeyId", task.ChannelKeyID, "attempt", attempt+1)
				continue
			}
			// 同渠道密钥池耗尽后，仅逻辑模型任务继续跨渠道切备用线路。
			if canAttemptTaskRouteSwitch(task) {
				switched, switchErr := svc.trySwitchFailedTaskRoute(ctx, task, owner, attemptErr)
				if switched {
					slog.Warn("logical route switched synchronously", "taskId", task.ID, "routeId", task.RouteID, "attempt", attempt+1)
					continue
				}
				if switchErr != nil {
					if isFatalRouteSwitchError(switchErr) {
						attemptErr = switchErr
					} else {
						slog.Warn("logical route fallback unavailable, keeping original failure", "taskId", task.ID, "cause", attemptErr, "switchErr", switchErr)
					}
				}
			}
		}
		finalErr := svc.failUnifiedTask(ctx, task, owner, attemptErr)
		if strings.TrimSpace(task.Type) == "canvas_text" && svc.deps.Runtime.NotifyTerminal != nil {
			svc.deps.Runtime.NotifyTerminal(task.ID, true)
		}
		return finalErr
	}
	return nil
}

// executeCanvasGenerationAttempt 执行单次线路提交或回查：
// done=true 表示任务已终态、已转入回查或已明确不得换线；done=false 且 err!=nil 表示可进入熔断与同步切线判定。
func (svc Service) executeCanvasGenerationAttempt(ctx context.Context, task *generationdto.Task, owner string) (bool, error) {
	exec := generationsvc.ParseTaskExecEnvelope(task.InputJSON)
	mode := strings.TrimSpace(exec.Mode)
	if mode == "" {
		var modeErr error
		mode, modeErr = generationsvc.CreateTaskMode(task.Type)
		if modeErr != nil {
			return false, modeErr
		}
	}
	inputMap := exec.InputMap
	if inputMap == nil {
		inputMap = map[string]any{}
	}
	pinnedKeyID := svc.resolveTaskPinnedChannelKeyID(task, inputMap)
	channel, row, err := svc.resolveUnifiedTaskChannel(ctx, task.UserID, inputMap, exec, pinnedKeyID)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(channel.SelectedKeyID) != "" && strings.TrimSpace(task.ChannelKeyID) == "" {
		_ = generationrepository.NewStore(svc.store).UpdateTaskChannelKeyIDForLease(task.ID, owner, channel.SelectedKeyID, "")
		task.ChannelKeyID = channel.SelectedKeyID
	}
	ctx = svc.withTaskAnalytics(ctx, task, channel, row, exec.ModelKey, kernel.FirstNonBlankRaw(exec.Mode, exec.Capability), mode, positiveVideoSeconds(exec.VideoSeconds))
	ctx = generationsvc.WithCanvasPromptPrecreate(ctx)
	ctx, input, row, err := svc.preparePinnedCanvasInput(svc.store, ctx, task, channel, row, mode)
	if err != nil {
		return false, err
	}
	if isWorkflowProviderProtocol(kernel.FirstNonBlankRaw(input.Config.InterfaceType, row.Protocol)) {
		workflowConfig := input.Config
		if strings.TrimSpace(workflowConfig.InterfaceType) == "" {
			workflowConfig.InterfaceType = row.Protocol
		}
		if err := validateWorkflowProviderConfig(mode, workflowConfig); err != nil {
			return false, err
		}
		// 工作流在 CreateTask 里同步走工作流执行，不进入统一生成队列。
		return true, svc.failUnifiedTask(ctx, task, owner, kernel.BadRequest("工作流协议不在统一生成队列执行"))
	}
	if input.ReleaseWithdrawn && strings.TrimSpace(task.ProviderRequestID) == "" {
		return false, errors.New("原任务的插件已撤下，无法创建新的上游任务")
	}
	if strings.TrimSpace(task.ProviderRequestID) != "" {
		return true, svc.pollUnifiedTaskUpstream(ctx, task, owner, channel, exec, mode, input)
	}
	if err := svc.prepareCanvasGenerationMedia(svc.store, ctx, task.UserID, &input); err != nil {
		return false, err
	}
	// 已进入 sending/accepted/unknown 但缺失上游任务号的任务绝不重排重发：先按幂等键/回执核对，
	// 只有确认未受理才返回 retry=true 继续本次提交，未知则写 unknown 终态并保留账单 uncertain。
	if strings.TrimSpace(task.ProviderRequestID) == "" && isSentProviderDispatchState(task.ProviderDispatchState) {
		retry, err := svc.reconcileUncertainProviderDispatch(ctx, task, owner, channel, exec, mode, input)
		if err != nil || !retry {
			return true, err
		}
	}
	switch strings.TrimSpace(task.Type) {
	case "canvas_text":
		return svc.executeUnifiedTextTask(ctx, task, owner, row, input, exec)
	case "canvas_image", "canvas_audio", "canvas_video", "video":
		return svc.submitUnifiedDeclarativeTask(ctx, task, owner, exec, mode, input)
	default:
		return true, svc.failUnifiedTask(ctx, task, owner, kernel.BadRequest("不支持的任务类型"))
	}
}

func positiveVideoSeconds(raw string) int {
	seconds, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || seconds <= 0 {
		return 0
	}
	return seconds
}

func (svc Service) withTaskAnalytics(ctx context.Context, task *generationdto.Task, channel channelsdto.ChannelRuntime, row ChannelModel, modelKey, capability, mode string, videoSeconds int) context.Context {
	ctx = kernel.EnsureContext(ctx)
	if task == nil {
		return ctx
	}
	channelName := kernel.FirstNonBlankRaw(channel.Name, row.ChannelLabel)
	modelName := kernel.FirstNonBlankRaw(modelKey, task.Model)
	capabilityName := kernel.FirstNonBlankRaw(mode, capability)
	if svc.deps.Logs.TaskAnalyticsMeta != nil {
		meta := svc.deps.Logs.TaskAnalyticsMeta(svc.store, svc.logTaskSnapshot(task), channel.ID, channelName, modelName, capabilityName, videoSeconds)
		meta.ChannelKeyID = channel.SelectedKeyID
		meta.ChannelKeyMasked = channel.SelectedKeyMasked
		return context.WithValue(ctx, logssvc.ProviderAnalyticsKey{}, meta)
	}
	meta := logssvc.ProviderAnalyticsContext{
		UserID: task.UserID, TaskID: task.ID, TraceID: task.TraceID, RequestID: task.RequestID,
		BillingOrderID: task.BillingOrderID, ChannelID: channel.ID, ChannelName: channelName,
		ChannelKeyID: channel.SelectedKeyID, ChannelKeyMasked: channel.SelectedKeyMasked,
		Model: modelName, Capability: capabilityName,
		Operation: task.Operation, ProviderRequestID: task.ProviderRequestID, RouteRun: task.RouteRun,
		VideoSeconds: videoSeconds,
	}
	return context.WithValue(ctx, logssvc.ProviderAnalyticsKey{}, meta)
}

func (svc Service) resolveTaskPinnedChannelKeyID(task *generationdto.Task, input map[string]any) string {
	if task != nil && strings.TrimSpace(task.ChannelKeyID) != "" {
		return strings.TrimSpace(task.ChannelKeyID)
	}
	// 视频样片升成片任务必须严格继承创建样片时的同一把 API Key。
	if input != nil && svc.store != nil {
		metadata, _ := input["metadata"].(map[string]any)
		if sourceID := generationsvc.MetadataString(metadata, "videoDraftSourceTaskId"); sourceID != "" {
			if srcTask, err := generationrepository.NewStore(svc.store).GetTask(sourceID); err == nil && srcTask != nil {
				return strings.TrimSpace(srcTask.ChannelKeyID)
			}
		}
	}
	return ""
}

// trySwitchTaskChannelKey 在任务确认未提交上游前，优先尝试同渠道内的下一把健康 Key 并原子落库，避免无谓跨渠道切线。
func (svc Service) trySwitchTaskChannelKey(ctx context.Context, task *generationdto.Task, owner string, excludedKeys map[string]bool) bool {
	if task == nil || svc.deps.Channels.AcquireModelChannel == nil || strings.TrimSpace(task.ChannelKeyID) == "" {
		return false
	}
	exec := generationsvc.ParseTaskExecEnvelope(task.InputJSON)
	channelID := strings.TrimSpace(exec.ChannelID)
	if channelID == "" {
		return false
	}
	excludeList := make([]string, 0, len(excludedKeys))
	for id := range excludedKeys {
		if id != "" {
			excludeList = append(excludeList, id)
		}
	}
	nextCh, found, err := svc.deps.Channels.AcquireModelChannel(ctx, svc.store, channelID, channelsvc.KeySelectOptions{
		ExcludeKeyIDs: excludeList,
	})
	if err != nil || !found || !nextCh.Enabled || strings.TrimSpace(nextCh.SelectedKeyID) == "" {
		return false
	}
	// ConnectionRef 仅编码渠道身份（channel.ID + BaseURL），同渠道换 Key 不改变连接指纹，无需重写 protocol_binding_json。
	if err := generationrepository.NewStore(svc.store).UpdateTaskChannelKeyIDForLease(task.ID, owner, nextCh.SelectedKeyID, ""); err != nil {
		return false
	}
	task.ChannelKeyID = nextCh.SelectedKeyID
	return true
}

func (svc Service) resolveUnifiedTaskChannel(ctx context.Context, userID string, input map[string]any, exec generationsvc.TaskExecEnvelope, pinnedKeyID string) (channelsdto.ChannelRuntime, ChannelModel, error) {
	_ = userID
	if strings.EqualFold(strings.TrimSpace(exec.ChannelID), "custom") || taskInputHasChannelCredentials(input) {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, errors.New("仅支持系统渠道任务，请重新提交")
	}
	channelID := strings.TrimSpace(exec.ChannelID)
	if channelID == "" {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("缺少系统渠道 ID").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	if svc.deps.Channels.AcquireModelChannel == nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, errors.New("渠道查询能力未配置")
	}
	affinityKey := channelsvc.ExtractTaskAffinityKey(input)
	channel, found, err := svc.deps.Channels.AcquireModelChannel(ctx, svc.store, channelID, channelsvc.KeySelectOptions{
		PinnedKeyID: strings.TrimSpace(pinnedKeyID),
		AffinityKey: affinityKey,
	})
	if err != nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, err
	}
	if !found {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("指定的渠道不可用").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	if svc.deps.Channels.GetChannelModel == nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, errors.New("渠道模型查询能力未配置")
	}
	row, found, err := svc.deps.Channels.GetChannelModel(svc.store, channel.ID, exec.ModelKey)
	if err != nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, err
	}
	if !found {
		if exec.ChannelModelID != "" && svc.deps.Channels.GetChannelModelByID != nil {
			if byID, ok, lookupErr := svc.deps.Channels.GetChannelModelByID(svc.store, exec.ChannelModelID); lookupErr == nil && ok {
				return channel, byID, nil
			}
		}
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("渠道模型不可用")
	}
	return channel, row, nil
}

func (svc Service) executeUnifiedTextTask(ctx context.Context, task *generationdto.Task, owner string, row ChannelModel, input channelsvc.Input, exec generationsvc.TaskExecEnvelope) (bool, error) {
	_ = generationrepository.NewStore(svc.store).UpdateTaskProgressForLease(task.ID, owner, "调用生成模型", 20)
	var stream *generationsvc.TaskTextStreamPublisher
	if exec.Stream {
		stream = generationsvc.NewTaskTextStreamPublisher(svc.store, task.UserID, task.ID, svc.deps.Runtime.NotifyTerminal)
	}
	if strings.TrimSpace(row.Protocol) == "" {
		row.Protocol = kernel.FirstNonBlankRaw(input.Config.InterfaceType, exec.Protocol)
	}
	out, raw, runErr := svc.ExecuteCanvasText(svc.store, ctx, row, input, stream)
	if runErr != nil {
		return false, runErr
	}
	defer func() {
		if svc.deps.Runtime.NotifyTerminal != nil {
			svc.deps.Runtime.NotifyTerminal(task.ID, true)
		}
	}()
	if err := svc.completeUnifiedTextTaskWithEvidence(ctx, task, owner, out, raw, func(evidence *billingdto.SettlementEvidence) {
		if stream != nil && stream.Degraded() {
			evidence.TextStreamDegraded = true
			evidence.Summary = "文本流增量落库降级，已保留最终结果"
		}
	}); err != nil {
		return true, svc.failUnifiedTask(ctx, task, owner, err)
	}
	return true, nil
}

func (svc Service) submitUnifiedDeclarativeTask(ctx context.Context, task *generationdto.Task, owner string, exec generationsvc.TaskExecEnvelope, mode string, input channelsvc.Input) (bool, error) {
	_ = generationrepository.NewStore(svc.store).UpdateTaskProgressForLease(task.ID, owner, "调用生成模型", 15)
	channel := channelsdto.ChannelRuntime{ID: input.Config.ChannelID, BaseURL: input.Config.BaseURL, APIKey: input.Config.APIKey, APIFormat: input.Config.APIFormat}
	out, handled, submitErr := svc.SubmitDeclarativeGenerationFromInput(svc.store, ctx, mode, channel, exec.ModelKey, input)
	if !handled {
		return false, kernel.BadRequest("当前模型未安装可用的请求协议")
	}
	if mode == "video" {
		return svc.finishUnifiedVideoSubmit(ctx, task, owner, out, submitErr)
	}
	hold, err := generationsvc.ClassifyDeclarativeSubmit(out, submitErr, mode)
	if err != nil {
		return false, err
	}
	if hold.Hold {
		return true, svc.deferUnifiedProviderPoll(task, owner, hold)
	}
	return true, svc.completeUnifiedDeclarativeResult(ctx, task, owner, mode, out)
}

func (svc Service) finishUnifiedVideoSubmit(ctx context.Context, task *generationdto.Task, owner string, out map[string]interface{}, submitErr error) (bool, error) {
	if submitErr != nil {
		var pending generationsvc.ProviderStatePendingError
		if errors.As(submitErr, &pending) && strings.TrimSpace(pending.TaskID) != "" {
			return true, svc.deferUnifiedProviderPoll(task, owner, generationsvc.DeclarativeSubmitHold{
				UpstreamTaskID: pending.TaskID,
				Stage:          kernel.FirstNonBlankRaw(pending.Stage, "等待上游任务同步"),
				PollDelay:      generationsvc.DeclarativePendingDelay(pending),
				Hold:           true,
			})
		}
		return false, submitErr
	}
	upstreamTaskID, status, videoURL, _ := VideoTaskCreateFromDeclarativeSubmit(out)
	if upstreamTaskID == "" && videoURL == "" {
		return false, kernel.BadRequest("视频接口没有返回任务 ID")
	}
	if videoURL != "" || generationsvc.IsCompletedVideoTaskStatus(status) {
		if strings.TrimSpace(upstreamTaskID) != "" {
			if err := svc.bindAcceptedProviderForLease(task, owner, upstreamTaskID); err != nil {
				return true, err
			}
		}
		raw, _ := json.Marshal(out)
		result := map[string]any{"url": videoURL, "response": json.RawMessage(raw)}
		return true, svc.succeedUnifiedTask(ctx, task, owner, result, 100)
	}
	return true, svc.deferUnifiedProviderPoll(task, owner, generationsvc.DeclarativeSubmitHold{
		UpstreamTaskID: upstreamTaskID,
		Stage:          "后台仍在生成",
		PollDelay:      svc.detachedProviderPollDelay(),
		Hold:           true,
	})
}

func (svc Service) pollUnifiedTaskUpstream(ctx context.Context, task *generationdto.Task, owner string, channel channelsdto.ChannelRuntime, exec generationsvc.TaskExecEnvelope, mode string, input channelsvc.Input) error {
	if strings.TrimSpace(channel.ID) == "" {
		channel.ID = input.Config.ChannelID
	}
	if strings.TrimSpace(channel.BaseURL) == "" {
		channel.BaseURL = input.Config.BaseURL
	}
	if strings.TrimSpace(channel.APIKey) == "" {
		channel.APIKey = input.Config.APIKey
	}
	out, handled, err := svc.PollDeclarativeGenerationFromInput(svc.store, ctx, mode, channel, exec.ModelKey, input, task.ProviderRequestID)
	if ctx.Err() != nil {
		_ = generationrepository.NewStore(svc.store).DeferRunningTaskForProviderPoll(task.ID, owner, "等待继续回查", svc.detachedProviderPollDelay())
		return nil
	}
	if !handled {
		return svc.failUnifiedTask(ctx, task, owner, kernel.BadRequest("当前模型未安装可用的请求协议"))
	}
	if err != nil {
		var pending generationsvc.ProviderStatePendingError
		if errors.As(err, &pending) {
			delay := generationsvc.DeclarativePendingDelay(pending)
			if delay <= 0 {
				delay = svc.detachedProviderPollDelay()
			}
			stage := kernel.FirstNonBlankRaw(pending.Stage, "等待上游任务同步")
			_ = generationrepository.NewStore(svc.store).UpdateTaskProgressForLease(task.ID, owner, stage, generationsvc.BumpCanvasPollProgress(task.Progress))
			return generationrepository.NewStore(svc.store).DeferRunningTaskForProviderPoll(task.ID, owner, stage, delay)
		}
		return svc.failUnifiedTask(ctx, task, owner, err)
	}
	if mode == "video" {
		rawURL, urlErr := VideoURLFromDeclarativeResult(out)
		if urlErr != nil {
			return svc.failUnifiedTask(ctx, task, owner, urlErr)
		}
		raw, _ := json.Marshal(out)
		result := map[string]any{"url": rawURL, "response": json.RawMessage(raw)}
		return svc.succeedUnifiedTask(ctx, task, owner, result, 100)
	}
	return svc.completeUnifiedDeclarativeResult(ctx, task, owner, mode, out)
}

func (svc Service) deferUnifiedProviderPoll(task *generationdto.Task, owner string, hold generationsvc.DeclarativeSubmitHold) error {
	stage := kernel.FirstNonBlankRaw(hold.Stage, "后台仍在生成")
	delay := hold.PollDelay
	if delay <= 0 {
		delay = svc.detachedProviderPollDelay()
	}
	if strings.TrimSpace(hold.UpstreamTaskID) != "" {
		if err := svc.bindAcceptedProviderForLease(task, owner, hold.UpstreamTaskID); err != nil {
			return err
		}
	}
	if err := generationsvc.UpdateTaskProviderStateForLease(svc.store, task.ID, owner, hold.UpstreamTaskID, "poll", nil); err != nil {
		return err
	}
	progress := task.Progress
	if progress < 10 {
		progress = 10
	}
	_ = generationrepository.NewStore(svc.store).UpdateTaskProgressForLease(task.ID, owner, stage, progress)
	if err := generationrepository.NewStore(svc.store).DeferRunningTaskForProviderPoll(task.ID, owner, stage, delay); err != nil {
		return err
	}
	if svc.deps.Runtime.Wake != nil {
		svc.deps.Runtime.Wake()
	}
	return nil
}

func (svc Service) completeUnifiedDeclarativeResult(ctx context.Context, task *generationdto.Task, owner, mode string, out map[string]interface{}) error {
	result, err := declarativeTaskResult(mode, out)
	if err != nil {
		return svc.failUnifiedTask(ctx, task, owner, err)
	}
	return svc.succeedUnifiedTask(ctx, task, owner, result, 100)
}

func declarativeTaskResult(mode string, out map[string]any) (map[string]any, error) {
	result := map[string]any{"mode": mode}
	raw, _ := json.Marshal(out)
	result["response"] = json.RawMessage(raw)
	switch mode {
	case "image":
		urls, mimeType, size, err := ImageURLsFromDeclarativeResult(out)
		if err != nil {
			return nil, err
		}
		media := make([]any, 0, len(urls))
		for _, url := range urls {
			item := declarativeResultMediaItem("image", url)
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
		url, mimeType, size, err := AudioURLFromDeclarativeResult(out)
		if err != nil {
			return nil, err
		}
		item := declarativeResultMediaItem("audio", url)
		if mimeType != "" {
			item["mimeType"] = mimeType
		}
		if size > 0 {
			item["bytes"] = size
		}
		result["media"] = []any{item}
	case "video":
		url, err := VideoURLFromDeclarativeResult(out)
		if err != nil {
			return nil, err
		}
		result["media"] = []any{declarativeResultMediaItem("video", url)}
	default:
		return nil, kernel.BadRequest("不支持的回查类型")
	}
	return result, nil
}

// 内联 data/blob 放 dataUrl；http(s) 与站内持久引用直接放 url，避免落库迁移时被当作内联数据丢弃。
func declarativeResultMediaItem(mediaType, location string) map[string]any {
	item := map[string]any{"mediaType": mediaType}
	trimmed := strings.TrimSpace(location)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "data:") || strings.HasPrefix(lower, "blob:") {
		item["dataUrl"] = trimmed
	} else {
		item["url"] = trimmed
	}
	return item
}

func (svc Service) resumeUnifiedTaskMedia(ctx context.Context, task *generationdto.Task, owner string) error {
	if task == nil {
		return nil
	}
	checkpoint, err := generationsvc.DecodeMediaCheckpoint(task)
	if err != nil {
		return svc.handleMediaRecoveryFailure(svc.store, task, owner, &generationsvc.MediaRecoveryError{Stage: "checkpoint", Cause: err})
	}
	transport := generationsvc.ProtocolTransportConfig{}
	if _, input, _, _, rebuildErr := svc.rebuildTaskProtocolExecution(ctx, task); rebuildErr == nil {
		transport = generationsvc.ProtocolTransportFromInput(input)
	}
	refs := make([]protocol.MediaReference, 0, len(checkpoint.Items))
	for _, item := range checkpoint.Items {
		refs = append(refs, item.Reference)
	}
	out, err := svc.finishDeclarativeMediaResult(svc.store, ctx, transport, checkpoint.Mode, refs)
	if err != nil {
		return svc.handleMediaRecoveryFailure(svc.store, task, owner, err)
	}
	out = generationsvc.WrapDeclarativeMediaOutput(checkpoint.Mode, out)
	result, err := declarativeTaskResult(checkpoint.Mode, out)
	if err != nil {
		return svc.handleMediaRecoveryFailure(svc.store, task, owner, &generationsvc.MediaRecoveryError{Stage: "download", Cause: err})
	}
	return svc.succeedUnifiedTaskWithMediaRecovery(ctx, task, owner, result, 100, mediaRecoveryBillingDecision{
		RefundedBilling: checkpoint.RefundedBilling,
		ActorID:         checkpoint.ActorID,
		ActorRole:       checkpoint.ActorRole,
	})
}

func (svc Service) rebuildTaskProtocolExecution(ctx context.Context, task *generationdto.Task) (context.Context, channelsvc.Input, protocol.Adapter, string, error) {
	ctx = kernel.EnsureContext(ctx)
	if task == nil {
		return ctx, channelsvc.Input{}, nil, "", errors.New("缺少任务")
	}
	exec := generationsvc.ParseTaskExecEnvelope(task.InputJSON)
	inputMap := exec.InputMap
	if inputMap == nil {
		inputMap = map[string]any{}
	}
	channel, row, err := svc.resolveUnifiedTaskChannel(ctx, task.UserID, inputMap, exec, svc.resolveTaskPinnedChannelKeyID(task, inputMap))
	mode := strings.TrimSpace(exec.Mode)
	if mode == "" {
		mode, _ = generationsvc.CreateTaskMode(task.Type)
	}
	protocolID := kernel.FirstNonBlankRaw(strings.TrimSpace(row.Protocol), strings.TrimSpace(exec.Protocol))
	if protocolID == "" && err == nil && svc.deps.Channels.BuildChannelModelProtocolBinding != nil {
		protocolID, _ = svc.deps.Channels.BuildChannelModelProtocolBinding(svc.store, channel, exec.ModelKey)
	}
	if err != nil {
		return ctx, channelsvc.Input{}, nil, protocolID, err
	}
	ctx, genInput, row, genErr := svc.preparePinnedCanvasInput(svc.store, ctx, task, channel, row, mode)
	ctx = svc.withTaskAnalytics(ctx, task, channel, row, exec.ModelKey, kernel.FirstNonBlankRaw(exec.Mode, exec.Capability, mode), mode, positiveVideoSeconds(exec.VideoSeconds))
	protocolID = kernel.FirstNonBlankRaw(strings.TrimSpace(genInput.Config.InterfaceType), strings.TrimSpace(row.Protocol), protocolID)
	var adapter protocol.Adapter
	if found, ok := channelsvc.DeclarativeProtocolAdapterForContext(ctx, protocolID); ok {
		adapter = found
	} else if svc.deps.Runtime.ProtocolRegistry != nil {
		if registry, regErr := svc.deps.Runtime.ProtocolRegistry(); regErr == nil && registry != nil {
			if live, ok := registry.Resolve(protocolID); ok {
				adapter = live
			}
		}
	}
	if genErr != nil {
		return ctx, channelsvc.Input{}, adapter, protocolID, genErr
	}
	return ctx, genInput, adapter, protocolID, nil
}

func validateWorkflowProviderConfig(mode string, config channelsvc.Config) error {
	if mode != "image" && mode != "video" && mode != "audio" {
		return fmt.Errorf("工作流协议暂不支持%s生成", mode)
	}
	interfaceType := strings.ToLower(strings.TrimSpace(config.InterfaceType))
	if workflowProviderProtocolCapability(interfaceType) != mode {
		return fmt.Errorf("接口类型 %s 不支持%s生成", config.InterfaceType, mode)
	}
	switch workflowProviderFromProtocol(interfaceType) {
	case "runninghub":
		if strings.TrimSpace(config.APIKey) == "" {
			return errors.New("RunningHub 工作流缺少积分 API Key")
		}
		root := strings.TrimSpace(config.BaseURL)
		if root == "" {
			root = "https://www.runninghub.cn"
		}
		if _, err := outbound.ValidateOutboundURL(root); err != nil {
			return err
		}
		if strings.TrimSpace(config.WorkflowID) == "" && strings.TrimSpace(config.WebappID) == "" && strings.TrimSpace(config.Model) == "" {
			return errors.New("RunningHub 缺少 workflowId 或 webappId")
		}
		return nil
	case "comfyui":
		return nil
	default:
		return errors.New("未知工作流协议")
	}
}
