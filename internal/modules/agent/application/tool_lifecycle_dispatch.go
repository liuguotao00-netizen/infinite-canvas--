package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

var errToolAlreadyTerminal = errors.New("tool call already terminal")

// pendingToolResult 生成非终态 pending 结果；永不标为 IsError，并携带等待关联字段。
func pendingToolResult(code, message string, fields map[string]any) map[string]any {
	result := map[string]any{
		"ok": false, "code": code, "message": message,
		"pending": true, "pendingCode": code,
		"retryable": false, "requiredAction": agentdto.RequiredActionReview,
	}
	for key, value := range fields {
		result[key] = value
	}
	return result
}

func toolResultSummary(result map[string]any) string {
	if result == nil {
		return ""
	}
	return kernel.FirstNonEmpty(stringValue(result["message"]), stringValue(result["summary"]))
}

func toolResultFields(result map[string]any) (nodeID string, nodeIDs []string, taskID, approvalID, waitingID, diagnosticID, mutationID string, revision int64, taskFacts, billing map[string]any) {
	if result == nil {
		return
	}
	nodeID = stringValue(result["nodeId"])
	nodeIDs = anyStringList(result["nodeIds"])
	taskID = kernel.FirstNonEmpty(stringValue(result["taskId"]), stringValue(result["userTaskId"]))
	approvalID = stringValue(result["approvalId"])
	waitingID = stringValue(result["waitingCallId"])
	diagnosticID = stringValue(result["diagnosticId"])
	mutationID = stringValue(result["mutationId"])
	if value, ok := result["revision"].(float64); ok {
		revision = int64(value)
	} else if value, ok := result["revision"].(int64); ok {
		revision = value
	} else if value, ok := result["revision"].(int); ok {
		revision = int64(value)
	}
	taskFacts = mapFromAny(result["taskFacts"])
	billing = mapFromAny(result["billing"])
	if diagnosticID == "" && taskFacts != nil {
		diagnosticID = stringValue(taskFacts["diagnosticId"])
	}
	return
}

func anyStringList(value any) []string {
	switch list := value.(type) {
	case []string:
		return list
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				out = append(out, strings.TrimSpace(text))
			}
		}
		return out
	}
	return nil
}

