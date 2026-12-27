package application

import (
	"context"
	"encoding/json"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// snapshotWithProjection 读取同一时刻的事件水位、工具调用与当前等待指针，生成带版本化投影的公开快照。
// 读取期间若有新事件提交则重读，保证 projection.eventWatermark == latestEventSeq。
func (s *Service) snapshotWithProjection(ctx context.Context, run *agentdto.AgentRun) (agentdto.RunSnapshot, error) {
	if run == nil {
		return agentdto.RunSnapshot{}, nil
	}
	var latestSeq int64
	var calls []agentdto.AgentToolCall
	var waiting *agentmodel.WaitingCall
	var usages []agentdto.RunContextUsageProjection
	consistent := false
	for attempt := 0; attempt < 4; attempt++ {
		seq, err := s.store.LatestEventSequence(ctx, run.ID)
		if err != nil {
			return agentdto.RunSnapshot{}, err
		}
		loadedCalls, err := s.store.ListToolCallsByRun(ctx, run.ID)
		if err != nil {
			return agentdto.RunSnapshot{}, err
		}
		var loadedWaiting *agentmodel.WaitingCall
		if strings.TrimSpace(run.WaitingCallID) != "" {
			w, found, waitErr := s.store.GetWaitingCallByID(ctx, run.WaitingCallID)
			if waitErr != nil {
				return agentdto.RunSnapshot{}, waitErr
			}
			if found && w != nil && w.RunID == run.ID {
				loadedWaiting = w
			}
		}
		loadedUsages, err := s.store.ContextUsagesUpTo(ctx, run.ID, seq)
		if err != nil {
			return agentdto.RunSnapshot{}, err
		}
		after, err := s.store.LatestEventSequence(ctx, run.ID)
		if err != nil {
			return agentdto.RunSnapshot{}, err
		}
		latestSeq, calls, waiting, usages = seq, loadedCalls, loadedWaiting, loadedUsages
		if after == seq {
			consistent = true
			break
		}
	}
	snapshot := runSnapshot(run, latestSeq)
	if consistent {
		snapshot.Projection = buildRunProjection(latestSeq, calls, waiting, usages)
	}
	return snapshot, nil
}

func buildRunProjection(latestSeq int64, calls []agentdto.AgentToolCall, waiting *agentmodel.WaitingCall, usages []agentdto.RunContextUsageProjection) *agentdto.RunSnapshotProjection {
	tools := make([]agentdto.RunToolProjection, 0, len(calls))
	for _, call := range calls {
		kind, payload, ok := buildToolProjectionEntry(call, waiting)
		if !ok {
			continue
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			continue
		}
		tools = append(tools, agentdto.RunToolProjection{Kind: kind, Payload: raw})
	}
	projectedUsage := make([]agentdto.RunContextUsageProjection, 0, 2)
	seenScopes := map[string]bool{}
	for _, record := range usages {
		if record.Sequence <= 0 || record.Sequence > latestSeq {
			continue
		}
		scope := record.Payload.Scope
		if scope != agentdto.ContextUsageScopeModelInput && scope != agentdto.ContextUsageScopeSession {
			continue
		}
		if seenScopes[scope] {
			continue
		}
		seenScopes[scope] = true
		projectedUsage = append(projectedUsage, record)
	}
	projection := &agentdto.RunSnapshotProjection{
		Version:        agentdto.SnapshotProjectionVersion,
		EventWatermark: latestSeq,
		Tools:          tools,
		ContextUsage:   projectedUsage,
	}
	if waiting != nil && (waiting.Status == agentdto.WaitingCallStatusWaiting || waiting.Status == agentdto.WaitingCallStatusReady || waiting.Status == agentdto.WaitingCallStatusResuming) {
		payload := waitingCallEventPayload(waiting)
		projection.WaitingCall = &payload
	}
	return projection
}

func buildToolProjectionEntry(call agentdto.AgentToolCall, waiting *agentmodel.WaitingCall) (string, any, bool) {
	result := map[string]any{}
	if strings.TrimSpace(call.ResultJSON) != "" {
		if json.Unmarshal([]byte(call.ResultJSON), &result) != nil {
			result = map[string]any{}
		}
	}
	switch call.Status {
	case agentdto.ToolStatusRunning:
		return "", nil, false
	case agentdto.ToolStatusPending, agentdto.ToolStatusInterrupted:
		code := kernel.FirstNonEmpty(stringValue(result["pendingCode"]), stringValue(result["code"]))
		if call.Status == agentdto.ToolStatusInterrupted || code == agentdto.ToolStatusInterrupted {
			code = agentdto.ToolPendingInterrupted
		}
		payload := buildPendingProjectionPayload(call, waiting, result, code)
		return agentdto.EventToolPending, payload, true
	}
	class := agentservice.ClassifyToolResult(result)
	switch class.Status {
	case agentdto.ToolStatusCompleted:
		result["ok"] = true
		payload := buildToolCompletedPayload(call.CallID, call.ToolName, class, result, nil)
		if payload.Outcome == "" {
			if call.Outcome != "" {
				payload.Outcome = call.Outcome
			} else {
				payload.Outcome = agentdto.ToolOutcomeCompleted
			}
		}
		if call.Outcome != "" && validCompletedOutcome(call.Outcome) {
			payload.Outcome = call.Outcome
		}
		return agentdto.EventToolCompleted, payload, true
	case agentdto.ToolStatusFailed:
		class.RequiredAction = validFailedRequiredAction(class)
		payload := buildToolFailedPayload(call.CallID, call.ToolName, class, result, nil)
		return agentdto.EventToolFailed, payload, true
	case agentdto.ToolStatusDeferred:
		payload := buildToolDeferredPayload(call.CallID, call.ToolName, class, result)
		return agentdto.EventToolDeferred, payload, true
	case agentdto.ToolStatusPending:
		payload := buildPendingProjectionPayload(call, waiting, result, class.PendingCode)
		return agentdto.EventToolPending, payload, true
	default:
		return "", nil, false
	}
}

func buildPendingProjectionPayload(call agentdto.AgentToolCall, waiting *agentmodel.WaitingCall, result map[string]any, code string) agentdto.ToolPendingPayload {
	validPending := map[string]bool{
		agentdto.ToolPendingWaitingApproval: true, agentdto.ToolPendingWaitingInput: true,
		agentdto.ToolPendingNeedsReview: true, agentdto.ToolPendingInterrupted: true,
	}
	if !validPending[code] {
		code = agentdto.ToolPendingNeedsReview
	}
	payload := agentdto.ToolPendingPayload{
		CallID: call.CallID, Name: call.ToolName, Code: code,
		Summary: toolResultSummary(result), WaitingCallID: kernel.FirstNonEmpty(stringValue(result["waitingCallId"]), call.WaitingCallID),
		ApprovalID: stringValue(result["approvalId"]), IntentID: stringValue(result["intentId"]),
		FormID: stringValue(result["formId"]), DiagnosticID: stringValue(result["diagnosticId"]),
		GroupID: stringValue(result["groupId"]),
	}
	if value, ok := intValue(result["formVersion"]); ok {
		payload.FormVersion = value
	}
	if value, ok := intValue(result["attempt"]); ok {
		payload.Attempt = int(value)
	}
	if value, ok := intValue(result["maxAttempts"]); ok {
		payload.MaxAttempts = int(value)
	}
	if waitingMatchesCall(waiting, call) {
		if payload.WaitingCallID == "" {
			payload.WaitingCallID = waiting.ID
		}
		if code == agentdto.ToolPendingWaitingApproval || waitingCallIsApproval(waiting) {
			if payload.ApprovalID == "" {
				payload.ApprovalID = waiting.FormID
			}
			if payload.FormID == "" {
				payload.FormID = waiting.FormID
			}
			if payload.FormVersion == 0 {
				payload.FormVersion = waiting.FormVersion
			}
			payload.Kind = "approval"
		} else if code == agentdto.ToolPendingWaitingInput {
			if payload.FormID == "" {
				payload.FormID = waiting.FormID
			}
			if payload.FormVersion == 0 {
				payload.FormVersion = waiting.FormVersion
			}
			payload.Kind = "form"
		}
	} else if value := stringValue(result["kind"]); value == "approval" || value == "form" {
		payload.Kind = value
	}
	if code == agentdto.ToolPendingWaitingApproval && payload.ApprovalID == "" && payload.WaitingCallID == "" && payload.FormID == "" {
		// 缺少关联标识的等待事件不符合终态契约，降级为待核对而非伪造关联。
		payload.Code = agentdto.ToolPendingNeedsReview
	}
	if code == agentdto.ToolPendingWaitingInput && payload.WaitingCallID == "" && payload.FormID == "" {
		payload.Code = agentdto.ToolPendingNeedsReview
	}
	return payload
}

func waitingMatchesCall(waiting *agentmodel.WaitingCall, call agentdto.AgentToolCall) bool {
	return waiting != nil && waiting.CallID == call.CallID && (call.RunID == "" || waiting.RunID == call.RunID)
}

func validCompletedOutcome(outcome string) bool {
	switch outcome {
	case agentdto.ToolOutcomeCompleted, agentdto.ToolOutcomeExecuted, agentdto.ToolOutcomeDraftCreated,
		agentdto.ToolOutcomeSubmitted, agentdto.ToolOutcomeMaterialized, agentdto.ToolOutcomeAnswered:
		return true
	default:
		return false
	}
}

func validFailedRequiredAction(class agentservice.ToolClassification) string {
	action := class.RequiredAction
	if action == agentdto.RequiredActionResend || action == "" {
		if action == agentdto.RequiredActionResend {
			return agentdto.RequiredActionReview
		}
	}
	switch action {
	case agentdto.RequiredActionFixArguments, agentdto.RequiredActionRereadCanvas, agentdto.RequiredActionRetry,
		agentdto.RequiredActionAskUser, agentdto.RequiredActionReportToUser, agentdto.RequiredActionReview:
		return action
	}
	switch class.ErrorClass {
	case agentdto.ErrorClassInvalidArguments:
		return agentdto.RequiredActionFixArguments
	case agentdto.ErrorClassStateConflict:
		return agentdto.RequiredActionRereadCanvas
	case agentdto.ErrorClassPermissionViolation:
		return agentdto.RequiredActionAskUser
	default:
		return agentdto.RequiredActionReportToUser
	}
}

func intValue(value any) (int64, bool) {
	switch typed := value.(type) {
	case float64:
		return int64(typed), true
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case json.Number:
		parsed, err := typed.Int64()
		return parsed, err == nil
	default:
		return 0, false
	}
}
