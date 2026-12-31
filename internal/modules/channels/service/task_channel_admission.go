package service

import (
	"encoding/json"
	"fmt"

	"mfncanvas/internal/shared/protocol"
	"strings"
)

func ApplyChannelCapabilityDefaults(config map[string]any, capability string, profile *ModelCapabilityConfig) {
	setDefault := func(key string, value any) {
		if existing, exists := config[key]; !exists || existing == nil || strings.TrimSpace(fmt.Sprint(existing)) == "" {
			config[key] = fmt.Sprint(value)
		}
	}
	switch NormalizeCapability(capability) {
	case "image":
		if profile == nil || profile.Image == nil {
			return
		}
		if profile.Image.Parameters != nil {
			for _, parameter := range GenerationImageParametersToProtocol(profile.Image.Parameters) {
				if parameter.IsEnabled() && parameter.Default != nil && IsCapabilityOptionFor("image", parameter.Name) {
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
		if VideoDurationSupported(profile.Video) {
			setDefault("videoSeconds", profile.Video.Duration.Default)
		}
		setDefault("size", profile.Video.DefaultRatio)
		setDefault("vquality", profile.Video.DefaultResolution)
		setDefault("videoGenerateAudio", profile.Video.GenerateAudio.Default)
		setDefault("videoWatermark", profile.Video.Watermark.Default)
		if profile.Video.PromptExtend.Supported {
			setDefault("videoPromptExtend", profile.Video.PromptExtend.Default)
		}
		if profile.Video.CameraFixed.Supported {
			setDefault("videoCameraFixed", profile.Video.CameraFixed.Default)
		}
		if profile.Video.ReturnLastFrame.Supported {
			setDefault("videoReturnLastFrame", profile.Video.ReturnLastFrame.Default)
		}
		if profile.Video.OutputFormat != nil && profile.Video.OutputFormat.Supported && strings.TrimSpace(profile.Video.OutputFormat.Default) != "" {
			setDefault("videoOutputFormat", strings.TrimSpace(profile.Video.OutputFormat.Default))
		}
	}
}

func CapabilityOptionsFromConfig(capability string, config map[string]any, declared map[string]OptionConstraint) map[string]any {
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
		if !IsCapabilityOptionFor(capability, canonical) || value == nil || strings.TrimSpace(fmt.Sprint(value)) == "" {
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

func DeclaredImageParameterValues(config map[string]any, parameters []protocol.ImageParameter) map[string]any {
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

func ProviderConfigOptionValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case json.Number:
		return typed.String()
	default:
		return fmt.Sprint(value)
	}
}

func QuoteInput(intent ModelRequestIntent, modelKey string) map[string]any {
	config := make(map[string]any, len(intent.Options)+1)
	for key, value := range intent.Options {
		if IsCapabilityOptionFor(intent.Capability, key) {
			config[key] = NormalizedScalar(value)
		} else {
			config[key] = value
		}
	}
	config["model"] = modelKey
	input := map[string]any{"mode": intent.Capability, "config": config}
	if intent.VideoDraft != nil {
		metadata := map[string]any{}
		if intent.VideoDraft.Create {
			metadata["videoDraft"] = true
		}
		if taskID := strings.TrimSpace(intent.VideoDraft.TaskID); taskID != "" {
			metadata["videoDraftProviderTaskId"] = taskID
		}
		if len(metadata) > 0 {
			input["metadata"] = metadata
		}
	}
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