func deliveryFactsFromResult(result map[string]any) map[string]any {
	if result == nil {
		return nil
	}
	delivery := map[string]any{}
	nodeID := stringValue(result["nodeId"])
	taskID := stringValue(result["taskId"])
	code := stringValue(result["code"])
	submitted, hasSubmitted := result["submitted"].(bool)
	if nodeID != "" && hasSubmitted && !submitted {
		draft := map[string]any{"nodeId": nodeID, "submitted": false}
		if revision, ok := intValue(result["revision"]); ok && revision >= 0 {
			draft["revision"] = revision
		}
		delivery["draft"] = draft
	}
	uncertain := code == "generation_uncertain" || code == "task_unconfirmed" || code == "result_unknown"
	if hasSubmitted || taskID != "" || result["inProgress"] == true || uncertain {
		submission := map[string]any{"submitted": submitted && !uncertain}
		if taskID != "" {
			submission["taskId"] = taskID
		}
		if uncertain && taskID == "" {
			submission["known"] = false
		} else if hasSubmitted || result["inProgress"] == true {
			submission["known"] = true
		}
		delivery["submission"] = submission
	}
	if taskID != "" {
		status := strings.ToLower(stringValue(result["status"]))
		if status == "" {
			status = strings.ToLower(stringValue(result["upstreamStatus"]))
		}
		if status == "" {
			status = "unknown"
		}
		delivery["generation"] = map[string]any{"status": status, "taskId": taskID}
	}
	if materialization := normalizeMaterializationFact(result["materialization"]); materialization != nil {
		delivery["materialization"] = materialization
	}
	if writeback := normalizeWritebackFact(result["writeback"]); writeback != nil {
		delivery["writeback"] = writeback
	} else if nodeID != "" || code == "canvas_writeback_failed" {
		state := ""
		switch {
		case code == "canvas_writeback_failed" || result["writebackFailed"] == true:
			state = "failed"
		case result["ok"] == true && submitted && nodeID != "":
			status := strings.ToLower(stringValue(result["status"]))
			if result["inProgress"] == true || status == "loading" || status == "running" || status == "queued" {
				state = "pending"
			} else if status == "success" || status == "succeeded" || status == "completed" {
				state = "committed"
			}
		}
		if state != "" {
			writeback := map[string]any{"state": state}
			if nodeID != "" {
				writeback["nodeId"] = nodeID
			}
			if taskID != "" {
				writeback["taskId"] = taskID
			}
			delivery["writeback"] = writeback
		}
	}
	if billing := mapFromAny(result["billing"]); billing != nil {
		state := "none"
		if submitted && !uncertain {
			state = "reserved"
		}
		rawStatus := strings.ToLower(kernel.FirstNonEmpty(stringValue(billing["status"]), stringValue(billing["state"])))
		switch rawStatus {
		case "settled", "succeeded", "completed", "success":
			state = "settled"
		case "refunded", "refund":
			state = "refunded"
		case "pending_review", "uncertain", "failed", "failed_settle", "unsettled":
			state = "pending_review"
		case "reserved", "running", "pending", "reserving":
			if state == "none" {
				state = "reserved"
			}
		}
		delivery["billing"] = map[string]any{"state": state}
	} else if result["billingPendingReview"] == true {
		delivery["billing"] = map[string]any{"state": "pending_review"}
	}
	if len(delivery) == 0 {
		return nil
	}
	return delivery
}

func normalizeMaterializationFact(raw any) map[string]any {
	fact := mapFromAny(raw)
	if fact == nil {
		return nil
	}
	expected, okExpected := intValue(fact["expected"])
	materialized, okMaterialized := intValue(fact["materialized"])
	if !okExpected || !okMaterialized || expected < 0 || materialized < 0 || materialized > expected {
		return nil
	}
	out := map[string]any{"expected": expected, "materialized": materialized}
	if indexes := anyIntList(fact["failedOutputIndexes"]); len(indexes) > 0 {
		out["failedOutputIndexes"] = indexes
	}
	return out
}

func normalizeWritebackFact(raw any) map[string]any {
	fact := mapFromAny(raw)
	if fact == nil {
		return nil
	}
	state := strings.ToLower(stringValue(fact["state"]))
	if state != "pending" && state != "committed" && state != "failed" {
		return nil
	}
	out := map[string]any{"state": state}
	if nodeID := stringValue(fact["nodeId"]); nodeID != "" {
		out["nodeId"] = nodeID
	}
	if taskID := stringValue(fact["taskId"]); taskID != "" {
		out["taskId"] = taskID
	}
	return out
}

