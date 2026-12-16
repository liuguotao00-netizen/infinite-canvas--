package service

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/protocol"
	"mfncanvas/internal/repository"
)

// resolveSystemChannelModelSelection 选择系统渠道、价档，并写入协议绑定与能力默认值。
// 图片/视频尺寸准入只在 ValidateTaskCapability 发生一次。
func resolveSystemChannelModelSelection(actor model.AuthUser, input map[string]any, taskType string, operation string) (map[string]any, error) {
	if input == nil {
		input = map[string]any{}
	}
	config, ok := input["config"].(map[string]any)
	if !ok {
		return input, InvalidModelSelection("缺少模型配置")
	}
	channelID := taskConfigString(config, "channelId")
	modelKey := strings.TrimPrefix(taskConfigString(config, "model"), "models/")
	if channelID == "" || modelKey == "" {
		return input, InvalidModelSelection("必须指定系统渠道和模型")
	}
	channel, found, err := repository.GetModelChannel(channelID)
	if err != nil {
		return input, err
	}
	if !found || !channel.Enabled {
		return input, InvalidModelSelection("指定的渠道不可用")
	}
	if err := RequireAuthUserChannelAccess(actor, channel.ID); err != nil {
		return input, err
	}
	channelModel, found, err := repository.GetChannelModel(channel.ID, modelKey)
	if err != nil {
		return input, err
	}
	if !found || !channelModel.Enabled {
		return input, InvalidModelSelection("指定的模型不存在")
	}
	if err := validateChannelModelProtocol(channelModel); err != nil {
		return input, err
	}
	if err := repository.AttachChannelModelPriceTiers(&channelModel); err != nil {
		return input, err
	}

	nextConfig := make(map[string]any, len(config)+8)
	for key, value := range config {
		switch key {
		case "channelId", "channelModelKey", "priceTierId", "providerModelKey", "apiFormat", "interfaceType", "baseUrl", "apiKey", "secretKey", "headers", "model", "capabilityConfig":
			continue
		default:
			nextConfig[key] = value
		}
	}
	if options, ok := input["capabilityOptions"].(map[string]any); ok {
		for key, value := range options {
			canonical := canonicalModelOptionName(channelModel.Capability, key)
			if isCapabilityOptionFor(channelModel.Capability, canonical) {
				nextConfig[canonical] = value
			}
		}
	}

	capabilityConfig, err := resolveStoredChannelModelCapability(channelModel)
	if err != nil {
		return input, InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}

	var capabilitySpec *CapabilitySpec
	if normalizeCapability(channelModel.Capability) != "audio" {
		spec, specErr := CapabilitySpecFromModelCapabilityConfig(capabilityConfig, channelModel.Capability)
		if specErr != nil {
			return input, InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
		}
		capabilitySpec = &spec
	}
	applyChannelCapabilityDefaults(nextConfig, channelModel.Capability, capabilityConfig)
	if err := applyVideoProcessingAdmission(input, nextConfig, capabilityConfig); err != nil {
		return input, err
	}
	nextConfig["channelId"] = channel.ID
	input["config"] = nextConfig
	var declaredOptions map[string]OptionConstraint
	if capabilitySpec != nil {
		declaredOptions = capabilitySpec.Options
	}
	input["capabilityOptions"] = capabilityOptionsFromConfig(channelModel.Capability, nextConfig, declaredOptions)

	intent := ModelRequestIntentFromTaskInput(input, taskType, operation)
	if capabilitySpec != nil && normalizeCapability(intent.Capability) == "image" {
		intent = normalizeImageSizeIntent(*capabilitySpec, intent)
		input["capabilityOptions"] = maps.Clone(intent.Options)
		for key, value := range intent.Options {
			if isProviderCapabilityOption(key) {
				nextConfig[key] = providerConfigOptionValue(value)
			}
		}
	}
	if normalizeCapability(intent.Capability) != normalizeCapability(channelModel.Capability) {
		return input, ModelCapabilityNotSupported("所选模型与任务能力不匹配")
	}
	// 图片/视频准入不在选模里做。创建与报价只调用一次 ValidateTaskCapability。

	pricingIntent := intent
	if normalizeCapability(channelModel.Capability) == "image" && (capabilityConfig == nil || capabilityConfig.Image == nil || capabilityConfig.Image.Parameters == nil) {
		pricingOptions := make(map[string]any, len(intent.Options)+2)
		for k, v := range intent.Options {
			pricingOptions[k] = v
		}
		rawQuality := strings.ToLower(strings.TrimSpace(fmt.Sprint(nextConfig["quality"])))
		if capabilityConfig == nil || capabilityConfig.Image == nil || !capabilityConfig.Image.Resolution.Supported {
			if rawQuality != "" && rawQuality != "<nil>" && rawQuality != "auto" && rawQuality != "any" {
				pricingOptions["quality"] = rawQuality
			}
		}
		if rawResolution := strings.ToLower(strings.TrimSpace(fmt.Sprint(nextConfig["imageResolution"]))); rawResolution != "" && rawResolution != "<nil>" && rawResolution != "auto" {
			pricingOptions["imageResolution"] = rawResolution
		}
		if rawSize := strings.ToLower(strings.TrimSpace(fmt.Sprint(nextConfig["size"]))); rawSize != "" && rawSize != "<nil>" && rawSize != "auto" {
			pricingOptions["size"] = rawSize
		}
		pricingIntent.Options = pricingOptions
	}
	// 单档视频：只在计价意图里用合同档匹配价档，不写回 config。画幅/分辨率写回只在 ValidateTaskCapability。
	if normalizeCapability(channelModel.Capability) == "video" && capabilityConfig != nil && capabilityConfig.Video != nil && len(capabilityConfig.Video.Resolutions) == 1 {
		fixed := generation.Input{Config: generation.Config{VQuality: taskConfigString(nextConfig, "vquality")}}
		generation.ApplyFixedVideoResolution(&fixed, capabilityConfig.Video)
		if quality := strings.TrimSpace(fixed.Config.VQuality); quality != "" {
			pricingOptions := make(map[string]any, len(pricingIntent.Options)+1)
			for k, v := range pricingIntent.Options {
				pricingOptions[k] = v
			}
			pricingOptions["vquality"] = quality
			pricingIntent.Options = pricingOptions
		}
	}

	var pricingSpecs []CapabilitySpec
	if capabilitySpec != nil {
		pricingSpecs = append(pricingSpecs, *capabilitySpec)
	}
	priceTier := channelModelPriceTierForIntent(channelModel, pricingIntent, pricingSpecs...)
	if priceTier == nil {
		priceTier = channelModelPriceTierForIntent(channelModel, intent, pricingSpecs...)
	}
	if priceTier == nil || !priceTier.Enabled || !priceTier.PriceConfigured {
		return input, ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
	}

	nextConfig["channelId"] = channel.ID
	nextConfig["model"] = channelModel.ModelKey
	nextConfig["priceTierId"] = priceTier.ID
	nextConfig["providerModelKey"] = firstNonEmpty(priceTier.ProviderModelKey, channelModel.ProviderModelKey, channelModel.ModelKey)
	nextConfig["interfaceType"] = strings.TrimSpace(channelModel.Protocol)
	if apiFormat := strings.TrimSpace(channel.APIFormat); apiFormat != "" {
		nextConfig["apiFormat"] = apiFormat
	}
	nextConfig["protocolRelease"] = channelModel.ProtocolRelease
	nextConfig["priceRevision"] = channelModel.PriceVersion
	nextConfig["profileRevision"] = channelModel.CapabilityVersion
	input["config"] = nextConfig
	return input, nil
}

