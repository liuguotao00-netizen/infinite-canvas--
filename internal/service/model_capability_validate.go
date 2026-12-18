package service

import (
	"encoding/json"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// ValidateTaskCapability 是创建任务与报价的唯一能力准入入口。
// 调用方须先完成选模；本函数只校验能力/参数是否可承接，并拒绝非法意图。
func ValidateTaskCapability(input map[string]any) error {
	if input == nil {
		return BadAuthRequest("任务输入不能为空")
	}
	config, _ := input["config"].(map[string]any)
	if config == nil {
		return InvalidModelSelection("缺少模型配置")
	}
	channelID := taskConfigString(config, "channelId")
	modelKey := strings.TrimPrefix(taskConfigString(config, "model"), "models/")
	if channelID == "" || modelKey == "" {
		return InvalidModelSelection("必须指定系统渠道和模型")
	}
	if strings.EqualFold(channelID, "custom") {
		return validateCustomTaskCapability(input)
	}
	channelModel, found, err := repository.GetChannelModel(channelID, modelKey)
	if err != nil {
		return err
	}
	if !found || !channelModel.Enabled {
		return InvalidModelSelection("指定的模型不存在")
	}
	capability := normalizeCapability(channelModel.Capability)
	mode := normalizeCapability(stringValue(input["mode"]))
	if mode != "" && capability != "" && mode != capability {
		return ModelCapabilityNotSupported("所选模型与任务能力不匹配")
	}
	if IsWorkflowProviderProtocol(channelModel.Protocol) {
		return validateWorkflowTaskCapability(mode, channelModel.Protocol)
	}
	if capability == "audio" {
		return admitAudioTaskInput(input, channelModel.Protocol, channelModel)
	}
	capabilityConfig, err := resolveStoredChannelModelCapability(channelModel)
	if err != nil {
		return InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	spec, specErr := CapabilitySpecFromModelCapabilityConfig(capabilityConfig, channelModel.Capability)
	if specErr != nil {
		return InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	taskType := ""
	if mode, _ := input["mode"].(string); strings.TrimSpace(mode) != "" {
		taskType = "canvas_" + strings.TrimSpace(mode)
	}
	operation, _ := input["operation"].(string)
	intent := ModelRequestIntentFromTaskInput(input, taskType, operation)
	if normalizeCapability(intent.Capability) == "image" {
		intent = normalizeImageSizeIntent(spec, intent)
	}
	if normalizeCapability(intent.Capability) != "" && normalizeCapability(intent.Capability) != capability {
		return ModelCapabilityNotSupported("所选模型与任务能力不匹配")
	}
	protocolID := strings.TrimSpace(channelModel.Protocol)
	// 视频先改写画幅再匹配，否则单档分辨率会被改写前的取值拒绝。
	if capability != "video" {
		if match := MatchCapability(spec, intent); !match.Matched {
			return capabilityMismatchError(match)
		}
	}
	switch capability {
	case "image":
		return admitImageTaskInput(input, protocolID, capabilityConfig)
	case "video":
		if err := admitVideoTaskInput(input, protocolID, capabilityConfig); err != nil {
			return err
		}
		if cfg, ok := input["config"].(map[string]any); ok {
			input["capabilityOptions"] = capabilityOptionsFromConfig(capability, cfg, spec.Options)
		}
		intent = ModelRequestIntentFromTaskInput(input, taskType, operation)
		if match := MatchCapability(spec, intent); !match.Matched {
			return capabilityMismatchError(match)
		}
		return nil
	case "text":
		gen, err := generationInputFromTaskMap(input)
		if err != nil {
			return err
		}
		gen.Mode = "text"
		generation.AttachCapabilityToInput(&gen, capabilityConfig)
		gen.Config.InterfaceType = protocolID
		if err := generation.ValidateTaskAgainstCapability(&gen); err != nil {
			return BadAuthRequest(err.Error())
		}
		return nil
	default:
		return nil
	}
}

func validateCustomTaskCapability(input map[string]any) error {
	mode := strings.TrimSpace(stringValue(input["mode"]))
	config, _ := input["config"].(map[string]any)
	if config == nil {
		return InvalidModelSelection("缺少模型配置")
	}
	profile, err := capabilityConfigFromTaskConfig(config)
	if err != nil || profile == nil {
		return InvalidModelSelection("本地渠道缺少有效的能力配置")
	}
	protocolID := taskConfigString(config, "interfaceType")
	switch normalizeCapability(mode) {
	case "image":
		return admitImageTaskInput(input, protocolID, profile)
	case "video":
		return admitVideoTaskInput(input, protocolID, profile)
	case "text":
		gen, err := generationInputFromTaskMap(input)
		if err != nil {
			return err
		}
		gen.Mode = "text"
		generation.AttachCapabilityToInput(&gen, profile)
		gen.Config.InterfaceType = protocolID
		if err := generation.ValidateTaskAgainstCapability(&gen); err != nil {
			return BadAuthRequest(err.Error())
		}
		return nil
	case "audio":
		gen, err := generationInputFromTaskMap(input)
		if err != nil {
			return err
		}
		gen.Mode = "audio"
		generation.AttachCapabilityToInput(&gen, profile)
		gen.Config.InterfaceType = protocolID
		if err := generation.ValidateTaskAgainstCapability(&gen); err != nil {
			return BadAuthRequest(err.Error())
		}
		return nil
	default:
		return nil
	}
}

func validateWorkflowTaskCapability(mode, protocolID string) error {
	if mode != "image" && mode != "video" && mode != "audio" {
		return BadAuthRequest("工作流协议暂不支持该生成类型")
	}
	if modelProtocol := strings.ToLower(strings.TrimSpace(protocolID)); !strings.HasSuffix(modelProtocol, "-"+mode) {
		return BadAuthRequest("工作流协议与任务类型不符")
	}
	return nil
}

func admitAudioTaskInput(input map[string]any, protocolID string, channelModel model.ChannelModel) error {
	capabilityConfig, err := resolveStoredChannelModelCapability(channelModel)
	if err != nil {
		return InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	gen, err := generationInputFromTaskMap(input)
	if err != nil {
		return err
	}
	gen.Mode = "audio"
	if capabilityConfig != nil {
		generation.AttachCapabilityToInput(&gen, capabilityConfig)
	}
	gen.Config.InterfaceType = protocolID
	if err := generation.ValidateTaskAgainstCapability(&gen); err != nil {
		return BadAuthRequest(err.Error())
	}
	return nil
}

func capabilityConfigFromTaskConfig(config map[string]any) (*generation.ModelCapabilityConfig, error) {
	raw, ok := config["capabilityConfig"]
	if !ok || raw == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	return generation.DecodeModelCapabilityConfig(encoded)
}