func (s *Service) applyCorrectionInState(state *runState, runID, toolName, callID string, class agentservice.ToolClassification, result map[string]any) (groupId string, attempt, maxAttempts int, status string) {
	if state == nil || result == nil {
		return "", 0, 0, ""
	}
	if state.ToolCorrections == nil {
		state.ToolCorrections = map[string]agentdto.ToolCorrection{}
	}
	step := state.Step
	existing, has := state.ToolCorrections[toolName]
	if class.Status == agentdto.ToolStatusCompleted {
		if agentservice.IsWriteTool(toolName) || agentservice.IsMediaTool(toolName) {
			state.StepHadEffectiveProgress = true
		}
		if has && existing.Status != "resolved" && existing.Attempt > 0 {
			recoveredAfter := existing.Attempt
			groupId = existing.GroupID
			existing.Status = "resolved"
			// 修正成功后该工具重新开始连续纠偏计数，并向回执输出 recovered 语义供观测与快照投影复用。
			existing.Attempt = 0
			existing.LastStep = 0
			state.ToolCorrections[toolName] = existing
			state.StepHadEffectiveProgress = true
			result["correctionStatus"] = agentdto.ToolCorrectionRecovered
			result["groupId"] = groupId
			result["attempt"] = recoveredAfter
			result["maxAttempts"] = existing.MaxAttempts
			result["recoveredAfterAttempt"] = recoveredAfter
			if s.metrics != nil && s.metrics.AgentToolCorrections != nil {
				s.metrics.AgentToolCorrections.WithLabelValues("resolved").Inc()
			}
			return groupId, recoveredAfter, existing.MaxAttempts, agentdto.ToolCorrectionRecovered
		}
		return "", 0, 0, ""
	}
	if class.Status != agentdto.ToolStatusFailed || !class.Correctable {
		// 权限拒绝、撤销、审批拒绝、余额不足与其他非参数错误不进入参数纠偏循环。
		return "", 0, 0, ""
	}
	if !has || existing.GroupID == "" {
		existing = agentdto.ToolCorrection{GroupID: agentservice.ToolCorrectionGroupID(runID, toolName), MaxAttempts: agentservice.MaxToolCorrectionAttempts}
	}
	existing.MaxAttempts = agentservice.MaxToolCorrectionAttempts
	// 同一模型步（同批）同工具的多个错误只计一次；重放走已有回执不会再次进入本函数。
	if existing.LastStep != step || existing.Attempt == 0 {
		existing.Attempt++
	}
	existing.LastStep = step
	existing.LastCallID = callID
	// 连续含参数问题的模型步与整轮累计纠偏步均按批计数：同一批多个工具/多个调用只计一次。
	if !state.InvalidArgumentRecorded || state.InvalidArgumentStep != step {
		state.InvalidArgumentRecorded = true
		state.InvalidArgumentStep = step
		state.InvalidArgumentSteps++
		state.TotalCorrectionSteps++
	}
	state.StepHadInvalidArguments = true
	groupId = existing.GroupID
	attempt = existing.Attempt
	maxAttempts = existing.MaxAttempts
	exhausted := agentservice.IsToolCorrectionBudgetExhausted(attempt, state.InvalidArgumentSteps, state.TotalCorrectionSteps)
	if exhausted || state.ToolCorrectionExhausted {
		status = agentdto.ToolCorrectionExhausted
		state.ToolCorrectionExhausted = true
		existing.Status = status
		result["correctionStatus"] = status
		result["requiredAction"] = agentdto.RequiredActionReportToUser
		result["guidance"] = "连续工具参数问题已达自动纠正上限，已停止自动纠偏；请停止重复调用并向用户明确说明需要修正的参数问题"
	} else {
		status = agentdto.ToolCorrectionCorrecting
		existing.Status = status
		result["correctionStatus"] = status
		if _, exists := result["requiredAction"]; !exists || stringValue(result["requiredAction"]) == "" {
			result["requiredAction"] = agentdto.RequiredActionFixArguments
		}
	}
	result["groupId"] = groupId
	result["attempt"] = attempt
	result["maxAttempts"] = maxAttempts
	result["status"] = status
	state.ToolCorrections[toolName] = existing
	if s.metrics != nil && s.metrics.AgentToolCorrections != nil {
		s.metrics.AgentToolCorrections.WithLabelValues(status).Inc()
	}
	return
}

