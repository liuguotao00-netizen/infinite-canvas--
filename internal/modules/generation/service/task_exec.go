package service

import (
	"encoding/json"

	"strings"
)

const taskExecEnvelopeKey = "_exec"

// taskExecEnvelope 存在 InputJSON 里，供 worker 重建提交/回查所需字段。
type TaskExecEnvelope struct {
	ChannelID      string `json:"channelId,omitempty"`
	UserChannelID  string `json:"userChannelId,omitempty"`
	ChannelName    string `json:"channelName,omitempty"`
	ChannelModelID string `json:"channelModelId,omitempty"`
	ModelKey       string `json:"modelKey"`
	Custom         bool   `json:"custom"`
	Source         string `json:"source,omitempty"`
	SourceID       string `json:"sourceId,omitempty"`
	NodeID         string `json:"nodeId,omitempty"`
	ClientTaskID   string `json:"clientTaskId,omitempty"`
	Stream         bool   `json:"stream,omitempty"`
	Capability     string `json:"capability,omitempty"`
	Protocol       string `json:"protocol,omitempty"`
	VideoSeconds   string `json:"videoSeconds,omitempty"`
	Size           string `json:"size,omitempty"`
	Mode           string `json:"mode,omitempty"`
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
		return TaskExecEnvelope{}
	}
	encoded, err := json.Marshal(execRaw)
	if err != nil {
		return TaskExecEnvelope{}
	}
	var exec TaskExecEnvelope
	_ = json.Unmarshal(encoded, &exec)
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
