package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"mfncanvas/internal/modules/agent/application/toolgate"
	"mfncanvas/internal/modules/agent/application/tools"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
)

var errToolAlreadyExists = errors.New("tool call already exists")

func decodeStoredToolResult(raw string) (map[string]any, error) {
	var result map[string]any
	if err := json.Unmarshal([]byte(raw), &result); err != nil || result == nil {
		return nil, errors.New("工具结果损坏，拒绝重放")
	}
	return result, nil
}

// shouldPauseTurn 判断工具结果是否让当前 Pi 回合停驻等待（等待审批/结构化表单）。
func shouldPauseTurn(result map[string]any, terminate bool) bool {
	if terminate {
		return true
	}
	class := agentservice.ClassifyToolResult(result)
	if class.Status == agentdto.ToolStatusPending && (class.PendingCode == agentdto.ToolPendingWaitingApproval || class.PendingCode == agentdto.ToolPendingWaitingInput) {
		return true
	}
	return false
}

// toolResponseFromResult 只有确定失败才标记 IsError；等待、未执行 deferred、待核对都非错误。
func toolResponseFromResult(result map[string]any, terminate bool) agentdto.BridgeToolResponse {
	if result == nil {
		result = agentservice.ToolErrorResult("tool_result_missing", "工具没有返回明确结果", agentdto.ErrorClassInternal, agentdto.RequiredActionReportToUser)
	}
	class := agentservice.ClassifyToolResult(result)
	raw, _ := json.Marshal(result)
	text := agentservice.TruncateUTF8(string(raw), agentservice.MaxToolResultBytes)
	return agentdto.BridgeToolResponse{
		Content:   []agentdto.BridgeContent{{Type: "text", Text: text}},
		Details:   result,
		IsError:   class.Status == agentdto.ToolStatusFailed,
		Terminate: shouldPauseTurn(result, terminate),
	}
}

func (s *Service) toolExecutionContext(ctx context.Context) (context.Context, context.CancelFunc) {
	timeout := s.cfg.ToolTimeout
	if timeout <= 0 {
		timeout = 10 * time.Minute
	}
	return context.WithTimeout(ctx, timeout)
}

func sanitizeMetricLabel(value, fallback string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "" || len(value) > 40 {
		return fallback
	}
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' {
			return fallback
		}
	}
	return value
}

func (s *Service) recordToolCallMetric(result string, toolName string) {
	if s.metrics == nil || s.metrics.AgentToolCalls == nil {
		return
	}
	label := strings.TrimSpace(toolName)
	if !agentservice.IsAllowedTool(label) {
		label = "unknown"
	}
	s.metrics.AgentToolCalls.WithLabelValues(label, sanitizeMetricLabel(result, "other")).Inc()
}

func (s *Service) recordReplayMetric(result string) {
	if s.metrics != nil && s.metrics.AgentToolReplays != nil {
		s.metrics.AgentToolReplays.WithLabelValues(result).Inc()
	}
}

// startToolCallTx 在 fenced 事务内创建调用行并追加 tool_started；重复调用返回已存在记录。
func (s *Service) startToolCallTx(ctx context.Context, fence agentdto.RunLeaseFence, callID, name, argumentsJSON string) (*agentdto.AgentToolCall, bool, error) {
	if !fence.Valid() {
		return nil, false, ErrStaleLease
	}
	now := time.Now().UTC()
	record := &agentdto.AgentToolCall{
		ID: uuid.NewString(), RunID: fence.RunID, CallID: callID, ToolName: name,
		ArgumentsJSON: argumentsJSON, Status: agentdto.ToolStatusRunning, LeaseEpoch: fence.LeaseEpoch,
		CreatedAt: now, UpdatedAt: now,
	}
	created := false
	_, err := s.withFencedRunTx(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, dbRun *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
		ok, createErr := tx.CreateToolCall(ctx, record)
		if createErr != nil {
			return nil, createErr
		}
		if !ok {
			return nil, errToolAlreadyExists
		}
		created = true
		payload := agentdto.ToolStartedPayload{
			CallID: callID, Name: name,
		}
		if json.Valid([]byte(argumentsJSON)) {
			payload.Arguments = json.RawMessage(argumentsJSON)
		}
		return map[string]any{}, emit(agentdto.EventToolStarted, payload)
	})
	if errors.Is(err, errToolAlreadyExists) {
		existing, found, readErr := s.store.GetToolCall(ctx, fence.RunID, callID)
		if readErr != nil {
			return nil, false, readErr
		}
		if found && existing != nil {
			return existing, false, nil
		}
		return nil, false, errors.New("工具调用创建冲突")
	}
	if err != nil {
		return nil, false, err
	}
	return record, created, nil
}

