package application

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/outbound"
	"mfncanvas/internal/shared/protocol"
)

// SubmitDeclarativeGenerationFromInput 用已经挂好能力的 Input 提交，不再把扁平 body 折回输入。
func (svc Service) SubmitDeclarativeGenerationFromInput(store *gorm.DB, ctx context.Context, mode string, channel channelsdto.ChannelRuntime, modelKey string, input channelsvc.Input) (map[string]interface{}, bool, error) {
	ctx, adapter, handled, err := svc.declarativeAdapterForInput(store, ctx, channel, modelKey, input)
	if !handled || err != nil {
		return nil, handled, err
	}
	if strings.TrimSpace(input.Mode) == "" {
		input.Mode = strings.TrimSpace(mode)
	}
	out, err := svc.SubmitDeclarativeProtocolTask(store, ctx, input, adapter)
	return out, true, err
}

// PollDeclarativeGenerationFromInput 用类型化输入回查上游，不读取任务信封里的 RequestBody。
func (svc Service) PollDeclarativeGenerationFromInput(store *gorm.DB, ctx context.Context, mode string, channel channelsdto.ChannelRuntime, modelKey string, input channelsvc.Input, upstreamTaskID string) (map[string]interface{}, bool, error) {
	ctx, adapter, handled, err := svc.declarativeAdapterForInput(store, ctx, channel, modelKey, input)
	if !handled || err != nil {
		return nil, handled, err
	}
	if strings.TrimSpace(input.Mode) == "" {
		input.Mode = strings.TrimSpace(mode)
	}
	out, err := svc.PollDeclarativeProtocolTaskOnce(store, ctx, input, adapter, upstreamTaskID)
	return out, true, err
}

func (svc Service) declarativeAdapterForInput(store *gorm.DB, ctx context.Context, channel channelsdto.ChannelRuntime, modelKey string, input channelsvc.Input) (context.Context, protocol.Adapter, bool, error) {
	protocolID := strings.TrimSpace(input.Config.InterfaceType)
	if protocolID == "" {
		if svc.deps.Channels.BuildChannelModelProtocolBinding != nil {
			protocolID, _ = svc.deps.Channels.BuildChannelModelProtocolBinding(store, channel, modelKey)
		} else if svc.deps.Channels.GetChannelModel != nil && channel.ID != "" && modelKey != "" {
			if row, found, err := svc.deps.Channels.GetChannelModel(store, channel.ID, modelKey); err == nil && found {
				protocolID = row.Protocol
			}
		}
	}
	protocolID = strings.TrimSpace(protocolID)
	if protocolID == "" {
		return ctx, nil, false, nil
	}
	ok, err := svc.isDeclarativeProtocol(protocolID)
	if err != nil {
		return ctx, nil, false, err
	}
	if !ok {
		return ctx, nil, false, nil
	}
	if adapter, found := channelsvc.DeclarativeProtocolAdapterForContext(ctx, protocolID); found && adapter != nil {
		return ctx, adapter, true, nil
	}
	if svc.deps.Runtime.ProtocolRegistry == nil {
		return ctx, nil, true, errors.New("协议注册表不可用")
	}
	registry, err := svc.deps.Runtime.ProtocolRegistry()
	if err != nil {
		return ctx, nil, true, err
	}
	if adapter, found := registry.Resolve(protocolID); found && adapter != nil {
		ctx = channelsvc.WithProtocolRegistry(ctx, registry)
		return ctx, adapter, true, nil
	}
	return ctx, nil, true, errors.New("请求协议 " + protocolID + " 未安装")
}

func (svc Service) attachResolvedChannelModel(input *channelsvc.Input, row ChannelModel, modelKey string) error {
	if input == nil {
		return nil
	}
	modelKey = strings.TrimSpace(kernel.FirstNonBlankRaw(modelKey, row.ModelKey))
	capability := strings.TrimSpace(input.Mode)
	if c := strings.TrimSpace(row.Capability); c != "" && !strings.EqualFold(c, capability) {
		return settingssvc.BadRequest("系统渠道模型能力与任务类型不符")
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
	raw := []byte(row.CapabilityConfigJSON)
	if key := strings.TrimSpace(row.ProviderModelKey); key != "" {
		modelName = key
	}
	if protocolID != "" {
		if err := svc.resolveChannelModelProtocol(protocolID, capability); err != nil {
			return err
		}
		input.Config.InterfaceType = protocolID
	}
	profile, err := channelsvc.ResolveModelCapabilityConfigForProtocol(protocolID, capability, raw, modelName)
	if err != nil {
		return err
	}
	channelsvc.BindDeclaredImageFields(input, profile)
	channelsvc.AttachCapabilityToInput(input, profile)
	return nil
}

func (svc Service) resolveChannelModelProtocol(stored, capability string) error {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return nil
	}
	if isWorkflowProviderProtocol(stored) {
		if workflowProviderProtocolCapability(stored) != strings.ToLower(strings.TrimSpace(capability)) {
			return settingssvc.BadRequest("工作流协议与模型能力不匹配")
		}
		return nil
	}
	if svc.deps.Runtime.ProtocolRegistry != nil {
		registry, err := svc.deps.Runtime.ProtocolRegistry()
		if err != nil {
			return settingssvc.BadRequest("请求协议 " + stored + " 未安装或插件未启用")
		}
		if _, ok := registry.Resolve(stored); !ok {
			return settingssvc.BadRequest("请求协议 " + stored + " 未安装或插件未启用")
		}
		if err := generationsvc.ValidateGenerationInterfaceWithRegistry(registry, capability, stored); err != nil {
			return settingssvc.BadRequest(err.Error())
		}
	}
	return nil
}

