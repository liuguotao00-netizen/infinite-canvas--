package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	billingdto "mfncanvas/internal/modules/billing/dto"
	generationdto "mfncanvas/internal/modules/generation/dto"
	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/protocol"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// QueryBillingTask 按任务只读查询上游或已落库终态，不改 tasks/billing 行。
func (svc Service) QueryBillingTask(ctx context.Context, req generationsvc.TaskQueryRequest) (generationsvc.TaskQueryResult, error) {
	ctx = kernel.EnsureContext(ctx)
	task, err := generationrepository.NewStore(svc.store).GetTask(strings.TrimSpace(req.TaskID))
	if err != nil {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryFailed, Message: "读取任务失败"}, nil
	}
	if task == nil {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryFailed, Message: "任务不存在"}, nil
	}
	if strings.TrimSpace(req.UserID) != "" && task.UserID != strings.TrimSpace(req.UserID) {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryUnauthorized, Message: "无权查询该任务"}, nil
	}
	kind := strings.TrimSpace(req.ExecutionKind)
	if kind == "" {
		kind = strings.TrimSpace(task.ExecutionKind)
	}
	if kind == generationdto.ExecutionKindWorkflow || kind == generationdto.ExecutionKindAgentDraft {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryUnsupported, Message: "工作流与草稿由 workflows 执行器查单"}, nil
	}
	return svc.queryStandardBillingTask(ctx, task, req)
}

func (svc Service) queryStandardBillingTask(ctx context.Context, task *generationdto.Task, req generationsvc.TaskQueryRequest) (generationsvc.TaskQueryResult, error) {
	providerID := generationsvc.RealProviderRequestID(task.ID, kernel.FirstNonBlankRaw(req.ProviderRequestID, task.ProviderRequestID))
	if generationsvc.TaskStatusTerminal(string(task.Status)) {
		if strings.TrimSpace(task.SettlementEvidenceJSON) != "" || providerID == "" {
			return persistedTaskQueryResult(task, providerID), nil
		}
	}
	if providerID == "" {
		if generationsvc.TaskStatusTerminal(string(task.Status)) {
			return persistedTaskQueryResult(task, ""), nil
		}
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryPending, Message: "任务尚未绑定真实上游请求号"}, nil
	}

	ctx, input, adapter, protocolID, rebuildErr := svc.rebuildTaskProtocolExecution(ctx, task)
	if rebuildErr != nil {
		if generationsvc.TaskStatusTerminal(string(task.Status)) {
			return persistedTaskQueryResult(task, providerID), nil
		}
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryFailed, ProviderRequestID: providerID, Message: "无法还原任务协议输入"}, nil
	}
	if adapter == nil || strings.TrimSpace(adapter.Metadata().Poll) == "" {
		if generationsvc.TaskStatusTerminal(string(task.Status)) {
			return persistedTaskQueryResult(task, providerID), nil
		}
		return generationsvc.TaskQueryResult{
			Kind: generationsvc.TaskQueryUnsupported, ProviderRequestID: providerID,
			Message: "当前协议不支持只读查单",
		}, nil
	}
	ok, declErr := svc.isDeclarativeProtocol(kernel.FirstNonBlankRaw(protocolID, adapter.Metadata().ID))
	if declErr != nil {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryFailed, ProviderRequestID: providerID, Message: "协议注册表不可用"}, nil
	}
	if !ok {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryUnsupported, ProviderRequestID: providerID, Message: "当前协议不支持只读查单"}, nil
	}

	state, pollErr := svc.pollDeclarativeProtocolTask(svc.store, ctx, input, adapter, protocolRequestFromInput(input), providerID)
	if pollErr != nil {
		return mapProtocolQueryError(providerID, pollErr), nil
	}
	return svc.mapStandardPollQuery(task, providerID, adapter, state), nil
}

func (svc Service) mapStandardPollQuery(task *generationdto.Task, providerID string, adapter protocol.Adapter, state protocol.PollResult) generationsvc.TaskQueryResult {
	mode := ""
	if task != nil {
		mode, _ = generationsvc.CreateTaskMode(task.Type)
	}
	switch state.Status {
	case protocol.StatusSucceeded:
		if !generationsvc.ProtocolResultReady(mode, state.Result, adapter) {
			return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryPending, ProviderRequestID: providerID, Message: "上游结果尚未就绪"}
		}
		evidence := svc.queryEvidenceFromTask(task, providerID)
		evidence.UpstreamSucceeded = true
		evidence.ProviderSubmitted = true
		evidence.SubmissionOutcome = billingdto.SubmissionOutcomeAccepted
		evidence.Delivered = task != nil && strings.TrimSpace(task.ResultJSON) != ""
		svc.fillQueryUsageEvidence(task, state.Result, &evidence)
		return generationsvc.TaskQueryResult{
			Kind: generationsvc.TaskQueryTerminal, Status: string(taskstate.TaskStatusSucceeded),
			ProviderRequestID: providerID, Evidence: evidence,
		}
	case protocol.StatusFailed:
		evidence := svc.queryEvidenceFromTask(task, providerID)
		evidence.UpstreamFailed = true
		evidence.ProviderSubmitted = true
		evidence.SubmissionOutcome = billingdto.SubmissionOutcomeAccepted
		evidence.Summary = strings.TrimSpace(state.Message)
		return generationsvc.TaskQueryResult{
			Kind: generationsvc.TaskQueryTerminal, Status: string(taskstate.TaskStatusFailed),
			ProviderRequestID: providerID, Evidence: evidence,
		}
	case protocol.StatusCancelled:
		evidence := svc.queryEvidenceFromTask(task, providerID)
		evidence.ProviderSubmitted = true
		evidence.SubmissionOutcome = billingdto.SubmissionOutcomeAccepted
		evidence.Summary = strings.TrimSpace(state.Message)
		return generationsvc.TaskQueryResult{
			Kind: generationsvc.TaskQueryTerminal, Status: string(taskstate.TaskStatusCancelled),
			ProviderRequestID: providerID, Evidence: evidence,
		}
	default:
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryPending, ProviderRequestID: providerID, Message: "上游任务状态未决"}
	}
}

