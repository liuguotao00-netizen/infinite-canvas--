package service

import (
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/repository"
)

// ValidateTaskCapability 影策硬切：创建任务唯一能力合同入口。
// 调用方须先完成选模（resolveTaskModelSelection）；本函数只校验能力/参数是否可承接，并拒绝非法意图。
func ValidateTaskCapability(input map[string]any) error {
	if input == nil {
		return BadAuthRequest("任务输入不能为空")
	}
	config, _ := input["config"].(map[string]any)
	if config == nil {
		return InvalidModelSelection("缺少模型配置")
	}
	channelID := taskConfigString(config, "channelId")
	modelKey := strings.TrimPrefix(firstNonEmpty(taskConfigString(config, "model"), taskConfigString(config, "channelModelKey")), "models/")
	if channelID == "" || modelKey == "" {
		return InvalidModelSelection("必须指定系统渠道和模型")
	}
	if strings.EqualFold(channelID, "custom") {
		return nil
	}
	channelModel, found, err := repository.GetChannelModel(channelID, modelKey)
	if err != nil {
		return err
	}
	if !found || !channelModel.Enabled {
		return InvalidModelSelection("指定的模型不存在")
	}
	capability := normalizeCapability(channelModel.Capability)
	if capability == "audio" {
		return nil
	}
	if IsWorkflowProviderProtocol(channelModel.Protocol) {
		return nil
	}
	identity := adminFirstNonEmpty(channelModel.ProviderModelKey, channelModel.ModelKey)
	capabilityConfig, err := generation.ResolveModelCapabilityConfigForProtocol(channelModel.Protocol, channelModel.Capability, channelModelCapabilityJSON(channelModel), identity)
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
	if match := MatchCapability(spec, intent); !match.Matched {
		return modelCapabilityMismatchError(match)
	}
	if capability == "text" {
		return validateTextTaskReferences(input, capabilityConfig)
	}
	return nil
}

func validateTextTaskReferences(input map[string]any, profile *generation.ModelCapabilityConfig) error {
	refs := countTaskMediaReferences(input)
	maxImages, maxVideos := 0, 0
	if profile != nil && profile.Text != nil {
		maxImages = profile.Text.References.MaxImages
		maxVideos = profile.Text.References.MaxVideos
	}
	if refs.images > maxImages {
		return ModelCapabilityNotSupported("所选文本模型不支持当前图片参考数量")
	}
	if refs.videos > maxVideos {
		return ModelCapabilityNotSupported("所选文本模型不支持当前视频参考数量")
	}
	return nil
}

type taskMediaRefCounts struct{ images, videos, audio int }

func countTaskMediaReferences(input map[string]any) taskMediaRefCounts {
	var counts taskMediaRefCounts
	if input == nil {
		return counts
	}
	for _, key := range []string{"images", "image", "referenceImages", "files"} {
		switch typed := input[key].(type) {
		case []any:
			counts.images += len(typed)
		case []string:
			counts.images += len(typed)
		case string:
			if strings.TrimSpace(typed) != "" {
				counts.images++
			}
		}
	}
	for _, key := range []string{"videos", "video", "referenceVideos"} {
		switch typed := input[key].(type) {
		case []any:
			counts.videos += len(typed)
		case []string:
			counts.videos += len(typed)
		case string:
			if strings.TrimSpace(typed) != "" {
				counts.videos++
			}
		}
	}
	return counts
}
