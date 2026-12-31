package application

import (
	"errors"
	"mfncanvas/internal/platform/kernel"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsvc "mfncanvas/internal/modules/channels/service"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingsdto "mfncanvas/internal/modules/settings/dto"
)

// requireSystemChannelForTaskInput 仅允许系统渠道，任何携带渠道凭据或非系统渠道的任务输入直接拒绝。
func (svc Service) requireSystemChannelForTaskInput(input map[string]any) error {
	if taskInputHasChannelCredentials(input) {
		return kernel.BadRequest("请选择系统渠道")
	}
	if config, ok := generationsvc.TaskInputConfig(input); ok && strings.EqualFold(generationsvc.TaskConfigString(config, "channelId"), "custom") {
		return kernel.BadRequest("请选择系统渠道")
	}
	return nil
}

func taskInputHasChannelCredentials(input map[string]any) bool {
	config, ok := generationsvc.TaskInputConfig(input)
	if !ok {
		return false
	}
	for _, key := range []string{"baseUrl", "apiKey", "secretKey", "headers"} {
		if strings.TrimSpace(generationsvc.TaskConfigString(config, key)) != "" {
			return true
		}
	}
	return false
}

// resolveCreateTaskChannelModel 在选模之后解析可执行系统渠道与渠道模型行。
func (svc Service) resolveCreateTaskChannelModel(store *gorm.DB, actor Actor, input map[string]any, mode string) (channelsdto.ChannelRuntime, ChannelModel, error) {
	if taskInputHasChannelCredentials(input) {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("请选择系统渠道")
	}
	_ = actor
	config, _ := input["config"].(map[string]any)
	channelID := generationsvc.TaskConfigString(config, "channelId")
	modelKey := strings.TrimPrefix(generationsvc.TaskConfigString(config, "model"), "models/")
	if channelID == "" || channelID == "custom" || modelKey == "" {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("必须指定系统渠道和模型")
	}
	if svc.deps.Channels.GetModelChannel == nil || svc.deps.Channels.GetChannelModel == nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, errors.New("渠道查询能力未配置")
	}
	channel, found, err := svc.deps.Channels.GetModelChannel(store, channelID)
	if err != nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, err
	}
	if !found || !channel.Enabled {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("指定的渠道不可用").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	row, found, err := svc.deps.Channels.GetChannelModel(store, channel.ID, modelKey)
	if err != nil {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, err
	}
	if !found || !row.Enabled {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("渠道模型未启用").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
	}
	if strings.ToLower(strings.TrimSpace(row.Capability)) != mode {
		return channelsdto.ChannelRuntime{}, ChannelModel{}, kernel.BadRequest("模型能力与任务类型不匹配")
	}
	return channel, row, nil
}

func taskInputUsesWorkflowProvider(input map[string]any) bool {
	config, ok := generationsvc.TaskInputConfig(input)
	if !ok {
		return false
	}
	if generationsvc.TaskConfigString(config, "channelId") != "" {
		return false
	}
	return isWorkflowProviderProtocol(generationsvc.TaskConfigString(config, "interfaceType"))
}

func (svc Service) resolveTaskModelSelection(store *gorm.DB, actor Actor, input map[string]any, taskType, operation, logicalModelID string, frontendEnabled bool) (*generationsvc.RoutedTaskSelection, map[string]any, error) {
	if input == nil {
		input = map[string]any{}
	}
	if err := svc.requireSystemChannelForTaskInput(input); err != nil {
		return nil, input, err
	}
	if frontendEnabled && !generationsvc.TaskInputUsesSystemChannel(input) {
		logicalModelID = strings.TrimSpace(logicalModelID)
		if logicalModelID == "" {
			return nil, input, channelsvc.InvalidModelSelection("前台模型模式下必须指定 logicalModelId")
		}
		if svc.deps.Channels.ResolveLogicalModelSelection == nil {
			return nil, input, errors.New("逻辑模型路由能力未配置")
		}
		metadata, _ := input["metadata"].(map[string]any)
		requiredRouteID := generationsvc.MetadataString(metadata, "videoDraftRouteId")
		resolved, routed, err := svc.deps.Channels.ResolveLogicalModelSelection(store, actor, logicalModelID, input, taskType, operation, requiredRouteID)
		if err != nil {
			return nil, input, err
		}
		return &generationsvc.RoutedTaskSelection{Routed: routed, Input: resolved}, resolved, nil
	}
	if strings.TrimSpace(logicalModelID) != "" {
		return nil, input, channelsvc.ModelCatalogMismatch("模型目录已更新，请重新选择")
	}
	if svc.deps.Channels.ResolveSystemChannelModelSelection == nil {
		return nil, input, errors.New("系统渠道选模能力未配置")
	}
	resolved, err := svc.deps.Channels.ResolveSystemChannelModelSelection(store, svc.isDeclarativeProtocol, actor, input, taskType, operation)
	if err != nil {
		return nil, input, err
	}
	return nil, resolved, nil
}

func (svc Service) isDeclarativeProtocol(protocolID string) (bool, error) {
	if svc.deps.Channels.IsDeclarativeProtocol != nil {
		return svc.deps.Channels.IsDeclarativeProtocol(protocolID)
	}
	if svc.deps.Runtime.ProtocolRegistry == nil {
		return false, errors.New("协议注册表不可用")
	}
	registry, err := svc.deps.Runtime.ProtocolRegistry()
	if err != nil {
		return false, err
	}
	return channelsvc.IsDeclarativeProtocolInRegistry(registry, protocolID), nil
}