func buildToolCompletedPayload(callID, name string, class agentservice.ToolClassification, result map[string]any, correction *toolCorrectionMeta) agentdto.ToolCompletedPayload {
	if result == nil {
		result = map[string]any{"ok": true}
	}
	nodeID, nodeIDs, taskID, approvalID, waitingID, diagnosticID, mutationID, revision, taskFacts, billing := toolResultFields(result)
	outcome := class.Outcome
	switch outcome {
	case agentdto.ToolOutcomeCompleted, agentdto.ToolOutcomeExecuted, agentdto.ToolOutcomeDraftCreated,
		agentdto.ToolOutcomeSubmitted, agentdto.ToolOutcomeMaterialized, agentdto.ToolOutcomeAnswered:
	default:
		outcome = agentdto.ToolOutcomeCompleted
	}
	payload := agentdto.ToolCompletedPayload{
		CallID: callID, Name: name, Outcome: outcome, Result: result,
		Summary: toolResultSummary(result), Code: class.Code, NodeID: nodeID, NodeIDs: nodeIDs, TaskID: taskID,
		ApprovalID: approvalID, WaitingCallID: waitingID, DiagnosticID: diagnosticID,
		TaskFacts: taskFacts, Billing: billing, Revision: revision, MutationID: mutationID,
		DeliveryFacts: deliveryFactsFromResult(result),
		Undo:          parseCanvasUndoReceipt(result["undo"]),
	}
	if undoStatus := stringValue(result["undoStatus"]); undoStatus == "applied" || undoStatus == "undone" {
		payload.UndoStatus = undoStatus
	}
	applyCorrectionMetaToCompleted(&payload, correction)
	return payload
}

type toolCorrectionMeta struct {
	GroupID     string
	Attempt     int
	MaxAttempts int
	Status      string
}

// correctionMetaFromResult 从持久化工具结果 JSON 恢复纠偏元数据，保证快照投影与实时事件流显示一致。
func correctionMetaFromResult(result map[string]any) *toolCorrectionMeta {
	if result == nil {
		return nil
	}
	groupID := stringValue(result["groupId"])
	status := agentservice.NormalizeToolCorrectionStatus(stringValue(result["correctionStatus"]))
	attempt, _ := intValue(result["attempt"])
	maxAttempts, _ := intValue(result["maxAttempts"])
	if groupID == "" && status == "" && attempt <= 0 {
		return nil
	}
	if maxAttempts <= 0 && (attempt > 0 || status != "") {
		maxAttempts = agentservice.MaxToolCorrectionAttempts
	}
	return &toolCorrectionMeta{
		GroupID:     groupID,
		Attempt:     int(attempt),
		MaxAttempts: int(maxAttempts),
		Status:      status,
	}
}

func applyCorrectionMetaToCompleted(payload *agentdto.ToolCompletedPayload, meta *toolCorrectionMeta) {
	if payload == nil || meta == nil || meta.GroupID == "" {
		return
	}
	payload.GroupID = meta.GroupID
	payload.Attempt = meta.Attempt
	payload.MaxAttempts = meta.MaxAttempts
	payload.CorrectionStatus = agentservice.NormalizeToolCorrectionStatus(meta.Status)
}

func buildToolFailedPayload(callID, name string, class agentservice.ToolClassification, result map[string]any, correction *toolCorrectionMeta) agentdto.ToolFailedPayload {
	// 唯一权威白名单收敛：绝不允许原始 result["requiredAction"] 绕过白名单覆盖进 tool_failed 事件。
	rawAction := kernel.FirstNonEmpty(class.RequiredAction, stringValue(result["requiredAction"]))
	requiredAction := agentservice.NormalizeFailedRequiredAction(rawAction, class.ErrorClass)
	payload := agentdto.ToolFailedPayload{
		CallID: callID, Name: name, Code: class.Code, Message: class.Message,
		ErrorClass: class.ErrorClass, ErrorClassLabel: agentdto.ErrorClassLabel(class.ErrorClass),
		Retryable: class.Retryable, RequiredAction: requiredAction,
		Reason: stringValue(result["reason"]),
		Field:  class.Field, Issue: class.Issue, Expected: class.Expected, Guidance: class.Guidance,
		ExampleArguments: class.ExampleArguments, DiagnosticID: class.DiagnosticID, Result: result,
	}
	if submitted, ok := result["taskSubmitted"].(bool); ok {
		payload.TaskSubmitted = &submitted
	}
	if result != nil {
		if guidance := stringValue(result["guidance"]); guidance != "" {
			payload.Guidance = guidance
		}
		if code := stringValue(result["code"]); code != "" {
			payload.Code = code
		}
		if message := kernel.FirstNonEmpty(stringValue(result["message"]), stringValue(result["error"])); message != "" {
			payload.Message = message
		}
	}
	if payload.ErrorClassLabel == "" || class.ErrorClassLabel != "" {
		payload.ErrorClassLabel = agentdto.ErrorClassLabel(class.ErrorClass)
	}
	if correction != nil {
		payload.GroupID = correction.GroupID
		payload.Attempt = correction.Attempt
		payload.MaxAttempts = correction.MaxAttempts
		payload.CorrectionStatus = agentservice.NormalizeToolCorrectionStatus(correction.Status)
	}
	return payload
}

