package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	agentwaiting "mfncanvas/internal/modules/agent/application/waiting"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// markToolPendingTx 在调用方事务内把 running 调用转入非终态并追加 tool_pending 事件。
func (s *Service) markToolPendingTx(ctx context.Context, tx *repository.Store, runID, callID, name string, epoch int64, payload agentdto.ToolPendingPayload, result map[string]any, emit func(string, any) error) (bool, error) {
	if callID == "" {
		return false, nil
	}
	if result == nil {
		result = pendingToolResult(payload.Code, payload.Summary, map[string]any{
			"waitingCallId": payload.WaitingCallID, "approvalId": payload.ApprovalID, "intentId": payload.IntentID,
			"formId": payload.FormID, "formVersion": payload.FormVersion,
		})
	}
	updated, err := tx.UpdateToolCallPending(ctx, runID, callID, payload.WaitingCallID, agentservice.EncodeToolResult(result), epoch)
	if err != nil {
		return false, err
	}
	if !updated {
		existing, found, readErr := tx.GetToolCall(ctx, runID, callID)
		if readErr != nil {
			return false, readErr
		}
		if found && existing != nil && (existing.Status == agentdto.ToolStatusPending || existing.Status == agentdto.ToolStatusCompleted || existing.Status == agentdto.ToolStatusFailed || existing.Status == agentdto.ToolStatusDeferred) {
			return false, nil
		}
		return false, nil
	}
	if emit != nil {
		if err := emit(agentdto.EventToolPending, payload); err != nil {
			return false, err
		}
	}
	if s.metrics != nil && s.metrics.AgentToolOutcomes != nil {
		s.metrics.AgentToolOutcomes.WithLabelValues(agentdto.ToolStatusPending).Inc()
	}
	return true, nil
}

func waitingCallEventPayload(w *agentmodel.WaitingCall) agentdto.WaitingCallPayload {
	if w == nil {
		return agentdto.WaitingCallPayload{}
	}
	return agentdto.WaitingCallPayload{
		WaitingCallID: w.ID, Runtime: w.Runtime, Kind: agentwaiting.NormalizeKind(w), CallID: w.CallID, Tool: w.ToolName,
		FormID: w.FormID, FormVersion: w.FormVersion, TaskID: w.TaskID, BatchID: w.BatchID, Status: w.Status,
	}
}

// registerWaitingInTx 在审批/表单登记的同一事务内：写等待记录、调用行 pending、Run 当前指针并追加事件。
func (s *Service) registerWaitingInTx(ctx context.Context, tx *repository.Store, run *agentdto.AgentRun, state *runState, emit func(string, any) error, w *agentmodel.WaitingCall, callID, name, pendingCode, summary string, result map[string]any, now time.Time) (map[string]any, error) {
	if w == nil {
		return nil, errors.New("缺少等待调用")
	}
	if err := tx.CreateWaitingCall(ctx, w); err != nil {
		return nil, err
	}
	updates, err := s.settlePreviousResumeTx(ctx, tx, run, state, emit, now)
	if err != nil {
		return nil, err
	}
	kind := agentwaiting.NormalizeKind(w)
	if pendingCode == "" {
		switch kind {
		case agentdto.WaitingCallKindApproval:
			pendingCode = agentdto.ToolPendingWaitingApproval
		case agentdto.WaitingCallKindMedia, agentdto.WaitingCallKindMediaBatch:
			pendingCode = agentdto.ToolPendingWaitingMedia
		default:
			pendingCode = agentdto.ToolPendingWaitingInput
		}
	}
	if result == nil {
		result = pendingToolResult(pendingCode, summary, map[string]any{
			"waitingCallId": w.ID, "formId": w.FormID, "formVersion": w.FormVersion,
			"approvalId": w.FormID, "taskId": w.TaskID, "batchId": w.BatchID, "kind": kind,
		})
	}
	payload := agentdto.ToolPendingPayload{
		CallID: callID, Name: name, Code: pendingCode, Summary: summary,
		WaitingCallID: w.ID, FormID: w.FormID, FormVersion: w.FormVersion,
		TaskID: w.TaskID, BatchID: w.BatchID, Kind: kind,
	}
	if kind == agentdto.WaitingCallKindApproval {
		payload.ApprovalID = w.FormID
		payload.IntentID = stringValue(result["intentId"])
	}
	if _, err := s.markToolPendingTx(ctx, tx, run.ID, callID, name, run.LeaseEpoch, payload, result, emit); err != nil {
		return nil, err
	}
	if err := emit(agentdto.EventWaitingCall, waitingCallEventPayload(w)); err != nil {
		return nil, err
	}
	updates["waiting_call_id"] = w.ID
	if state != nil {
		state.WaitingCallID = w.ID
		updates["state_json"] = encodeRunState(state)
	}
	return updates, nil
}

