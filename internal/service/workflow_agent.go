package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

func DraftCreativeWorkflow(ctx context.Context, request WorkflowAgentDraftRequest) (WorkflowAgentDraftResponse, error) {
	startedAt := time.Now()
	user, ok := UserFromContext(ctx)
	if !ok || user.ID == "" {
		return WorkflowAgentDraftResponse{}, safeMessageError{message: MsgLoginRequired}
	}
	prompt := strings.TrimSpace(request.Prompt)
	if prompt == "" {
		return WorkflowAgentDraftResponse{}, safeMessageError{message: "请输入工作流需求"}
	}

	modelName, err := workflowDraftModel(request.Model)
	if err != nil {
		return WorkflowAgentDraftResponse{}, err
	}
	if request.ChannelMode == "local" {
		if !UserCanUseLocalModelChannel(user) {
			return WorkflowAgentDraftResponse{}, safeMessageError{message: MsgLocalChannelDenied}
		}
	} else if !UserCanUseRemoteModelChannel(user) {
		return WorkflowAgentDraftResponse{}, safeMessageError{message: MsgLoginRequired}
	}
	channel, err := workflowDraftChannel(user.ID, request, modelName)
	if err != nil {
		return WorkflowAgentDraftResponse{}, err
	}

	credits := 0.0
	var billingOrder *model.BillingOrder
	if request.ChannelMode != "local" {
		actor := model.AuthUser{ID: user.ID, Role: user.Role}
		resolved, resolveErr := resolveSystemChannelModelSelection(actor, map[string]any{"config": map[string]any{"channelId": channel.ID, "model": modelName}}, "text", "")
		if resolveErr != nil {
			return WorkflowAgentDraftResponse{}, resolveErr
		}
		config, _ := resolved["config"].(map[string]any)
		priceTierID := taskConfigString(config, "priceTierId")
		order, reserveErr := ReserveBillingForModel(user.ID, "", modelName, "text", channel.ID, 1, nil, 0, 0, 0, 0, "", "workflow_agent", priceTierID)
		if reserveErr != nil {
			return WorkflowAgentDraftResponse{}, reserveErr
		}
		billingOrder = order
		credits = model.MicroToCredits(order.ReservedAmountMicrocredits)
	}
	refundCredits := func() {
		if billingOrder != nil {
			_ = RefundBilling(billingOrder.ID, "工作流 Agent 失败退款")
		}
	}
	settleCredits := func(responseBody []byte) {
		if billingOrder == nil {
			return
		}
		if billingOrder.BillingMode == model.BillingModeToken {
			_ = RecordBillingTokenUsage(billingOrder.ID, responseBody)
		}
		_ = SettleBillingOrder(billingOrder.ID)
	}

	messages := workflowAgentMessages(prompt, request.References)
	body, _ := json.Marshal(map[string]any{
		"model":       modelName,
		"messages":    messages,
		"temperature": 0.2,
	})
	upstreamPath := "/chat/completions"
	if IsGeminiChannel(channel) {
		body = GeminiMessagesRequestBody(modelName, messages)
		body, _ = StripGeminiModelField(body, "application/json")
		upstreamPath = GeminiModelActionPath(modelName, "generateContent")
	}
	requestLogBody := string(body)
	if IsGeminiChannel(channel) && len(request.References) > 0 {
		requestLogBody = "[redacted Gemini workflow request]"
	}

	httpRequest, err := http.NewRequest(
		http.MethodPost,
		BuildModelChannelURL(channel, upstreamPath),
		bytes.NewReader(body),
	)
	if err != nil {
		refundCredits()
		return WorkflowAgentDraftResponse{}, err
	}
	SetModelChannelAuthHeader(httpRequest, channel)
	httpRequest.Header.Set("Content-Type", "application/json")

	traceCtx := withWorkflowAgentLogMeta(ctx, user, channel, modelName, billingOrder, credits)
	client := &http.Client{Timeout: time.Duration(maxInt(channel.Timeout, 600)) * time.Second}
	response, err := client.Do(httpRequest.WithContext(traceCtx))
	if err != nil {
		refundCredits()
		LogUpstreamCall(traceCtx, model.ApiCallLog{
			UserID:          user.ID,
			UserDisplayName: user.Username,
			Source:          "workflow",
			Path:            "/workflows/agent-draft",
			Method:          http.MethodPost,
			Model:           modelName,
			ChannelID:       channel.ID,
			ChannelName:     channel.Name,
			Capability:      "text",
			RequestKind:     model.ApiCallRequestKindCreate,
			StatusCode:      0,
			DurationMs:      time.Since(startedAt).Milliseconds(),
			RequestBody:     requestLogBody,
			Error:           err.Error(),
			Billable:        false,
		})
		return WorkflowAgentDraftResponse{}, err
	}
	defer response.Body.Close()

	responseBody, _ := io.ReadAll(response.Body)
	if response.StatusCode >= http.StatusBadRequest {
		refundCredits()
		LogUpstreamCall(traceCtx, model.ApiCallLog{
			UserID:          user.ID,
			UserDisplayName: user.Username,
			Source:          "workflow",
			Path:            "/workflows/agent-draft",
			Method:          http.MethodPost,
			Model:           modelName,
			ChannelID:       channel.ID,
			ChannelName:     channel.Name,
			Capability:      "text",
			RequestKind:     model.ApiCallRequestKindCreate,
			StatusCode:      response.StatusCode,
			DurationMs:      time.Since(startedAt).Milliseconds(),
			RequestBody:     requestLogBody,
			ResponseBody:    string(responseBody),
			Error:           string(responseBody),
			Billable:        false,
		})
		return WorkflowAgentDraftResponse{}, readChannelError(string(responseBody), "工作流 Agent 请求失败")
	}

	content := extractChatMessage(string(responseBody))
	if IsGeminiChannel(channel) {
		content = GeminiResponseText(responseBody)
	}
	draft, warnings, err := normalizeWorkflowDraft(content)
	if err != nil {
		refundCredits()
		LogUpstreamCall(traceCtx, model.ApiCallLog{
			UserID:          user.ID,
			UserDisplayName: user.Username,
			Source:          "workflow",
			Path:            "/workflows/agent-draft",
			Method:          http.MethodPost,
			Model:           modelName,
			ChannelID:       channel.ID,
			ChannelName:     channel.Name,
			Capability:      "text",
			RequestKind:     model.ApiCallRequestKindCreate,
			StatusCode:      response.StatusCode,
			DurationMs:      time.Since(startedAt).Milliseconds(),
			RequestBody:     requestLogBody,
			ResponseBody:    string(responseBody),
			Error:           err.Error(),
			Billable:        false,
		})
		return WorkflowAgentDraftResponse{}, err
	}

	settleCredits(responseBody)
	LogUpstreamCall(traceCtx, model.ApiCallLog{
		UserID:          user.ID,
		UserDisplayName: user.Username,
		Source:          "workflow",
		Path:            "/workflows/agent-draft",
		Method:          http.MethodPost,
		Model:           modelName,
		ChannelID:       channel.ID,
		ChannelName:     channel.Name,
		Capability:      "text",
		RequestKind:     model.ApiCallRequestKindCreate,
		StatusCode:      response.StatusCode,
		DurationMs:      time.Since(startedAt).Milliseconds(),
		RequestBody:     requestLogBody,
		ResponseBody:    string(responseBody),
		Billable:        false,
	})
	return WorkflowAgentDraftResponse{Draft: draft, Warnings: warnings, Model: modelName}, nil
}

