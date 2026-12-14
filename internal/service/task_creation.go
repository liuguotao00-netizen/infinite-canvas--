package service

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"mfncanvas/internal/generation"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// CreateTaskRequest 影策硬切合同：选模在 logicalModelId 或 input.config。
type CreateTaskRequest struct {
	Type                  string         `json:"type"`
	Operation             string         `json:"operation,omitempty"`
	Prompt                string         `json:"prompt"`
	LogicalModelID        string         `json:"logicalModelId,omitempty"`
	Input                 map[string]any `json:"input"`
	Source                string         `json:"source,omitempty"`
	SourceID              string         `json:"sourceId,omitempty"`
	NodeID                string         `json:"nodeId,omitempty"`
	ClientTaskID          string         `json:"clientTaskId,omitempty"`
	IdempotencyKey        string         `json:"idempotencyKey,omitempty"`
	MaxChargeMicrocredits int64          `json:"maxChargeMicrocredits,omitempty"`
}

type CreateTaskResult struct {
	Type string `json:"type"`
	Task any    `json:"task"`
}

func CreateTask(ctx context.Context, actor model.AuthUser, req CreateTaskRequest) (*CreateTaskResult, error) {
	taskType := strings.TrimSpace(req.Type)
	mode, err := createTaskMode(taskType)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	ensureTaskInputConfig(&input)
	if err := prepareVideoDraftTask(actor, &req, input); err != nil {
		return nil, err
	}

	features, err := GetFeatureAvailability()
	if err != nil {
		return nil, err
	}
	routed, input, err := resolveTaskModelSelection(actor, input, req.LogicalModelID, taskType, req.Operation, features.FrontendModelsEnabled)
	if err != nil {
		return nil, err
	}
	req.Input = input
	if mode, modeErr := createTaskMode(taskType); modeErr == nil && mode != "" {
		input["mode"] = mode
		if strings.TrimSpace(req.Operation) != "" {
			input["operation"] = strings.TrimSpace(req.Operation)
		}
	}
	if err := ValidateTaskCapability(input); err != nil {
		return nil, err
	}
	if err := requireCustomChannelsForTaskInput(actor, input); err != nil {
		return nil, err
	}

	channel, row, custom, err := resolveCreateTaskChannelModel(actor, input, routed, mode)
	if err != nil {
		return nil, err
	}
	protocol := strings.TrimSpace(row.Protocol)
	workflowExec := IsWorkflowProviderProtocol(protocol)
	if workflowExec {
		if workflowProviderFromProtocol(protocol) == "runninghub" {
			if err := RequireWorkflowPluginForUser(actor.ID, protocol); err != nil {
				return nil, err
			}
		}
	} else {
		ok, err := IsDeclarativeProtocol(protocol)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, BadAuthRequest("模型协议不可执行")
		}
	}
	if !custom {
		if err := repository.AttachChannelModelPriceTiers(&row); err != nil {
			return nil, err
		}
	}
	modelKey := strings.TrimSpace(row.ModelKey)
	identity := adminFirstNonEmpty(row.ProviderModelKey, modelKey)
	capJSON := []byte(row.CapabilityConfigJSON)
	if custom && len(capJSON) == 0 {
		if raw := customCapabilityConfigJSON(input); len(raw) > 0 {
			capJSON = raw
		}
	}
	profile, err := generation.ResolveModelCapabilityConfigForProtocol(protocol, row.Capability, capJSON, identity)
	if err != nil {
		return nil, BadAuthRequest(err.Error())
	}

	body, contentType, err := buildCreateTaskRequestBody(req, modelKey)
	if err != nil {
		return nil, err
	}

	var orderID string
	var credits float64
	refund := func(note string) { _ = RefundBilling(orderID, note) }

	if !custom && features.CreditsEnabled {
		billInput := generationInputForBilling(input)
		quoteContext := BuildBillingQuoteContext(row.Capability, billInput)
		qty := RequestedBillingQuantity(row.Capability, billInput, quoteContext)
		if qty <= 0 && strings.TrimSpace(row.Capability) == "video" {
			return nil, BadAuthRequest("缺少视频时长（seconds）")
		}
		refUsage := ReferenceVideoUsageFromInput(billInput)
		if err := validateReferenceVideoUsageForReserve(row.ReferenceVideoBilling, refUsage); err != nil {
			return nil, err
		}
		var imageInputs, imageOutputs int64
		if strings.TrimSpace(row.Capability) == "image" {
			imageOutputs = qty
			imageInputs = CountImageInputs(body, contentType)
		}
		resolution := billingResolutionLabel(row.Capability, quoteContext)
		priceTierID := ""
		if cfg, ok := input["config"].(map[string]any); ok {
			priceTierID = taskConfigString(cfg, "priceTierId")
		}
		if priceTierID == "" {
			return nil, ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
		}
		quoted, err := QuoteModelPrice(QuoteRequest{
			UserID: actor.ID, ModelKey: modelKey, ChannelID: channel.ID, PriceTierID: priceTierID, Quantity: qty,
			Resolution: resolution, Context: quoteContext,
			ImageInputs: imageInputs, ImageOutputs: imageOutputs,
			ReferenceVideoCount: refUsage.Count, ReferenceVideoSeconds: refUsage.Seconds,
		})
		if err != nil {
			return nil, ModelPriceNotConfigured("当前模型尚未配置所选规格的用户积分价格")
		}
		if req.MaxChargeMicrocredits > 0 && quoted.AmountMicrocredits > req.MaxChargeMicrocredits {
			return nil, BadAuthRequest("预估费用超过上限")
		}
		order, err := ReserveBillingForModel(actor.ID, req.IdempotencyKey, modelKey, row.Capability, channel.ID, qty, resolution, quoteContext, imageInputs, imageOutputs, refUsage.Count, refUsage.Seconds, "", "create_task:"+taskType, priceTierID)
		if err != nil {
			return nil, err
		}
		orderID = order.ID
		credits = model.MicroToCredits(order.ReservedAmountMicrocredits)
	}

	if workflowExec {
		if custom {
			return nil, BadAuthRequest("自定义渠道不支持工作流协议任务")
		}
		entry, entryErr := workflowEntryFromChannelModel(row, profile)
		if entryErr != nil {
			refund(entryErr.Error())
			return nil, entryErr
		}
		runInput := workflowRunInputFromCreateTask(req, row.Capability)
		task, execErr := ExecuteChannelModelWorkflow(ctx, actor, channel, row, entry, runInput, orderID, credits)
		if execErr != nil {
			refund(execErr.Error())
			return nil, execErr
		}
		return &CreateTaskResult{Type: taskType, Task: task}, nil
	}

	switch taskType {
	case "canvas_image", "canvas_audio", "canvas_video", "video", "canvas_text":
		task, err := enqueueUnifiedGenerationTask(enqueueUnifiedTaskInput{
			Actor: actor, Req: req, TaskType: taskType, Mode: mode, ModelKey: modelKey, OrderID: orderID,
			Routed: routed, Channel: channel, Row: row, Input: input, Body: body, ContentType: contentType, Custom: custom,
		})
		if err != nil {
			refund(err.Error())
			return nil, err
		}
		return &CreateTaskResult{Type: taskType, Task: UnifiedTaskPublicResponse(task)}, nil
	default:
		refund("不支持的任务类型")
		return nil, BadAuthRequest("不支持的任务类型")
	}
}

