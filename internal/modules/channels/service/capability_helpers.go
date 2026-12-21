package service

import (
	"strings"
)

func NormalizeCapability(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "text", "image", "video", "audio", "workflow":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return ""
	}
}

func CapabilityFromTaskType(taskType string) string {
	value := strings.ToLower(taskType)
	for _, capability := range []string{"video", "image", "audio", "text", "workflow"} {
		if strings.Contains(value, capability) {
			return capability
		}
	}
	return ""
}

func MergeIntentDefaults(options map[string]any, defaults map[string]any) map[string]any {
	result := make(map[string]any, len(defaults)+len(options))
	for key, value := range defaults {
		result[key] = value
	}
	for key, value := range options {
		result[key] = value
	}
	return result
}
