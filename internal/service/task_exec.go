package service

import (
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

const taskExecEnvelopeKey = "_exec"

// taskExecEnvelope 存在 InputJSON 里，供 worker 重建提交/回查所需字段。
type taskExecEnvelope struct {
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

func parseTaskInputMap(raw string) map[string]any {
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

func parseTaskExecEnvelope(raw string) taskExecEnvelope {
	input := parseTaskInputMap(raw)
	execRaw, _ := input[taskExecEnvelopeKey].(map[string]any)
	if execRaw == nil {
		return taskExecEnvelope{}
	}
	encoded, err := json.Marshal(execRaw)
	if err != nil {
		return taskExecEnvelope{}
	}
	var exec taskExecEnvelope
	_ = json.Unmarshal(encoded, &exec)
	return exec
}

func withTaskExecEnvelope(input map[string]any, exec taskExecEnvelope) (string, error) {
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

type enqueueUnifiedTaskInput struct {
	Actor    model.AuthUser
	Req      CreateTaskRequest
	TaskType string
	Mode     string
	ModelKey string
	OrderID  string
	Channel  model.ModelChannel
	Row      model.ChannelModel
	Input    map[string]any
	Custom   bool
	Routed   *RoutedTaskSelection
}

func enqueueUnifiedGenerationTask(in enqueueUnifiedTaskInput) (*model.Task, error) {
	encoded, err := json.Marshal(in.Input)
	if err != nil {
		return nil, BadAuthRequest("任务参数无效")
	}
	if err := AdmitMediaTaskCreate(in.Actor.ID, int64(len(encoded)+len(in.Req.Prompt)+4096)); err != nil {
		return nil, err
	}
	source := strings.TrimSpace(in.Req.Source)
	if source == "" {
		switch in.TaskType {
		case "video":
			source = "video-workbench"
		default:
			source = "canvas"
		}
	}
	userChannelID := ""
	channelID := in.Channel.ID
	if in.Custom {
		channelID = ""
		userChannelID = matchUserLocalChannelID(in.Actor.ID, in.Channel.BaseURL, in.ModelKey)
	}
	billInput := generationInputForBilling(in.Input)
	exec := taskExecEnvelope{
		ChannelID:      channelID,
		UserChannelID:  userChannelID,
		ChannelName:    in.Channel.Name,
		ChannelModelID: in.Row.ID,
		ModelKey:       in.ModelKey,
		Custom:         in.Custom,
		Source:         source,
		SourceID:       strings.TrimSpace(in.Req.SourceID),
		NodeID:         strings.TrimSpace(in.Req.NodeID),
		ClientTaskID:   strings.TrimSpace(in.Req.ClientTaskID),
		Stream:         in.TaskType == "canvas_text" && canvasTextInputWantsStream(in.Input),
		Capability:     strings.TrimSpace(in.Row.Capability),
		Protocol:       strings.TrimSpace(in.Row.Protocol),
		VideoSeconds:   stringifyCatalogValue(billInput["videoSeconds"]),
		Size:           stringifyCatalogValue(billInput["size"]),
		Mode:           in.Mode,
	}
	inputJSON, err := withTaskExecEnvelope(in.Input, exec)
	if err != nil {
		return nil, BadAuthRequest("任务参数无效")
	}
	binding := ""
	if !in.Custom && !IsWorkflowProviderProtocol(in.Row.Protocol) {
		binding, err = captureTaskProtocolBinding(in.Input, &in.Row)
		if err != nil {
			return nil, err
		}
	}
	taskID := firstNonEmpty(in.Req.ClientTaskID, "task_"+uuid.NewString())
	provider := strings.TrimSpace(in.Row.Protocol)
	modelName := in.ModelKey
	if in.Routed != nil && in.Routed.Routed != nil {
		provider = "managed"
		modelName = in.Routed.Routed.LogicalModel.Code
	}
	task := &model.Task{
		ID:                  taskID,
		TraceID:             uuid.NewString(),
		RequestID:           uuid.NewString(),
		UserID:              in.Actor.ID,
		ProjectID:           strings.TrimSpace(in.Req.SourceID),
		Type:                in.TaskType,
		Status:              model.TaskStatusQueued,
		Prompt:              in.Req.Prompt,
		Operation:           strings.TrimSpace(in.Req.Operation),
		Provider:            provider,
		Model:               modelName,
		BillingOrderID:      in.OrderID,
		ChannelModelID:      in.Row.ID,
		ProtocolBindingJSON: binding,
		InputJSON:           inputJSON,
		RouteRun:            1,
	}
	if in.Routed != nil && in.Routed.Routed != nil {
		task.LogicalModelID = in.Routed.Routed.LogicalModel.ID
		task.LogicalModelRevisionID = in.Routed.Routed.Revision.ID
		task.RouteID = in.Routed.Routed.Route.ID
	}
	if err := repository.CreateTask(task); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.OrderID) != "" {
		_ = repository.UpdateBillingOrderTaskID(in.OrderID, task.ID)
		_ = MarkBillingRunning(in.OrderID, task.ID)
	}
	wakeTaskDispatcher()
	return task, nil
}
