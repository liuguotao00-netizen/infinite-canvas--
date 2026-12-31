package application

import (
	"context"
	"net/http"
	"strings"
	"time"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
)

// ChannelModelProbe 是渠道模型连通性测试端口入参，公开类型定义在 channels/service。
type ChannelModelProbe = channelssvc.ChannelModelProbe

// AdminChannelModelTestResult 是渠道模型测试结果。
type AdminChannelModelTestResult struct {
	DurationMs int64 `json:"durationMs"`
}

// TestAdminChannelModel 校验并测试渠道模型连通性；实际上游执行由注入的 TestChannelModel 端口完成。
func (svc Service) TestAdminChannelModel(ctx context.Context, actor Actor, channelID string, input channelssvc.AdminChannelModelSaveInput, runProbe func(context.Context, ChannelModelProbe) error) (*AdminChannelModelTestResult, error) {
	store := channelsrepository.NewStore(svc.store).WithContext(ctx).DB()
	if err := requireAdminChannelActor(actor); err != nil {
		return nil, err
	}
	channel, err := adminSystemChannel(store, channelID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(channel.BaseURL) == "" {
		return nil, kernel.BadRequest("请先在渠道中配置 Base URL 和 API Key")
	}
	// 优先通过 AcquireChannelRuntime 选取健康单 Key 并按需解密，避免使用已停用/熔断密钥或全池解密。
	rt, found, rtErr := svc.AcquireChannelRuntime(ctx, store, channel.ID, channelssvc.KeySelectOptions{})
	if rtErr != nil {
		return nil, rtErr
	}
	if !found || strings.TrimSpace(rt.APIKey) == "" {
		return nil, kernel.BadRequest("请先在渠道中配置 Base URL 和 API Key")
	}
	channel.APIKey = rt.APIKey
	profile, capability, protocolID, modelKey, providerKey, err := svc.prepareAdminChannelModelCapabilityForProbe(input)
	if err != nil {
		return nil, err
	}
	if runProbe == nil {
		return nil, kernel.BadRequest("模型测试端口尚未接入")
	}
	testCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	startedAt := time.Now()
	probe := ChannelModelProbe{
		Channel: channel, Capability: capability, Protocol: protocolID,
		ModelKey: modelKey, ProviderModelKey: providerKey, Profile: profile,
	}
	if err := runProbe(testCtx, probe); err != nil {
		status := http.StatusBadGateway
		if err == context.DeadlineExceeded {
			status = http.StatusGatewayTimeout
		}
		message := "模型测试失败：" + err.Error()
		if err == context.DeadlineExceeded {
			message = "模型测试失败：请求超时"
		}
		return nil, kernel.WrapAppError(status, message, err)
	}
	return &AdminChannelModelTestResult{DurationMs: time.Since(startedAt).Milliseconds()}, nil
}

func (svc Service) prepareAdminChannelModelCapabilityForProbe(input channelssvc.AdminChannelModelSaveInput) (*channelssvc.ModelCapabilityConfig, string, string, string, string, error) {
	capability := strings.ToLower(strings.TrimSpace(input.Capability))
	if capability == "" {
		return nil, "", "", "", "", kernel.BadRequest("请选择模型能力")
	}
	protocolID, err := svc.CanonicalizeChannelModelProtocolForSave(input.Protocol, capability)
	if err != nil {
		return nil, "", "", "", "", err
	}
	if strings.TrimSpace(protocolID) == "" {
		return nil, "", "", "", "", kernel.BadRequest("请选择有效的模型请求协议")
	}
	modelKey := strings.TrimSpace(input.ModelKey)
	providerKey := strings.TrimPrefix(strings.TrimSpace(input.ProviderModelKey), "models/")
	if providerKey == "" {
		providerKey = modelKey
	}
	if providerKey == "" {
		return nil, "", "", "", "", kernel.BadRequest("请填写上游模型 ID")
	}
	if modelKey == "" {
		modelKey = providerKey
	}
	modelName := providerKey
	var prepared = input.CapabilityConfig
	if channelsdto.IsWorkflowProviderProtocol(protocolID) {
		prepared, err = channelssvc.PrepareWorkflowCapabilityConfigForSave(modelName, input.CapabilityConfig)
	} else if capability == "audio" {
		prepared = nil
	} else {
		if len(strings.TrimSpace(string(input.CapabilityConfig))) == 0 {
			return nil, "", "", "", "", kernel.BadRequest("请配置能力合同")
		}
		prepared, err = svc.prepareCapabilityConfigForSave(capability, protocolID, modelKey, input.CapabilityConfig)
		if err != nil {
			return nil, "", "", "", "", kernel.BadRequest("capabilityConfig 无法解析")
		}
		prepared, err = svc.normalizeCapabilityConfigForSave(capability, protocolID, modelName, prepared)
	}
	if err != nil {
		return nil, "", "", "", "", err
	}
	profile, err := channelssvc.DecodeModelCapabilityConfig(prepared)
	if err != nil || profile == nil {
		return nil, "", "", "", "", kernel.BadRequest("capabilityConfig 无法解析")
	}
	return profile, capability, protocolID, modelKey, providerKey, nil
}