// preparePinnedCanvasInput 还原任务输入，按 ProtocolBindingJSON 钉扎发行包，再挂能力合同。
func (svc Service) preparePinnedCanvasInput(store *gorm.DB, ctx context.Context, task *generationdto.Task, channel channelsdto.ChannelRuntime, row ChannelModel, mode string) (context.Context, channelsvc.Input, ChannelModel, error) {
	ctx = kernel.EnsureContext(ctx)
	if task == nil {
		return ctx, channelsvc.Input{}, row, settingssvc.BadRequest("缺少任务")
	}
	input, err := generationsvc.GenerationInputFromTaskJSON(task.InputJSON, mode)
	if err != nil {
		return ctx, channelsvc.Input{}, row, err
	}
	if strings.TrimSpace(input.Prompt) == "" {
		input.Prompt = strings.TrimSpace(task.Prompt)
	}
	if generationsvc.CanvasPromptPrecreateEnabled(ctx) {
		if err := svc.applyCanvasPromptPrecreate(store, task.UserID, &input); err != nil {
			return ctx, channelsvc.Input{}, row, err
		}
	}
	resolved, err := svc.resolveProviderConfig(store, task, channel, &row, &input)
	if err != nil {
		return ctx, channelsvc.Input{}, row, err
	}
	if resolved.Registry != nil {
		ctx = channelsvc.WithProtocolRegistry(ctx, resolved.Registry)
	}
	if resolved.VideoPoll != nil {
		ctx = context.WithValue(ctx, generationsvc.PinnedVideoPollKey{}, resolved.VideoPoll)
	}
	if isWorkflowProviderProtocol(kernel.FirstNonBlankRaw(input.Config.InterfaceType, row.Protocol)) {
		return ctx, input, row, nil
	}
	modelKey := kernel.FirstNonBlankRaw(row.ModelKey, input.Config.ChannelModelKey, input.Config.Model)
	if err := svc.attachResolvedChannelModel(&input, row, modelKey); err != nil {
		return ctx, channelsvc.Input{}, row, err
	}
	if strings.TrimSpace(input.Mode) == "image" && input.Config.CapabilityConfig != nil {
		channelsvc.BindDeclaredImageFields(&input, input.Config.CapabilityConfig)
	}
	return ctx, input, row, nil
}

func (svc Service) applyCanvasPromptPrecreate(store *gorm.DB, userID string, input *channelsvc.Input) error {
	if input == nil {
		return nil
	}
	if err := generationsvc.CompileCanvasPrompt(input); err != nil {
		return err
	}
	resolved, err := svc.resolveToolMentionTokens(store, userID, input.Mode, input.Prompt)
	if err != nil {
		return err
	}
	input.Prompt = resolved
	return nil
}

