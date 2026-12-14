package service

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"mfncanvas/generation"
	"mfncanvas/model"
	"mfncanvas/protocol"
	"mfncanvas/repository"
)

// resolveSystemChannelModelSelection 是系统渠道任务的 admission 边界。
// 客户端只表达创作参数；协议、能力合同、价档和上游模型键由服务端重建。
func resolveSystemChannelModelSelection(actor model.AuthUser, input map[string]any, taskType string, operation string) (map[string]any, error) {
	if input == nil {
		input = map[string]any{}
	}
	config, ok := input["config"].(map[string]any)
	if !ok {
		return input, InvalidModelSelection("缺少模型配置")
	}
	channelID := taskConfigString(config, "channelId")
	modelKey := strings.TrimPrefix(firstNonEmpty(taskConfigString(config, "model"), taskConfigString(config, "channelModelKey")), "models/")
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

	identity := adminFirstNonEmpty(channelModel.ProviderModelKey, channelModel.ModelKey)
	capabilityConfig, err := generation.ResolveModelCapabilityConfigForProtocol(channelModel.Protocol, channelModel.Capability, channelModelCapabilityJSON(channelModel), identity)
	if err != nil {
		return input, InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
	}
	if generation.LegacyImageResolutionProtocol(channelModel.Protocol) && capabilityConfig != nil && capabilityConfig.Image != nil && capabilityConfig.Image.Resolution.Supported {
		legacyQuality := strings.ToLower(strings.TrimSpace(fmt.Sprint(nextConfig["quality"])))
		if legacyQuality != "" && legacyQuality != "<nil>" && legacyQuality != "auto" && legacyQuality != "any" && !containsString(capabilityConfig.Image.Resolution.Values, legacyQuality) {
			return input, ModelCapabilityNotSupported("所选模型不支持当前图片分辨率：" + legacyQuality)
		}
	}
	legacyImageResolutionTier := generation.NormalizeLegacyImageResolutionRequest(channelModel.Protocol, capabilityConfig, nextConfig)
	if capabilityConfig != nil && capabilityConfig.Video != nil && capabilityConfig.Video.FixedScreenSpec != nil {
		applyAutoDLVideoScreenSpec(nextConfig, capabilityConfig.Video)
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
	if capabilityConfig != nil && capabilityConfig.Image != nil && capabilityConfig.Image.Parameters != nil {
		parameters := generationImageParametersToProtocol(capabilityConfig.Image.Parameters)
		values := declaredImageParameterValues(nextConfig, parameters)
		if explicit, ok := input["capabilityOptions"].(map[string]any); ok {
			values = explicit
		}
		if value, ok := values["size"]; ok && capabilitySpec != nil && capabilityImageSizePresetMatches(*capabilitySpec, value, values) {
			values = maps.Clone(values)
			if encoded := imageSizeValueForDeclaredPreset(capabilityConfig.Image, fmt.Sprint(value), stringifyCatalogValue(values["imageResolution"])); encoded != "" {
				values["size"] = encoded
			}
		}
		resolved, parameterErr := resolveImageParameterValues(parameters, values)
		if parameterErr != nil {
			return input, parameterErr
		}
		nextConfig["imageParameters"] = resolved
		for _, p := range parameters {
			if value, ok := resolved[p.Name]; ok && isCapabilityOptionFor("image", p.Name) {
				nextConfig[p.Name] = providerConfigOptionValue(value)
			}
		}
		for _, name := range []string{"size", "quality", "imageResolution", "transparentBackground"} {
			if _, ok := resolved[name]; !ok {
				delete(nextConfig, name)
			}
		}
	}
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
	if normalizeCapability(channelModel.Capability) != "audio" {
		if capabilitySpec == nil {
			return input, InvalidModelSelection("指定的模型能力配置无效，请联系管理员")
		}
		if match := MatchCapability(*capabilitySpec, intent); !match.Matched {
			return input, modelCapabilityMismatchError(match)
		}
	}

	pricingIntent := intent
	if normalizeCapability(channelModel.Capability) == "image" && (capabilityConfig == nil || capabilityConfig.Image == nil || capabilityConfig.Image.Parameters == nil) {
		pricingOptions := make(map[string]any, len(intent.Options)+2)
		for k, v := range intent.Options {
			pricingOptions[k] = v
		}
		rawQuality := strings.ToLower(strings.TrimSpace(fmt.Sprint(nextConfig["quality"])))
		if legacyImageResolutionTier != "" {
			pricingOptions["quality"] = strings.ToLower(legacyImageResolutionTier)
		} else if capabilityConfig == nil || capabilityConfig.Image == nil || !capabilityConfig.Image.Resolution.Supported {
			if rawQuality != "" && rawQuality != "<nil>" && rawQuality != "auto" && rawQuality != "any" {
				pricingOptions["quality"] = rawQuality
			} else if pricingOptions["quality"] == nil || pricingOptions["quality"] == "" || pricingOptions["quality"] == "auto" {
				pricingOptions["quality"] = "1k"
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
	nextConfig["channelModelKey"] = channelModel.ModelKey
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
		if videoDurationSupported(profile.Video) {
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
		if parameters, ok := config["imageParameters"].(map[string]any); ok {
			return maps.Clone(parameters)
		}
	}
	for key, value := range config {
		canonical := canonicalCapabilityOptionName(key)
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
		config[key] = value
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

func applyAutoDLVideoScreenSpec(config map[string]any, video *generation.VideoCapabilityConfig) {
	if config == nil || video == nil || video.FixedScreenSpec == nil {
		return
	}
	config["size"] = ""
	raw := strings.TrimSpace(fmt.Sprint(config["vquality"]))
	if raw == "<nil>" {
		raw = ""
	}
	resolutions := video.FixedScreenSpec.Resolutions
	if len(resolutions) == 0 {
		resolutions = video.Resolutions
	}
	for _, resolution := range resolutions {
		if strings.EqualFold(resolution, raw) {
			config["vquality"] = resolution
			return
		}
	}
	defaultResolution := strings.TrimSpace(video.FixedScreenSpec.DefaultResolution)
	if defaultResolution == "" {
		defaultResolution = strings.TrimSpace(video.DefaultResolution)
	}
	if defaultResolution != "" {
		config["vquality"] = defaultResolution
	}
}

func channelModelCapabilityJSON(row model.ChannelModel) []byte {
	if len(row.CapabilityConfig) > 0 {
		return row.CapabilityConfig
	}
	return []byte(row.CapabilityConfigJSON)
}