func runClosedResult() map[string]any {
	return map[string]any{
		"ok": false, "code": "run_closed", "deferred": true, "deferredCode": agentdto.ToolDeferredCancelled,
		"message": "Run 已结束，未执行", "requiredAction": agentdto.RequiredActionReportToUser,
	}
}

// existingToolCallResponse 处理同 callId 重放/并发：先鉴权（调用方已校验访问权），异参冲突，同参读已有结果。
func (s *Service) existingToolCallResponse(ctx context.Context, existing *agentdto.AgentToolCall, name, canonical string, fence agentdto.RunLeaseFence) (agentdto.BridgeToolResponse, bool, error) {
	if existing == nil {
		return agentdto.BridgeToolResponse{}, false, nil
	}
	if existing.ToolName != name || existing.ArgumentsJSON != canonical {
		result := agentservice.ToolErrorResult("idempotency_key_conflict", "同一调用标识不能改变工具或参数", agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionFixArguments)
		s.recordToolCallMetric("conflict", name)
		if s.metrics != nil && s.metrics.AgentToolReplays != nil {
			s.metrics.AgentToolReplays.WithLabelValues("conflict").Inc()
		}
		return toolResponseFromResult(result, false), true, nil
	}
	switch existing.Status {
	case agentdto.ToolStatusCompleted, agentdto.ToolStatusFailed, agentdto.ToolStatusDeferred:
		result, err := decodeStoredToolResult(existing.ResultJSON)
		if err != nil {
			return agentdto.BridgeToolResponse{}, true, err
		}
		s.recordReplayMetric("replayed")
		// present_choices 的重放保持停驻/结束当前回合语义，避免重复进入下一模型步。
		terminate := existing.Status == agentdto.ToolStatusCompleted && existing.ToolName == "present_choices"
		return toolResponseFromResult(result, terminate), true, nil
	case agentdto.ToolStatusPending:
		result, err := decodeStoredToolResult(existing.ResultJSON)
		if err != nil {
			return agentdto.BridgeToolResponse{}, true, err
		}
		s.recordReplayMetric("replayed")
		return toolResponseFromResult(result, shouldPauseTurn(result, false)), true, nil
	case agentdto.ToolStatusInterrupted:
		result := pendingToolResult(agentdto.ToolPendingInterrupted, "上一次租约中该工具调用已中断，请核对原业务键后再决定是否重试", map[string]any{
			"requiredAction": agentdto.RequiredActionReview,
		})
		s.recordReplayMetric("interrupted")
		return toolResponseFromResult(result, false), true, nil
	case agentdto.ToolStatusRunning:
		if existing.LeaseEpoch < fence.LeaseEpoch {
			interrupted := pendingToolResult(agentdto.ToolPendingInterrupted, "上一次租约中该工具调用已中断，请核对原业务键后再决定是否重试", map[string]any{
				"requiredAction": agentdto.RequiredActionReview,
			})
			encoded := agentservice.EncodeToolResult(interrupted)
			opCtx := ctx
			if opCtx == nil {
				var cancel context.CancelFunc
				opCtx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
			}
			updated := false
			_, txErr := s.withFencedRunTx(opCtx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, func(tx *repository.Store, dbRun *agentdto.AgentRun, emit func(string, any) error) (map[string]any, error) {
				ok, err := tx.MarkToolCallInterrupted(opCtx, fence.RunID, existing.CallID, encoded, fence.LeaseEpoch)
				if err != nil {
					return nil, err
				}
				if !ok {
					return nil, errNoop
				}
				updated = true
				payload := agentdto.ToolPendingPayload{
					CallID: existing.CallID, Name: existing.ToolName, Code: agentdto.ToolPendingInterrupted,
					Summary: "工具调用因失租中断，等待核对",
				}
				return map[string]any{}, emit(agentdto.EventToolPending, payload)
			})
			if txErr != nil && !errors.Is(txErr, errNoop) && !errors.Is(txErr, ErrRunClosed) {
				return agentdto.BridgeToolResponse{}, true, txErr
			}
			if updated && s.metrics != nil && s.metrics.AgentToolOutcomes != nil {
				s.metrics.AgentToolOutcomes.WithLabelValues(agentdto.ToolStatusPending).Inc()
			}
			s.recordReplayMetric("interrupted")
			return toolResponseFromResult(interrupted, false), true, nil
		}
		result := agentservice.ToolErrorResult("tool_call_in_progress", "该工具调用正在执行", agentdto.ErrorClassStateConflict, agentdto.RequiredActionRetry)
		result["retryable"] = true
		s.recordReplayMetric("in_progress")
		return toolResponseFromResult(result, false), true, nil
	default:
		result, err := decodeStoredToolResult(existing.ResultJSON)
		if err != nil {
			result = pendingToolResult(agentdto.ToolPendingNeedsReview, "工具调用状态待核对", map[string]any{"requiredAction": agentdto.RequiredActionReview})
		}
		return toolResponseFromResult(result, false), true, nil
	}
}

