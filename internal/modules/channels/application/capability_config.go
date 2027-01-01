package application

import (
	"encoding/json"
	"fmt"
	"strings"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	channelssvc "mfncanvas/internal/modules/channels/service"
	"mfncanvas/internal/platform/kernel"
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
		return nil, kernel.BadRequest("不支持的渠道模型能力：" + capability)
	}
	out, err := json.Marshal(profile)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (svc Service) normalizeTextCapabilityOnSave(profile *channelssvc.ModelCapabilityConfig, protocolID string) error {
	if profile == nil || profile.Text == nil {
		return kernel.BadRequest("请配置文本模型能力参数")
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
		return kernel.BadRequest(err.Error())
	}
	thinking, err := channelssvc.NormalizeTextThinkingConfig(text.Thinking, svc.textThinkingWire(protocolID), text.MaxOutputTokens)
	if err != nil {
		return kernel.BadRequest(err.Error())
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
		return kernel.BadRequest("请配置图片模型能力参数")
	}
	if err := svc.resolveImageCapabilityParameters(profile.Image, protocolID, modelName); err != nil {
		return err
	}
	if profile.Image.Parameters != nil {
		channelssvc.ProjectImageParameters(profile.Image)
	}
	if err := channelssvc.ValidateImageCapabilityConfig(profile.Image); err != nil {
		return kernel.BadRequest(err.Error())
	}
	return nil
}

func (svc Service) resolveImageCapabilityParameters(image *channelssvc.ImageCapabilityConfig, protocolID, modelName string) error {
	configured := channelssvc.GenerationImageParametersToProtocol(image.Parameters)
	registry, err := svc.protocolRegistry()
	if err != nil || registry == nil {
		if err := protocol.ValidateImageParameters(configured); err != nil {
			return kernel.BadRequest(err.Error())
		}
		return nil
	}
	adapter, ok := registry.Resolve(protocolID)
	if !ok {
		if err := protocol.ValidateImageParameters(configured); err != nil {
			return kernel.BadRequest(err.Error())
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
		return kernel.BadRequest("图片参数配置无效：" + err.Error())
	}
	if resolved == nil {
		resolved = []protocol.ImageParameter{}
	}
	image.Parameters = channelssvc.ProtocolImageParametersToGeneration(resolved)
	return nil
}

func (svc Service) normalizeVideoCapabilityOnSave(profile *channelssvc.ModelCapabilityConfig, protocolID, modelName string) error {
	if profile == nil || profile.Video == nil {
		return kernel.BadRequest("请配置视频模型能力参数")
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
		return kernel.BadRequest(err.Error())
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
			return kernel.BadRequest("当前插件版本未声明视频型号 " + modelName)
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
				return kernel.BadRequest("当前插件版本的该型号不支持生成模式 " + operation)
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
			return kernel.BadRequest("当前插件版本的该型号不接受音频文件引用")
		}
		for _, ratio := range video.Ratios {
			if !allowedRatios[ratio] {
				return kernel.BadRequest("当前插件版本的该型号不支持画面比例 " + ratio)
			}
		}
	}
	if metadata.DisallowsAudioWithoutVisual {
		video.References.DisallowsAudioWithoutVisual = true
	}
	draft, hasDraft := metadata.VideoDrafts[modelName]
	channelssvc.AssignVideoDraft(video, draft, hasDraft)
	output, ok := metadata.VideoOutputs[modelName]
	if !ok {
		return nil
	}
	if output.GenerateAudio != nil && !*output.GenerateAudio && video.GenerateAudio.Supported {
		return kernel.BadRequest("当前插件版本的该型号不提供生成声音开关")
	}
	for _, resolution := range video.Resolutions {
		if !channelssvc.ContainsString(output.Resolutions, resolution) {
			return kernel.BadRequest("当前插件版本的该型号不支持分辨率 " + resolution)
		}
	}
	seconds := video.Duration.Values
	if video.Duration.Selection == "range" {
		seconds = []int{video.Duration.Min, video.Duration.Max}
	}
	for _, value := range seconds {
		if value < output.MinSeconds || value > output.MaxSeconds {
			return kernel.BadRequest(fmt.Sprintf("当前插件版本的该型号支持 %d–%d 秒", output.MinSeconds, output.MaxSeconds))
		}
	}
	return nil
}