// resolveToolMentionTokens 将 @[tool:type:ID:label:icon] 换成工具提示词。
func (svc Service) resolveToolMentionTokens(store *gorm.DB, userID, mode, prompt string) (string, error) {
	if !strings.Contains(prompt, "@[tool:") {
		return prompt, nil
	}
	if strings.TrimSpace(userID) == "" {
		return "", settingssvc.BadRequest("请先登录")
	}
	if strings.Contains(generationsvc.ToolMentionPattern.ReplaceAllString(prompt, ""), "@[tool:") {
		return "", settingssvc.BadRequest("工具标签无效，请重新选择工具")
	}
	prompts := make(map[string]string)
	for _, match := range generationsvc.ToolMentionPattern.FindAllStringSubmatch(prompt, -1) {
		if _, ok := prompts[match[0]]; ok {
			continue
		}
		id, err := strconv.ParseInt(match[2], 10, 64)
		if err != nil || id <= 0 {
			return "", settingssvc.BadRequest("工具 ID 无效")
		}
		if svc.deps.Admin.ToolPromptResolver == nil {
			return "", settingssvc.BadRequest("工具提示词不可用")
		}
		toolPrompt, enabled, toolType, err := svc.deps.Admin.ToolPromptResolver(store, userID, match[1], id)
		if err != nil {
			return "", err
		}
		if !enabled || toolType != match[1] {
			return "", settingssvc.BadRequest("工具已停用或类型不匹配")
		}
		imageTool := toolType == "style" || toolType == "nine_grid"
		if (imageTool && mode != "image") || (!imageTool && mode != "video") {
			return "", settingssvc.BadRequest("工具不适用于当前生成类型")
		}
		if strings.TrimSpace(toolPrompt) == "" || strings.Contains(toolPrompt, "@[tool:") {
			return "", settingssvc.BadRequest("工具提示词为空或包含嵌套工具标签")
		}
		prompts[match[0]] = toolPrompt
	}
	return generationsvc.ToolMentionPattern.ReplaceAllStringFunc(prompt, func(token string) string { return prompts[token] }), nil
}

func (svc Service) resolveProviderConfig(store *gorm.DB, task *generationdto.Task, channel channelsdto.ChannelRuntime, channelModel *ChannelModel, input *channelsvc.Input) (generationsvc.ResolvedProviderConfig, error) {
	if input == nil {
		return generationsvc.ResolvedProviderConfig{}, errors.New("缺少任务输入")
	}
	if channelModel == nil {
		return generationsvc.ResolvedProviderConfig{}, errors.New("当前系统渠道未授权该模型")
	}
	if strings.TrimSpace(channel.ID) == "" || channel.ID == "custom" {
		if svc.deps.Runtime.ProtocolRegistry == nil {
			return generationsvc.ResolvedProviderConfig{}, errors.New("协议注册表不可用")
		}
		registry, err := svc.deps.Runtime.ProtocolRegistry()
		if err != nil {
			return generationsvc.ResolvedProviderConfig{}, err
		}
		if err := copyChannelCredentials(input, channel); err != nil {
			return generationsvc.ResolvedProviderConfig{}, err
		}
		return generationsvc.ResolvedProviderConfig{Registry: registry}, nil
	}
	if task == nil || strings.TrimSpace(task.ProtocolBindingJSON) == "" {
		return generationsvc.ResolvedProviderConfig{}, errors.New("任务缺少协议钉扎")
	}
	binding, err := generationsvc.DecodeTaskProtocolBinding(task.ProtocolBindingJSON)
	if err != nil {
		return generationsvc.ResolvedProviderConfig{}, err
	}
	if strings.TrimSpace(binding.Digest) == "" {
		return generationsvc.ResolvedProviderConfig{}, errors.New("任务协议钉扎无效")
	}
	item := channelModel
	if item.ID != binding.ChannelModelID || item.ChannelID != binding.ChannelID {
		if svc.deps.Channels.GetChannelModelByID == nil {
			return generationsvc.ResolvedProviderConfig{}, errors.New("渠道查询能力未配置")
		}
		loaded, ok, err := svc.deps.Channels.GetChannelModelByID(store, binding.ChannelModelID)
		if err != nil {
			return generationsvc.ResolvedProviderConfig{}, err
		}
		if !ok || loaded.ChannelID != binding.ChannelID {
			return generationsvc.ResolvedProviderConfig{}, errors.New("任务原始渠道模型绑定无效")
		}
		*channelModel = loaded
		item = channelModel
	}
	if !item.Enabled {
		return generationsvc.ResolvedProviderConfig{}, errors.New("当前系统渠道未授权该模型")
	}
	resolved := generationsvc.ResolvedProviderConfig{}
	pinned, videoPoll, bindErr := svc.boundChannelModel(binding, &channel, item, input)
	if bindErr != nil {
		return generationsvc.ResolvedProviderConfig{}, bindErr
	}
	resolved.Registry = pinned
	resolved.VideoPoll = videoPoll
	resolved.Pinned = true
	resolved.ReleaseWithdrawn = input.ReleaseWithdrawn
	if err := svc.reloadTaskCapability(input, item); err != nil {
		return generationsvc.ResolvedProviderConfig{}, err
	}
	if err := copyChannelCredentials(input, channel); err != nil {
		return generationsvc.ResolvedProviderConfig{}, err
	}
	return resolved, nil
}

