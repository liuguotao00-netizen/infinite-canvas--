package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/protocol"
)

func executeDeclarativeProtocolCreate(ctx context.Context, input generation.Input, adapter protocol.Adapter) (protocol.GenerationRequest, protocol.CreateResult, error) {
	if adapter == nil {
		return protocol.GenerationRequest{}, protocol.CreateResult{}, errors.New("声明式适配器无效")
	}
	request := protocolRequestFromInput(input)
	transport := protocolTransportFromInput(input)
	lookup, hasLookup := protocolReceiptAdapter(adapter)
	if hasLookup {
		ensureProtocolIdempotencyKey(&request)
	}
	if err := uploadProtocolMedia(ctx, input, transport, adapter, &request); err != nil {
		return request, protocol.CreateResult{}, err
	}
	spec, err := adapter.BuildCreate(ctx, protocol.RequestContext{BaseURL: transport.BaseURL, Request: request})
	if err != nil {
		return request, protocol.CreateResult{}, err
	}
	if err := validateMediaTransportRequest(spec, input); err != nil {
		return request, protocol.CreateResult{}, err
	}
	applyDeclarativeTextThinking(input, &spec)
	var body []byte
	if wire := declarativeTextStreamWire(input, adapter, spec); wire != "" {
		var streamed *protocol.Result
		body, streamed, err = executeDeclarativeTextStream(ctx, transport, spec, wire, input.OnTextDelta)
		if err == nil && streamed != nil {
			return request, protocol.CreateResult{Status: protocol.StatusSucceeded, Result: streamed}, nil
		}
	} else {
		body, err = executeProtocolRequest(ctx, transport, spec)
	}
	if err == nil {
		created, parseErr := parseDeclarativeCreate(ctx, adapter, request, body)
		if !hasLookup || (parseErr == nil && declarativeCreateUsable(created)) {
			return request, created, parseErr
		}
	} else if !hasLookup || ctx.Err() != nil || !retryableReceiptLookup(err) {
		return request, protocol.CreateResult{}, err
	}
	taskID, lookupErr := lookupProtocolSubmission(ctx, transport, request, lookup, protocolRetryAfter(err))
	return request, protocol.CreateResult{TaskID: taskID, Status: protocol.StatusPending, QueueAhead: -1}, lookupErr
}

func mapDeclarativeCreateResult(ctx context.Context, input generation.Input, adapter protocol.Adapter, request protocol.GenerationRequest, created protocol.CreateResult) (map[string]interface{}, error) {
	mode := strings.TrimSpace(input.Mode)
	taskID := strings.TrimSpace(created.TaskID)
	stage := created.Stage
	if created.Status == protocol.StatusSucceeded {
		canPoll := taskID != "" && adapter != nil && strings.TrimSpace(adapter.Metadata().Poll) != ""
		if protocolResultReady(mode, created.Result, adapter) || !canPoll {
			out, err := finishProtocolAdapterResult(ctx, input, adapter, request, mode, taskID, created.Result)
			if !canPoll || !errors.Is(err, errProtocolResultNotReady) {
				return out, err
			}
		}
		if strings.TrimSpace(stage) == "" {
			stage = protocolLateResultStage
		}
	}
	if created.Status == protocol.StatusFailed || created.Status == protocol.StatusCancelled {
		msg := strings.TrimSpace(created.Message)
		if msg == "" {
			msg = "上游任务失败"
		}
		return nil, errors.New(msg)
	}
	if taskID == "" {
		return nil, errors.New("声明式协议未返回任务 ID 或同步结果")
	}
	return map[string]interface{}{
		"mode":   mode,
		"taskId": taskID,
		"status": string(created.Status),
		"stage":  stage,
	}, nil
}

// SubmitDeclarativeProtocolTask 仅提交上游任务（视频 POST 用）；有 poll 时不阻塞等待。
func SubmitDeclarativeProtocolTask(ctx context.Context, input generation.Input, adapter protocol.Adapter) (map[string]interface{}, error) {
	request, created, err := executeDeclarativeProtocolCreate(ctx, input, adapter)
	if err != nil {
		return nil, err
	}
	return mapDeclarativeCreateResult(ctx, input, adapter, request, created)
}