func (s *Service) finishToolFailureResult(ctx context.Context, fence agentdto.RunLeaseFence, callID, name string, result map[string]any, effects *toolTerminalSideEffects) (agentdto.BridgeToolResponse, error) {
	actual, _, err := s.writeToolTerminal(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, name, result, effects)
	if err != nil {
		return agentdto.BridgeToolResponse{}, err
	}
	class := agentservice.ClassifyToolResult(actual)
	s.recordToolCallMetric(class.Status, name)
	return toolResponseFromResult(actual, false), nil
}

func timeoutOrCancelResult(ctx context.Context, name string, result map[string]any) map[string]any {
	if ctx.Err() == nil {
		return nil
	}
	timeout := errors.Is(ctx.Err(), context.DeadlineExceeded)
	code := agentdto.ToolDeferredCancelled
	errorClass := agentdto.ErrorClassCancelled
	message := "工具执行已取消"
	required := agentdto.RequiredActionReportToUser
	if timeout {
		code = agentdto.ToolDeferredTimeout
		errorClass = agentdto.ErrorClassTimeout
		message = "工具执行超时"
		required = agentdto.RequiredActionRetry
	}
	maybeSubmitted := agentservice.IsMediaTool(name) || (result != nil && (result["submitted"] == true || stringValue(result["taskId"]) != ""))
	if maybeSubmitted {
		return map[string]any{
			"ok": false, "code": "result_unknown", "pending": true, "pendingCode": agentdto.ToolPendingNeedsReview,
			"message":    "提交结果未知，请按原业务键核对，禁止重复提交或计费",
			"errorClass": agentdto.ErrorClassUnknown, "errorClassLabel": agentdto.ErrorClassLabel(agentdto.ErrorClassUnknown),
			"retryable": false, "requiredAction": agentdto.RequiredActionReview,
		}
	}
	if result == nil {
		result = map[string]any{}
	}
	result["ok"] = false
	result["code"] = code
	result["errorClass"] = errorClass
	result["errorClassLabel"] = agentdto.ErrorClassLabel(errorClass)
	result["retryable"] = false
	result["requiredAction"] = required
	result["deferred"] = true
	result["deferredCode"] = code
	result["message"] = message
	return result
}

// updateReadCacheAfterTool 在工具调用结束后更新或失效进程内只读缓存；
// 返回 true 表示需要在事务内对最新 runState 置 HideReadToolsForNextStep。
func updateReadCacheAfterTool(readCache *agentservice.ReadCache, name string, cacheable, cachedRead bool, cacheArgs, result map[string]any, status string) bool {
	if cacheable && !cachedRead && status == agentdto.ToolStatusCompleted {
		readCache.Record(name, cacheArgs, result)
		return readCache.ConsumeHideReadTools()
	}
	if !agentservice.IsReadOnlyTool(name) && status != agentdto.ToolStatusDeferred {
		// 写工具成功或可能产生副作用时必须失效只读缓存；仅确定未执行的 deferred 可保留缓存。
		readCache.Invalidate()
	}
	return false
}

