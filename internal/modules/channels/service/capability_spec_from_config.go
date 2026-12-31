package service

import (
	"mfncanvas/internal/platform/kernel"

	channelsdto "mfncanvas/internal/modules/channels/dto"
	settingsdto "mfncanvas/internal/modules/settings/dto"

	"mfncanvas/internal/shared/protocol"
	"strconv"
	"strings"
)

// CapabilitySpecFromModelCapabilityConfig 将渠道模型能力声明投影为路由用 CapabilitySpec。
func CapabilitySpecFromModelCapabilityConfig(config *ModelCapabilityConfig, capability string) (CapabilitySpec, error) {
	capability = NormalizeCapability(capability)
	spec := CapabilitySpec{Version: 1, Capability: capability, Inputs: map[string]InputConstraint{}, Options: map[string]OptionConstraint{}}
	if capability == "audio" {
		return spec, nil
	}
	if config == nil {
		switch capability {
		case "text":
			return spec, kernel.BadRequest("渠道文本模型尚未配置能力参数")
		case "image":
			return spec, kernel.BadRequest("渠道图片模型尚未配置能力参数")
		case "video":
			return spec, kernel.BadRequest("渠道视频模型尚未配置能力参数")
		default:
			return spec, kernel.BadRequest("渠道模型尚未配置能力参数")
		}
	}
	switch capability {
	case "text":
		if config.Text == nil {
			return spec, kernel.BadRequest("渠道文本模型尚未配置能力参数")
		}
		addInputConstraint(spec.Inputs, "image", 0, config.Text.References.MaxImages)
		addInputConstraint(spec.Inputs, "video", 0, config.Text.References.MaxVideos)
		if config.Text.Thinking != nil && !strings.EqualFold(strings.TrimSpace(config.Text.Thinking.Mode), ThinkingModeNone) && len(config.Text.Thinking.Levels) > 0 {
			spec.Options["thinkingLevel"] = anyValues(config.Text.Thinking.Levels)
		}
	case "image":
		if config.Image == nil {
			if config.Workflow != nil {
				applyWorkflowFieldInputConstraints(spec.Inputs, config.Workflow.Fields)
				return spec, nil
			}
			return spec, kernel.BadRequest("渠道图片模型尚未配置能力参数")
		}
		image := config.Image
		addInputConstraint(spec.Inputs, "image", 0, image.References.MaxImages)
		if image.References.MaskSupported {
			addInputConstraint(spec.Inputs, "mask", 0, 1)
		}
		if image.Size.Parameter != "none" {
			spec.Options["size"] = imageSizeOptionConstraint(image.Size)
			size := image.Size
			if image.Parameters != nil && !image.Resolution.Supported {
				size.Presets = activeImageSizePresets(image)
				if strings.TrimSpace(size.DefaultTier) == "" {
					if tier, ok := singleImageSizeTier(image); ok && tier != "" {
						size.DefaultTier = tier
					}
				}
			}
			spec.ImageSize = capabilityImageSizeFromConfig(size)
		}
		if image.Resolution.Supported {
			spec.Options["imageResolution"] = anyValues(image.Resolution.Values)
		}
		if image.Quality.Supported {
			spec.Options["quality"] = anyValues(image.Quality.Values)
		}
		if image.TransparentBackground.Supported {
			spec.Options["transparentBackground"] = boolValues(true)
		} else {
			spec.Options["transparentBackground"] = boolValues(false)
		}
		maxOutputs := image.MaxOutputs
		if maxOutputs <= 0 {
			maxOutputs = 1
		}
		spec.Options["count"] = numericRange(1, float64(maxOutputs), 1)
		if image.Parameters != nil {
			params := GenerationImageParametersToProtocol(image.Parameters)
			spec.Options = imageParameterConstraints(params)
			spec.ImageParameters = publicImageParameters(params)
		}
	case "video":
		if config.Video == nil {
			if config.Workflow != nil {
				applyWorkflowFieldInputConstraints(spec.Inputs, config.Workflow.Fields)
				return spec, nil
			}
			return spec, kernel.BadRequest("渠道视频模型尚未配置能力参数")
		}
		video := config.Video
		spec.Operations = append([]string(nil), video.Operations...)
		addInputConstraint(spec.Inputs, "image", video.References.MinImages, video.References.MaxImages)
		addInputConstraint(spec.Inputs, "video", 0, video.References.MaxVideos)
		addInputConstraint(spec.Inputs, "audio", 0, video.References.MaxAudios)
		if len(video.Ratios) > 0 {
			spec.Options["size"] = anyValues(video.Ratios)
		}
		if len(video.Resolutions) > 0 {
			spec.Options["vquality"] = anyValues(video.Resolutions)
		}
		if VideoDurationSupported(video) {
			if video.Duration.Selection == "enum" || len(video.Duration.Values) > 0 {
				values := make([]any, 0, len(video.Duration.Values))
				for _, value := range video.Duration.Values {
					values = append(values, value)
				}
				if len(values) > 0 {
					spec.Options["videoSeconds"] = OptionConstraint{Values: values}
				}
			} else if video.Duration.Min > 0 || video.Duration.Max > 0 {
				step := float64(video.Duration.Step)
				if step <= 0 {
					step = 1
				}
				spec.Options["videoSeconds"] = numericRange(float64(video.Duration.Min), float64(video.Duration.Max), step)
			}
		}
		if video.GenerateAudio.Supported {
			spec.Options["videoGenerateAudio"] = boolValues(true)
		} else {
			spec.Options["videoGenerateAudio"] = boolValues(false)
		}
		if video.Watermark.Supported {
			spec.Options["videoWatermark"] = boolValues(true)
		} else {
			spec.Options["videoWatermark"] = boolValues(false)
		}
		if video.PromptExtend.Supported {
			spec.Options["videoPromptExtend"] = boolValues(true)
		} else {
			spec.Options["videoPromptExtend"] = boolValues(false)
		}
		if video.CameraFixed.Supported {
			spec.Options["videoCameraFixed"] = boolValues(true)
		} else {
			spec.Options["videoCameraFixed"] = boolValues(false)
		}
		if video.ReturnLastFrame.Supported {
			spec.Options["videoReturnLastFrame"] = boolValues(true)
		} else {
			spec.Options["videoReturnLastFrame"] = boolValues(false)
		}
		if video.OutputFormat != nil && video.OutputFormat.Supported && len(video.OutputFormat.Values) > 0 {
			spec.Options["videoOutputFormat"] = anyValues(video.OutputFormat.Values)
		}
		if video.Processing != nil {
			spec.Options["fpsBand"] = anyValues([]string{"le30", "le60", "le120"})
		}
	case "workflow":
		if config.Workflow != nil {
			applyWorkflowFieldInputConstraints(spec.Inputs, config.Workflow.Fields)
		}
		return spec, nil
	default:
		return spec, kernel.BadRequest("未知模型能力类型")
	}
	return spec, nil
}