// PollDeclarativeProtocolTaskOnce 对已有上游任务执行单次回查；完成时下载并返回最终结果。
func PollDeclarativeProtocolTaskOnce(ctx context.Context, input generation.Input, adapter protocol.Adapter, upstreamTaskID string) (map[string]interface{}, error) {
	upstreamTaskID = strings.TrimSpace(upstreamTaskID)
	if upstreamTaskID == "" {
		return nil, errors.New("缺少上游任务 ID")
	}
	request := protocolRequestFromInput(input)
	mode := strings.TrimSpace(input.Mode)
	state, err := pollDeclarativeProtocolTask(ctx, input, adapter, request, upstreamTaskID)
	if err != nil {
		return nil, err
	}
	return mapDeclarativePollState(ctx, input, adapter, request, mode, upstreamTaskID, state)
}

func mapDeclarativePollState(ctx context.Context, input generation.Input, adapter protocol.Adapter, request protocol.GenerationRequest, mode, taskID string, state protocol.PollResult) (map[string]interface{}, error) {
	switch state.Status {
	case protocol.StatusSucceeded:
		var out map[string]interface{}
		var err error
		if protocolResultReady(mode, state.Result, adapter) {
			out, err = finishProtocolAdapterResult(ctx, input, adapter, request, mode, taskID, state.Result)
		} else {
			err = errProtocolResultNotReady
		}
		if errors.Is(err, errProtocolResultNotReady) {
			return nil, declarativeResultStillPending(adapter, mode, taskID, state)
		}
		return out, err
	case protocol.StatusFailed, protocol.StatusCancelled:
		msg := strings.TrimSpace(state.Message)
		if msg == "" {
			msg = "上游任务失败"
		}
		return nil, errors.New(msg)
	default:
		if protocolDetachedPolling(adapter, mode) {
			return nil, detachedProtocolPending(taskID, state.Stage, state.QueueAhead, 0)
		}
		return nil, ProviderStatePendingError{TaskID: taskID, Stage: state.Stage, PollDelay: defaultDeclarativePollPolicy(mode, adapter.Metadata().PollIntervalSeconds).Interval}
	}
}

func declarativeResultStillPending(adapter protocol.Adapter, mode, taskID string, state protocol.PollResult) error {
	stage := state.Stage
	if strings.TrimSpace(stage) == "" {
		stage = protocolLateResultStage
	}
	if protocolDetachedPolling(adapter, mode) {
		return detachedProtocolPending(taskID, stage, state.QueueAhead, 0)
	}
	var interval time.Duration
	if adapter != nil {
		interval = defaultDeclarativePollPolicy(mode, adapter.Metadata().PollIntervalSeconds).Interval
	}
	return ProviderStatePendingError{TaskID: taskID, Stage: stage, PollDelay: interval}
}

func applyDeclarativeTextThinking(input generation.Input, spec *protocol.RequestSpec) {
	if spec == nil || !strings.EqualFold(strings.TrimSpace(input.Mode), "text") {
		return
	}
	body, ok := spec.Body.(map[string]any)
	if !ok || body == nil {
		return
	}
	generation.ApplyTextThinking(body, input, textThinkingWire(input.Config.InterfaceType))
}

// RunDeclarativeProtocolTask 声明式协议宿主运行时（Create → 出站 → ParseCreate → 轮询 → 结果下载）。
func RunDeclarativeProtocolTask(ctx context.Context, input generation.Input, adapter protocol.Adapter) (map[string]interface{}, error) {
	request, created, err := executeDeclarativeProtocolCreate(ctx, input, adapter)
	if err != nil {
		return nil, err
	}
	mode := strings.TrimSpace(input.Mode)
	out, err := mapDeclarativeCreateResult(ctx, input, adapter, request, created)
	if err != nil || out == nil {
		return out, err
	}
	if _, hasTask := out["taskId"]; !hasTask {
		return out, nil
	}
	taskID, _ := out["taskId"].(string)
	if strings.TrimSpace(adapter.Metadata().Poll) == "" {
		return out, nil
	}
	return runDeclarativeProtocolPoll(ctx, input, adapter, request, taskID, mode)
}
