package application

import (
	"encoding/json"
	"fmt"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	settingsservice "mfncanvas/internal/modules/settings/service"
	"mfncanvas/internal/shared/protocol"
)

// normalizeCapabilityConfigForSave 保存前补齐文本/图片/视频能力合同默认值并对照协议元数据校验。
func (svc Service) normalizeCapabilityConfigForSave(capability, protocolID, modelName string, raw json.RawMessage) (json.RawMessage, error) {
	profile, err := channelssvc.DecodeModelCapabilityConfig(raw)
	if err != nil {
		return nil, err
	}
	if profile == nil {
		return raw, nil
	}
	capability = strings.ToLower(strings.TrimSpace(capability))
	protocolID = strings.TrimSpace(protocolID)
	modelName = strings.TrimSpace(modelName)
	if profile.Version <= 0 {
		profile.Version = 1
	}
	switch capability {
	case "text":
		if err := svc.normalizeTextCapabilityOnSave(profile, protocolID); err != nil {
			return nil, err
		}
	case "image":
		if err := svc.normalizeImageCapabilityOnSave(profile, protocolID, modelName); err != nil {
			return nil, err
		}
	case "video":
		if err := svc.normalizeVideoCapabilityOnSave(profile, protocolID, modelName); err != nil {
			return nil, err
		}
	case "audio":
	default:
		return nil, settingsservice.BadRequest("不支持的渠道模型能力：" + capability)
	}
	out, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (svc Service) normalizeTextCapabilityOnSave(profile *channelssvc.ModelCapabilityConfig, protocolID string) error {
	if profile == nil || profile.Text == nil {
		return settingsservice.BadRequest("请配置文本模型能力参数")
	}
	text := profile.Text
	if text.Streaming == nil {
		streaming := true
		text.Streaming = &streaming
	}
	if text.ContextWindowTokens == 0 {
		text.ContextWindowTokens = 128000
	}
	if text.MaxOutputTokens == 0 {
		text.MaxOutputTokens = 16384
	}
	if err := channelssvc.ValidateTextCapabilityConfig(text); err != nil {
		return settingsservice.BadRequest(err.Error())
	}
	thinking, err := channelssvc.NormalizeTextThinkingConfig(text.Thinking, svc.textThinkingWire(protocolID), text.MaxOutputTokens)
	if err != nil {
		return settingsservice.BadRequest(err.Error())
	}
	text.Thinking = thinking
	return nil
}

func (svc Service) textThinkingWire(protocolID string) string {
	registry, err := svc.protocolRegistry()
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

func (svc Service) normalizeImageCapabilityOnSave(profile *channelssvc.ModelCapabilityConfig, protocolID, modelName string) error {
	if profile == nil || profile.Image == nil {
		return settingsservice.BadRequest("请配置图片模型能力参数")
	}
	if err := svc.resolveImageCapabilityParameters(profile.Image, protocolID, modelName); err != nil {
		return err
	}
	if profile.Image.Parameters != nil {
		channelssvc.ProjectImageParameters(profile.Image)
	}
	if err := channelssvc.ValidateImageCapabilityConfig(profile.Image); err != nil {
		return settingsservice.BadRequest(err.Error())
	}
	return nil
}

func (svc Service) resolveImageCapabilityParameters(image *channelssvc.ImageCapabilityConfig, protocolID, modelName string) error {
	configured := channelssvc.GenerationImageParametersToProtocol(image.Parameters)
	registry, err := svc.protocolRegistry()
	if err != nil || registry == nil {
		if err := protocol.ValidateImageParameters(configured); err != nil {
			return settingsservice.BadRequest(err.Error())
		}
		return nil
	}
	adapter, ok := registry.Resolve(protocolID)
	if !ok {
		if err := protocol.ValidateImageParameters(configured); err != nil {
			return settingsservice.BadRequest(err.Error())
		}
		return nil
	}
	metadata := adapter.Metadata()
	definitions := append([]protocol.ImageParameter(nil), metadata.ImageParameters...)
	if len(definitions) == 0 && image.Parameters == nil {
		return nil
	}
	encoding := protocol.StandardImageSizeEncoding(metadata.Create)
	for index := range definitions {
		if definitions[index].Name == "size" && definitions[index].Encoding == "" && encoding != "" {
			definitions[index].Encoding = encoding
		}
	}
	resolved, err := protocol.ResolveImageParameters(definitions, configured, modelName)
	if err != nil {
		return settingsservice.BadRequest("图片参数配置无效：" + err.Error())
	}
	if resolved == nil {
		resolved = []protocol.ImageParameter{}
	}
	image.Parameters = channelssvc.ProtocolImageParametersToGeneration(resolved)
	return nil
}

func (svc Service) normalizeVideoCapabilityOnSave(profile *channelssvc.ModelCapabilityConfig, protocolID, modelName string) error {
	if profile == nil || profile.Video == nil {
		return settingsservice.BadRequest("请配置视频模型能力参数")
	}
	video := profile.Video
	video.ModeLimits = nil
	video.Draft = nil
	// 先整包规范化 duration/operations，再套插件画面规格校验。
	channelssvc.NormalizeVideoCapabilityContract(video)
	if err := svc.applyRegistryVideoScreenSpec(video, protocolID, modelName); err != nil {
		return err
	}
	channelssvc.NormalizeVideoCapabilityContract(video)
	if err := channelssvc.ValidateVideoCapabilityConfig(video); err != nil {
		return settingsservice.BadRequest(err.Error())
	}
	return nil
}

func (svc Service) applyRegistryVideoScreenSpec(video *channelssvc.VideoCapabilityConfig, protocolID, modelName string) error {
	registry, err := svc.protocolRegistry()
	if err != nil || registry == nil {
		return nil
	}
	adapter, ok := registry.Resolve(protocolID)
	if !ok {
		return nil
	}
	metadata := adapter.Metadata()
	if len(metadata.VideoModes) > 0 {
		raw, exists := metadata.VideoModes[modelName]
		if !exists || len(raw) == 0 {
			return settingsservice.BadRequest("当前插件版本未声明视频型号 " + modelName)
		}
		limits := make(map[string]channelssvc.VideoModeLimit, len(raw))
		for operation, limit := range raw {
			limits[operation] = channelssvc.VideoModeLimit{
				MaxImages:  limit.MaxImages,
				InputRoles: append([]string(nil), limit.InputRoles...),
				Ratios:     append([]string(nil), limit.Ratios...),
			}
		}
		video.ModeLimits = limits
		for _, operation := range video.Operations {
			if _, ok := limits[operation]; !ok {
				return settingsservice.BadRequest("当前插件版本的该型号不支持生成模式 " + operation)
			}
		}
		allowedRatios := map[string]bool{}
		rawAudioAllowed := false
		for _, mode := range limits {
			for _, ratio := range mode.Ratios {
				allowedRatios[ratio] = true
			}
			rawAudioAllowed = rawAudioAllowed || mode.InputRoles == nil || channelssvc.ContainsString(mode.InputRoles, "reference_audio")
		}
		if !rawAudioAllowed && video.References.MaxAudios > 0 {
			return settingsservice.BadRequest("当前插件版本的该型号不接受音频文件引用")
		}
		for _, ratio := range video.Ratios {
			if !allowedRatios[ratio] {
				return settingsservice.BadRequest("当前插件版本的该型号不支持画面比例 " + ratio)
			}
		}
	}
	draft, hasDraft := metadata.VideoDrafts[modelName]
	channelssvc.AssignVideoDraft(video, draft, hasDraft)
	output, ok := metadata.VideoOutputs[modelName]
	if !ok {
		return nil
	}
	if output.GenerateAudio != nil && !*output.GenerateAudio && video.GenerateAudio.Supported {
		return settingsservice.BadRequest("当前插件版本的该型号不提供生成声音开关")
	}
	for _, resolution := range video.Resolutions {
		if !channelssvc.ContainsString(output.Resolutions, resolution) {
			return settingsservice.BadRequest("当前插件版本的该型号不支持分辨率 " + resolution)
		}
	}
	seconds := video.Duration.Values
	if video.Duration.Selection == "range" {
		seconds = []int{video.Duration.Min, video.Duration.Max}
	}
	for _, value := range seconds {
		if value < output.MinSeconds || value > output.MaxSeconds {
			return settingsservice.BadRequest(fmt.Sprintf("当前插件版本的该型号支持 %d–%d 秒", output.MinSeconds, output.MaxSeconds))
		}
	}
	return nil
}

// attachProtocolImageParameters 把协议声明的图片参数附加到默认能力合同。
func (svc Service) attachProtocolImageParameters(profile *channelssvc.ModelCapabilityConfig, protocolID, modelKey string) {
	if profile == nil || profile.Image == nil {
		return
	}
	registry, err := svc.protocolRegistry()
	if err != nil || registry == nil {
		return
	}
	adapter, ok := registry.Resolve(strings.TrimSpace(protocolID))
	if !ok {
		return
	}
	params := adapter.Metadata().ImageParameters
	if len(params) == 0 {
		return
	}
	out := make([]channelssvc.ImageProtocolParameter, 0, len(params))
	for _, param := range params {
		if !param.IsEnabled() || !param.AppliesTo(modelKey) {
			continue
		}
		out = append(out, channelssvc.ImageProtocolParameter{
			Name: param.Name, Label: param.Label, Type: param.Type, Description: param.Description,
			Values: param.Values, Min: param.Min, Max: param.Max, Step: param.Step, MaxLength: param.MaxLength,
			Default: param.Default, Required: param.Required, Pricing: param.Pricing, Binding: param.Binding,
			Encoding: param.Encoding, Models: param.Models, Enabled: param.Enabled,
		})
	}
	if len(out) > 0 {
		profile.Image.Parameters = out
	}
}

// ResolveChannelModelProtocol 接受注册表 provider id，以及 RunningHub / ComfyUI 工作流协议。
func (svc Service) ResolveChannelModelProtocol(stored, capability string) (string, error) {
	stored = strings.TrimSpace(stored)
	if stored == "" {
		return "", nil
	}
	if channelsdto.IsWorkflowProviderProtocol(stored) {
		want := strings.ToLower(strings.TrimSpace(capability))
		if channelsdto.WorkflowProviderProtocolCapability(stored) != want {
			return "", settingsservice.BadRequest("工作流协议与模型能力不匹配")
		}
		return stored, nil
	}
	registry, err := svc.protocolRegistry()
	if err != nil {
		return "", err
	}
	if _, ok := registry.Resolve(stored); !ok {
		return "", settingsservice.BadRequest("请求协议 " + stored + " 未安装或插件未启用")
	}
	if err := validateGenerationInterface(registry, capability, stored); err != nil {
		return "", settingsservice.BadRequest(err.Error())
	}
	return stored, nil
}

// CanonicalizeChannelModelProtocolForSave 保存前确认协议已安装且匹配能力。
func (svc Service) CanonicalizeChannelModelProtocolForSave(protocolID, capability string) (string, error) {
	protocolID = strings.TrimSpace(protocolID)
	if protocolID == "" {
		return "", settingsservice.BadRequest("请选择调用协议")
	}
	return svc.ResolveChannelModelProtocol(protocolID, capability)
}
