package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"mfncanvas/internal/modules/agent/application/tools"
	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/modules/agent/toolcatalog"
)

// modelToolBatchPlan 是一次原生工具调用批次的整步检查结果。
// Structural 非空表示调用身份/工具名/批次上限/整体输出上限无法可靠配对，必须整步拒绝且零工具副作用；
// 否则 Calls 与入参一一对应，Kind 为空表示可继续进入正常权限、审批、校验与执行流程。
type modelToolBatchPlan struct {
	Structural *modelBatchFailure
	Calls      []modelBatchCallIssue
}

type modelBatchFailure struct {
	Code    string
	Message string
}

type modelBatchCallIssue struct {
	Kind       string // parameter | policy
	Code       string
	Message    string
	Field      string
	Issue      string
	Expected   string
	Guidance   string
	ErrorKind  string // invalid_json | not_object | too_long（参数类）
	Decisions  string
	Conditions []string
}

func rawToolArguments(call agentdto.BridgeToolCall) string {
	if call.ArgumentsRaw != "" {
		return call.ArgumentsRaw
	}
	return string(call.Arguments)
}

// toolCallArgumentsState 返回原始参数文本、参数解析错误类型与稳定摘要。
func toolCallArgumentsState(call agentdto.BridgeToolCall) (raw, errorKind, digest string) {
	raw = rawToolArguments(call)
	errorKind = strings.TrimSpace(call.ArgumentsError)
	if errorKind == "" {
		errorKind = agentservice.ToolArgumentsIssue(raw)
	}
	if errorKind != "" {
		digest = strings.TrimSpace(call.ArgumentsDigest)
		if digest == "" {
			digest = agentservice.ToolArgumentsDigest(raw)
		}
	}
	return raw, errorKind, digest
}

// planModelToolBatch 先检查整步结构，再按调用分类参数问题与策略拒绝。
// 无效/重复 ID、无效工具名、超批次数量或整体参数输出上限都整步拒绝：
// 这些场景无法按调用 ID 可靠配对，逐调用纠偏会产生歧义。
func planModelToolBatch(calls []agentdto.BridgeToolCall, decisions map[string]toolDecision) modelToolBatchPlan {
	plan := modelToolBatchPlan{Calls: make([]modelBatchCallIssue, len(calls))}
	if len(calls) > agentservice.MaxToolCallsPerStep {
		plan.Structural = &modelBatchFailure{
			Code:    "invalid_tool_calls",
			Message: fmt.Sprintf("模型单步返回 %d 个工具调用，超过 %d 个上限，已整步拒绝", len(calls), agentservice.MaxToolCallsPerStep),
		}
		return plan
	}
	seen := map[string]bool{}
	total := 0
	for _, call := range calls {
		raw, _, _ := toolCallArgumentsState(call)
		total += len(raw)
		if total > agentservice.MaxToolArgumentsTotalBytes {
			plan.Structural = &modelBatchFailure{
				Code:    "invalid_tool_calls",
				Message: fmt.Sprintf("模型单步工具参数总量超过 %d 字节上限，已整步拒绝", agentservice.MaxToolArgumentsTotalBytes),
			}
			return plan
		}
	}
	for _, call := range calls {
		id := strings.TrimSpace(call.ID)
		if id == "" || len(id) > 160 || !utf8.ValidString(id) || invalidToolCallID(id) {
			plan.Structural = &modelBatchFailure{Code: "invalid_tool_calls", Message: "模型返回的工具调用 ID 无效，无法可靠配对回执，已整步拒绝"}
			return plan
		}
		if seen[id] {
			plan.Structural = &modelBatchFailure{Code: "invalid_tool_calls", Message: "模型同批工具调用包含重复 ID，无法可靠配对回执，已整步拒绝"}
			return plan
		}
		seen[id] = true
		name := strings.TrimSpace(call.Name)
		if name == "" || len(name) > 80 || !utf8.ValidString(name) || !agentservice.IsAllowedTool(name) {
			plan.Structural = &modelBatchFailure{Code: "invalid_tool_calls", Message: "模型返回了无效工具名，已整步拒绝"}
			return plan
		}
	}
	for index, call := range calls {
		name := strings.TrimSpace(call.Name)
		raw, errorKind, _ := toolCallArgumentsState(call)
		decision, known := decisions[name]
		if !known || !decision.Allowed {
			issue := modelBatchCallIssue{Kind: "policy"}
			if decision.Reason == toolRejectReasonDisabled {
				issue.Code = "tool_disabled"
				issue.Message = "该工具已被管理员禁用"
			} else {
				issue.Code = "tool_unavailable"
				issue.Message = "该工具当前运行条件未满足"
				if labels := toolConditionLabelText(decision.Conditions); labels != "" {
					issue.Message += "：" + labels
				}
			}
			plan.Calls[index] = issue
			continue
		}
		if len(raw) > agentservice.MaxToolArgumentBytes {
			plan.Calls[index] = parameterIssue("too_long",
				"invalid_arguments",
				fmt.Sprintf("arguments 超过 %d 字节上限，请拆分调用", agentservice.MaxToolArgumentBytes),
				"arguments", "too_long", fmt.Sprintf("不超过 %d 字节", agentservice.MaxToolArgumentBytes),
				"长文本请拆分为多次调用，例如先创建结构再逐段补充；本次调用未执行，请以新的调用 ID 重新提交")
			continue
		}
		if errorKind != "" {
			plan.Calls[index] = malformedArgumentsIssue(errorKind)
		}
	}
	return plan
}

