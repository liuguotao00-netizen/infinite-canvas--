package service

import (
	settingssvc "mfncanvas/internal/modules/settings/service"

	"strings"
)

func ValidateWorkflowTaskCapability(mode, protocolID string) error {
	if mode != "image" && mode != "video" && mode != "audio" {
		return settingssvc.BadRequest("工作流协议暂不支持该生成类型")
	}
	if modelProtocol := strings.ToLower(strings.TrimSpace(protocolID)); !strings.HasSuffix(modelProtocol, "-"+mode) {
		return settingssvc.BadRequest("工作流协议与任务类型不符")
	}
	return nil
}
