package service

import (
	"fmt"
	"strconv"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
)

// CapabilitySpecFromModelCapabilityConfig 将渠道模型能力声明投影为路由用 CapabilitySpec。
func CapabilitySpecFromModelCapabilityConfig(config *generation.ModelCapabilityConfig, capability string) (CapabilitySpec, error) {
	capability = normalizeCapability(capability)
	spec := CapabilitySpec{Version: 1, Capability: capability, Inputs: map[string]InputConstraint{}, Options: map[string]OptionConstraint{}}
	if capability == "audio" {
		return spec, nil
	}
	if config == nil {
		switch capability {
		case "text":
			return spec, BadAuthRequest("渠道文本模型尚未配置能力参数")
		case "image":
			return spec, BadAuthRequest("渠道图片模型尚未配置能力参数")
		case "video":
			return spec, BadAuthRequest("渠道视频模型尚未配置能力参数")
		default:
			return spec, BadAuthRequest("渠道模型尚未配置能力参数")
		}
	}
	switch capability {
	case "text":
		if config.Text == nil {
			return spec, BadAuthRequest("渠道文本模型尚未配置能力参数")
		}
		addInputConstraint(spec.Inputs, "image", 0, config.Text.References.MaxImages)
		addInputConstraint(spec.Inputs, "video", 0, config.Text.References.MaxVideos)
	case "image":
		if config.Image == nil {
			return spec, BadAuthRequest("渠道图片模型尚未配置能力参数")
		}
		image := config.Image
		addInputConstraint(spec.Inputs, "image", 0, image.References.MaxImages)
		if image.References.MaskSupported {
			addInputConstraint(spec.Inputs, "mask", 0, 1)
		}
		if image.Size.Parameter != "none" {
			spec.Options["size"] = imageSizeOptionConstraint(image.Size)
			spec.ImageSize = capabilityImageSizeFromConfig(image.Size)
			if image.Parameters != nil && !image.Resolution.Supported {
				size := image.Size
				size.Presets = capabilityActiveImageSizePresets(image)
				spec.ImageSize = capabilityImageSizeFromConfig(size)
			}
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
			params := generationImageParametersToProtocol(image.Parameters)
			spec.Options = imageParameterConstraints(params)
			spec.ImageParameters = publicImageParameters(params)
		}
	case "video":
		if config.Video == nil {
			return spec, BadAuthRequest("渠道视频模型尚未配置能力参数")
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
		if videoDurationSupported(video) {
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
		if video.Processing != nil {
			spec.Options["fpsBand"] = anyValues([]string{"le30", "le60", "le120"})
		}
	case "workflow":
		return spec, nil
	default:
		return spec, BadAuthRequest("未知模型能力类型")
	}
	return spec, nil
}

func videoDurationSupported(value *generation.VideoCapabilityConfig) bool {
	if value == nil {
		return false
	}
	if value.DurationSupported != nil {
		return *value.DurationSupported
	}
	return len(value.Duration.Values) > 0 || value.Duration.Min > 0 || value.Duration.Max > 0 || value.Duration.Default > 0
}

func imageSizeOptionConstraint(size generation.ImageSizeConfig) OptionConstraint {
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
		if len(values) == 0 {
			for _, value := range legacyImageSizeValues() {
				seen[value] = struct{}{}
				values = append(values, value)
			}
		}
		values = append(values, "*")
	}
	return anyValues(values)
}

func capabilityImageSizeFromConfig(size generation.ImageSizeConfig) *CapabilityImageSize {
	if size.Parameter == "" || size.Parameter == "none" {
		return nil
	}
	result := &CapabilityImageSize{Parameter: size.Parameter, AllowCustom: size.AllowCustom}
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

func legacyImageSizeValues() []string {
	return []string{"1:1", "16:9", "9:16", "4:3", "3:4"}
}

func capabilityActiveImageSizePresets(image *generation.ImageCapabilityConfig) []generation.ImageSizePreset {
	if image == nil {
		return nil
	}
	if image.Parameters == nil || image.Resolution.Supported {
		return image.Size.Presets
	}
	declaresResolution := false
	for _, field := range image.Parameters {
		declaresResolution = declaresResolution || field.Name == "imageResolution"
	}
	if !declaresResolution && image.Size.Parameter == "size" {
		return image.Size.Presets
	}
	tier, ok := capabilitySingleImageSizeTier(image)
	if !ok {
		return nil
	}
	result := make([]generation.ImageSizePreset, 0, len(image.Size.Presets))
	for _, preset := range image.Size.Presets {
		if preset.Tier == tier {
			result = append(result, preset)
		}
	}
	return result
}

func capabilitySingleImageSizeTier(image *generation.ImageCapabilityConfig) (string, bool) {
	if image == nil {
		return "", false
	}
	for _, field := range image.Parameters {
		if field.Name == "imageResolution" && field.Default != nil && fmt.Sprint(field.Default) != "" && fmt.Sprint(field.Default) != "auto" {
			return fmt.Sprint(field.Default), true
		}
	}
	for _, preset := range image.Size.Presets {
		if preset.Size == image.Size.Default {
			return preset.Tier, true
		}
	}
	if len(image.Size.Presets) == 0 {
		return "", true
	}
	tier := image.Size.Presets[0].Tier
	for _, preset := range image.Size.Presets {
		if preset.Tier != tier {
			return "", false
		}
	}
	return tier, true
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

func channelModelCapabilitySpec(channelModel model.ChannelModel, registries ...*protocol.Registry) (CapabilitySpec, error) {
	_ = registries
	var config *generation.ModelCapabilityConfig
	if strings.TrimSpace(channelModel.CapabilityConfigJSON) != "" {
		decoded, err := generation.DecodeModelCapabilityConfig([]byte(channelModel.CapabilityConfigJSON))
		if err != nil {
			return CapabilitySpec{}, BadAuthRequest("渠道模型能力配置无效")
		}
		config = decoded
	}
	spec, err := CapabilitySpecFromModelCapabilityConfig(config, normalizeCapability(channelModel.Capability))
	if err != nil {
		return CapabilitySpec{}, err
	}
	return capabilitySpecWithPriceTiers(spec, channelModel), nil
}

func capabilitySpecWithPriceTiers(spec CapabilitySpec, channelModel model.ChannelModel) CapabilitySpec {
	if normalizeCapability(spec.Capability) != "video" || len(channelModel.PriceTiers) == 0 {
		return spec
	}
	tiers := make([]model.ChannelModelPriceTier, 0, len(channelModel.PriceTiers))
	for _, tier := range channelModel.PriceTiers {
		if tier.Enabled && tier.PriceConfigured {
			tiers = append(tiers, tier)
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
	for _, tier := range tiers {
		selector := skuSelectorForTier(tier)
		// SelectorJSON 是价档真相。视频分辨率可能写在 vquality，存量档也可能写在 resolution。
		resolution := videoTierResolution(selector)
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
					if matchOptionConstraint("vquality", declared, value) {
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

// videoTierResolution 从价档选择器取出视频输出分辨率。画幅比例不是分辨率，不能收进 vquality。
func videoTierResolution(selector map[string]string) string {
	raw := adminFirstNonEmpty(selector["vquality"], selector["resolution"])
	resolution := normalizeChannelModelTierResolution(raw)
	if resolution == "*" || strings.HasSuffix(resolution, "p") {
		return resolution
	}
	return "*"
}