func applyChannelCapabilityDefaults(config map[string]any, capability string, profile *generation.ModelCapabilityConfig) {
	setDefault := func(key string, value any) {
		if existing, exists := config[key]; !exists || existing == nil || strings.TrimSpace(fmt.Sprint(existing)) == "" {
			config[key] = fmt.Sprint(value)
		}
	}
	switch normalizeCapability(capability) {
	case "image":
		if profile == nil || profile.Image == nil {
			return
		}
		if profile.Image.Parameters != nil {
			for _, parameter := range generationImageParametersToProtocol(profile.Image.Parameters) {
				if parameter.IsEnabled() && parameter.Default != nil && isCapabilityOptionFor("image", parameter.Name) {
					setDefault(parameter.Name, parameter.Default)
				}
			}
			return
		}
		if profile.Image.Size.Parameter != "none" {
			setDefault("size", profile.Image.Size.Default)
		}
		if profile.Image.Resolution.Supported {
			setDefault("imageResolution", profile.Image.Resolution.Default)
		}
		if profile.Image.Quality.Supported {
			setDefault("quality", profile.Image.Quality.Default)
		}
		setDefault("transparentBackground", profile.Image.TransparentBackground.Default)
		setDefault("count", 1)
	case "video":
		if profile == nil || profile.Video == nil {
			return
		}
		if generation.VideoDurationSupported(profile.Video) {
			setDefault("videoSeconds", profile.Video.Duration.Default)
		}
		setDefault("size", profile.Video.DefaultRatio)
		setDefault("vquality", profile.Video.DefaultResolution)
		setDefault("videoGenerateAudio", profile.Video.GenerateAudio.Default)
		setDefault("videoWatermark", profile.Video.Watermark.Default)
	}
}

