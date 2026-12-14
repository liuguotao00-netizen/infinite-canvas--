package service

import (
	"fmt"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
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

// resolveTaskModelSelection 按请求实际携带的模型选择决定路由。
// 前台逻辑模型、系统渠道、自定义渠道互斥。自定义渠道不选路，输入原样返回（计费稍后跳过）。
func resolveTaskModelSelection(actor model.AuthUser, input map[string]any, logicalModelID, taskType, operation string, frontendEnabled bool) (*RoutedChannelSelection, map[string]any, error) {
	if input == nil {
		input = map[string]any{}
	}
	custom := taskInputUsesCustomChannel(input)
	if frontendEnabled && !taskInputUsesSystemChannel(input) && !custom {
		logicalModelID = strings.TrimSpace(logicalModelID)
		if logicalModelID == "" {
			return nil, input, BadAuthRequest("前台模型模式下必须指定 logicalModelId")
		}
		user, ok, err := repository.GetUserByID(actor.ID)
		if err != nil {
			return nil, input, err
		}
		if !ok {
			return nil, input, BadAuthRequest("用户不存在")
		}
		intent := ModelRequestIntentFromTaskInput(input, taskType, operation)
		routedModel, err := ResolveLogicalModel(user, actor.Role == model.UserRoleAdmin, logicalModelID, intent)
		if err != nil {
			return nil, input, err
		}
		if err := ensureSelectionCapability(routedModel.LogicalModel.Capability, taskType, operation); err != nil {
			return nil, input, err
		}
		if err := ensureSelectionCapability(routedModel.ChannelModel.Capability, taskType, operation); err != nil {
			return nil, input, err
		}
		if err := validateChannelModelProtocol(routedModel.ChannelModel); err != nil {
			return nil, input, err
		}
		channel, found, err := repository.GetModelChannel(routedModel.ChannelModel.ChannelID)
		if err != nil {
			return nil, input, err
		}
		if !found || !channel.Enabled {
			return nil, input, BadAuthRequest("指定模型渠道不可用")
		}
		picked := RoutedChannelSelection{
			LogicalModel: routedModel.LogicalModel,
			Revision:     routedModel.Revision,
			Route:        routedModel.Route,
			ChannelModel: routedModel.ChannelModel,
			Channel:      channel,
			PriceTier:    routedModel.PriceTier,
		}
		return &picked, applyRoutedProviderSelection(input, &picked), nil
	}
	if strings.TrimSpace(logicalModelID) != "" {
		return nil, input, BadAuthRequest("模型目录已更新，请重新选择")
	}
	if !custom {
		resolved, err := resolveSystemChannelModelSelection(actor, input, taskType, operation)
		if err != nil {
			return nil, input, err
		}
		return nil, resolved, nil
	}
	return nil, input, nil
}

// applyRoutedProviderSelection 用供应图选中的渠道模型覆盖 config 里的渠道、模型与协议。
func applyRoutedProviderSelection(input map[string]any, routed *RoutedChannelSelection) map[string]any {
	if input == nil {
		input = map[string]any{}
	}
	config, _ := input["config"].(map[string]any)
	next := cloneTaskConfig(config)
	if routed != nil {
		channelID := strings.TrimSpace(routed.ChannelModel.ChannelID)
		if channelID == "" {
			channelID = strings.TrimSpace(routed.Channel.ID)
		}
		modelKey := strings.TrimSpace(routed.ChannelModel.ModelKey)
		next["channelId"] = channelID
		next["model"] = modelKey
		next["channelModelKey"] = modelKey
		next["interfaceType"] = strings.TrimSpace(routed.ChannelModel.Protocol)
		next["providerModelKey"] = firstNonEmpty(routed.ChannelModel.ProviderModelKey, modelKey)
		if routed.PriceTier != nil {
			next["priceTierId"] = routed.PriceTier.ID
			next["providerModelKey"] = firstNonEmpty(routed.PriceTier.ProviderModelKey, routed.ChannelModel.ProviderModelKey, modelKey)
		}
	}
	input["config"] = next
	return input
}

// resolveSystemChannelFromInput 保留给旧调用；系统渠道一律走 admission。
func resolveSystemChannelFromInput(actor model.AuthUser, input map[string]any) (map[string]any, error) {
	return resolveSystemChannelModelSelection(actor, input, "", "")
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
