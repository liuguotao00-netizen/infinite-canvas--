package service

import (
	"fmt"
	"strings"

	"mfncanvas/internal/model"
)

// taskInputUsesCustomChannel 用户自带 baseUrl 与 apiKey，且不是系统渠道或工作流协议。
func taskInputUsesCustomChannel(input map[string]any) bool {
	if taskInputUsesWorkflowProvider(input) {
		return false
	}
	config, ok := taskInputConfig(input)
	if !ok {
		return false
	}
	if taskInputUsesSystemChannel(input) {
		return false
	}
	return taskConfigString(config, "baseUrl") != "" && taskConfigString(config, "apiKey") != ""
}

// taskInputUsesSystemChannel 请求显式带了系统渠道 ID。
func taskInputUsesSystemChannel(input map[string]any) bool {
	config, ok := taskInputConfig(input)
	if !ok {
		return false
	}
	return taskConfigString(config, "channelId") != ""
}

// taskInputUsesWorkflowProvider 无渠道 ID、但 interfaceType 是工作流执行协议。
// 这类请求必须走渠道模型准入，不能当成自定义渠道。
func taskInputUsesWorkflowProvider(input map[string]any) bool {
	config, ok := taskInputConfig(input)
	if !ok {
		return false
	}
	if taskConfigString(config, "channelId") != "" {
		return false
	}
	return model.IsWorkflowProviderProtocol(taskConfigString(config, "interfaceType"))
}

// resolveTaskModelSelection 只认系统渠道或自定义渠道。
func resolveTaskModelSelection(actor model.AuthUser, input map[string]any, taskType, operation string) (map[string]any, error) {
	if input == nil {
		input = map[string]any{}
	}
	custom := taskInputUsesCustomChannel(input)
	if !custom {
		resolved, err := resolveSystemChannelModelSelection(actor, input, taskType, operation)
		if err != nil {
			return input, err
		}
		return resolved, nil
	}
	return input, nil
}

func selectionRouteError(err error) error {
	if err == nil {
		return nil
	}
	switch err.Error() {
	case "缺少模型", "没有可用供应线路", "指定模型渠道不可用":
		return BadAuthRequest(err.Error())
	default:
		return err
	}
}

func validateChannelModelProtocol(row model.ChannelModel) error {
	protocol := strings.TrimSpace(row.Protocol)
	if protocol == "" {
		return BadAuthRequest("指定的模型未配置请求协议")
	}
	if IsWorkflowProviderProtocol(protocol) {
		return nil
	}
	ok, err := IsDeclarativeProtocol(protocol)
	if err != nil {
		return err
	}
	if !ok {
		return BadAuthRequest("模型协议不可执行")
	}
	return nil
}

func ensureSelectionCapability(modelCapability, taskType, operation string) error {
	want, err := selectionCapability(taskType, operation)
	if err != nil {
		return err
	}
	got := strings.ToLower(strings.TrimSpace(modelCapability))
	if want == "" || got == "" || got == "workflow" || got == want {
		return nil
	}
	return BadAuthRequest("模型能力与任务类型不匹配")
}

func selectionCapability(taskType, operation string) (string, error) {
	taskType = strings.TrimSpace(taskType)
	operation = strings.ToLower(strings.TrimSpace(operation))
	fromType := ""
	if taskType != "" {
		mode, err := createTaskMode(taskType)
		if err != nil {
			return "", err
		}
		fromType = mode
	}
	fromOp := ""
	switch operation {
	case "image", "video", "audio", "text":
		fromOp = operation
	}
	if fromType != "" && fromOp != "" && fromType != fromOp {
		return "", BadAuthRequest("模型能力与任务类型不匹配")
	}
	if fromType != "" {
		return fromType, nil
	}
	return fromOp, nil
}

func taskInputConfig(input map[string]any) (map[string]any, bool) {
	if input == nil {
		return nil, false
	}
	config, ok := input["config"].(map[string]any)
	return config, ok
}

func taskConfigString(config map[string]any, key string) string {
	if config == nil {
		return ""
	}
	value, ok := config[key]
	if !ok || value == nil {
		return ""
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	text := strings.TrimSpace(fmt.Sprint(value))
	if text == "<nil>" {
		return ""
	}
	return text
}

func cloneTaskConfig(config map[string]any) map[string]any {
	next := make(map[string]any, len(config)+4)
	for key, value := range config {
		switch key {
		case "channelId", "channelModelKey", "model", "interfaceType", "apiKey", "secretKey", "baseUrl", "headers", "providerModelKey", "priceTierId":
			continue
		default:
			next[key] = value
		}
	}
	return next
}