func withWorkflowAgentLogMeta(ctx context.Context, user model.AuthUser, channel model.ModelChannel, modelName string, order *model.BillingOrder, credits float64) context.Context {
	meta := providerAnalyticsContext{
		UserID:          user.ID,
		UserDisplayName: user.Username,
		ChannelID:       channel.ID,
		ChannelName:     channel.Name,
		Model:           modelName,
		Capability:      "text",
	}
	if order != nil {
		meta.BillingOrderID = order.ID
	}
	_ = credits
	return withProviderAnalytics(ctx, meta)
}

func workflowDraftModel(modelName string) (string, error) {
	modelName = strings.TrimSpace(modelName)
	if modelName != "" {
		return modelName, nil
	}
	settings, err := repository.GetSettings()
	if err != nil {
		return "", err
	}
	normalized := normalizeSettings(settings)
	if strings.TrimSpace(normalized.Public.ModelChannel.DefaultTextModel) != "" {
		return strings.TrimSpace(normalized.Public.ModelChannel.DefaultTextModel), nil
	}
	if strings.TrimSpace(normalized.Public.ModelChannel.DefaultModel) != "" {
		return strings.TrimSpace(normalized.Public.ModelChannel.DefaultModel), nil
	}
	channels, err := LoadSystemChannels()
	if err != nil {
		return "", err
	}
	channels, err = hydrateChannelsFromChannelModels(channels)
	if err != nil {
		return "", err
	}
	for _, channel := range channels {
		for _, model := range channel.Models {
			if strings.TrimSpace(model) != "" {
				return strings.TrimSpace(model), nil
			}
		}
	}
	return "", safeMessageError{message: "请先配置文本模型"}
}

