package service

import (
	"mfncanvas/internal/platform/kernel"

	"strings"
)

func ValidateWorkflowTaskCapability(mode, protocolID string) error {
	if mode != "image" && mode != "video" && mode != "audio" {
		return kernel.BadRequest("工作流协议暂不支持该生成类型")
	}
	if modelProtocol := strings.ToLower(strings.TrimSpace(protocolID)); !strings.HasSuffix(modelProtocol, "-"+mode) {
		return kernel.BadRequest("工作流协议与任务类型不符")
	}
	return nil
}