// finalizeWaitingToolCallTx 把等待期间 pending 的调用投影为一次确定终态；CAS 保证只写一次。
func (s *Service) finalizeWaitingToolCallTx(ctx context.Context, tx *repository.Store, runID string, waiting *agentmodel.WaitingCall, resumeJSON string, epoch int64, emit func(string, any) error, now time.Time) (bool, error) {
	if waiting == nil || strings.TrimSpace(waiting.CallID) == "" {
		return false, nil
	}
	call, found, err := tx.GetToolCall(ctx, runID, waiting.CallID)
	if err != nil {
		return false, err
	}
	if !found || call == nil || call.Status == agentdto.ToolStatusCompleted || call.Status == agentdto.ToolStatusFailed || call.Status == agentdto.ToolStatusDeferred {
		return false, nil
	}
	var payload agentdto.WorkResumePayload
	if strings.TrimSpace(resumeJSON) != "" {
		_ = json.Unmarshal([]byte(resumeJSON), &payload)
	}
	name := kernel.FirstNonEmpty(waiting.ToolName, call.ToolName)
	var result map[string]any
	var class agentservice.ToolClassification
	if agentwaiting.NormalizeKind(waiting) == agentdto.WaitingCallKindForm {
		// 表单等待：工具本身已在等待前完成展示，答案/拒绝是真实结果投影。
		answers := payload.Answers
		if payload.Rejected {
			answers = nil
		}
		result = map[string]any{
			"ok": true, "outcome": agentdto.ToolOutcomeAnswered,
			"waitingCallId": waiting.ID, "formId": waiting.FormID, "formVersion": waiting.FormVersion,
			"workVersion": payload.WorkVersion,
			"answered":    !payload.Rejected, "rejected": payload.Rejected,
		}
		if len(answers) > 0 {
			result["answers"] = answers
		}
		if payload.Reason != "" {
			result["reason"] = payload.Reason
		}
		class = agentservice.ClassifyToolResult(result)
		class.Outcome = agentdto.ToolOutcomeAnswered
	} else {
		if payload.Approval == nil {
			// 缺少审批回执时不伪造成功或失败，保持 pending 待核对。
			return false, nil
		}
		approval := payload.Approval
		decision := stringValue(approval.Decision)
		if decision == "" {
			decision = stringValue(payload.Reason)
		}
		if decision == "approved" && approval.Executed {
			result = cloneResultMap(approval.Result)
			if len(result) == 0 {
				result = map[string]any{}
			}
			result["approvalId"] = approval.ApprovalID
			class = agentservice.ClassifyToolResult(result)
			if class.Status == agentdto.ToolStatusCompleted {
				outcome := inferApprovalToolOutcome(result, approval.Outcome)
				if validCompletedOutcome(outcome) {
					class.Outcome = outcome
					result["outcome"] = outcome
				}
			}
		} else if decision == "approved" && !approval.Executed {
			if approval.Outcome == "preparation_failed" || approval.Outcome == "failed" {
				result = cloneResultMap(approval.Result)
				result["ok"] = false
				if stringValue(result["code"]) == "" {
					result["code"] = "preparation_failed"
				}
				if stringValue(result["message"]) == "" {
					result["message"] = kernel.FirstNonEmpty(approval.Reason, "操作准备失败，尚未提交")
				}
				result["approvalId"] = approval.ApprovalID
				agentservice.ApplyToolErrorContract(result)
				class = agentservice.ClassifyToolResult(result)
			} else {
				// 已批准未执行且提交状态不明：保留 pending 待核对，不伪造失败或未执行。
				return false, nil
			}
		} else {
			code := deferredCodeForDecision(decision)
			required := agentservice.NormalizeDeferredRequiredAction("", code)
			reason := kernel.FirstNonEmpty(approval.Reason, payload.Reason, stringValue(approval.Result["message"]))
			result = map[string]any{
				"ok": false, "code": code, "deferred": true, "deferredCode": code,
				"message": reason, "reason": reason, "requiredAction": required,
				"waitingCallId": waiting.ID, "approvalId": approval.ApprovalID, "intentId": approval.IntentID,
				"executed": false,
			}
			if approval.UserTaskID != "" {
				result["userTaskId"] = approval.UserTaskID
			}
			if approval.Result != nil {
				for key, value := range approval.Result {
					if _, exists := result[key]; !exists {
						result[key] = value
					}
				}
			}
			// superseded_by_node 契约要求必带真实 userTaskId；缺失时降级为 needs_review，绝不发残缺 deferred 事件。
			if code == agentdto.ToolDeferredSupersededByNode && stringValue(result["userTaskId"]) == "" {
				result = pendingToolResult(agentdto.ToolPendingNeedsReview, kernel.FirstNonEmpty(reason, "原审批已被替换但缺少关联任务编号，结果待核对"), map[string]any{
					"waitingCallId": waiting.ID, "approvalId": approval.ApprovalID, "intentId": approval.IntentID,
				})
			}
			class = agentservice.ClassifyToolResult(result)
		}
	}
	agentservice.ApplyToolErrorContract(result)
	class = agentservice.ClassifyToolResult(result)
	if class.Status == agentdto.ToolStatusPending {
		return false, nil
	}
	encoded := agentservice.EncodeToolResult(result)
	updated, err := tx.UpdateToolCallTerminal(ctx, runID, waiting.CallID, class.Status, class.Outcome, class.ErrorClass, encoded, epoch)
	if err != nil {
		return false, err
	}
	if !updated {
		return false, nil
	}
	if emit != nil {
		switch class.Status {
		case agentdto.ToolStatusCompleted:
			if err := emit(agentdto.EventToolCompleted, buildToolCompletedPayload(waiting.CallID, name, class, result, nil)); err != nil {
				return false, err
			}
		case agentdto.ToolStatusFailed:
			if err := emit(agentdto.EventToolFailed, buildToolFailedPayload(waiting.CallID, name, class, result, nil)); err != nil {
				return false, err
			}
		case agentdto.ToolStatusDeferred:
			if err := emit(agentdto.EventToolDeferred, buildToolDeferredPayload(waiting.CallID, name, class, result)); err != nil {
				return false, err
			}
		}
	}
	recordToolOutcomeMetric(s.metrics, class)
	return true, nil
}

func inferApprovalToolOutcome(result map[string]any, approvalOutcome string) string {
	if strings.EqualFold(approvalOutcome, "running") || result["inProgress"] == true {
		return agentdto.ToolOutcomeSubmitted
	}
	if strings.EqualFold(approvalOutcome, "completed") || strings.EqualFold(approvalOutcome, "success") {
		if next := agentservice.ClassifyToolResult(map[string]any{"ok": true, "submitted": result["submitted"], "status": result["status"], "assetId": result["assetId"], "storageKey": result["storageKey"], "content": result["content"], "nodeId": result["nodeId"]}); next.Outcome != "" {
			return next.Outcome
		}
	}
	return agentdto.ToolOutcomeExecuted
}

func deferredCodeForDecision(decision string) string {
	switch decision {
	case "rejected":
		return agentdto.ToolDeferredApprovalRejected
	case "expired":
		return agentdto.ToolDeferredApprovalExpired
	case "invalidated":
		return agentdto.ToolDeferredApprovalInvalid
	case agentdto.ToolDeferredSupersededByNode:
		return agentdto.ToolDeferredSupersededByNode
	case "cancelled":
		return agentdto.ToolDeferredCancelled
	default:
		return agentdto.ToolDeferredApprovalDeferred
	}
}
