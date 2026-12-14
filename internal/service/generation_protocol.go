package service

import (
	"fmt"
	"strings"

	"mfncanvas/internal/protocol"
)

// ProtocolRegistryForGeneration 返回用于生成/渠道校验的协议注册表（仅插件运行时，硬切无 host builtins 回退）。
func ProtocolRegistryForGeneration() (*protocol.Registry, error) {
	return ProtocolRegistry()
}

// ResolveGenerationAdapter 在插件运行时注册表中查找协议提供者。
func ResolveGenerationAdapter(providerID string) (protocol.Adapter, bool, error) {
	providerID = strings.TrimSpace(providerID)
	if providerID == "" {
		return nil, false, nil
	}
	registry, err := ProtocolRegistryForGeneration()
	if err != nil {
		return nil, false, err
	}
	adapter, ok := registry.Resolve(providerID)
	return adapter, ok, nil
}

// ValidateGenerationInterface 校验接口类型是否已安装且支持给定能力（空 mode 仅校验安装与可用性）。
func ValidateGenerationInterface(mode, interfaceType string) error {
	interfaceType = strings.TrimSpace(interfaceType)
	if interfaceType == "" {
		return nil
	}
	registry, err := ProtocolRegistryForGeneration()
	if err != nil {
		return err
	}
	return validateGenerationInterfaceWithRegistry(registry, mode, interfaceType)
}

func validateGenerationInterfaceWithRegistry(registry *protocol.Registry, mode, interfaceType string) error {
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