func buildToolDeferredPayload(callID, name string, class agentservice.ToolClassification, result map[string]any) agentdto.ToolDeferredPayload {
	_, _, _, approvalID, waitingID, _, _, _, _, _ := toolResultFields(result)
	code := class.DeferredCode
	if code == "" {
		code = class.Code
	}
	if code == "" {
		code = agentdto.ToolDeferredApprovalDeferred
	}
	reason := kernel.FirstNonEmpty(stringValue(result["reason"]), class.Message, stringValue(result["message"]))
	rawAction := kernel.FirstNonEmpty(class.RequiredAction, stringValue(result["requiredAction"]))
	requiredAction := agentservice.NormalizeDeferredRequiredAction(rawAction, code)
	payload := agentdto.ToolDeferredPayload{
		CallID: callID, Name: name, Code: code, Reason: reason, Message: class.Message,
		RequiredAction: requiredAction, WaitingCallID: waitingID, ApprovalID: approvalID,
		IntentID: stringValue(result["intentId"]), UserTaskID: stringValue(result["userTaskId"]),
		CompletedActions: normalizeCompletedActions(result["completedActions"]), Result: result,
	}
	return payload
}

func normalizeCompletedActions(raw any) []agentdto.DeferredCompletedAction {
	if raw == nil {
		return nil
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		return nil
	}
	var actions []agentdto.DeferredCompletedAction
	if json.Unmarshal(encoded, &actions) != nil {
		return nil
	}
	out := make([]agentdto.DeferredCompletedAction, 0, len(actions))
	for _, action := range actions {
		if strings.TrimSpace(action.CallID) == "" && strings.TrimSpace(action.Name) == "" {
			continue
		}
		out = append(out, action)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func appendCompletedBatchAction(existing []agentdto.DeferredCompletedAction, callID, name string, class agentservice.ToolClassification, result map[string]any) []agentdto.DeferredCompletedAction {
	if strings.TrimSpace(callID) == "" {
		return existing
	}
	for _, item := range existing {
		if item.CallID == callID {
			return existing
		}
	}
	action := agentdto.DeferredCompletedAction{
		CallID: callID, Name: name, Outcome: class.Outcome, Summary: toolResultSummary(result),
	}
	next := append(append([]agentdto.DeferredCompletedAction(nil), existing...), action)
	if len(next) > 12 {
		next = next[len(next)-12:]
	}
	return next
}

func anyIntList(value any) []int {
	switch list := value.(type) {
	case []int:
		return list
	case []int64:
		out := make([]int, 0, len(list))
		for _, item := range list {
			if item >= 0 {
				out = append(out, int(item))
			}
		}
		return out
	case []any:
		out := make([]int, 0, len(list))
		for _, item := range list {
			if parsed, ok := intValue(item); ok && parsed >= 0 {
				out = append(out, int(parsed))
			}
		}
		return out
	default:
		return nil
	}
}

func cloneObjectMap(input map[string]any) map[string]any {
	return cloneResultMap(input)
}

func cloneResultMap(result map[string]any) map[string]any {
	if result == nil {
		return map[string]any{}
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		return map[string]any{}
	}
	return out
}

// toolTerminalSideEffects 描述工具终态落库事务内的强类型状态副作用，彻底消除 map 魔法键传递。
type toolTerminalSideEffects struct {
	MutateRunState func(*runState)
	CanvasChanged  *agentdto.CanvasChangedPayload
	ExtraColumns   map[string]any
}

// writeToolTerminal 是工具 completed/failed/deferred 的唯一终态写入器：
// 调用行条件 CAS 命中才同事务追加一次事件；冲突方读取已有结果，不重复执行或计数。
func (s *Service) writeToolTerminal(ctx context.Context, runID, owner string, epoch int64, callID, name string, result map[string]any, effects *toolTerminalSideEffects) (map[string]any, bool, error) {
	if result == nil {
		result = agentservice.ToolErrorResult("tool_result_missing", "工具没有返回明确结果", agentdto.ErrorClassInternal, agentdto.RequiredActionReportToUser)
	}
	result = cloneResultMap(result)
	agentservice.ApplyToolErrorContract(result)
	class := agentservice.ClassifyToolResult(result)
	if class.Status == agentdto.ToolStatusPending {
		return result, false, nil
	}
	var actual map[string]any
	applied := false
	var finalClass agentservice.ToolClassification
	fenced := func() error {
		_, err := s.withFencedRunTx(ctx, runID, owner, epoch, func(tx *repository.Store, run *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
			state, parseErr := parseRunState(run.StateJSON)
			if parseErr != nil {
				return nil, parseErr
			}
			if effects != nil && effects.MutateRunState != nil {
				effects.MutateRunState(state)
			}
			class = agentservice.ClassifyToolResult(result)
			var meta *toolCorrectionMeta
			if class.Status == agentdto.ToolStatusFailed && isBudgetStopCode(class.Code) && run != nil {
				// 预算耗尽：同事务把该 Run 尚未决定的媒体审批置失效，避免恢复后继续等待或重放；
				// 任何 SQL 错误必须显式返回，防止 PostgreSQL 事务进入 25P02 aborted 状态。
				pendingCards, readErr := tx.MediaApprovalCardsForScope(ctx, run.UserID, run.ProjectID, []string{"pending"})
				if readErr != nil {
					return nil, readErr
				}
				for _, card := range pendingCards {
					if card.Intent.RunID == run.ID {
						if _, invErr := tx.InvalidatePendingApprovalTx(ctx, card.Approval.ID, card.Intent.ID, kernel.FirstNonEmpty(class.Message, "本轮预算已耗尽"), time.Now().UTC()); invErr != nil {
							return nil, invErr
						}
					}
				}
			}
			if class.Status == agentdto.ToolStatusFailed || class.Status == agentdto.ToolStatusCompleted {
				groupID, attempt, maxAttempts, status := s.applyCorrectionInState(state, runID, name, callID, class, result)
				if groupID != "" {
					meta = &toolCorrectionMeta{GroupID: groupID, Attempt: attempt, MaxAttempts: maxAttempts, Status: status}
				}
			}
			if class.Status == agentdto.ToolStatusFailed {
				// 纠正元数据写入后重新生成结构化错误字段，保持事件与结果一致。
				result["errorClass"] = class.ErrorClass
				result["errorClassLabel"] = agentdto.ErrorClassLabel(class.ErrorClass)
				result["retryable"] = class.Retryable
				if stringValue(result["requiredAction"]) == "" && class.RequiredAction != "" {
					result["requiredAction"] = class.RequiredAction
				}
			}
			class = agentservice.ClassifyToolResult(result)
			finalClass = class
			if class.Status == agentdto.ToolStatusFailed && isBudgetStopCode(class.Code) && state.BudgetStoppedCode == "" {
				state.BudgetStoppedCode = class.Code
				state.BudgetStoppedMessage = kernel.FirstNonEmpty(class.Message, stringValue(result["message"]), "本轮预算已耗尽")
			}
			if class.Status == agentdto.ToolStatusCompleted {
				state.CompletedBatchActions = appendCompletedBatchAction(state.CompletedBatchActions, callID, name, class, result)
			}
			encoded := agentservice.EncodeToolResult(result)
			updated, err := tx.UpdateToolCallTerminal(ctx, runID, callID, class.Status, class.Outcome, class.ErrorClass, encoded, epoch)
			if err != nil {
				return nil, err
			}
			if !updated {
				existing, found, readErr := tx.GetToolCall(ctx, runID, callID)
				if readErr != nil {
					return nil, readErr
				}
				if found && existing != nil && strings.TrimSpace(existing.ResultJSON) != "" {
					var replay map[string]any
					if json.Unmarshal([]byte(existing.ResultJSON), &replay) == nil && len(replay) > 0 {
						actual = replay
						return nil, errToolAlreadyTerminal
					}
				}
				return nil, errToolAlreadyTerminal
			}
			updates := map[string]any{"state_json": encodeRunState(state)}
			if effects != nil {
				for key, value := range effects.ExtraColumns {
					if key == "state_json" {
						continue
					}
					updates[key] = value
				}
			}
			switch class.Status {
			case agentdto.ToolStatusCompleted:
				if err := emit(agentdto.EventToolCompleted, buildToolCompletedPayload(callID, name, class, result, meta)); err != nil {
					return nil, err
				}
			case agentdto.ToolStatusFailed:
				if err := emit(agentdto.EventToolFailed, buildToolFailedPayload(callID, name, class, result, meta)); err != nil {
					return nil, err
				}
			case agentdto.ToolStatusDeferred:
				if err := emit(agentdto.EventToolDeferred, buildToolDeferredPayload(callID, name, class, result)); err != nil {
					return nil, err
				}
			}
			applied = true
			actual = result
			return updates, nil
		})
		return err
	}
	err := fenced()
	if errors.Is(err, errToolAlreadyTerminal) {
		return actual, false, nil
	}
	if errors.Is(err, ErrRunClosed) || errors.Is(err, gorm.ErrRecordNotFound) {
		// Run 已终态时仍只补写调用行真实回执，不追加已关闭事件流。
		encoded := agentservice.EncodeToolResult(result)
		updated, updateErr := s.store.UpdateToolCallTerminal(ctx, runID, callID, class.Status, class.Outcome, class.ErrorClass, encoded, epoch)
		if updateErr != nil {
			return nil, false, updateErr
		}
		if updated {
			return result, true, nil
		}
		if call, found, readErr := s.store.GetToolCall(ctx, runID, callID); readErr == nil && found && call != nil {
			var replay map[string]any
			if json.Unmarshal([]byte(call.ResultJSON), &replay) == nil && len(replay) > 0 {
				return replay, false, nil
			}
		}
		return result, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if applied {
		recordToolOutcomeMetric(s.metrics, finalClass)
	}
	if actual == nil {
		actual = result
	}
	return actual, applied, nil
}

func recordToolOutcomeMetric(metrics *observability.Metrics, class agentservice.ToolClassification) {
	if metrics == nil {
		return
	}
	if metrics.AgentToolOutcomes != nil {
		metrics.AgentToolOutcomes.WithLabelValues(class.Status).Inc()
	}
	if class.Status == agentdto.ToolStatusFailed && metrics.AgentToolErrorClasses != nil {
		errorClass := class.ErrorClass
		if errorClass == "" {
			errorClass = agentdto.ErrorClassUnknown
		}
		metrics.AgentToolErrorClasses.WithLabelValues(sanitizeMetricLabel(errorClass, agentdto.ErrorClassUnknown)).Inc()
	}
}
