package application

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	channelsvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/shared/protocol"
)

// PollDeclarativeProtocolTaskOnce 对已有上游任务执行单次回查；完成时下载并返回最终结果。
func (svc Service) PollDeclarativeProtocolTaskOnce(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter, upstreamTaskID string) (map[string]interface{}, error) {
	upstreamTaskID = strings.TrimSpace(upstreamTaskID)
	if upstreamTaskID == "" {
		return nil, errors.New("缺少上游任务 ID")
	}
	request := protocolRequestFromInput(input)
	mode := strings.TrimSpace(input.Mode)
	state, err := svc.pollDeclarativeProtocolTask(store, ctx, input, adapter, request, upstreamTaskID)
	if err != nil {
		return nil, err
	}
	return svc.mapDeclarativePollState(store, ctx, input, adapter, request, mode, upstreamTaskID, state)
}

func (svc Service) mapDeclarativePollState(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter, request protocol.GenerationRequest, mode, taskID string, state protocol.PollResult) (map[string]interface{}, error) {
	switch state.Status {
	case protocol.StatusSucceeded:
		var out map[string]interface{}
		var err error
		if generationsvc.ProtocolResultReady(mode, state.Result, adapter) {
			out, err = svc.finishProtocolAdapterResult(store, ctx, input, adapter, request, mode, taskID, state.Result)
		} else {
			err = generationsvc.ErrProtocolResultNotReady
		}
		if errors.Is(err, generationsvc.ErrProtocolResultNotReady) {
			return nil, generationsvc.DeclarativeResultStillPending(adapter, mode, taskID, state)
		}
		return out, err
	case protocol.StatusFailed, protocol.StatusCancelled:
		msg := strings.TrimSpace(state.Message)
		if msg == "" {
			msg = "上游任务失败"
		}
		return nil, errors.New(msg)
	default:
		if generationsvc.ProtocolDetachedPolling(adapter, mode) {
			return nil, generationsvc.DetachedProtocolPending(taskID, state.Stage, state.QueueAhead, 0)
		}
		return nil, generationsvc.ProviderStatePendingError{TaskID: taskID, Stage: state.Stage, PollDelay: generationsvc.DefaultDeclarativePollPolicy(mode, adapter.Metadata().PollIntervalSeconds).Interval}
	}
}

func (svc Service) pollDeclarativeProtocolTask(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter, request protocol.GenerationRequest, taskID string) (protocol.PollResult, error) {
	if strings.TrimSpace(adapter.Metadata().Poll) == "" {
		return protocol.PollResult{}, errors.New("声明式协议未配置轮询")
	}
	ctx = withAdapterProtocolAnalytics(ctx, adapter)
	transport := generationsvc.ProtocolTransportFromInput(input)
	poll := protocol.PollContext{
		BaseURL: transport.BaseURL,
		Model:   request.Model,
		Request: request,
		TaskID:  taskID,
	}
	spec, err := adapter.BuildPoll(ctx, poll)
	if err != nil {
		return protocol.PollResult{}, err
	}
	body, err := svc.executeProtocolRequest(store, ctx, transport, spec)
	if err != nil {
		return protocol.PollResult{}, err
	}
	state, err := adapter.ParsePoll(ctx, poll, body)
	if err != nil {
		return protocol.PollResult{}, err
	}
	if alt := generationsvc.PinnedVideoPollAdapter(ctx); alt != nil && strings.TrimSpace(input.Mode) == "video" && state.Status == protocol.StatusSucceeded && !generationsvc.ProtocolResultReady("video", state.Result, adapter) {
		reparsed, parseErr := alt.ParsePoll(ctx, poll, body)
		if parseErr != nil {
			return protocol.PollResult{}, parseErr
		}
		if reparsed.TaskID == taskID && reparsed.Status == protocol.StatusSucceeded && generationsvc.ProtocolResultHasOutput("video", reparsed.Result) {
			if state.Result == nil {
				state.Result = &protocol.Result{}
			}
			state.Result.Videos = reparsed.Result.Videos
		}
	}
	if state.TaskID != "" && state.TaskID != taskID {
		return protocol.PollResult{}, errors.New("上游回查返回了不匹配的任务 ID")
	}
	return state, nil
}

func (svc Service) runDeclarativeProtocolPoll(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter, request protocol.GenerationRequest, taskID string, mode string) (map[string]interface{}, error) {
	if generationsvc.ProtocolDetachedPolling(adapter, mode) {
		state, err := svc.pollDeclarativeProtocolTask(store, ctx, input, adapter, request, taskID)
		if err != nil {
			return nil, err
		}
		return svc.mapDeclarativePollState(store, ctx, input, adapter, request, mode, taskID, state)
	}
	policy := generationsvc.DefaultDeclarativePollPolicy(mode, adapter.Metadata().PollIntervalSeconds)
	return generationsvc.RunDeclarativePollLoop(ctx, policy, func(ctx context.Context) (generationsvc.DeclarativePollOutcome, error) {
		state, err := svc.pollDeclarativeProtocolTask(store, ctx, input, adapter, request, taskID)
		if err != nil {
			return generationsvc.DeclarativePollOutcome{}, err
		}
		switch state.Status {
		case protocol.StatusSucceeded:
			if !generationsvc.ProtocolResultReady(mode, state.Result, adapter) {
				return generationsvc.DeclarativePollOutcome{Delay: policy.Interval}, nil
			}
			out, err := svc.finishProtocolAdapterResult(store, ctx, input, adapter, request, mode, taskID, state.Result)
			if errors.Is(err, generationsvc.ErrProtocolResultNotReady) {
				return generationsvc.DeclarativePollOutcome{Delay: policy.Interval}, nil
			}
			return generationsvc.DeclarativePollOutcome{Done: err == nil, Result: out}, err
		case protocol.StatusFailed, protocol.StatusCancelled:
			msg := strings.TrimSpace(state.Message)
			if msg == "" {
				msg = "上游任务失败"
			}
			return generationsvc.DeclarativePollOutcome{}, errors.New(msg)
		default:
			return generationsvc.DeclarativePollOutcome{Delay: policy.Interval}, nil
		}
	})
}