func createTaskMode(taskType string) (string, error) {
	switch strings.TrimSpace(taskType) {
	case "canvas_image":
		return "image", nil
	case "canvas_video", "video":
		return "video", nil
	case "canvas_audio":
		return "audio", nil
	case "canvas_text":
		return "text", nil
	default:
		return "", BadAuthRequest("不支持的任务类型")
	}
}

func buildCreateTaskRequestBody(req CreateTaskRequest, modelKey string) ([]byte, string, error) {
	// 上游 body 只带创作字段；凭证与选模字段留在 input.config，不发给供应商。
	payload := generationInputForBilling(req.Input)
	delete(payload, "config")
	payload["model"] = modelKey
	if strings.TrimSpace(req.Prompt) != "" {
		if _, ok := payload["prompt"]; !ok {
			payload["prompt"] = req.Prompt
		}
		if _, ok := payload["input"]; !ok && strings.TrimSpace(req.Type) == "canvas_audio" {
			payload["input"] = req.Prompt
		}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, "", BadAuthRequest("任务参数无效")
	}
	return raw, "application/json", nil
}

func GetTask(ctx context.Context, actor model.AuthUser, id string) (*CreateTaskResult, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, BadAuthRequest("缺少任务 ID")
	}
	if isWorkflowTaskID(id) {
		if _, err := GetWorkflowTask(ctx, actor, id); err != nil && !errors.Is(err, ErrWorkflowTaskNotFound) {
			return nil, err
		}
	}
	task, found, err := repository.GetTaskForUser(actor.ID, id)
	if err != nil {
		return nil, err
	}
	if !found || task == nil {
		return nil, BadAuthRequest("任务不存在")
	}
	return &CreateTaskResult{Type: task.Type, Task: UnifiedTaskPublicResponse(task)}, nil
}

func isWorkflowTaskID(id string) bool {
	return strings.HasPrefix(id, "wf-image-") || strings.HasPrefix(id, "wf-video-") || strings.HasPrefix(id, "wf-audio-")
}

func CancelTask(actor model.AuthUser, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return BadAuthRequest("缺少任务 ID")
	}
	task, changed, err := repository.CancelTaskForUser(actor.ID, id, actor.ID)
	if err != nil {
		return err
	}
	if task == nil {
		return BadAuthRequest("任务不存在")
	}
	if changed {
		if err := settleCancelledTaskBilling(task); err != nil {
			return err
		}
		if task.Type == "canvas_text" {
			PublishCanvasTextTerminal(actor.ID, task.ID)
		}
	}
	return nil
}

func settleCancelledTaskBilling(task *model.Task) error {
	if task == nil {
		return nil
	}
	if strings.TrimSpace(task.ProviderRequestID) != "" {
		return requestProviderCancellation(context.Background(), task)
	}
	if orderID := strings.TrimSpace(task.BillingOrderID); orderID != "" {
		_ = RefundBilling(orderID, "任务已取消")
	}
	return nil
}