func (svc Service) boundChannelModel(binding generationsvc.TaskProtocolBinding, channel *channelsdto.ChannelRuntime, item *ChannelModel, input *channelsvc.Input) (*protocol.Registry, protocol.Adapter, error) {
	if channel == nil || item == nil {
		return nil, nil, errors.New("任务原始渠道模型绑定无效")
	}
	if binding.ChannelID != channel.ID || binding.ChannelModelID != item.ID {
		return nil, nil, errors.New("任务原始渠道模型绑定无效")
	}
	connection, err := protocolConnectionRef(channel)
	if err != nil {
		return nil, nil, err
	}
	if connection != binding.ConnectionRef {
		return nil, nil, errors.New("原任务的渠道地址或凭据已更换，请核对原账号")
	}
	if svc.deps.Runtime.ProtocolRegistry == nil {
		return nil, nil, errors.New("协议注册表不可用")
	}
	registry, err := svc.deps.Runtime.ProtocolRegistry()
	if err != nil {
		return nil, nil, err
	}
	release, err := registry.BoundRelease(binding.ProviderID, binding.Digest)
	if err != nil {
		return nil, nil, err
	}
	var videoPoll protocol.Adapter
	if binding.Capability == "video" && strings.TrimSpace(item.Protocol) == binding.ProviderID && item.ProtocolRelease != binding.Digest {
		selected, selectErr := channelsvc.SelectModelRelease(registry, binding.ProviderID, item.ProtocolRelease)
		if selectErr == nil && selected.PluginID == release.PluginID && selected.SHA256 != release.SHA256 && selected.Registry != nil && selected.Registry.IsCapability(binding.ProviderID, protocol.CapabilityVideo) {
			if adapter, ok := selected.Registry.Get(binding.ProviderID); ok {
				videoPoll = adapter
			}
		}
	}
	item.Protocol = binding.ProviderID
	item.Capability = binding.Capability
	item.CapabilityConfigJSON = binding.CapabilityConfig
	item.ProviderModelKey = binding.ProfileModel
	if input != nil {
		input.ProtocolPinned = true
		input.ReleaseWithdrawn = !release.Selectable
		input.Config.ProviderModelKey = binding.UpstreamModel
		input.Config.Model = kernel.FirstNonBlankRaw(binding.UpstreamModel, binding.ProfileModel)
		input.Config.InterfaceType = binding.ProviderID
	}
	if release.Registry == nil {
		return nil, videoPoll, errors.New("请求协议 " + binding.ProviderID + " 的已锁定发行包不可用，请核对原包")
	}
	return release.Registry, videoPoll, nil
}

