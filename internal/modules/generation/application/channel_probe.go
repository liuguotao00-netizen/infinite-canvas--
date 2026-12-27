package application

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	logssvc "mfncanvas/internal/modules/logs/service"
	kernel "mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
)

// RunChannelModelProbe 使用当前生成执行器探测渠道模型连通性。
// 探测默认值由 channels 域 ChannelModelProbeInput 提供，本函数只执行文本/媒体探测。
func (svc Service) RunChannelModelProbe(ctx context.Context, probe channelssvc.ChannelModelProbe) error {
	store := svc.store
	capability := probe.Capability
	protocolID := probe.Protocol
	modelKey := probe.ModelKey
	providerKey := probe.ProviderModelKey
	gen := channelssvc.ChannelModelProbeInput(probe)
	if err := svc.applyResolvedMediaTransport(store, &gen); err != nil {
		return err
	}
	testCtx, err := svc.ContextWithProtocolRegistry(ctx)
	if err != nil {
		return err
	}
	// 为渠道模型连通性探测注入完整日志归属（渠道/模型/能力/协议），避免管理端日志出现空白模型与未记录协议插件。
	probeMeta := logssvc.ProviderAnalyticsFromContext(testCtx)
	probeMeta.ChannelID = kernel.FirstNonBlankRaw(strings.TrimSpace(probe.Channel.ID), probeMeta.ChannelID)
	probeMeta.ChannelName = kernel.FirstNonBlankRaw(strings.TrimSpace(probe.Channel.Name), probeMeta.ChannelName)
	probeMeta.Model = kernel.FirstNonBlankRaw(strings.TrimSpace(modelKey), strings.TrimSpace(providerKey), probeMeta.Model)
	probeMeta.Capability = kernel.FirstNonBlankRaw(strings.TrimSpace(capability), probeMeta.Capability)
	probeMeta.Operation = kernel.FirstNonBlankRaw(probeMeta.Operation, "channel_probe")
	if strings.TrimSpace(protocolID) != "" {
		probeMeta.APICallProtocol.ProtocolProviderID = kernel.FirstNonBlankRaw(probeMeta.APICallProtocol.ProtocolProviderID, strings.TrimSpace(protocolID))
	}
	testCtx = context.WithValue(testCtx, logssvc.ProviderAnalyticsKey{}, probeMeta)
	testCtx = generationsvc.WithProviderLogSource(testCtx, "channel-probe")
	switch capability {
	case "text":
		row := ChannelModel{Protocol: protocolID, ModelKey: modelKey, ProviderModelKey: providerKey}
		_, _, err = svc.ExecuteCanvasText(store, testCtx, row, gen, nil)
	case "video":
		channelDTO := channelsdto.ChannelRuntime{
			ID: probe.Channel.ID, APIFormat: probe.Channel.APIFormat, Name: probe.Channel.Name,
			BaseURL: probe.Channel.BaseURL, APIKey: probe.Channel.APIKey, Models: probe.Channel.Models,
			Timeout: probe.Channel.Timeout, Enabled: probe.Channel.Enabled,
		}
		return svc.runVideoChannelModelProbe(store, testCtx, channelDTO, modelKey, gen)
	case "image", "audio":
		channelDTO := channelsdto.ChannelRuntime{
			ID: probe.Channel.ID, APIFormat: probe.Channel.APIFormat, Name: probe.Channel.Name,
			BaseURL: probe.Channel.BaseURL, APIKey: probe.Channel.APIKey, Models: probe.Channel.Models,
			Timeout: probe.Channel.Timeout, Enabled: probe.Channel.Enabled,
		}
		out, handled, submitErr := svc.SubmitDeclarativeGenerationFromInput(store, testCtx, capability, channelDTO, modelKey, gen)
		if !handled {
			if submitErr != nil {
				return submitErr
			}
			return kernel.BadRequest("当前模型协议未安装或未启用")
		}
		if submitErr != nil {
			return submitErr
		}
		_ = out
	default:
		return kernel.BadRequest("不支持的能力类型")
	}
	return err
}