func workflowEntryFromChannelModel(row model.ChannelModel, profile *generation.ModelCapabilityConfig) (model.WorkflowEntry, error) {
	if profile == nil || profile.Workflow == nil {
		return model.WorkflowEntry{}, BadAuthRequest("模型未配置工作流合同")
	}
	kind := strings.ToLower(strings.TrimSpace(profile.Workflow.Kind))
	if kind != "workflow" && kind != "app" {
		return model.WorkflowEntry{}, BadAuthRequest("工作流类型无效")
	}
	workflowID := adminFirstNonEmpty(row.ProviderModelKey, row.ModelKey)
	if workflowID == "" {
		return model.WorkflowEntry{}, BadAuthRequest("工作流标识缺失")
	}
	fields := append([]model.WorkflowFieldMapping(nil), profile.Workflow.Fields...)
	return model.WorkflowEntry{
		Provider:      workflowProviderFromProtocol(row.Protocol),
		Kind:          kind,
		WorkflowID:    workflowID,
		Title:         adminFirstNonEmpty(row.DisplayName, row.ModelKey),
		Capability:    strings.ToLower(strings.TrimSpace(row.Capability)),
		Enabled:       true,
		Fields:        fields,
		WorkflowJSON:  profile.Workflow.WorkflowJSON,
		WorkflowGraph: profile.Workflow.WorkflowGraph,
	}, nil
}

func workflowRunInputFromCreateTask(req CreateTaskRequest, capability string) WorkflowRunInput {
	in := req.Input
	if in == nil {
		in = map[string]any{}
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		if strings.TrimSpace(req.Type) == "video" {
			source = "video-workbench"
		} else {
			source = "canvas"
		}
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		prompt = workflowInputString(in["prompt"])
	}
	seconds := workflowInputString(in["seconds"])
	if seconds == "" {
		seconds = workflowInputString(in["videoSeconds"])
	}
	fieldValues, _ := in["fieldValues"].(map[string]any)
	return WorkflowRunInput{
		ExpectedCapability:    strings.ToLower(strings.TrimSpace(capability)),
		Prompt:                prompt,
		SystemPrompt:          workflowInputString(in["systemPrompt"]),
		FieldValues:           fieldValues,
		ReferenceImages:       workflowMediaList(in["referenceImages"]),
		ReferenceVideos:       workflowMediaList(in["referenceVideos"]),
		ReferenceAudios:       workflowMediaList(in["referenceAudios"]),
		Mask:                  workflowInputString(in["mask"]),
		Size:                  workflowInputString(in["size"]),
		Quality:               workflowInputString(in["quality"]),
		TransparentBackground: workflowInputBool(in["transparentBackground"]),
		Count:                 workflowInputInt(in["count"]),
		VideoSeconds:          seconds,
		VideoQuality:          adminFirstNonEmpty(workflowInputString(in["videoQuality"]), workflowInputString(in["vquality"]), workflowInputString(in["resolution"])),
		VideoGenerateAudio:    workflowInputBool(firstWorkflowInput(in, "videoGenerateAudio", "generateAudio")),
		VideoWatermark:        workflowInputBool(firstWorkflowInput(in, "videoWatermark", "watermark")),
		AudioVoice:            adminFirstNonEmpty(workflowInputString(in["audioVoice"]), workflowInputString(in["voice"])),
		AudioFormat:           adminFirstNonEmpty(workflowInputString(in["audioFormat"]), workflowInputString(in["format"])),
		AudioSpeed:            workflowInputFloat(in["audioSpeed"]),
		AudioInstructions:     workflowInputString(in["audioInstructions"]),
		Source:                source,
		SourceID:              req.SourceID,
		NodeID:                req.NodeID,
		ClientTaskID:          req.ClientTaskID,
	}
}

func firstWorkflowInput(in map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := in[key]; ok {
			return value
		}
	}
	return nil
}

func workflowInputString(value any) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(stringifyCatalogValue(value))
}

func workflowInputBool(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		text := strings.ToLower(strings.TrimSpace(typed))
		return text == "true" || text == "1"
	case float64:
		return typed != 0
	default:
		return false
	}
}

func workflowInputInt(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case json.Number:
		n, _ := typed.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(typed))
		return n
	default:
		return 0
	}
}

func workflowInputFloat(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case json.Number:
		n, _ := typed.Float64()
		return n
	case string:
		n, _ := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return n
	default:
		return 0
	}
}

func workflowMediaList(value any) []string {
	switch typed := value.(type) {
	case []string:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if strings.TrimSpace(item) != "" {
				out = append(out, strings.TrimSpace(item))
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			switch current := item.(type) {
			case string:
				if strings.TrimSpace(current) != "" {
					out = append(out, strings.TrimSpace(current))
				}
			case map[string]any:
				for _, key := range []string{"dataUrl", "url", "dataURL"} {
					if text := workflowInputString(current[key]); text != "" {
						out = append(out, text)
						break
					}
				}
			}
		}
		return out
	default:
		return nil
	}
}