func invalidToolCallID(id string) bool {
	for _, r := range id {
		if r <= 0x20 || r == 0x7f || r == utf8.RuneError {
			return true
		}
	}
	return false
}

func parameterIssue(errorKind, code, message, field, issue, expected, guidance string) modelBatchCallIssue {
	return modelBatchCallIssue{
		Kind: "parameter", Code: code, Message: message, Field: field, Issue: issue,
		Expected: expected, Guidance: guidance, ErrorKind: errorKind,
	}
}

func malformedArgumentsIssue(errorKind string) modelBatchCallIssue {
	switch errorKind {
	case "invalid_json":
		return parameterIssue("invalid_json", "invalid_arguments", "arguments 不是合法的 JSON 对象", "arguments",
			"invalid_json", "合法 JSON 对象", "请修正 arguments 的 JSON 语法后以新的调用 ID 重新提交；本次调用未执行，不会使用空对象代替")
	case "not_object":
		return parameterIssue("not_object", "invalid_arguments", "arguments 必须是 JSON 对象", "arguments",
			"invalid_type", "object", "arguments 不能是数组、字符串或数字；请修正后以新的调用 ID 重新提交")
	default:
		return parameterIssue(errorKind, "invalid_arguments", "arguments 无法解析为 JSON 对象", "arguments",
			"invalid_json", "合法 JSON 对象", "请修正 arguments 后以新的调用 ID 重新提交；本次调用未执行")
	}
}

// exposedToolSchemas 汇总本轮实际暴露给模型的工具参数契约（仅这些工具可随参数错误回执返回 schema）。
func exposedToolSchemas(reqTools []map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, item := range reqTools {
		name := toolNameFromOpenAIItem(item)
		if name == "" {
			continue
		}
		var params map[string]any
		if fn, ok := item["function"].(map[string]any); ok {
			params, _ = fn["parameters"].(map[string]any)
		} else if raw, ok := item["parameters"].(map[string]any); ok {
			params = raw
		}
		if params != nil {
			out[name] = params
		}
	}
	return out
}

// exposedSchemasForRun 返回本轮实际暴露给模型的工具参数契约。
// 模型步记录过实际暴露工具时严格取交集，避免把被禁用/隐藏工具 schema 带回回执；直连工具回调无模型步时回落允许工具集。
func exposedSchemasForRun(state *runState, definitions []toolcatalog.Definition) map[string]map[string]any {
	allowed := make(map[string]map[string]any, len(definitions))
	for _, definition := range definitions {
		if definition.InputSchema != nil {
			allowed[definition.Name] = definition.InputSchema
		}
	}
	if state == nil || len(state.ExposedToolNames) == 0 {
		return allowed
	}
	exposed := make(map[string]map[string]any, len(state.ExposedToolNames))
	for _, name := range state.ExposedToolNames {
		if schema, ok := allowed[name]; ok {
			exposed[name] = schema
		}
	}
	return exposed
}