func (svc Service) reloadTaskCapability(input *channelsvc.Input, item *ChannelModel) error {
	if input == nil || item == nil {
		return nil
	}
	protocolID := strings.TrimSpace(item.Protocol)
	modelName := kernel.FirstNonBlankRaw(item.ProviderModelKey, item.ModelKey)
	profile, err := svc.resolveStoredChannelModelCapability(*item)
	if err != nil {
		return channelsvc.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	input.Config.CapabilityConfig = profile
	if protocolID != "" {
		input.Config.InterfaceType = protocolID
	}
	if key := strings.TrimSpace(item.ModelKey); key != "" {
		input.Config.ChannelModelKey = key
	}
	if input.ProtocolPinned {
		input.Config.Model = kernel.FirstNonBlankRaw(input.Config.ProviderModelKey, input.Config.Model, modelName)
		return nil
	}
	input.Config.ProviderModelKey = kernel.FirstNonBlankRaw(item.ProviderModelKey, input.Config.ProviderModelKey, item.ModelKey)
	input.Config.Model = kernel.FirstNonBlankRaw(input.Config.ProviderModelKey, item.ModelKey)
	return nil
}

func copyChannelCredentials(input *channelsvc.Input, channel channelsdto.ChannelRuntime) error {
	if input == nil {
		return nil
	}
	if id := strings.TrimSpace(channel.ID); id != "" && id != "custom" {
		input.Config.ChannelID = id
	}
	if base := strings.TrimSpace(channel.BaseURL); base != "" {
		input.Config.BaseURL = channel.BaseURL
	}
	if key := strings.TrimSpace(channel.APIKey); key != "" {
		input.Config.APIKey = channel.APIKey
	}
	if format := strings.TrimSpace(channel.APIFormat); format != "" {
		input.Config.APIFormat = channelsvc.NormalizeChannelAPIFormat(format)
	}
	if strings.TrimSpace(channel.ID) == "" || channel.ID == "custom" {
		return nil
	}
	if headersJSON := ""; strings.TrimSpace(headersJSON) != "" {
		headers, err := outbound.ParseOutboundHeadersJSON(headersJSON)
		if err != nil {
			return err
		}
		input.Config.Headers = headers
	} else {
		input.Config.Headers = nil
	}
	return nil
}

func (svc Service) executeDeclarativeProtocolCreate(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter) (protocol.GenerationRequest, protocol.CreateResult, error) {
	if adapter == nil {
		return protocol.GenerationRequest{}, protocol.CreateResult{}, errors.New("声明式适配器无效")
	}
	request := protocolRequestFromInput(input)
	transport := generationsvc.ProtocolTransportFromInput(input)
	lookup, hasLookup := generationsvc.ProtocolReceiptAdapter(adapter)
	if execution, ok := ctx.Value(generationsvc.MediaExecutionTaskKey{}).(generationsvc.MediaExecution); ok && execution.Task != nil {
		if key := strings.TrimSpace(execution.Task.ProviderSubmitKey); key != "" {
			if request.Extra == nil {
				request.Extra = map[string]any{}
			}
			request.Extra["idempotencyKey"] = key
			_ = generationsvc.PersistProviderSubmitKey(store, execution.Task.ID, key)
		}
	}
	if hasLookup {
		generationsvc.EnsureProtocolIdempotencyKey(&request)
	}
	if err := svc.uploadProtocolMedia(store, ctx, input, transport, adapter, &request); err != nil {
		return request, protocol.CreateResult{}, err
	}
	spec, err := adapter.BuildCreate(ctx, protocol.RequestContext{BaseURL: transport.BaseURL, Request: request})
	if err != nil {
		return request, protocol.CreateResult{}, err
	}
	if err := generationsvc.ValidateMediaTransportRequest(spec, input); err != nil {
		return request, protocol.CreateResult{}, err
	}
	svc.applyDeclarativeTextThinking(input, &spec)
	var body []byte
	if wire := generationsvc.DeclarativeTextStreamWire(input, adapter, spec); wire != "" {
		var streamed *protocol.Result
		body, streamed, err = svc.executeDeclarativeTextStream(store, ctx, transport, spec, wire, input.OnTextDelta)
		if err == nil && streamed != nil {
			return request, protocol.CreateResult{Status: protocol.StatusSucceeded, Result: streamed}, nil
		}
	} else {
		body, err = svc.executeProtocolRequest(store, ctx, transport, spec)
	}
	if err == nil {
		created, parseErr := generationsvc.ParseDeclarativeCreate(ctx, adapter, request, body)
		if !hasLookup || (parseErr == nil && generationsvc.DeclarativeCreateUsable(created)) {
			return request, created, parseErr
		}
	} else if !hasLookup || ctx.Err() != nil || !generationsvc.RetryableReceiptLookup(err) {
		return request, protocol.CreateResult{}, err
	}
	taskID, lookupErr := svc.lookupProtocolSubmission(store, ctx, transport, request, lookup, generationsvc.ProtocolRetryAfter(err))
	return request, protocol.CreateResult{TaskID: taskID, Status: protocol.StatusPending, QueueAhead: -1}, lookupErr
}

func (svc Service) mapDeclarativeCreateResult(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter, request protocol.GenerationRequest, created protocol.CreateResult) (map[string]interface{}, error) {
	mode := strings.TrimSpace(input.Mode)
	taskID := strings.TrimSpace(created.TaskID)
	stage := created.Stage
	if created.Status == protocol.StatusSucceeded {
		canPoll := taskID != "" && adapter != nil && strings.TrimSpace(adapter.Metadata().Poll) != ""
		if generationsvc.ProtocolResultReady(mode, created.Result, adapter) || !canPoll {
			out, err := svc.finishProtocolAdapterResult(store, ctx, input, adapter, request, mode, taskID, created.Result)
			if !canPoll || !errors.Is(err, generationsvc.ErrProtocolResultNotReady) {
				return out, err
			}
		}
		if strings.TrimSpace(stage) == "" {
			stage = generationsvc.ProtocolLateResultStage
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

// SubmitDeclarativeProtocolTask 仅提交上游任务；有 poll 时不阻塞等待。
func (svc Service) SubmitDeclarativeProtocolTask(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter) (map[string]interface{}, error) {
	request, created, err := svc.executeDeclarativeProtocolCreate(store, ctx, input, adapter)
	if err != nil {
		return nil, err
	}
	return svc.mapDeclarativeCreateResult(store, ctx, input, adapter, request, created)
}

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

func (svc Service) applyDeclarativeTextThinking(input channelsvc.Input, spec *protocol.RequestSpec) {
	if spec == nil || !strings.EqualFold(strings.TrimSpace(input.Mode), "text") {
		return
	}
	body, ok := spec.Body.(map[string]any)
	if !ok || body == nil {
		return
	}
	channelsvc.ApplyTextThinking(body, input, svc.textThinkingWire(input.Config.InterfaceType))
}

func (svc Service) textThinkingWire(protocolID string) string {
	if svc.deps.Runtime.ProtocolRegistry == nil {
		return ""
	}
	registry, err := svc.deps.Runtime.ProtocolRegistry()
	if err != nil || registry == nil {
		return ""
	}
	adapter, ok := registry.Resolve(protocolID)
	if !ok {
		return ""
	}
	metadata := adapter.Metadata()
	if metadata.TextWire != "" {
		return metadata.TextWire
	}
	if metadata.AgentWire != "" {
		return metadata.AgentWire
	}
	path := strings.ToLower(protocol.OperationPath(metadata.Create))
	if index := strings.IndexAny(path, "?#"); index >= 0 {
		path = path[:index]
	}
	path = strings.TrimRight(path, "/")
	if strings.HasSuffix(path, ":generatecontent") || strings.HasSuffix(path, ":streamgeneratecontent") {
		return "gemini"
	}
	return ""
}

// RunDeclarativeProtocolTask 声明式协议宿主运行时（Create → 出站 → ParseCreate → 轮询 → 结果下载）。
func (svc Service) RunDeclarativeProtocolTask(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter) (map[string]interface{}, error) {
	request, created, err := svc.executeDeclarativeProtocolCreate(store, ctx, input, adapter)
	if err != nil {
		return nil, err
	}
	mode := strings.TrimSpace(input.Mode)
	out, err := svc.mapDeclarativeCreateResult(store, ctx, input, adapter, request, created)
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
	return svc.runDeclarativeProtocolPoll(store, ctx, input, adapter, request, taskID, mode)
}

func (svc Service) pollDeclarativeProtocolTask(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter, request protocol.GenerationRequest, taskID string) (protocol.PollResult, error) {
	if strings.TrimSpace(adapter.Metadata().Poll) == "" {
		return protocol.PollResult{}, errors.New("声明式协议未配置轮询")
	}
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

// finishProtocolAdapterResult 优先消费 create/poll 已返回的内联或 URL 结果；
// 只有插件声明了独立结果端点且当前没有媒体时，才按 ResultAdapter.BuildResult 下载。
func (svc Service) finishProtocolAdapterResult(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter, request protocol.GenerationRequest, mode, taskID string, result *protocol.Result) (map[string]interface{}, error) {
	mode = strings.TrimSpace(mode)
	transport := generationsvc.ProtocolTransportFromInput(input)
	if generationsvc.ProtocolResultHasOutput(mode, result) {
		return svc.finishDeclarativeProtocolResult(store, ctx, input, mode, result)
	}
	resultAdapter, ok := generationsvc.ProtocolResultEndpoint(adapter)
	if !ok {
		return svc.finishDeclarativeProtocolResult(store, ctx, input, mode, result)
	}
	poll := protocol.PollContext{BaseURL: transport.BaseURL, Model: request.Model, Request: request, TaskID: taskID}
	spec, err := resultAdapter.BuildResult(ctx, poll)
	if err != nil {
		return nil, err
	}
	data, mimeType, err := svc.executeProtocolBinaryRequest(store, generationsvc.WithProviderRequestKind(ctx, requestKindDownload), transport, spec)
	if err != nil {
		return nil, fmt.Errorf("声明式协议结果下载失败：%w", err)
	}
	if len(data) == 0 {
		return nil, errors.New("声明式协议结果下载返回空内容")
	}
	mimeType = strings.TrimSpace(strings.Split(mimeType, ";")[0])
	if mimeType == "application/json" || strings.HasSuffix(mimeType, "+json") {
		state, parseErr := adapter.ParsePoll(ctx, poll, data)
		if parseErr != nil {
			return nil, fmt.Errorf("解析声明式协议结果清单失败：%w", parseErr)
		}
		if state.Status == protocol.StatusFailed || state.Status == protocol.StatusCancelled {
			msg := strings.TrimSpace(state.Message)
			if msg == "" {
				msg = "上游任务失败"
			}
			return nil, errors.New(msg)
		}
		if !generationsvc.ProtocolResultHasOutput(mode, state.Result) {
			return nil, generationsvc.ErrProtocolResultNotReady
		}
		manifestURL, parseErr := generationsvc.ProtocolRequestURL(transport.BaseURL, spec)
		if parseErr != nil {
			return nil, parseErr
		}
		base, parseErr := url.Parse(manifestURL)
		if parseErr != nil {
			return nil, parseErr
		}
		for _, media := range [][]protocol.MediaReference{state.Result.Images, state.Result.Videos, state.Result.Audios} {
			for index := range media {
				if media[index].URL == "" {
					continue
				}
				reference, err := url.Parse(media[index].URL)
				if err != nil {
					return nil, err
				}
				media[index].URL = base.ResolveReference(reference).String()
			}
		}
		return svc.finishDeclarativeProtocolResult(store, ctx, input, mode, state.Result)
	}
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	reference := protocol.MediaReference{DataURL: "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data), MIMEType: mimeType}
	downloaded := &protocol.Result{}
	if result != nil {
		downloaded.Usage = result.Usage
	}
	switch mode {
	case "image":
		downloaded.Images = []protocol.MediaReference{reference}
	case "video":
		downloaded.Videos = []protocol.MediaReference{reference}
	case "audio":
		downloaded.Audios = []protocol.MediaReference{reference}
	default:
		return nil, fmt.Errorf("声明式协议结果下载不支持生成模式 %s", mode)
	}
	return svc.finishDeclarativeProtocolResult(store, ctx, input, mode, downloaded)
}

func (svc Service) finishDeclarativeProtocolResult(store *gorm.DB, ctx context.Context, input channelsvc.Input, mode string, result *protocol.Result) (map[string]interface{}, error) {
	if result == nil {
		return nil, generationsvc.ErrProtocolResultNotReady
	}
	mode = strings.TrimSpace(mode)
	transport := generationsvc.ProtocolTransportFromInput(input)
	switch mode {
	case "text":
		out := map[string]interface{}{"mode": "text", "text": result.Text}
		if strings.TrimSpace(result.Reasoning) != "" {
			out["reasoning"] = result.Reasoning
		}
		if len(result.Usage) > 0 {
			out["usage"] = result.Usage
		}
		return out, nil
	case "image":
		return svc.finishDeclarativeMediaResult(store, ctx, transport, mode, result.Images)
	case "video":
		out, err := svc.finishDeclarativeMediaResult(store, ctx, transport, mode, result.Videos)
		if err != nil {
			return nil, err
		}
		return generationsvc.WrapDeclarativeMediaOutput(mode, out), nil
	case "audio":
		out, err := svc.finishDeclarativeMediaResult(store, ctx, transport, mode, result.Audios)
		if err != nil {
			return nil, err
		}
		return generationsvc.WrapDeclarativeMediaOutput(mode, out), nil
	default:
		return nil, fmt.Errorf("声明式协议不支持生成模式 %s", mode)
	}
}

func (svc Service) finishDeclarativeMediaResult(store *gorm.DB, ctx context.Context, transport generationsvc.ProtocolTransportConfig, mode string, refs []protocol.MediaReference) (map[string]interface{}, error) {
	if len(refs) == 0 {
		return nil, generationsvc.ErrProtocolResultNotReady
	}
	task := generationsvc.MediaTaskFromContext(ctx)
	if task != nil && strings.TrimSpace(task.MediaRecoveryJSON) == "" && generationsvc.DeclarativeMediaNeedsCheckpoint(mode, refs) {
		if err := generationsvc.SaveDeclarativeMediaCheckpoint(store, task, mode, refs); err != nil {
			return nil, &generationsvc.MediaRecoveryError{Stage: "checkpoint", Cause: err}
		}
	}
	tracked := task != nil && strings.TrimSpace(task.MediaRecoveryJSON) != ""
	if tracked {
		release := func() func() { return nil }()
		if execution, ok := ctx.Value(generationsvc.MediaExecutionTaskKey{}).(generationsvc.MediaExecution); ok && execution.Try != nil {
			release = execution.Try()
		}
		if release == nil {
			err := generationsvc.ErrMediaRecoveryBusy
			return nil, &generationsvc.MediaRecoveryError{Stage: "download", Retryable: true, Cause: err}
		}
		defer release()
	}
	items := make([]interface{}, 0, len(refs))
	for _, ref := range refs {
		item, err := svc.declarativeMediaItem(store, ctx, transport, ref)
		if err != nil {
			if tracked {
				return nil, &generationsvc.MediaRecoveryError{Stage: "download", Retryable: generationsvc.RetryableMediaDownload(err), Cause: err}
			}
			return nil, err
		}
		items = append(items, item)
	}
	if tracked {
		rememberRecoveredMedia(store, task, items)
	}
	return map[string]interface{}{"mode": mode, "images": items}, nil
}

func (svc Service) declarativeMediaItem(store *gorm.DB, ctx context.Context, transport generationsvc.ProtocolTransportConfig, ref protocol.MediaReference) (map[string]interface{}, error) {
	task := generationsvc.MediaTaskFromContext(ctx)
	persistDirectly := task != nil && strings.TrimSpace(task.UserID) != "" && svc.deps.Storage.StoreGeneratedResource != nil
	limit, limitErr := svc.generatedFileByteLimit(store)
	if limitErr != nil {
		return nil, limitErr
	}
	persist := func(mimeType string, data []byte) (map[string]interface{}, error) {
		return svc.persistDeclarativeMediaItem(ctx, store, task, mimeType, data)
	}
	if data := strings.TrimSpace(ref.DataURL); data != "" {
		if !persistDirectly {
			return map[string]interface{}{"dataUrl": data, "url": data, "mimeType": ref.MIMEType}, nil
		}
		mimeType, decoded, ok := generationsvc.DecodeResultDataURL(data)
		if !ok || int64(len(decoded)) > limit {
			return nil, errors.New("生成结果内联数据无效或超过单文件大小限制")
		}
		return persist(generationsvc.NormalizedMediaMimeType(kernel.FirstNonBlankRaw(mimeType, ref.MIMEType), decoded), decoded)
	}
	rawURL := strings.TrimSpace(ref.URL)
	if rawURL == "" {
		return nil, errors.New("声明式协议返回的媒体缺少地址")
	}
	if data, mimeType, ok := generationsvc.MediaPayloadFromCheckpoint(task, rawURL); ok {
		if !persistDirectly {
			return map[string]interface{}{"dataUrl": generationsvc.DataURL(mimeType, data), "url": rawURL, "mimeType": mimeType}, nil
		}
		if int64(len(data)) > limit {
			return nil, fmt.Errorf("下载媒体超过单文件 %dMB 限制", limit>>20)
		}
		return persist(mimeType, data)
	}
	if strings.HasPrefix(rawURL, "data:") {
		if !persistDirectly {
			return map[string]interface{}{"dataUrl": rawURL, "url": rawURL, "mimeType": ref.MIMEType}, nil
		}
		mimeType, decoded, ok := generationsvc.DecodeResultDataURL(rawURL)
		if !ok || int64(len(decoded)) > limit {
			return nil, errors.New("生成结果内联数据无效或超过单文件大小限制")
		}
		return persist(generationsvc.NormalizedMediaMimeType(kernel.FirstNonBlankRaw(mimeType, ref.MIMEType), decoded), decoded)
	}
	if _, err := outbound.ValidateOutboundURL(rawURL); err != nil {
		return nil, err
	}
	startedAt := time.Now()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	outbound.ApplyOutboundHeaders(req, transport.Headers)
	pcfg := channelsvc.ProtocolChannelConfig{APIKey: transport.APIKey, SecretKey: transport.SecretKey}
	if err := ApplyProtocolAuth(req, pcfg, protocol.ManifestAuth{}); err != nil {
		return nil, err
	}
	resp, err := svc.httpClient(10 * time.Minute).Do(req)
	if err != nil {
		svc.emitDownloadLog(store, ctx, rawURL, startedAt, 0, nil, err)
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		statusErr := fmt.Errorf("下载媒体失败 HTTP %d", resp.StatusCode)
		svc.emitDownloadLog(store, ctx, rawURL, startedAt, resp.StatusCode, nil, statusErr)
		return nil, statusErr
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		svc.emitDownloadLog(store, ctx, rawURL, startedAt, resp.StatusCode, nil, err)
		return nil, err
	}
	if int64(len(data)) > limit {
		tooLarge := fmt.Errorf("下载媒体超过单文件 %dMB 限制", limit>>20)
		svc.emitDownloadLog(store, ctx, rawURL, startedAt, resp.StatusCode, nil, tooLarge)
		return nil, tooLarge
	}
	svc.emitDownloadLog(store, ctx, rawURL, startedAt, resp.StatusCode, nil, nil)
	mimeType := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if mimeType == "" {
		mimeType = strings.TrimSpace(ref.MIMEType)
	}
	if mimeType == "" {
		mimeType = http.DetectContentType(data)
	}
	if persistDirectly {
		return persist(mimeType, data)
	}
	dataURL := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(data)
	return map[string]interface{}{"dataUrl": dataURL, "url": rawURL, "mimeType": mimeType, "bytes": len(data)}, nil
}

func (svc Service) persistDeclarativeMediaItem(ctx context.Context, store *gorm.DB, task *generationdto.Task, mimeType string, data []byte) (map[string]interface{}, error) {
	ref, err := svc.storeTaskResultMedia(ctx, store, task, mimeType, data, generationsvc.ResultMediaMeta{})
	if err != nil {
		return nil, err
	}
	item := map[string]interface{}{
		"url":      ref.Url,
		"mimeType": kernel.FirstNonBlankRaw(ref.MimeType, mimeType),
		"bytes":    ref.Bytes,
	}
	if item["bytes"] == int64(0) {
		item["bytes"] = len(data)
	}
	if ref.StorageKey != "" {
		item["storageKey"] = ref.StorageKey
	}
	if ref.Width > 0 {
		item["width"] = ref.Width
	}
	if ref.Height > 0 {
		item["height"] = ref.Height
	}
	if ref.DurationMs > 0 {
		item["durationMs"] = ref.DurationMs
	}
	return item, nil
}

// protocolRequestFromInput 按已校验的 Input 组装声明式请求。
