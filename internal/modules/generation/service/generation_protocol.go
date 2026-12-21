package service

import (
	"fmt"
	"strings"

	"mfncanvas/internal/shared/protocol"
)

func ValidateGenerationInterfaceWithRegistry(registry *protocol.Registry, mode, interfaceType string) error {
	interfaceType = strings.TrimSpace(interfaceType)
	adapter, ok := registry.Resolve(interfaceType)
	if !ok {
		return fmt.Errorf("接口类型 %s 未安装", interfaceType)
	}
	metadata := adapter.Metadata()
	if !metadata.Enabled || strings.TrimSpace(metadata.UnavailableReason) != "" {
		reason := strings.TrimSpace(metadata.UnavailableReason)
		if reason == "" {
			reason = "插件已禁用"
		}
		return fmt.Errorf("接口类型 %s 当前不可用：%s", interfaceType, reason)
	}
	capability := protocol.Capability(strings.TrimSpace(mode))
	if capability == "" {
		return nil
	}
	for _, item := range metadata.Categories {
		if item == capability {
			return nil
		}
	}
	return fmt.Errorf("接口类型 %s 不支持%s生成", interfaceType, modeLabel(capability))
}

func modeLabel(capability protocol.Capability) string {
	switch capability {
	case protocol.CapabilityVideo:
		return "视频"
	case protocol.CapabilityImage:
		return "图片"
	case protocol.CapabilityAudio:
		return "音频"
	case protocol.CapabilityText:
		return "文本"
	default:
		return string(capability)
	}
}
