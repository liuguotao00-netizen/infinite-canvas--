package service

import (
	"context"
	"errors"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/protocol"
)

func pollDeclarativeProtocolTask(ctx context.Context, input generation.Input, adapter protocol.Adapter, request protocol.GenerationRequest, taskID string) (protocol.PollResult, error) {
	if strings.TrimSpace(adapter.Metadata().Poll) == "" {
		return protocol.PollResult{}, errors.New("声明式协议未配置轮询")
	}
	transport := protocolTransportFromInput(input)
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
	body, err := executeProtocolRequest(ctx, transport, spec)
	if err != nil {
		return protocol.PollResult{}, err
	}
	state, err := adapter.ParsePoll(ctx, poll, body)
	if err != nil {
		return protocol.PollResult{}, err
	}
	if alt := pinnedVideoPollAdapter(ctx); alt != nil && strings.TrimSpace(input.Mode) == "video" && state.Status == protocol.StatusSucceeded && !protocolResultReady("video", state.Result, adapter) {
		reparsed, parseErr := alt.ParsePoll(ctx, poll, body)
		if parseErr != nil {
			return protocol.PollResult{}, parseErr
		}
		if reparsed.TaskID == taskID && reparsed.Status == protocol.StatusSucceeded && protocolResultHasOutput("video", reparsed.Result) {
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

func protocolDetachedPolling(adapter protocol.Adapter, mode string) bool {
	// 影策同构：仅 video|image 可分离回查；audio 始终进程内轮询。
	return adapter != nil && adapter.Metadata().DetachedPolling && (mode == "video" || mode == "image")
}

func runDeclarativeProtocolPoll(ctx context.Context, input generation.Input, adapter protocol.Adapter, request protocol.GenerationRequest, taskID string, mode string) (map[string]interface{}, error) {
	// 分离式回查只打一次上游，然后把 PollDelay 交回外层调度，不在进程内睡到出片。
	if protocolDetachedPolling(adapter, mode) {
		state, err := pollDeclarativeProtocolTask(ctx, input, adapter, request, taskID)
		if err != nil {
			return nil, err
		}
		return mapDeclarativePollState(ctx, input, adapter, request, mode, taskID, state)
	}
	policy := defaultDeclarativePollPolicy(mode, adapter.Metadata().PollIntervalSeconds)
	return runDeclarativePollLoop(ctx, policy, func(ctx context.Context) (declarativePollOutcome, error) {
		state, err := pollDeclarativeProtocolTask(ctx, input, adapter, request, taskID)
		if err != nil {
			return declarativePollOutcome{}, err
		}
		switch state.Status {
		case protocol.StatusSucceeded:
			if !protocolResultReady(mode, state.Result, adapter) {
				return declarativePollOutcome{Delay: policy.Interval}, nil
			}
			out, err := finishProtocolAdapterResult(ctx, input, adapter, request, mode, taskID, state.Result)
			if errors.Is(err, errProtocolResultNotReady) {
				return declarativePollOutcome{Delay: policy.Interval}, nil
			}
			return declarativePollOutcome{Done: err == nil, Result: out}, err
		case protocol.StatusFailed, protocol.StatusCancelled:
			msg := strings.TrimSpace(state.Message)
			if msg == "" {
				msg = "上游任务失败"
			}
			return declarativePollOutcome{}, errors.New(msg)
		default:
			return declarativePollOutcome{Delay: policy.Interval}, nil
		}
	})
}
