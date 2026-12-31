package service

import (
	"encoding/json"

	"strings"
)

const taskExecEnvelopeKey = "_exec"

// TaskExecEnvelope 存在 InputJSON 里，供 worker 重建提交/回查所需字段。
// InputMap 缓存同一份已解析的完整输入 map，避免热路径对同一 task.InputJSON 重复执行 JSON 反序列化。
type TaskExecEnvelope struct {
	ChannelID      string         `json:"channelId,omitempty"`
	ChannelName    string         `json:"channelName,omitempty"`
	ChannelModelID string         `json:"channelModelId,omitempty"`
	ModelKey       string         `json:"modelKey"`
	Source         string         `json:"source,omitempty"`
	SourceID       string         `json:"sourceId,omitempty"`
	NodeID         string         `json:"nodeId,omitempty"`
	ClientTaskID   string         `json:"clientTaskId,omitempty"`
	Stream         bool           `json:"stream,omitempty"`
	Capability     string         `json:"capability,omitempty"`
	Protocol       string         `json:"protocol,omitempty"`
	VideoSeconds   string         `json:"videoSeconds,omitempty"`
	Size           string         `json:"size,omitempty"`
	Mode           string         `json:"mode,omitempty"`
	InputMap       map[string]any `json:"-"`
}

func ParseTaskInputMap(raw string) map[string]any {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return map[string]any{}
	}
	var input map[string]any
	if json.Unmarshal([]byte(raw), &input) != nil || input == nil {
		return map[string]any{}
	}
	return input
}

func ParseTaskExecEnvelope(raw string) TaskExecEnvelope {
	input := ParseTaskInputMap(raw)
	execRaw, _ := input[taskExecEnvelopeKey].(map[string]any)
	if execRaw == nil {
		return TaskExecEnvelope{InputMap: input}
	}
	encoded, err := json.Marshal(execRaw)
	if err != nil {
		return TaskExecEnvelope{InputMap: input}
	}
	var exec TaskExecEnvelope
	_ = json.Unmarshal(encoded, &exec)
	exec.InputMap = input
	return exec
}

func WithTaskExecEnvelope(input map[string]any, exec TaskExecEnvelope) (string, error) {
	payload := map[string]any{}
	for key, value := range input {
		if key == taskExecEnvelopeKey {
			continue
		}
		payload[key] = value
	}
	payload[taskExecEnvelopeKey] = exec
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}