// runVideoChannelModelProbe 提交视频探针并等待异步上游任务完成。
// 某些视频协议创建接口返回 PENDING + taskId，必须按协议配置轮询到终态而非立即判失败。
func (svc Service) runVideoChannelModelProbe(store *gorm.DB, ctx context.Context, channel channelsdto.ChannelRuntime, modelKey string, gen channelssvc.Input) error {
	if strings.TrimSpace(gen.Mode) == "" {
		gen.Mode = "video"
	}
	testCtx, adapter, handled, err := svc.declarativeAdapterForInput(store, ctx, channel, modelKey, gen)
	if err != nil {
		return err
	}
	if !handled || adapter == nil {
		return kernel.BadRequest("当前模型协议未安装或未启用")
	}
	request := protocolRequestFromInput(gen)
	out, submitErr := svc.SubmitDeclarativeProtocolTask(store, testCtx, gen, adapter)
	taskID := ""
	if submitErr != nil {
		var pending generationsvc.ProviderStatePendingError
		if !errors.As(submitErr, &pending) || strings.TrimSpace(pending.TaskID) == "" {
			return submitErr
		}
		taskID = strings.TrimSpace(pending.TaskID)
	} else {
		var status, videoURL string
		taskID, status, videoURL, _ = VideoTaskCreateFromDeclarativeSubmit(out)
		if videoURL != "" || generationsvc.IsCompletedVideoTaskStatus(status) {
			return nil
		}
		taskID = strings.TrimSpace(taskID)
	}
	if taskID == "" {
		return kernel.BadRequest("视频测试未返回上游任务 ID 或结果")
	}
	if strings.TrimSpace(adapter.Metadata().Poll) == "" {
		return kernel.BadRequest("视频测试任务已提交但当前协议未配置结果查询")
	}
	return svc.waitVideoProbeTask(testCtx, store, gen, adapter, request, taskID)
}

func (svc Service) waitVideoProbeTask(ctx context.Context, store *gorm.DB, input channelssvc.Input, adapter protocol.Adapter, request protocol.GenerationRequest, taskID string) error {
	policy := generationsvc.DefaultDeclarativePollPolicy("video", adapter.Metadata().PollIntervalSeconds)
	// 测试提交后立即做一次回查；仍为进行中时再按协议轮询间隔等待。
	policy.InitialDelay = 0
	_, err := generationsvc.RunDeclarativePollLoop(ctx, policy, func(pollCtx context.Context) (generationsvc.DeclarativePollOutcome, error) {
		state, pollErr := svc.pollDeclarativeProtocolTask(store, pollCtx, input, adapter, request, taskID)
		if pollErr != nil {
			var pending generationsvc.ProviderStatePendingError
			if errors.As(pollErr, &pending) {
				delay := pending.PollDelay
				if delay <= 0 {
					delay = policy.Interval
				}
				return generationsvc.DeclarativePollOutcome{Delay: delay}, nil
			}
			return generationsvc.DeclarativePollOutcome{}, pollErr
		}
		switch state.Status {
		case protocol.StatusSucceeded:
			if generationsvc.ProtocolResultReady("video", state.Result, adapter) {
				return generationsvc.DeclarativePollOutcome{Done: true, Result: map[string]any{"taskId": taskID}}, nil
			}
			return generationsvc.DeclarativePollOutcome{Delay: policy.Interval}, nil
		case protocol.StatusFailed, protocol.StatusCancelled:
			message := strings.TrimSpace(state.Message)
			if message == "" {
				message = "上游任务失败"
			}
			return generationsvc.DeclarativePollOutcome{}, errors.New(message)
		default:
			return generationsvc.DeclarativePollOutcome{Delay: policy.Interval}, nil
		}
	})
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || strings.Contains(err.Error(), "轮询超时") {
		return kernel.BadRequest("视频测试超时：上游任务已提交但未在时限内完成，请到创作中心查看")
	}
	return err
}
