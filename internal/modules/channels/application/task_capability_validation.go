package application

import (
	"fmt"
	"strings"

	"gorm.io/gorm"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelsrepository "mfncanvas/internal/modules/channels/repository"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
)

func taskConfigStringValue(config map[string]any, key string) string {
	if config == nil {
		return ""
	}
	raw, ok := config[key]
	if !ok || raw == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(raw))
}

func taskInputHasChannelCredentialsForValidation(input map[string]any) bool {
	if input == nil {
		return false
	}
	config, _ := input["config"].(map[string]any)
	if config == nil {
		return false
	}
	for _, key := range []string{"baseUrl", "apiKey", "secretKey", "headers"} {
		if taskConfigStringValue(config, key) != "" {
			return true
		}
	}
	return false
}

// ValidateTaskCapability 是创建任务与切线的统一能力准入入口（严格执行态，视频处理 user_select 必传具体 fps）。
func (svc Service) ValidateTaskCapability(store *gorm.DB, input map[string]any) error {
	return svc.validateTaskCapability(store, input, channelssvc.VideoProcessingAdmissionExecute, false)
}

// ValidateTaskCapabilityWithOptions 允许调用方显式透传服务端参考图压缩开关，使可压缩图片按 32 MiB 源图准入上限进入派发水合压缩。
func (svc Service) ValidateTaskCapabilityWithOptions(store *gorm.DB, input map[string]any, compressEnabled bool) error {
	return svc.validateTaskCapability(store, input, channelssvc.VideoProcessingAdmissionExecute, compressEnabled)
}

func (svc Service) validateTaskCapability(store *gorm.DB, input map[string]any, processingMode channelssvc.VideoProcessingAdmissionMode, compressEnabled bool) error {
	if input == nil {
		return kernel.BadRequest("任务输入不能为空")
	}
	config, _ := input["config"].(map[string]any)
	if config == nil {
		return channelssvc.InvalidModelSelection("缺少模型配置")
	}
	channelID := taskConfigStringValue(config, "channelId")
	modelKey := strings.TrimPrefix(taskConfigStringValue(config, "model"), "models/")
	if channelID == "" || modelKey == "" {
		return channelssvc.InvalidModelSelection("必须指定系统渠道和模型")
	}
	if channelID == "custom" || taskInputHasChannelCredentialsForValidation(input) {
		return kernel.BadRequest("请选择系统渠道")
	}
	channelModel, found, err := channelsrepository.NewStore(store).GetChannelModel(channelID, modelKey)
	if err != nil {
		return err
	}
	if !found || !channelModel.Enabled {
		return channelssvc.InvalidModelSelection("指定的模型不存在")
	}
	capability := channelssvc.NormalizeCapability(channelModel.Capability)
	mode := channelssvc.NormalizeCapability(fmt.Sprint(input["mode"]))
	if mode == "<nil>" {
		mode = ""
	}
	if mode != "" && capability != "" && mode != capability {
		return channelssvc.ModelCapabilityNotSupported("所选模型与任务能力不匹配")
	}
	if channelsdto.IsWorkflowProviderProtocol(channelModel.Protocol) {
		return channelssvc.ValidateWorkflowTaskCapability(mode, channelModel.Protocol)
	}
	if capability == "audio" {
		return svc.admitAudioTaskInput(input, channelModel.Protocol, channelModel)
	}
	capabilityConfig, err := svc.resolveStoredChannelModelCapability(channelModel)
	if err != nil {
		return channelssvc.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	spec, specErr := channelssvc.CapabilitySpecFromModelCapabilityConfig(capabilityConfig, channelModel.Capability)
	if specErr != nil {
		return channelssvc.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	taskType := ""
	if modeValue, _ := input["mode"].(string); strings.TrimSpace(modeValue) != "" {
		taskType = "canvas_" + strings.TrimSpace(modeValue)
	}
	operation, _ := input["operation"].(string)
	intent := channelssvc.ModelRequestIntentFromTaskInput(input, taskType, operation)
	if channelssvc.NormalizeCapability(intent.Capability) == "image" {
		intent = channelssvc.NormalizeImageSizeIntent(spec, intent)
	}
	if channelssvc.NormalizeCapability(intent.Capability) != "" && channelssvc.NormalizeCapability(intent.Capability) != capability {
		return channelssvc.ModelCapabilityNotSupported("所选模型与任务能力不匹配")
	}
	protocolID := strings.TrimSpace(channelModel.Protocol)
	if capability != "video" {
		if match := MatchCapability(spec, intent); !match.Matched {
			return channelssvc.CapabilityMismatchError(match)
		}
	}
	valOpts := channelssvc.CapabilityValidationOptions{ImageCompressEnabled: compressEnabled}
	switch capability {
	case "image":
		return channelssvc.AdmitImageTaskInputWithOptions(input, protocolID, capabilityConfig, valOpts)
	case "video":
		if cfg, ok := input["config"].(map[string]any); ok {
			if strings.TrimSpace(taskConfigStringValue(cfg, "interfaceType")) == "" && protocolID != "" {
				cfg["interfaceType"] = protocolID
			}
			if err := channelssvc.ApplyVideoProcessingAdmission(input, cfg, capabilityConfig, processingMode); err != nil {
				return err
			}
		}
		if err := channelssvc.AdmitVideoTaskInputWithOptions(input, protocolID, capabilityConfig, valOpts); err != nil {
			return err
		}
		if cfg, ok := input["config"].(map[string]any); ok {
			input["capabilityOptions"] = channelssvc.CapabilityOptionsFromConfig(capability, cfg, spec.Options)
		}
		intent = channelssvc.ModelRequestIntentFromTaskInput(input, taskType, operation)
		if match := MatchCapability(spec, intent); !match.Matched {
			return channelssvc.CapabilityMismatchError(match)
		}
		return nil
	case "text":
		gen, err := channelssvc.GenerationInputFromTaskMap(input)
		if err != nil {
			return err
		}
		gen.Mode = "text"
		channelssvc.AttachCapabilityToInput(&gen, capabilityConfig)
		gen.Config.InterfaceType = protocolID
		if err := channelssvc.ValidateTaskAgainstCapabilityWithOptions(&gen, valOpts); err != nil {
			return kernel.BadRequest(err.Error())
		}
		return nil
	default:
		return nil
	}
}

func (svc Service) admitAudioTaskInput(input map[string]any, protocolID string, channelModel channelsdto.ChannelModel) error {
	capabilityConfig, err := svc.resolveStoredChannelModelCapability(channelModel)
	if err != nil {
		return channelssvc.InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	gen, err := channelssvc.GenerationInputFromTaskMap(input)
	if err != nil {
		return err
	}
	gen.Mode = "audio"
	if capabilityConfig != nil {
		channelssvc.AttachCapabilityToInput(&gen, capabilityConfig)
	}
	gen.Config.InterfaceType = protocolID
	if err := channelssvc.ValidateTaskAgainstCapability(&gen); err != nil {
		return kernel.BadRequest(err.Error())
	}
	return nil
}
