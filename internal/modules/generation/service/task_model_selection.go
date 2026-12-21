package service

import (
	"fmt"

	channelsservice "mfncanvas/internal/modules/channels/service"

	"strings"
)

// taskInputUsesSystemChannel 请求显式带了系统渠道 ID。
func TaskInputUsesSystemChannel(input map[string]any) bool {
	config, ok := TaskInputConfig(input)
	if !ok {
		return false
	}
	return TaskConfigString(config, "channelId") != ""
}

// RoutedTaskSelection 逻辑模型路由成功时的快照。
type RoutedTaskSelection struct {
	Routed *channelsservice.RoutedModel
	Input  map[string]any
}

func TaskInputConfig(input map[string]any) (map[string]any, bool) {
	if input == nil {
		return nil, false
	}
	config, ok := input["config"].(map[string]any)
	return config, ok
}

func TaskConfigString(config map[string]any, key string) string {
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