// attachProtocolImageParameters 把协议声明的图片参数附加到默认能力合同，
// 并为像素型尺寸参数注入与已启用分辨率档位匹配的默认像素矩阵，保证管理端开箱即用。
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
	metadata := adapter.Metadata()
	params := metadata.ImageParameters
	if len(params) == 0 {
		return
	}
	standardEncoding := protocol.StandardImageSizeEncoding(metadata.Create)
	allowedTiers := map[string]bool{}
	defaultTier := ""
	for _, param := range params {
		if param.Name != "imageResolution" || !param.IsEnabled() || !param.AppliesTo(modelKey) {
			continue
		}
		for _, v := range param.Values {
			tier := strings.ToLower(strings.TrimSpace(fmt.Sprint(v)))
			if tier != "" && tier != "auto" {
				allowedTiers[tier] = true
			}
		}
		if param.Default != nil {
			defaultTier = strings.ToLower(strings.TrimSpace(fmt.Sprint(param.Default)))
		}
	}

	out := make([]channelssvc.ImageProtocolParameter, 0, len(params))
	for _, param := range params {
		if !param.IsEnabled() || !param.AppliesTo(modelKey) {
			continue
		}
		if param.Name == "size" && param.Encoding == "" && standardEncoding != "" {
			param.Encoding = standardEncoding
		}
		item := channelssvc.ImageProtocolParameter{
			Name: param.Name, Label: param.Label, Type: param.Type, Description: param.Description,
			Values: param.Values, Min: param.Min, Max: param.Max, Step: param.Step, MaxLength: param.MaxLength,
			Default: param.Default, Required: param.Required, Pricing: param.Pricing, Binding: param.Binding,
			Encoding: param.Encoding, Models: param.Models, Enabled: param.Enabled,
		}
		if param.Name == "size" && param.Encoding == "pixels" {
			presets := profile.Image.Size.Presets
			if len(presets) == 0 {
				presets = channelssvc.OpenAIImageDefaultSizePresets()
			}
			filteredPresets := make([]channelssvc.ImageSizePreset, 0, len(presets))
			values := make([]any, 0, len(presets))
			seen := map[string]bool{}
			initialDefault := ""
			for _, preset := range presets {
				tier := strings.ToLower(strings.TrimSpace(preset.Tier))
				if len(allowedTiers) > 0 && !allowedTiers[tier] {
					continue
				}
				if !param.Accepts(preset.Size) {
					continue
				}
				filteredPresets = append(filteredPresets, preset)
				if !seen[preset.Size] {
					seen[preset.Size] = true
					values = append(values, preset.Size)
				}
				if initialDefault == "" && (defaultTier == "" || tier == defaultTier) && preset.Ratio == "1:1" {
					initialDefault = preset.Size
				}
			}
			if len(filteredPresets) > 0 {
				profile.Image.Size.Presets = filteredPresets
				item.Values = values
				if initialDefault == "" {
					initialDefault = fmt.Sprint(values[0])
				}
				if item.Default == nil || !containsAnyString(values, fmt.Sprint(item.Default)) {
					item.Default = initialDefault
				}
			}
		}
		out = append(out, item)
	}
	if len(out) > 0 {
		profile.Image.Parameters = out
	}
}

func containsAnyString(items []any, target string) bool {
	for _, item := range items {
		if strings.EqualFold(strings.TrimSpace(fmt.Sprint(item)), strings.TrimSpace(target)) {
			return true
		}
	}
	return false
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
			return "", kernel.BadRequest("工作流协议与模型能力不匹配")
		}
		return stored, nil
	}
	registry, err := svc.protocolRegistry()
	if err != nil {
		return "", err
	}
	if _, ok := registry.Resolve(stored); !ok {
		return "", kernel.BadRequest("请求协议 " + stored + " 未安装或插件未启用")
	}
	if err := validateGenerationInterface(registry, capability, stored); err != nil {
		return "", kernel.BadRequest(err.Error())
	}
	return stored, nil
}

// CanonicalizeChannelModelProtocolForSave 保存前确认协议已安装且匹配能力。
func (svc Service) CanonicalizeChannelModelProtocolForSave(protocolID, capability string) (string, error) {
	protocolID = strings.TrimSpace(protocolID)
	if protocolID == "" {
		return "", kernel.BadRequest("请选择调用协议")
	}
	return svc.ResolveChannelModelProtocol(protocolID, capability)
}
