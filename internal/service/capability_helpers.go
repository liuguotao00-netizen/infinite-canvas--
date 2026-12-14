package service

import (
	"strconv"
	"strings"

	"mfncanvas/internal/generation"
)

func normalizeCapability(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "text", "image", "video", "audio", "workflow":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

func capabilityFromTaskType(taskType string) string {
	value := strings.ToLower(taskType)
	for _, capability := range []string{"video", "image", "audio", "text", "workflow"} {
		if strings.Contains(value, capability) {
			return capability
		}
	}
	return ""
}

func mergeIntentDefaults(options map[string]any, defaults map[string]any) map[string]any {
	result := make(map[string]any, len(defaults)+len(options))
	for key, value := range defaults {
		result[key] = value
	}
	for key, value := range options {
		result[key] = value
	}
	return result
}

func imageSizeValueForDeclaredPreset(profile *generation.ImageCapabilityConfig, size string, quality string) string {
	if profile == nil {
		return ""
	}
	fallback := strings.TrimSpace(profile.Size.DefaultTier)
	if fallback == "" && profile.Resolution.Supported {
		fallback = strings.TrimSpace(profile.Resolution.Default)
	}
	preset, ok := declaredImageSizePreset(profile.Size.Presets, size, quality, fallback)
	if !ok {
		return ""
	}
	if profile.Size.Parameter == "size" {
		return strings.TrimSpace(preset.Size)
	}
	return strings.TrimSpace(preset.Ratio)
}

func declaredImageSizePreset(presets []generation.ImageSizePreset, value string, quality string, fallbackQuality string) (generation.ImageSizePreset, bool) {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "auto") {
		return generation.ImageSizePreset{}, false
	}
	tier := strings.TrimSpace(quality)
	if tier == "" {
		tier = strings.TrimSpace(fallbackQuality)
	}
	ratio := ""
	if strings.Contains(value, ":") {
		ratio = capabilityNormalizeDeclaredImageRatio(value)
	}
	for _, preset := range presets {
		if tier != "" && !strings.EqualFold(strings.TrimSpace(preset.Tier), tier) {
			continue
		}
		if (ratio != "" && capabilityNormalizeDeclaredImageRatio(preset.Ratio) == ratio) || strings.EqualFold(strings.TrimSpace(preset.Size), value) {
			return preset, true
		}
	}
	if ratio == "" {
		sourceRatio := ""
		for _, preset := range presets {
			if strings.EqualFold(strings.TrimSpace(preset.Size), value) {
				sourceRatio = capabilityNormalizeDeclaredImageRatio(preset.Ratio)
				break
			}
		}
		if sourceRatio != "" {
			for _, preset := range presets {
				if tier != "" && !strings.EqualFold(strings.TrimSpace(preset.Tier), tier) {
					continue
				}
				if capabilityNormalizeDeclaredImageRatio(preset.Ratio) == sourceRatio {
					return preset, true
				}
			}
		}
	}
	return generation.ImageSizePreset{}, false
}

func capabilityNormalizeDeclaredImageRatio(value string) string {
	ratio := strings.TrimSpace(strings.ToLower(value))
	left, right, found := strings.Cut(ratio, ":")
	if !found {
		return ratio
	}
	width, widthErr := strconv.Atoi(left)
	height, heightErr := strconv.Atoi(right)
	if widthErr != nil || heightErr != nil || width <= 0 || height <= 0 {
		return ratio
	}
	divisor := capabilityGCD(width, height)
	return strconv.Itoa(width/divisor) + ":" + strconv.Itoa(height/divisor)
}

func capabilityGCD(left, right int) int {
	for right != 0 {
		left, right = right, left%right
	}
	if left < 0 {
		return -left
	}
	return left
}