func (svc Service) resolveStoredChannelModelCapability(store *gorm.DB, row ChannelModel) (*channelsvc.ModelCapabilityConfig, error) {
	if svc.deps.Channels.ResolveStoredChannelModelCapability != nil {
		return svc.deps.Channels.ResolveStoredChannelModelCapability(store, row)
	}
	dtoRow := channelsdto.ChannelModel{
		ID: row.ID, ChannelID: row.ChannelID, ModelKey: row.ModelKey, ProviderModelKey: row.ProviderModelKey,
		Capability: row.Capability, Protocol: row.Protocol, ProtocolRelease: row.ProtocolRelease,
		CapabilityConfigJSON: row.CapabilityConfigJSON,
	}
	if strings.TrimSpace(row.Protocol) != "" && !isWorkflowProviderProtocol(row.Protocol) {
		if svc.deps.Runtime.ProtocolRegistry == nil {
			return nil, errors.New("协议注册表不可用")
		}
		registry, err := svc.deps.Runtime.ProtocolRegistry()
		if err != nil {
			return nil, err
		}
		return channelsvc.ResolveStoredChannelModelCapabilityWithRegistry(registry, dtoRow)
	}
	return channelsvc.ResolveStoredChannelModelCapabilityWithRegistry(nil, dtoRow)
}

// ValidateTaskCapability 委托渠道域的唯一能力准入规则，并透传当前生效的参考图压缩开关。
func (svc Service) ValidateTaskCapability(store *gorm.DB, input map[string]any) error {
	if svc.deps.Channels.ValidateTaskCapabilityWithOptions != nil {
		return svc.deps.Channels.ValidateTaskCapabilityWithOptions(store, input, svc.imageCompressEnabled())
	}
	if svc.deps.Channels.ValidateTaskCapability == nil {
		return errors.New("能力准入能力未配置")
	}
	return svc.deps.Channels.ValidateTaskCapability(store, input)
}

func workflowEntryFromChannelModel(row ChannelModel, profile *channelsvc.ModelCapabilityConfig) (WorkflowEntry, error) {
	if profile == nil || profile.Workflow == nil {
		return WorkflowEntry{}, kernel.BadRequest("模型未配置工作流合同")
	}
	kind := strings.ToLower(strings.TrimSpace(profile.Workflow.Kind))
	if kind != "workflow" && kind != "app" {
		return WorkflowEntry{}, kernel.BadRequest("工作流类型无效")
	}
	workflowID := channelsvc.AdminFirstNonEmpty(row.ProviderModelKey, row.ModelKey)
	if workflowID == "" {
		return WorkflowEntry{}, kernel.BadRequest("工作流标识缺失")
	}
	fields := append([]settingsdto.WorkflowFieldMapping(nil), profile.Workflow.Fields...)
	return WorkflowEntry{
		Provider:      workflowProviderFromProtocol(row.Protocol),
		Kind:          kind,
		WorkflowID:    workflowID,
		Title:         channelsvc.AdminFirstNonEmpty(row.DisplayName, row.ModelKey),
		Capability:    strings.ToLower(strings.TrimSpace(row.Capability)),
		Enabled:       true,
		Fields:        fields,
		WorkflowJSON:  profile.Workflow.WorkflowJSON,
		WorkflowGraph: profile.Workflow.WorkflowGraph,
	}, nil
}

func workflowRunInputFromCreateTask(req generationsvc.CreateTaskRequest, capability string) WorkflowRunInput {
	in := req.Input
	if in == nil {
		in = map[string]any{}
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		if strings.TrimSpace(req.Type) == "video" {
			source = "video-workbench"
		} else {
			source = "canvas"
		}
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		prompt = generationsvc.WorkflowInputString(in["prompt"])
	}
	seconds := generationsvc.WorkflowInputString(in["videoSeconds"])
	fieldValues, _ := in["fieldValues"].(map[string]any)
	return WorkflowRunInput{
		ExpectedCapability:    strings.ToLower(strings.TrimSpace(capability)),
		Prompt:                prompt,
		SystemPrompt:          generationsvc.WorkflowInputString(in["systemPrompt"]),
		FieldValues:           fieldValues,
		ReferenceImages:       generationsvc.WorkflowMediaList(in["referenceImages"]),
		ReferenceVideos:       generationsvc.WorkflowMediaList(in["referenceVideos"]),
		ReferenceAudios:       generationsvc.WorkflowMediaList(in["referenceAudios"]),
		Mask:                  generationsvc.WorkflowInputString(in["mask"]),
		Size:                  generationsvc.WorkflowInputString(in["size"]),
		Quality:               generationsvc.WorkflowInputString(in["quality"]),
		TransparentBackground: generationsvc.WorkflowInputBool(in["transparentBackground"]),
		Count:                 generationsvc.WorkflowInputInt(in["count"]),
		VideoSeconds:          seconds,
		VideoQuality:          generationsvc.WorkflowInputString(in["vquality"]),
		VideoGenerateAudio:    generationsvc.WorkflowInputBool(in["videoGenerateAudio"]),
		VideoWatermark:        generationsvc.WorkflowInputBool(in["videoWatermark"]),
		AudioVoice:            generationsvc.WorkflowInputString(in["audioVoice"]),
		AudioFormat:           generationsvc.WorkflowInputString(in["audioFormat"]),
		AudioSpeed:            generationsvc.WorkflowInputFloat(in["audioSpeed"]),
		AudioInstructions:     generationsvc.WorkflowInputString(in["audioInstructions"]),
		Source:                source,
		SourceID:              req.SourceID,
		NodeID:                req.NodeID,
		ClientTaskID:          req.ClientTaskID,
	}
}