// applyWorkflowFieldInputConstraints 从工作流启用字段的参考素材槽位推导基础输入上限，
// 使绑定工作流协议的 image/video 渠道模型能无阻进入逻辑模型路由与能力投影。
func applyWorkflowFieldInputConstraints(inputs map[string]InputConstraint, fields []settingsdto.WorkflowFieldMapping) {
	var imageCount, videoCount, audioCount, maskCount int
	for _, field := range fields {
		if field.Enabled != nil && !*field.Enabled {
			continue
		}
		switch strings.TrimSpace(field.Source) {
		case "referenceImage":
			imageCount++
		case "referenceVideo":
			videoCount++
		case "referenceAudio":
			audioCount++
		case "mask":
			maskCount++
		}
	}
	addInputConstraint(inputs, "image", 0, imageCount)
	addInputConstraint(inputs, "video", 0, videoCount)
	addInputConstraint(inputs, "audio", 0, audioCount)
	if maskCount > 0 {
		addInputConstraint(inputs, "mask", 0, 1)
	}
}

func imageSizeOptionConstraint(size ImageSizeConfig) OptionConstraint {
	values := make([]string, 0, len(size.Values)+1)
	seen := make(map[string]struct{}, len(size.Values)+1)
	for _, value := range size.Values {
		value = strings.TrimSpace(value)
		if value == "" || value == "*" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	if size.AllowCustom {
		values = append(values, "*")
	}
	return anyValues(values)
}

func capabilityImageSizeFromConfig(size ImageSizeConfig) *CapabilityImageSize {
	if size.Parameter == "" || size.Parameter == "none" {
		return nil
	}
	result := &CapabilityImageSize{
		Parameter:   size.Parameter,
		AllowCustom: size.AllowCustom,
		DefaultTier: strings.ToLower(strings.TrimSpace(size.DefaultTier)),
	}
	for _, preset := range size.Presets {
		tier := strings.ToLower(strings.TrimSpace(preset.Tier))
		ratio := strings.TrimSpace(preset.Ratio)
		value := strings.TrimSpace(preset.Size)
		if ratio == "" || value == "" {
			continue
		}
		result.Presets = append(result.Presets, CapabilityImageSizePreset{
			Size: value, Tier: tier, Ratio: ratio, Width: preset.Width, Height: preset.Height,
		})
	}
	return result
}

func addInputConstraint(inputs map[string]InputConstraint, name string, min int, max int) {
	if min <= 0 && max <= 0 {
		return
	}
	inputs[name] = InputConstraint{Min: min, Max: max}
}

func publicImageParameters(parameters []protocol.ImageParameter) []protocol.ImageParameter {
	result := make([]protocol.ImageParameter, 0, len(parameters))
	for _, p := range parameters {
		p.Binding, p.Models = "", nil
		p.Encoding = ""
		result = append(result, p)
	}
	return result
}

func imageParameterConstraints(parameters []protocol.ImageParameter) map[string]OptionConstraint {
	result := map[string]OptionConstraint{}
	for _, p := range parameters {
		if !p.IsEnabled() {
			continue
		}
		constraint := OptionConstraint{Values: p.Values, Min: p.Min, Max: p.Max, Step: p.Step}
		if len(p.Values) > 0 {
			constraint.Min, constraint.Max, constraint.Step = nil, nil, nil
		}
		if len(p.Values) == 0 && p.Type == "boolean" {
			constraint.Values = []any{false, true}
		}
		if len(p.Values) == 0 && p.Type == "string" {
			constraint.Values = []any{"*"}
		}
		if len(p.Values) == 0 && (p.Type == "number" || p.Type == "integer") && (p.Min == nil || p.Max == nil) {
			constraint = OptionConstraint{Values: []any{"*"}}
		}
		result[p.Name] = constraint
	}
	return result
}

// ChannelModelCapabilitySpecForPolicy 按逻辑模型价格策略生成渠道模型能力规格：
// unified 策略纳入纯成本档，channel 策略纳入有效销售档，未指定策略时兼容两者。
func ChannelModelCapabilitySpecForPolicy(channelModel channelsdto.ChannelModel, pricePolicy string) (CapabilitySpec, error) {
	var config *ModelCapabilityConfig
	if strings.TrimSpace(channelModel.CapabilityConfigJSON) != "" {
		decoded, err := DecodeModelCapabilityConfig([]byte(channelModel.CapabilityConfigJSON))
		if err != nil {
			return CapabilitySpec{}, kernel.BadRequest("渠道模型能力配置无效").WithPublicMessage("当前模型暂不可用，请联系管理员处理")
		}
		config = decoded
	}
	spec, err := CapabilitySpecFromModelCapabilityConfig(config, NormalizeCapability(channelModel.Capability))
	if err != nil {
		return CapabilitySpec{}, err
	}
	return CapabilitySpecWithPriceTiers(spec, channelModel, pricePolicy), nil
}

func CapabilitySpecWithPriceTiers(spec CapabilitySpec, channelModel channelsdto.ChannelModel, pricePolicies ...string) CapabilitySpec {
	if NormalizeCapability(spec.Capability) != "video" || len(channelModel.PriceTiers) == 0 {
		return spec
	}
	policy := ""
	if len(pricePolicies) > 0 {
		policy = strings.ToLower(strings.TrimSpace(pricePolicies[0]))
	}
	tiers := make([]channelsdto.ChannelModelPriceTier, 0, len(channelModel.PriceTiers))
	for _, tier := range channelModel.PriceTiers {
		if !tier.Enabled {
			continue
		}
		switch policy {
		case "unified":
			if CostPricingReady(channelModel.Capability, tier.BillingMode, tier.CostPricing) {
				tiers = append(tiers, tier)
			}
		case "channel":
			if tier.PriceConfigured {
				tiers = append(tiers, tier)
			}
		default:
			if tier.PriceConfigured || CostPricingReady(channelModel.Capability, tier.BillingMode, tier.CostPricing) {
				tiers = append(tiers, tier)
			}
		}
	}
	if len(tiers) == 0 {
		return spec
	}
	result := spec
	result.Options = make(map[string]OptionConstraint, len(spec.Options))
	for name, option := range spec.Options {
		result.Options[name] = option
	}
	hasResolutionWildcard, hasDurationWildcard := false, false
	resolutions := make([]any, 0, len(tiers))
	durations := make([]any, 0, len(tiers))
	seenResolutions := make(map[string]bool, len(tiers))
	seenDurations := make(map[int]bool, len(tiers))
	declaredVQuality := spec.Options["vquality"]
	for _, tier := range tiers {
		selector := skuSelectorForTier(&tier)
		resolution := videoTierResolution(selector, declaredVQuality)
		if resolution == "*" {
			hasResolutionWildcard = true
		} else if !seenResolutions[resolution] {
			seenResolutions[resolution] = true
			resolutions = append(resolutions, resolution)
		}
		seconds := 0
		if raw := strings.TrimSpace(selector["videoSeconds"]); raw != "" && raw != "*" {
			if n, err := strconv.Atoi(raw); err == nil {
				seconds = n
			}
		}
		if seconds <= 0 {
			hasDurationWildcard = true
		} else if !seenDurations[seconds] {
			seenDurations[seconds] = true
			durations = append(durations, seconds)
		}
	}
	if !hasResolutionWildcard && len(resolutions) > 0 {
		if channelModel.Protocol == "autodl-comfyui" {
			if declared, ok := spec.Options["vquality"]; ok {
				allowed := make([]any, 0, len(resolutions))
				for _, value := range resolutions {
					if MatchOptionConstraint("vquality", declared, value) {
						allowed = append(allowed, value)
					}
				}
				resolutions = allowed
			}
		}
		if len(resolutions) > 0 {
			result.Options["vquality"] = OptionConstraint{Values: resolutions}
		}
	}
	if !hasDurationWildcard && len(durations) > 0 {
		result.Options["videoSeconds"] = OptionConstraint{Values: durations}
	}
	return result
}

// videoTierResolution 从价档选择器取出视频输出分辨率（支持 <digits>p / <digits>k 及已声明特殊分辨率）。
// 画幅比例不是分辨率，不能收进 vquality。
func videoTierResolution(selector map[string]string, declared OptionConstraint) string {
	resolution := normalizeChannelModelTierResolution(selector["vquality"])
	if resolution == "*" {
		return "*"
	}
	if isVideoResolutionToken(resolution) {
		return resolution
	}
	if !strings.Contains(resolution, ":") && len(declared.Values) > 0 && MatchOptionConstraint("vquality", declared, resolution) {
		return resolution
	}
	return "*"
}
