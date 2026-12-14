package generation

import (
	"fmt"
	"strings"
)

func legacyImageResolutionTiers(protocol string) map[string]bool {
	switch strings.TrimSpace(protocol) {
	case "grok-image":
		return map[string]bool{"1k": true, "2k": true}
	case "agnes-image":
		return map[string]bool{"1k": true, "2k": true, "4k": true}
	case "km-kemei-seedream":
		return map[string]bool{"1k": true, "2k": true}
	default:
		return nil
	}
}

func LegacyImageResolutionProtocol(protocol string) bool {
	return len(legacyImageResolutionTiers(protocol)) > 0
}

func NormalizeLegacyImageResolutionConfig(protocol string, image *ImageCapabilityConfig) {
	if image == nil || image.Resolution.Supported || !image.Quality.Supported {
		return
	}
	allowed := legacyImageResolutionTiers(protocol)
	if len(allowed) == 0 {
		return
	}
	values := make([]string, 0, len(image.Quality.Values))
	for _, value := range image.Quality.Values {
		value = strings.ToLower(strings.TrimSpace(value))
		if !allowed[value] {
			return
		}
		values = append(values, value)
	}
	defaultValue := strings.ToLower(strings.TrimSpace(image.Quality.Default))
	if len(values) == 0 || !allowed[defaultValue] || !containsCapabilityString(values, defaultValue) {
		return
	}
	image.Resolution = ImageResolutionConfig{Supported: true, Values: values, Default: defaultValue}
	image.Quality = ImageQualityConfig{Supported: false, Values: []string{}, Default: "auto"}
}

func NormalizeLegacyImageResolutionRequest(protocol string, capability *ModelCapabilityConfig, config map[string]any) string {
	if capability == nil || capability.Image == nil || !capability.Image.Resolution.Supported || capability.Image.Quality.Supported {
		return ""
	}
	trimmed := strings.TrimSpace(protocol)
	imageResolutionProtocol := trimmed == "grok-image" || trimmed == "agnes-image" || strings.Contains(trimmed, "seedream")
	if !imageResolutionProtocol {
		return ""
	}
	legacy := strings.ToLower(strings.TrimSpace(configString(config, "quality")))
	if legacy == "" || legacy == "<nil>" || !containsCapabilityString(capability.Image.Resolution.Values, legacy) {
		return ""
	}
	if strings.TrimSpace(configString(config, "imageResolution")) != "" {
		delete(config, "quality")
		return ""
	}
	config["imageResolution"] = legacy
	delete(config, "quality")
	return legacy
}

func configString(config map[string]any, key string) string {
	if config == nil {
		return ""
	}
	value, ok := config[key]
	if !ok || value == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(value))
}