func openAIToolNames(items []map[string]any) []string {
	names := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		name := toolNameFromOpenAIItem(item)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

func attachExposedToolContract(result map[string]any, name string, exposed map[string]map[string]any) {
	if result == nil || exposed == nil {
		return
	}
	schema, ok := exposed[strings.TrimSpace(name)]
	if !ok || schema == nil {
		return
	}
	if _, exists := result["parameters"]; !exists {
		result["parameters"] = schema
	}
}

// argsParseErrorResult 为无法绑定 callId 或参数无法解析的调用生成结构化纠偏回执（不执行任何工具）。
func argsParseErrorResult(name, message string) map[string]any {
	return parameterReceipt(name, "", modelBatchCallIssue{
		Kind: "parameter", Code: "invalid_arguments", Message: message,
		Issue: "invalid_arguments", Guidance: "请检查原始参数与调用 ID 后以新的调用 ID 重新提交",
	}, nil)
}

// parameterReceipt 把批次参数问题转换为绑定原 callId 的结构化纠偏回执。
func parameterReceipt(name, callID string, issue modelBatchCallIssue, exposed map[string]map[string]any) map[string]any {
	result := agentservice.ToolValidationFailureResult(name, issue.Code, issue.Message, issue.Field, issue.Issue, issue.Expected, issue.Guidance, nil)
	result["reason"] = agentdto.InvalidArgumentsReason
	result["taskSubmitted"] = false
	if callID != "" {
		result["callId"] = callID
	}
	result["issues"] = []map[string]any{{
		"field": issue.Field, "issue": issue.Issue, "expected": issue.Expected, "guidance": issue.Guidance,
	}}
	attachExposedToolContract(result, name, exposed)
	return result
}

func policyRejectReceipt(issue modelBatchCallIssue) map[string]any {
	result := agentservice.ToolErrorResult(issue.Code, issue.Message, agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
	result["taskSubmitted"] = false
	return result
}

func (s *Service) prewriteModelToolBatchFailures(ctx context.Context, fence agentdto.RunLeaseFence, run *agentdto.AgentRun, calls []agentdto.BridgeToolCall, plan modelToolBatchPlan, exposed map[string]map[string]any) error {
	for index, call := range calls {
		issue := plan.Calls[index]
		if issue.Kind == "" {
			continue
		}
		name := strings.TrimSpace(call.Name)
		callID := strings.TrimSpace(call.ID)
		canonical := toolCallCanonicalForIssue(call, issue)
		existing, found, err := s.store.GetToolCall(ctx, run.ID, callID)
		if err != nil {
			return err
		}
		if found && existing != nil {
			// 恢复/重放不覆盖既有回执，也不重复计入纠偏次数。
			continue
		}
		var result map[string]any
		if issue.Kind == "policy" {
			result = policyRejectReceipt(issue)
		} else {
			result = parameterReceipt(name, callID, issue, exposed)
		}
		_, created, err := s.startToolCallTx(ctx, fence, callID, name, canonical)
		if err != nil {
			return err
		}
		if !created {
			continue
		}
		if _, _, err := s.writeToolTerminal(ctx, fence.RunID, fence.LeaseOwner, fence.LeaseEpoch, callID, name, result, nil); err != nil {
			return err
		}
	}
	return nil
}

// toolCallCanonicalForIssue 让预写回执身份与 Pi /tool-validation、/tool 回调计算保持一致。
func toolCallCanonicalForIssue(call agentdto.BridgeToolCall, issue modelBatchCallIssue) string {
	raw := rawToolArguments(call)
	kind := issue.ErrorKind
	if kind == "" {
		_, parseKind, _ := toolCallArgumentsState(call)
		kind = parseKind
		if kind == "" && len(raw) > agentservice.MaxToolArgumentBytes {
			kind = "too_long"
		}
	}
	if kind != "" {
		return agentservice.InvalidArgumentsCanonical(kind, agentservice.ToolArgumentsDigest(raw))
	}
	canonical, _, malformed, parseKind := toolCallCanonical(call)
	if malformed {
		return agentservice.InvalidArgumentsCanonical(parseKind, agentservice.ToolArgumentsDigest(raw))
	}
	if canonical == "" {
		canonical = "{}"
	}
	return canonical
}

// validateToolResultReceipt 为服务端 Schema 校验失败补齐跨端一致字段，只附加本轮暴露工具的 schema。
func validateToolResultReceipt(name, callID string, validation *tools.ValidationError, exposed map[string]map[string]any) map[string]any {
	var result map[string]any
	if validation != nil {
		result = validation.Result("invalid_arguments")
	} else {
		result = agentservice.ToolValidationFailureResult(name, "invalid_arguments", "工具参数校验失败", "", "invalid_arguments", "", "请按本轮工具参数契约修正后以新的调用 ID 重新提交", nil)
	}
	result["reason"] = agentdto.InvalidArgumentsReason
	result["taskSubmitted"] = false
	if callID != "" {
		result["callId"] = callID
	}
	attachExposedToolContract(result, name, exposed)
	return result
}

// bridgeRequestCanonical 统一 HandleTool 与 HandleToolValidation 的调用身份计算。
// 参数非法/非对象时按错误类型 + 原始文本摘要生成稳定 canonical，不把坏参数当合法空对象。
func bridgeRequestCanonical(rawArguments json.RawMessage, rawError, rawDigest string) (canonical string, args map[string]any, malformed bool, errorKind string) {
	rawText := ""
	if len(rawArguments) > 0 {
		rawText = strings.TrimSpace(string(rawArguments))
	}
	errorKind = strings.TrimSpace(rawError)
	if errorKind == "" && rawText != "" && len(rawArguments) > 0 {
		errorKind = agentservice.ToolArgumentsIssue(rawText)
	}
	if errorKind != "" {
		digest := strings.TrimSpace(rawDigest)
		if digest == "" {
			digest = agentservice.ToolArgumentsDigest(rawText)
		}
		return agentservice.InvalidArgumentsCanonical(errorKind, digest), nil, true, errorKind
	}
	if rawText == "" {
		return "{}", map[string]any{}, false, ""
	}
	if err := json.Unmarshal([]byte(rawText), &args); err != nil || args == nil {
		kind := "not_object"
		if err != nil {
			kind = "invalid_json"
		}
		return agentservice.InvalidArgumentsCanonical(kind, agentservice.ToolArgumentsDigest(rawText)), nil, true, kind
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		return agentservice.InvalidArgumentsCanonical("not_object", agentservice.ToolArgumentsDigest(rawText)), nil, true, "not_object"
	}
	return string(encoded), args, false, ""
}

// toolCallCanonical 从已解析的上游调用得到与 Bridge 请求一致的 canonical 和规范化参数。
func toolCallCanonical(call agentdto.BridgeToolCall) (canonical string, args map[string]any, malformed bool, errorKind string) {
	raw, kind, digest := toolCallArgumentsState(call)
	if kind != "" {
		return agentservice.InvalidArgumentsCanonical(kind, digest), nil, true, kind
	}
	if strings.TrimSpace(raw) == "" {
		return "{}", map[string]any{}, false, ""
	}
	if err := json.Unmarshal([]byte(raw), &args); err != nil || args == nil {
		return agentservice.InvalidArgumentsCanonical("not_object", agentservice.ToolArgumentsDigest(raw)), nil, true, "not_object"
	}
	encoded, err := json.Marshal(args)
	if err != nil {
		return agentservice.InvalidArgumentsCanonical("not_object", agentservice.ToolArgumentsDigest(raw)), nil, true, "not_object"
	}
	return string(encoded), args, false, ""
}
