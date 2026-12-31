package application

import (
	"context"
	"errors"
	"strings"

	"github.com/google/uuid"
	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/kernel"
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
		return kernel.BadRequest("系统渠道模型能力与任务类型不符")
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
			return kernel.BadRequest("工作流协议与模型能力不匹配")
		}
		return nil
	}
	if svc.deps.Runtime.ProtocolRegistry != nil {
		registry, err := svc.deps.Runtime.ProtocolRegistry()
		if err != nil {
			return kernel.BadRequest("请求协议 " + stored + " 未安装或插件未启用")
		}
		if _, ok := registry.Resolve(stored); !ok {
			return kernel.BadRequest("请求协议 " + stored + " 未安装或插件未启用")
		}
		if err := generationsvc.ValidateGenerationInterfaceWithRegistry(registry, capability, stored); err != nil {
			return kernel.BadRequest(err.Error())
		}
	}
	return nil
}

// preparePinnedCanvasInput 还原任务输入，按 ProtocolBindingJSON 钉扎发行包，再挂能力合同。
func (svc Service) preparePinnedCanvasInput(store *gorm.DB, ctx context.Context, task *generationdto.Task, channel channelsdto.ChannelRuntime, row ChannelModel, mode string) (context.Context, channelsvc.Input, ChannelModel, error) {
	ctx = kernel.EnsureContext(ctx)
	if task == nil {
		return ctx, channelsvc.Input{}, row, kernel.BadRequest("缺少任务")
	}
	input, err := generationsvc.GenerationInputFromTaskJSON(task.InputJSON, mode)
	if err != nil {
		return ctx, channelsvc.Input{}, row, err
	}
	if strings.TrimSpace(input.Prompt) == "" {
		input.Prompt = strings.TrimSpace(task.Prompt)
	}
	if generationsvc.CanvasPromptPrecreateEnabled(ctx) {
		if err := svc.applyCanvasPromptPrecreate(task.UserID, &input); err != nil {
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

// preparePinnedDirectTextInput 面向同步直连文本步直接挂载已选路的渠道凭据、结构化协议发行包与能力合同：
// 绝不经 JSON 序列化伪造虚拟 Task，也不重复查询渠道或渠道模型。
func (svc Service) preparePinnedDirectTextInput(
	store *gorm.DB,
	ctx context.Context,
	input channelsvc.Input,
	routeCtx resolvedRouteContext,
) (context.Context, channelsvc.Input, ChannelModel, error) {
	ctx = kernel.EnsureContext(ctx)
	channel := routeCtx.channel
	row := routeCtx.row
	if strings.TrimSpace(channel.ID) == "" {
		return ctx, channelsvc.Input{}, row, errors.New("缺少系统渠道")
	}
	if !channel.Enabled {
		return ctx, channelsvc.Input{}, row, kernel.BadRequest("指定的渠道不可用").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	if !row.Enabled {
		return ctx, channelsvc.Input{}, row, errors.New("当前系统渠道未授权该模型")
	}
	if strings.TrimSpace(routeCtx.binding.Digest) == "" {
		return ctx, channelsvc.Input{}, row, errors.New("任务协议钉扎无效")
	}
	pinned, _, bindErr := svc.boundChannelModel(routeCtx.binding, &channel, &row, &input)
	if bindErr != nil {
		return ctx, channelsvc.Input{}, row, bindErr
	}
	if pinned != nil {
		ctx = channelsvc.WithProtocolRegistry(ctx, pinned)
	}
	if routeCtx.capabilityConfig != nil {
		input.Config.CapabilityConfig = routeCtx.capabilityConfig
		if protocolID := strings.TrimSpace(row.Protocol); protocolID != "" {
			input.Config.InterfaceType = protocolID
		}
		if key := strings.TrimSpace(row.ModelKey); key != "" {
			input.Config.ChannelModelKey = key
		}
		input.Config.Model = kernel.FirstNonBlankRaw(input.Config.ProviderModelKey, input.Config.Model, row.ProviderModelKey, row.ModelKey)
	} else {
		if err := svc.reloadTaskCapability(store, &input, &row); err != nil {
			return ctx, channelsvc.Input{}, row, err
		}
	}
	if err := copyChannelCredentials(&input, channel); err != nil {
		return ctx, channelsvc.Input{}, row, err
	}
	if input.Config.CapabilityConfig == nil {
		modelKey := kernel.FirstNonBlankRaw(row.ModelKey, input.Config.ChannelModelKey, input.Config.Model)
		if err := svc.attachResolvedChannelModel(&input, row, modelKey); err != nil {
			return ctx, channelsvc.Input{}, row, err
		}
	}
	return ctx, input, row, nil
}

func (svc Service) applyCanvasPromptPrecreate(userID string, input *channelsvc.Input) error {
	if input == nil {
		return nil
	}
	if err := generationsvc.CompileCanvasPrompt(input); err != nil {
		return err
	}
	resolved, err := svc.resolveToolMentionTokens(userID, input.Mode, input.Prompt)
	if err != nil {
		return err
	}
	input.Prompt = resolved
	return nil
}

// resolveToolMentionTokens 将 @[tool:type:ID:label:icon] 换成工具提示词。
func (svc Service) resolveToolMentionTokens(userID, mode, prompt string) (string, error) {
	if !strings.Contains(prompt, "@[tool:") {
		return prompt, nil
	}
	if strings.TrimSpace(userID) == "" {
		return "", kernel.BadRequest("请先登录")
	}
	if strings.Contains(prompt, "@[tool:") {
		return "", kernel.BadRequest("工具标签功能已下线")
	}
	return prompt, nil
}

func (svc Service) resolveProviderConfig(store *gorm.DB, task *generationdto.Task, channel channelsdto.ChannelRuntime, channelModel *ChannelModel, input *channelsvc.Input) (generationsvc.ResolvedProviderConfig, error) {
	if input == nil {
		return generationsvc.ResolvedProviderConfig{}, errors.New("缺少任务输入")
	}
	if channelModel == nil {
		return generationsvc.ResolvedProviderConfig{}, errors.New("当前系统渠道未授权该模型")
	}
	if strings.TrimSpace(channel.ID) == "" {
		return generationsvc.ResolvedProviderConfig{}, errors.New("缺少系统渠道")
	}
	if task == nil || strings.TrimSpace(task.ProtocolBindingJSON) == "" {
		return generationsvc.ResolvedProviderConfig{}, kernel.BadRequest("任务缺少协议钉扎").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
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
	if err := svc.reloadTaskCapability(store, input, item); err != nil {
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

func (svc Service) reloadTaskCapability(store *gorm.DB, input *channelsvc.Input, item *ChannelModel) error {
	if input == nil || item == nil {
		return nil
	}
	protocolID := strings.TrimSpace(item.Protocol)
	modelName := kernel.FirstNonBlankRaw(item.ProviderModelKey, item.ModelKey)
	profile, err := svc.resolveStoredChannelModelCapability(store, *item)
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
	if id := strings.TrimSpace(channel.ID); id != "" {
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
	input.Config.Headers = nil
	return nil
}

func (svc Service) executeDeclarativeProtocolCreate(store *gorm.DB, ctx context.Context, input channelsvc.Input, adapter protocol.Adapter) (protocol.GenerationRequest, protocol.CreateResult, error) {
	if adapter == nil {
		return protocol.GenerationRequest{}, protocol.CreateResult{}, errors.New("声明式适配器无效")
	}
	ctx = withAdapterProtocolAnalytics(ctx, adapter)
	meta := adapter.Metadata()
	request := protocolRequestFromInputWithMeta(input, &meta)
	transport := generationsvc.ProtocolTransportFromInput(input)
	lookup, hasLookup := generationsvc.ProtocolReceiptAdapter(adapter)
	createCtx := generationsvc.WithProviderRequestKind(ctx, requestKindCreate)
	// 先准备内存态提交键用于前置构造与幂等头；此时不落库 sending，确保前置媒体上传/本地校验失败时任务仍停留在 pending。
	if execution, ok := ctx.Value(generationsvc.MediaExecutionTaskKey{}).(generationsvc.MediaExecution); ok && execution.Task != nil {
		key := strings.TrimSpace(execution.Task.ProviderSubmitKey)
		if key == "" {
			key = uuid.NewString()
			execution.Task.ProviderSubmitKey = key
		}
		if request.Extra == nil {
			request.Extra = map[string]any{}
		}
		request.Extra["idempotencyKey"] = key
	}
	if hasLookup {
		generationsvc.EnsureProtocolIdempotencyKey(&request)
	}
	if err := svc.uploadProtocolMedia(store, ctx, input, transport, adapter, &request); err != nil {
		return request, protocol.CreateResult{}, err
	}
	spec, err := adapter.BuildCreate(createCtx, protocol.RequestContext{BaseURL: transport.BaseURL, Request: request})
	if err != nil {
		return request, protocol.CreateResult{}, err
	}
	if err := generationsvc.ValidateMediaTransportRequest(spec, input); err != nil {
		return request, protocol.CreateResult{}, err
	}
	svc.applyDeclarativeTextThinking(input, &spec)
	var body []byte
	if wire := generationsvc.DeclarativeTextStreamWire(input, adapter, spec); wire != "" {
		var emittedAny bool
		onDelta := func(delta string) {
			if delta != "" {
				emittedAny = true
			}
			if input.OnTextDelta != nil {
				input.OnTextDelta(delta)
			}
		}
		onReasoning := func(delta string) {
			if delta != "" {
				emittedAny = true
			}
			if input.OnReasoningDelta != nil {
				input.OnReasoningDelta(delta)
			}
		}
		var streamed *protocol.Result
		body, streamed, err = svc.executeDeclarativeTextStream(store, createCtx, transport, cloneProtocolRequestSpec(spec), wire, onDelta, onReasoning)
		if err == nil && streamed != nil {
			return request, protocol.CreateResult{Status: protocol.StatusSucceeded, Result: streamed}, nil
		}
		if err != nil && !emittedAny && isStreamRejectedBeforeFirstByte(err) {
			body, err = svc.executeProtocolRequest(store, createCtx, transport, spec)
		}
	} else {
		body, err = svc.executeProtocolRequest(store, createCtx, transport, spec)
	}
	if err == nil {
		created, parseErr := generationsvc.ParseDeclarativeCreate(ctx, adapter, request, body)
		if parseErr == nil && strings.EqualFold(strings.TrimSpace(input.Mode), "text") && created.Result != nil && len(created.Result.Usage) == 0 {
			if usage := generationsvc.TextProviderUsageFromRaw(svc.textThinkingWire(input.Config.InterfaceType), body); len(usage) > 0 {
				created.Result.Usage = usage
			}
		}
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
