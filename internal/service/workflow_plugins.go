package service

import (
	"strings"

	"mfncanvas/internal/model"
)

func WorkflowPluginStatuses() map[string]string {
	statuses := make(map[string]string, 1)
	items := Plugins()
	actor := model.AuthUser{Role: model.UserRoleAdmin}
	for _, pluginID := range []string{WorkflowPluginRunningHub} {
		state, err := pluginStateForUserWithItems(actor, pluginID, items)
		if err == nil && state.PlatformAvailable {
			statuses[pluginID] = "enabled"
		} else {
			statuses[pluginID] = "disabled"
		}
	}
	return statuses
}

func WorkflowPluginStatusesForUser(userID string) (map[string]string, error) {
	statuses := make(map[string]string, 1)
	actor := model.AuthUser{ID: strings.TrimSpace(userID)}
	items := Plugins()
	for _, pluginID := range []string{WorkflowPluginRunningHub} {
		state, err := pluginStateForUserWithItems(actor, pluginID, items)
		if err != nil {
			return nil, err
		}
		if state.EffectiveEnabled {
			statuses[pluginID] = "enabled"
		} else {
			statuses[pluginID] = "disabled"
		}
	}
	return statuses, nil
}

// IsWorkflowProviderProtocol 为 true 时表示 channel_models.protocol 是 RunningHub 或 ComfyUI 工作流执行协议。
func IsWorkflowProviderProtocol(protocol string) bool {
	return model.IsWorkflowProviderProtocol(protocol)
}

// WorkflowProviderProtocolForCapability 由供应商（runninghub|comfyui）与能力拼出执行协议。
func WorkflowProviderProtocolForCapability(provider, capability string) string {
	return model.WorkflowProviderProtocolForCapability(provider, capability)
}

func workflowProviderFromProtocol(protocol string) string {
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

// workflowPluginIDForInterface 只给 RunningHub 工作流协议绑定插件。ComfyUI 协议不走插件闸门。
func workflowPluginIDForInterface(value string) (string, bool) {
	switch model.ChannelInterfaceType(strings.ToLower(strings.TrimSpace(value))) {
	case model.ChannelInterfaceRunningHubImage, model.ChannelInterfaceRunningHubVideo, model.ChannelInterfaceRunningHubAudio:
		return WorkflowPluginRunningHub, true
	default:
		return "", false
	}
}

func RequireWorkflowPluginForUser(userID, interfaceType string) error {
	pluginID, ok := workflowPluginIDForInterface(interfaceType)
	if !ok {
		return ForbiddenError("未知工作流插件")
	}
	if err := RequirePluginForUser(userID, pluginID); err != nil {
		if pluginID == WorkflowPluginRunningHub {
			return ForbiddenError("RunningHub 工作流插件未启用")
		}
		return ForbiddenError("工作流插件未启用")
	}
	return nil
}
