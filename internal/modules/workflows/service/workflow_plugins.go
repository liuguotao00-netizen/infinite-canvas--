package service

import (
	"strings"
)

func WorkflowProviderFromProtocol(protocol string) string {
	protocol = strings.ToLower(strings.TrimSpace(protocol))
	switch {
	case strings.HasPrefix(protocol, "runninghub-workflow-"):
		return "runninghub"
	case strings.HasPrefix(protocol, "comfyui-workflow-"):
		return "comfyui"
	default:
		return ""
	}
}

// IsWorkflowProviderProtocol 为 true 时表示 protocol 是 RunningHub 或 ComfyUI 工作流执行协议。
func IsWorkflowProviderProtocol(protocol string) bool {
	value := strings.ToLower(strings.TrimSpace(protocol))
	switch value {
	case "runninghub-workflow-image", "runninghub-workflow-video", "runninghub-workflow-audio",
		"comfyui-workflow-image", "comfyui-workflow-video", "comfyui-workflow-audio":
		return true
	default:
		return false
	}
}

// WorkflowProviderProtocolForCapability 由供应商与能力拼出工作流执行协议。
func WorkflowProviderProtocolForCapability(provider, capability string) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	capability = strings.ToLower(strings.TrimSpace(capability))
	if capability != "image" && capability != "video" && capability != "audio" {
		return ""
	}
	switch provider {
	case "runninghub":
		return "runninghub-workflow-" + capability
	case "comfyui":
		return "comfyui-workflow-" + capability
	default:
		return ""
	}
}