// HandleToolValidation 接收 Pi 在 /tool 前本地 Schema 校验失败的回报，严格绑定不可变 RunLeaseFence，按 run+callId 去重并进入统一纠正/终态。
func (s *Service) HandleToolValidation(ctx context.Context, fence agentdto.RunLeaseFence, req agentdto.BridgeToolValidationRequest) (agentdto.BridgeToolResponse, error) {
	if !fence.Valid() {
		return agentdto.BridgeToolResponse{}, ErrStaleLease
	}
	if req.RunID != "" && req.RunID != fence.RunID {
		return agentdto.BridgeToolResponse{}, ErrStaleLease
	}
	if req.ProtocolVersion != agentdto.BridgeProtocolVersion {
		return toolResponseFromResult(agentservice.ToolErrorResult("protocol_version_mismatch", "Bridge 协议版本不一致", agentdto.ErrorClassInvalidArguments, agentdto.RequiredActionReportToUser), false), nil
	}
	runID := fence.RunID
	name := strings.TrimSpace(req.Name)
	callID := strings.TrimSpace(req.CallID)
	if callID == "" {
		return toolResponseFromResult(toolgate.ArgsParseErrorResult(name, "缺少 callId"), false), nil
	}
	if !agentservice.IsAllowedTool(name) {
		result := agentservice.ToolErrorResult("unsupported_tool", "模型返回了不允许的工具 "+name, agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return toolResponseFromResult(result, false), nil
	}
	run, state, err := s.loadActiveRunFenced(ctx, fence)
	if err != nil {
		if errors.Is(err, ErrRunClosed) {
			return toolResponseFromResult(runClosedResult(), false), nil
		}
		return agentdto.BridgeToolResponse{}, err
	}
	active, guardErr := s.accountActive(ctx, run.UserID)
	if guardErr != nil {
		return agentdto.BridgeToolResponse{}, guardErr
	}
	if !active {
		_ = s.cancelRunForDisabledAccount(ctx, run.ID)
		return accountDisabledToolResponse(), nil
	}
	if s.ports.Workspace.Canvas == nil {
		return agentdto.BridgeToolResponse{}, errors.New("画布能力未配置")
	}
	accessSnapshot, accessErr := s.ports.Workspace.Canvas.GetProject(ctx, run.UserID, run.ProjectID)
	if accessErr != nil {
		return toolResponseFromResult(classifyCanvasAccessError(ctx, accessErr), false), nil
	}
	if accessSnapshot.ID != run.ProjectID || run.UserID == "" || run.ProjectID == "" {
		result := agentservice.ToolErrorResult("canvas_not_found", "画布不存在或无权访问", agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		return toolResponseFromResult(result, false), nil
	}
	canonical, supplied, malformed, malformedKind := toolgate.BridgeRequestCanonical(req.Arguments, req.ArgumentsError, req.ArgumentsDigest)
	existing, found, lookupErr := s.store.GetToolCall(ctx, runID, callID)
	if lookupErr != nil {
		return agentdto.BridgeToolResponse{}, lookupErr
	}
	if found && existing != nil {
		// 预写的参数错误回执在此原样回放；同调用同身份不重复计数，异参由 existingToolCallResponse 拒绝。
		resp, handled, handleErr := s.existingToolCallResponse(ctx, existing, name, canonical, fence)
		if handled || handleErr != nil {
			return resp, handleErr
		}
	}
	record, created, startErr := s.startToolCallTx(ctx, fence, callID, name, canonical)
	if startErr != nil {
		if errors.Is(startErr, ErrStaleLease) {
			return agentdto.BridgeToolResponse{}, startErr
		}
		if errors.Is(startErr, ErrRunClosed) {
			return toolResponseFromResult(runClosedResult(), false), nil
		}
		return agentdto.BridgeToolResponse{}, startErr
	}
	if !created {
		resp, handled, handleErr := s.existingToolCallResponse(ctx, record, name, canonical, fence)
		if handled || handleErr != nil {
			return resp, handleErr
		}
	}
	policy, policyErr := s.loadToolPolicy(ctx, runID, run.UserID, "tool")
	if policyErr != nil {
		s.metricsIncAgentTool("rejected", name)
		s.metricsIncToolPolicyRejection(name, toolRejectReasonPolicyUnavailable)
		result := agentservice.ToolErrorResult("tool_policy_unavailable", "工具配置暂不可用，请稍后重试", agentdto.ErrorClassStateConflict, agentdto.RequiredActionRetry)
		result["retryable"] = true
		return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
	}
	allowedDefinitions, decisions := toolgate.Evaluate(toolRuntimeContext(state), policy)
	decision, knownTool := decisions[name]
	if !knownTool || !decision.Allowed {
		s.metricsIncAgentTool("rejected", name)
		if knownTool {
			s.metricsIncToolPolicyRejection(name, decision.Reason)
		}
		code, message := "tool_unavailable", "该工具当前运行条件未满足"
		if decision.Reason == toolRejectReasonDisabled {
			code, message = "tool_disabled", "该工具已被管理员禁用"
		} else if labels := toolgate.ConditionLabelText(decision.Conditions); labels != "" {
			message += "：" + labels
		}
		result := agentservice.ToolErrorResult(code, message, agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
		result["taskSubmitted"] = false
		return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
	}
	permission, permissionErr := s.store.Permission(ctx, run.UserID, run.ProjectID, run.ConversationID)
	if permissionErr != nil {
		return agentdto.BridgeToolResponse{}, permissionErr
	}
	if agentservice.IsWriteTool(name) || name == "memory_update" {
		if permission.Mode == "read_only" {
			result := agentservice.ToolErrorResult("read_only", "当前会话只读", agentdto.ErrorClassPermissionViolation, agentdto.RequiredActionAskUser)
			return s.finishToolFailureResult(ctx, fence, callID, name, result, nil)
		}
		pending, e := s.store.HasPending(ctx, run.UserID, runID)
		if e != nil {
			return agentdto.BridgeToolResponse{}, e
		}
		if pending {
			result := map[string]any{
				"ok": false, "code": agentdto.ToolDeferredApprovalDeferred, "deferred": true,
				"deferredCode": agentdto.ToolDeferredApprovalDeferred,
				"message":      "请先处理待审批操作", "requiredAction": agentdto.RequiredActionResend,
				"taskSubmitted": false,
			}
			actual, _, writeErr := s.writeToolTerminal(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, name, result, nil)
			if writeErr != nil {
				return agentdto.BridgeToolResponse{}, writeErr
			}
			return toolResponseFromResult(actual, false), nil
		}
	}
	exposed := toolgate.ExposedSchemasForRun(state.ExposedToolNames, allowedDefinitions)
	var result map[string]any
	switch {
	case malformed:
		result = toolgate.ParameterReceipt(name, callID, toolgate.MalformedArgumentsIssue(malformedKind), exposed)
	case len(req.Arguments) > agentservice.MaxToolArgumentBytes:
		result = toolgate.ParameterReceipt(name, callID, toolgate.MalformedArgumentsIssue("too_long"), exposed)
	default:
		if validationErr := tools.ValidateArgumentsAt(name, supplied, ""); validationErr != nil {
			result = toolgate.ValidateToolResultReceipt(name, callID, validationErr.Result("invalid_arguments"), exposed)
		} else {
			code := strings.TrimSpace(req.Code)
			if code == "" {
				code = "tool_validation_failed"
			}
			message := strings.TrimSpace(req.Message)
			field, issue, expected, guidance := "", "invalid_arguments", "", ""
			if len(req.Issues) > 0 {
				first := req.Issues[0]
				field, issue, expected, guidance = first.Field, first.Issue, first.Expected, first.Guidance
			}
			if message == "" {
				message = "工具参数校验失败"
			}
			result = agentservice.ToolValidationFailureResult(name, code, message, field, issue, expected, guidance, nil)
			result["reason"] = agentdto.InvalidArgumentsReason
			result["taskSubmitted"] = false
			result["callId"] = callID
			if len(req.Issues) > 0 {
				issues := make([]map[string]any, 0, len(req.Issues))
				for _, item := range req.Issues {
					issues = append(issues, map[string]any{
						"field": item.Field, "issue": item.Issue, "expected": item.Expected, "guidance": item.Guidance,
					})
				}
				result["issues"] = issues
			}
			toolgate.AttachExposedToolContract(result, name, exposed)
		}
	}
	agentservice.ApplyToolErrorContract(result)
	if reqCode := strings.TrimSpace(req.Code); reqCode != "" {
		// Pi 校验回调保留原始校验 code（tool_validation_failed），reason/字段仍由服务端统一生成。
		result["code"] = reqCode
	}
	actual, _, writeErr := s.writeToolTerminal(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, name, result, nil)
	if writeErr != nil {
		return agentdto.BridgeToolResponse{}, writeErr
	}
	// Pi 在 /tool 前拒绝的调用按已声明身份和租约去重：重复回报同 callId 只读已有结果（含服务端预写回执）。
	return toolResponseFromResult(actual, false), nil
}