func capabilityOptionsFromConfig(capability string, config map[string]any, declared map[string]OptionConstraint) map[string]any {
	options := map[string]any{}
	if capability == "image" {
		if parameters, ok := config["imageParameters"].(map[string]any); ok && len(parameters) > 0 {
			for name, value := range parameters {
				options[name] = value
			}
		}
	}
	for key, value := range config {
		if capability == "image" && key == "imageParameters" {
			continue
		}
		canonical := strings.TrimSpace(key)
		if !isCapabilityOptionFor(capability, canonical) || value == nil || strings.TrimSpace(fmt.Sprint(value)) == "" {
			continue
		}
		if declared != nil {
			if _, ok := declared[canonical]; !ok {
				continue
			}
		}
		options[canonical] = value
	}
	return options
}

func declaredImageParameterValues(config map[string]any, parameters []protocol.ImageParameter) map[string]any {
	values := map[string]any{}
	for _, p := range parameters {
		if !p.IsEnabled() {
			continue
		}
		if value, exists := config[p.Name]; exists && value != nil && strings.TrimSpace(fmt.Sprint(value)) != "" {
			values[p.Name] = value
		}
	}
	if extras, ok := config["imageParameters"].(map[string]any); ok {
		for name, value := range extras {
			values[name] = value
		}
	}
	if encoded, ok := config["imageParameters"].(string); ok && encoded != "" {
		var extras map[string]any
		if json.Unmarshal([]byte(encoded), &extras) == nil {
			for name, value := range extras {
				values[name] = value
			}
		}
	}
	return values
}

func providerConfigOptionValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	default:
		return fmt.Sprint(value)
	}
}

func quoteInput(intent ModelRequestIntent, modelKey string) map[string]any {
	config := make(map[string]any, len(intent.Options)+1)
	for key, value := range intent.Options {
		if isCapabilityOptionFor(intent.Capability, key) {
			config[key] = normalizedScalar(value)
		} else {
			config[key] = value
		}
	}
	config["model"] = modelKey
	input := map[string]any{"mode": intent.Capability, "config": config}
	for kind, key := range map[string]string{"image": "referenceImages", "video": "referenceVideos", "audio": "referenceAudios"} {
		if count := intent.Inputs[kind]; count > 0 {
			references := make([]any, count)
			if kind == "video" && len(intent.ReferenceVideoDurationsMs) == count {
				for index, duration := range intent.ReferenceVideoDurationsMs {
					references[index] = map[string]any{"durationMs": duration}
				}
			}
			input[key] = references
		}
	}
	return input
}

func channelModelCapabilityJSON(row model.ChannelModel) []byte {
	if len(row.CapabilityConfig) > 0 {
		return row.CapabilityConfig
	}
	return []byte(row.CapabilityConfigJSON)
}
