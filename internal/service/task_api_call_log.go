package service

import (
	"context"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"
)

// ensureFailedProviderAttemptLogged 任务失败时若没有管理端可见的失败日志，补写一条 INTERNAL 失败记录。
func ensureFailedProviderAttemptLogged(ctx context.Context, task *model.Task, taskErr error) {
	if task == nil || strings.TrimSpace(task.ID) == "" || taskErr == nil {
		return
	}
	hasVisibleFailure, err := repository.HasVisibleFailedAPICallLogForAttempt(*task)
	if err != nil {
		log.Printf("provider attempt log lookup failed: task_id=%s error=%v", task.ID, err)
		return
	}
	if hasVisibleFailure {
		return
	}
	now := time.Now()
	startedAt := now
	if task.StartedAt != nil && !task.StartedAt.IsZero() {
		startedAt = *task.StartedAt
	}
	path := "/task/provider-preflight"
	errorCode := "request_not_sent"
	statusCode := 0
	var httpErr protocolHTTPStatusError
	if errors.As(taskErr, &httpErr) {
		path = "/task/provider-request"
		errorCode = "provider_request_unlogged"
		statusCode = httpErr.StatusCode
	} else if strings.TrimSpace(task.ProviderRequestID) != "" {
		path = "/task/provider-state"
		errorCode = "provider_state_unlogged"
	}
	call := model.ApiCallLog{
		ID:                uuid.NewString(),
		UserID:            task.UserID,
		TraceID:           task.TraceID,
		RequestID:         task.RequestID,
		TaskID:            task.ID,
		RouteRun:          task.RouteRun,
		BillingOrderID:    task.BillingOrderID,
		Capability:        capabilityFromTaskType(task.Type),
		Operation:         task.Operation,
		Source:            "backend-task",
		RequestKind:       model.ApiCallRequestKindCreate,
		Billable:          false,
		APIFormat:         "internal",
		Method:            "INTERNAL",
		Path:              path,
		Model:             task.Model,
		Status:            model.ApiCallStatusFailed,
		StatusCode:        statusCode,
		DurationMs:        now.Sub(startedAt).Milliseconds(),
		ProviderRequestID: task.ProviderRequestID,
		ErrorCode:         errorCode,
		Error:             truncateLogText(taskErr.Error(), apiLogErrorTextLimit),
		StartedAt:         startedAt,
		CreatedAt:         now,
	}
	if task.BillingOrderID != "" {
		if order, orderErr := repository.GetBillingOrder(task.BillingOrderID); orderErr == nil && order != nil {
			call.ChannelID = order.ChannelID
		}
	}
	if channel, row, channelErr := resolveTaskChannelForLog(task); channelErr == nil {
		call.ChannelID = firstNonEmpty(call.ChannelID, channel.ID)
		call.ChannelName = channel.Name
		providerID := strings.TrimSpace(row.Protocol)
		if config, ok := parseTaskInputMap(task.InputJSON)["config"].(map[string]any); ok {
			providerID = firstNonEmpty(stringValue(config["interfaceType"]), providerID)
		}
		call.APICallProtocol = protocolAnalyticsMeta(providerID, row.ProtocolRelease, task.ProtocolBindingJSON)
	}
	if call.Capability == "video" || call.Capability == "image" || call.Capability == "audio" {
		input, ok := generationInputFromTask(task)
		if ok {
			snapshot := buildGenerationSnapshot(call.ID, input)
			call.GenerationContentJSON = encodeGenerationSnapshot(snapshot)
		}
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := LogAPICall(ctx, call); err != nil {
		log.Printf("provider attempt log write failed: task_id=%s error=%v", task.ID, err)
	}
}

func resolveTaskChannelForLog(task *model.Task) (model.ModelChannel, model.ChannelModel, error) {
	exec := parseTaskExecEnvelope(task.InputJSON)
	channel, row, err := resolveUnifiedTaskChannel(task.UserID, parseTaskInputMap(task.InputJSON), exec)
	return channel, row, err
}
