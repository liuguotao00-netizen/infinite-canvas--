package application

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	logsdto "mfncanvas/internal/modules/logs/dto"
	logsrepository "mfncanvas/internal/modules/logs/repository"
	logssvc "mfncanvas/internal/modules/logs/service"
	kernel "mfncanvas/internal/platform/kernel"
)

// EnsureFailedProviderAttemptLogged 任务失败时若没有管理端可见的失败日志，补写一条 INTERNAL 失败记录。
func (svc Service) EnsureFailedProviderAttemptLogged(store *gorm.DB, ctx context.Context, task TaskInfo, taskErr error) {
	if strings.TrimSpace(task.ID) == "" || taskErr == nil {
		return
	}
	hasVisibleFailure, err := logsrepository.NewStore(store).HasVisibleFailedAPICallLogForAttempt(task.ID, task.BillingOrderID, task.RouteRun, task.StartedAt)
	if err != nil {
		slog.Warn(fmt.Sprintf("provider attempt log lookup failed: task_id=%s error=%v", task.ID, err))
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
	info := TaskErrorInfo{Path: "/task/provider-preflight", ErrorCode: "request_not_sent"}
	if svc.deps.ClassifyTaskError != nil {
		info = svc.deps.ClassifyTaskError(taskErr)
	} else if strings.TrimSpace(task.ProviderRequestID) != "" {
		info.Path = "/task/provider-state"
		info.ErrorCode = "provider_state_unlogged"
	}
	capability := ""
	if svc.deps.CapabilityFromTaskType != nil {
		capability = svc.deps.CapabilityFromTaskType(task.Type)
	}
	call := logsdto.ApiCallLog{
		ID:                uuid.NewString(),
		UserID:            task.UserID,
		TraceID:           task.TraceID,
		RequestID:         task.RequestID,
		TaskID:            task.ID,
		RouteRun:          task.RouteRun,
		BillingOrderID:    task.BillingOrderID,
		Capability:        capability,
		Operation:         task.Operation,
		Source:            "backend-task",
		RequestKind:       logsdto.ApiCallRequestKindCreate,
		Billable:          false,
		APIFormat:         "internal",
		Method:            "INTERNAL",
		Path:              info.Path,
		Model:             task.Model,
		Status:            logsdto.ApiCallStatusFailed,
		StatusCode:        info.StatusCode,
		DurationMs:        now.Sub(startedAt).Milliseconds(),
		ProviderRequestID: task.ProviderRequestID,
		ErrorCode:         info.ErrorCode,
		Error:             logssvc.TruncateLogText(taskErr.Error(), logssvc.ApiLogErrorTextLimit),
		StartedAt:         startedAt,
		CreatedAt:         now,
	}
	if task.BillingOrderID != "" && svc.deps.BillingOrdersByIDs != nil {
		if orders, orderErr := svc.deps.BillingOrdersByIDs(store, []string{task.BillingOrderID}); orderErr == nil {
			if order, ok := orders[task.BillingOrderID]; ok {
				call.ChannelID = order.ChannelID
			}
		}
	}
	if config, ok := svc.requireTaskInputMap(task.InputJSON)["config"].(map[string]any); ok {
		call.ChannelID = kernel.FirstNonBlankRaw(call.ChannelID, stringValue(config["channelId"]))
		providerID := stringValue(config["interfaceType"])
		release := stringValue(config["protocolRelease"])
		call.APICallProtocol = svc.protocolAnalyticsMeta(providerID, release, task.ProtocolBindingJSON)
	}
	if call.Capability == "video" || call.Capability == "image" || call.Capability == "audio" {
		input, ok := svc.generationInputFromTask(task)
		if ok {
			snapshot := svc.buildGenerationSnapshot(call.ID, input)
			call.GenerationContentJSON = logssvc.EncodeGenerationSnapshot(snapshot)
		}
	}
	ctx = kernel.EnsureContext(ctx)
	if err := svc.LogAPICall(store, ctx, call); err != nil {
		slog.Warn(fmt.Sprintf("provider attempt log write failed: task_id=%s error=%v", task.ID, err))
	}
}

func stringValue(value any) string {
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text)
	}
	return ""
}
