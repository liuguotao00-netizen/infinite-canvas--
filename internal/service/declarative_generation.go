package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
)

// SubmitDeclarativeGenerationFromInput 用已经挂好能力的 generation.Input 提交，不再把扁平 body 折回输入。
func SubmitDeclarativeGenerationFromInput(ctx context.Context, mode string, channel model.ModelChannel, modelKey string, input generation.Input) (map[string]interface{}, bool, error) {
	ctx, adapter, handled, err := declarativeAdapterForInput(ctx, channel, modelKey, input)
	if !handled || err != nil {
		return nil, handled, err
	}
	if strings.TrimSpace(input.Mode) == "" {
		input.Mode = strings.TrimSpace(mode)
	}
	out, err := SubmitDeclarativeProtocolTask(ctx, input, adapter)
	return out, true, err
}

// PollDeclarativeGenerationFromInput 用类型化输入回查上游，不读取任务信封里的 RequestBody。
func PollDeclarativeGenerationFromInput(ctx context.Context, mode string, channel model.ModelChannel, modelKey string, input generation.Input, upstreamTaskID string) (map[string]interface{}, bool, error) {
	ctx, adapter, handled, err := declarativeAdapterForInput(ctx, channel, modelKey, input)
	if !handled || err != nil {
		return nil, handled, err
	}
	if strings.TrimSpace(input.Mode) == "" {
		input.Mode = strings.TrimSpace(mode)
	}
	out, err := PollDeclarativeProtocolTaskOnce(ctx, input, adapter, upstreamTaskID)
	return out, true, err
}

func declarativeAdapterForInput(ctx context.Context, channel model.ModelChannel, modelKey string, input generation.Input) (context.Context, protocol.Adapter, bool, error) {
	protocolID := strings.TrimSpace(input.Config.InterfaceType)
	if protocolID == "" {
		protocolID, _ = channelModelProtocolBinding(channel, modelKey)
	}
	protocolID = strings.TrimSpace(protocolID)
	if protocolID == "" {
		return ctx, nil, false, nil
	}
	ok, err := IsDeclarativeProtocol(protocolID)
	if err != nil {
		return ctx, nil, false, err
	}
	if !ok {
		return ctx, nil, false, nil
	}
	ctx, err = ContextWithProtocolRegistry(ctx)
	if err != nil {
		return ctx, nil, true, err
	}
	adapter, found := generation.DeclarativeProtocolAdapterForContext(ctx, protocolID)
	if !found || adapter == nil {
		return ctx, nil, true, errors.New("请求协议 " + protocolID + " 未安装")
	}
	return ctx, adapter, true, nil
}

func attachResolvedChannelModel(input *generation.Input, row model.ChannelModel, modelKey string) error {
	if input == nil {
		return nil
	}
	syncConfigImageParameters(input)
	modelKey = strings.TrimSpace(firstNonEmpty(modelKey, row.ModelKey))
	capability := strings.TrimSpace(input.Mode)
	if c := strings.TrimSpace(row.Capability); c != "" && !strings.EqualFold(c, capability) {
		return BadAuthRequest("系统渠道模型能力与任务类型不符")
	}
	if !input.ProtocolPinned {
		if key := strings.TrimSpace(row.ProviderModelKey); key != "" {
			input.Config.ProviderModelKey = key
			if strings.TrimSpace(input.Config.Model) == "" || strings.TrimSpace(input.Config.Model) == modelKey {
				input.Config.Model = key
			}
		}
	}
	protocolID := strings.TrimSpace(row.Protocol)
	modelName := modelKey
	raw := row.CapabilityConfig
	if len(raw) == 0 && strings.TrimSpace(row.CapabilityConfigJSON) != "" {
		raw = []byte(row.CapabilityConfigJSON)
	}
	if key := strings.TrimSpace(row.ProviderModelKey); key != "" {
		modelName = key
	}
	if protocolID != "" {
		if _, canonErr := ResolveChannelModelProtocol(protocolID, capability); canonErr != nil {
			return canonErr
		}
		input.Config.InterfaceType = protocolID
	}
	profile, err := generation.ResolveModelCapabilityConfigForProtocol(protocolID, capability, raw, modelName)
	if err != nil {
		return err
	}
	generation.BindDeclaredImageFields(input, profile)
	generation.AttachCapabilityToInput(input, profile)
	if input.ImageCapability != nil && input.ImageCapability.Parameters != nil && input.ImageParameters != nil {
		input.Config.ImageParameters = input.ImageParameters
	}
	return nil
}

// generationInputFromTaskJSON 从任务 InputJSON 还原 generation.Input，并丢掉 _exec 信封。
func generationInputFromTaskJSON(rawJSON, mode string) (generation.Input, error) {
	payload := parseTaskInputMap(rawJSON)
	delete(payload, taskExecEnvelopeKey)
	encoded, err := json.Marshal(payload)
	if err != nil {
		return generation.Input{}, BadAuthRequest("任务参数无效")
	}
	var input generation.Input
	if err := json.Unmarshal(encoded, &input); err != nil {
		return generation.Input{}, BadAuthRequest("任务参数无效")
	}
	if strings.TrimSpace(mode) != "" {
		input.Mode = strings.TrimSpace(mode)
	}
	return input, nil
}

// preparePinnedCanvasInput 还原任务输入，按 ProtocolBindingJSON 钉扎发行包，再挂能力合同。
func preparePinnedCanvasInput(ctx context.Context, task *model.Task, channel model.ModelChannel, row model.ChannelModel, mode string) (context.Context, generation.Input, model.ChannelModel, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if task == nil {
		return ctx, generation.Input{}, row, BadAuthRequest("缺少任务")
	}
	input, err := generationInputFromTaskJSON(task.InputJSON, mode)
	if err != nil {
		return ctx, generation.Input{}, row, err
	}
	if strings.TrimSpace(input.Prompt) == "" {
		input.Prompt = strings.TrimSpace(task.Prompt)
	}
	if canvasPromptPrecreateEnabled(ctx) {
		if err := applyCanvasPromptPrecreate(task.UserID, &input); err != nil {
			return ctx, generation.Input{}, row, err
		}
	}
	resolved, err := resolveProviderConfig(task, channel, &row, &input)
	if err != nil {
		return ctx, generation.Input{}, row, err
	}
	if resolved.Registry != nil {
		ctx = generation.WithProtocolRegistry(ctx, resolved.Registry)
	}
	if resolved.VideoPoll != nil {
		ctx = context.WithValue(ctx, pinnedVideoPollKey{}, resolved.VideoPoll)
	}
	if IsWorkflowProviderProtocol(firstNonEmpty(input.Config.InterfaceType, row.Protocol)) {
		return ctx, input, row, nil
	}
	modelKey := firstNonEmpty(row.ModelKey, input.Config.ChannelModelKey, input.Config.Model)
	if err := attachResolvedChannelModel(&input, row, modelKey); err != nil {
		return ctx, generation.Input{}, row, err
	}
	if strings.TrimSpace(input.Mode) == "image" && input.Config.CapabilityConfig != nil {
		generation.BindDeclaredImageFields(&input, input.Config.CapabilityConfig)
	}
	return ctx, input, row, nil
}