func (svc Service) queryEvidenceFromTask(task *generationdto.Task, providerID string) generationsvc.TaskQueryEvidence {
	base := svc.baseSettlementEvidence(svc.store, task)
	if providerID != "" {
		base.ProviderRequestID = providerID
	} else if task != nil {
		base.ProviderRequestID = generationsvc.RealProviderRequestID(task.ID, task.ProviderRequestID)
	}
	return generationsvc.DecodeTaskQueryEvidence(billingdto.EncodeSettlementEvidence(base))
}

func (svc Service) fillQueryUsageEvidence(task *generationdto.Task, result *protocol.Result, evidence *generationsvc.TaskQueryEvidence) {
	if evidence == nil {
		return
	}
	capability := evidence.Capability
	if capability == "" && task != nil {
		capability = taskCapability(task.Type, "")
	}
	if result != nil && len(result.Usage) > 0 {
		raw, err := json.Marshal(map[string]any{"usage": result.Usage})
		if err == nil {
			usage := svc.tokenUsageEvidence(raw, capability)
			if usage != nil {
				evidence.TokenUsage = &generationsvc.TaskQueryTokenUsage{
					InputTokens: usage.InputTokens, OutputTokens: usage.OutputTokens,
					CachedTokens: usage.CachedTokens, CacheWriteTokens: usage.CacheWriteTokens,
					Available: usage.Available, Source: usage.Source, Error: usage.Error,
				}
			}
		}
		if seconds := usagePositiveSeconds(result.Usage, "outputDurationSeconds", "duration", "videoSeconds"); seconds > 0 && evidence.VideoSeconds == 0 {
			evidence.VideoSeconds = seconds
		}
		if ms := usagePositiveSeconds(result.Usage, "final_duration_ms", "durationMs", "audioDurationMs"); ms > 0 && evidence.AudioDurationMs == 0 {
			evidence.AudioDurationMs = ms
			evidence.AudioEvidenceSource = billingdto.AudioEvidenceMetadata
		}
	}
	if task != nil && task.Type == "canvas_audio" && evidence.AudioDurationMs == 0 && strings.TrimSpace(task.ResultJSON) != "" {
		ms, source, errMsg := evidenceFromPersistedResult(task)
		evidence.AudioDurationMs, evidence.AudioEvidenceSource, evidence.AudioEvidenceError = ms, source, errMsg
	}
}

func persistedTaskQueryResult(task *generationdto.Task, providerID string) generationsvc.TaskQueryResult {
	evidence := generationsvc.DecodeTaskQueryEvidence("")
	if task != nil {
		evidence = generationsvc.DecodeTaskQueryEvidence(task.SettlementEvidenceJSON)
		if providerID == "" {
			providerID = generationsvc.RealProviderRequestID(task.ID, task.ProviderRequestID)
		}
		if evidence.ProviderRequestID == "" {
			evidence.ProviderRequestID = providerID
		}
		if evidence.Delivered == false && strings.TrimSpace(task.ResultJSON) != "" && task.Status == taskstate.TaskStatusSucceeded {
			evidence.Delivered = true
		}
	}
	status := ""
	if task != nil {
		status = string(task.Status)
	}
	return generationsvc.TaskQueryResult{
		Kind: generationsvc.TaskQueryTerminal, Status: status, ProviderRequestID: providerID, Evidence: evidence,
	}
}

func mapProtocolQueryError(providerID string, err error) generationsvc.TaskQueryResult {
	var httpErr generationsvc.ProtocolHTTPStatusError
	if errors.As(err, &httpErr) && (httpErr.StatusCode == 401 || httpErr.StatusCode == 403) {
		return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryUnauthorized, ProviderRequestID: providerID, Message: "无权查询上游任务"}
	}
	return generationsvc.TaskQueryResult{Kind: generationsvc.TaskQueryFailed, ProviderRequestID: providerID, Message: "任务查单失败"}
}

func usagePositiveSeconds(usage map[string]any, keys ...string) int64 {
	for _, key := range keys {
		if usage == nil {
			return 0
		}
		switch value := usage[key].(type) {
		case float64:
			if value > 0 {
				return int64(value)
			}
		case int64:
			if value > 0 {
				return value
			}
		case int:
			if value > 0 {
				return int64(value)
			}
		case json.Number:
			if n, err := value.Int64(); err == nil && n > 0 {
				return n
			}
		}
	}
	return 0
}
