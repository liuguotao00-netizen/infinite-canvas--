package application

import (
	"strings"

	"gorm.io/gorm"

	settingssvc "mfncanvas/internal/modules/settings/service"
)

const workflowPluginRunningHub = "runninghub-workflow-provider"

// WorkflowPluginStatusesForUser 返回指定用户视角工作流插件生效状态。
func (svc Service) WorkflowPluginStatusesForUser(userID string) (map[string]string, error) {
	store := svc.store
	statuses := make(map[string]string, 1)
	if svc.deps.PluginStateForUser == nil {
		return statuses, nil
	}
	_, effective, err := svc.deps.PluginStateForUser(store, strings.TrimSpace(userID), false, workflowPluginRunningHub)
	if err != nil {
		return nil, err
	}
	if effective {
		statuses[workflowPluginRunningHub] = "enabled"
	} else {
		statuses[workflowPluginRunningHub] = "disabled"
	}
	return statuses, nil
}

func workflowPluginIDForInterface(value string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "runninghub-workflow-image", "runninghub-workflow-video", "runninghub-workflow-audio":
		return workflowPluginRunningHub, true
	default:
		return "", false
	}
}

// RequireWorkflowPluginForUser 校验 RunningHub 工作流插件是否对用户启用。
func (svc Service) RequireWorkflowPluginForUser(store *gorm.DB, userID, interfaceType string) error {
	pluginID, ok := workflowPluginIDForInterface(interfaceType)
	if !ok {
		return settingssvc.ForbiddenError("未知工作流插件")
	}
	if svc.deps.RequirePluginForUser == nil {
		return settingssvc.ForbiddenError("工作流插件未启用")
	}
	if err := svc.deps.RequirePluginForUser(userID, pluginID); err != nil {
		if pluginID == workflowPluginRunningHub {
			return settingssvc.ForbiddenError("RunningHub 工作流插件未启用")
		}
		return settingssvc.ForbiddenError("工作流插件未启用")
	}
	return nil
}