func workflowDraftChannel(userID string, request WorkflowAgentDraftRequest, modelName string) (model.ModelChannel, error) {
	if request.ChannelMode == "local" {
		return SelectUserLocalModelChannelForModel(userID, modelName, strings.TrimSpace(request.ChannelID))
	}
	return SelectModelChannel(modelName)
}

func workflowAgentMessages(prompt string, references []string) []map[string]any {
	systemPrompt := ""
	if settings, err := repository.GetSettings(); err == nil {
		normalized := normalizeSettings(settings)
		systemPrompt = strings.TrimSpace(normalized.Public.ModelChannel.SystemPrompts.WorkflowAgent)
	}
	if systemPrompt == "" {
		systemPrompt = "你是一个创意工作流设计助手。根据用户描述生成一个JSON格式的工作流模板。"
	}

	messages := []map[string]any{{"role": "system", "content": systemPrompt}}
	var content []map[string]any
	content = append(content, map[string]any{"type": "text", "text": prompt})
	for _, dataURL := range references {
		dataURL = strings.TrimSpace(dataURL)
		if strings.HasPrefix(dataURL, "data:image/") {
			content = append(content, map[string]any{
				"type":      "image_url",
				"image_url": map[string]string{"url": dataURL},
			})
		}
	}
	if len(content) == 1 {
		messages = append(messages, map[string]any{"role": "user", "content": prompt})
	} else {
		messages = append(messages, map[string]any{"role": "user", "content": content})
	}
	return messages
}

func extractChatMessage(responseBody string) string {
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal([]byte(responseBody), &result); err != nil {
		return responseBody
	}
	if len(result.Choices) > 0 {
		return result.Choices[0].Message.Content
	}
	return responseBody
}

func normalizeWorkflowDraft(content string) (any, []string, error) {
	content = strings.TrimSpace(content)
	jsonStart := strings.Index(content, "{")
	if jsonStart < 0 {
		jsonStart = strings.Index(content, "[")
	}
	if jsonStart >= 0 {
		content = content[jsonStart:]
	}
	jsonEnd := strings.LastIndex(content, "}")
	if bracketEnd := strings.LastIndex(content, "]"); bracketEnd > jsonEnd {
		jsonEnd = bracketEnd
	}
	if jsonEnd >= 0 {
		content = content[:jsonEnd+1]
	}

	var draft map[string]any
	if err := json.Unmarshal([]byte(content), &draft); err != nil {
		return nil, nil, safeMessageError{message: "工作流 Agent 返回内容格式异常，请重试"}
	}

	warnings := []string{}
	draft["catalog"] = model.WorkflowCatalogPersonal

	// Sanitize variable keys: enforce [a-zA-Z0-9_-]
	if variables, ok := draft["variables"].([]any); ok {
		for i, v := range variables {
			if vmap, ok := v.(map[string]any); ok {
				if key, ok := vmap["key"].(string); ok {
					vmap["key"] = sanitizeVariableKey(key)
				}
				variables[i] = vmap
			}
		}
		draft["variables"] = variables
	}

	return draft, warnings, nil
}

func sanitizeVariableKey(key string) string {
	var result strings.Builder
	for _, r := range key {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			result.WriteRune(r)
		} else {
			result.WriteRune('_')
		}
	}
	out := result.String()
	if out == "" {
		return "var"
	}
	return out
}

func readChannelError(body string, fallback string) safeMessageError {
	var payload struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err == nil {
		if strings.TrimSpace(payload.Error.Message) != "" {
			return safeMessageError{message: payload.Error.Message}
		}
		if strings.TrimSpace(payload.Msg) != "" {
			return safeMessageError{message: payload.Msg}
		}
	}
	return safeMessageError{message: fallback}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
