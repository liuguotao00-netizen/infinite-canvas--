package toolgate

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/modules/agent/toolcatalog"
)

// BatchPlan 是一次原生工具调用批次的整步检查结果。
// Structural 非空表示调用身份/工具名/批次上限/整体输出上限无法可靠配对，必须整步拒绝且零工具副作用；
// 否则 Calls 与入参一一对应，Kind 为空表示可继续进入正常权限、审批、校验与执行流程。
type BatchPlan struct {
	Structural *BatchFailure
	Calls      []BatchCallIssue
}

// BatchFailure 描述导致整步拒绝的结构性错误。
type BatchFailure struct {
	Code    string
	Message string
}

// BatchCallIssue 描述单个工具调用在批次预检阶段命中的参数问题或策略拒绝。
type BatchCallIssue struct {
	Kind       string // parameter | policy
	Code       string
	Message    string
	Field      string
	Issue      string
	Expected   string
	Guidance   string
	ErrorKind  string // invalid_json | not_object | too_long（参数类）
	ChildTool  string
	Conditions []toolcatalog.Condition
}

// RawToolArguments 返回上游工具调用的原始参数文本。
func RawToolArguments(call agentdto.BridgeToolCall) string {
	if call.ArgumentsRaw != "" {
		return call.ArgumentsRaw
	}
	return string(call.Arguments)
}

// ToolCallArgumentsState 返回原始参数文本、参数解析错误类型与稳定摘要。
func ToolCallArgumentsState(call agentdto.BridgeToolCall) (raw, errorKind, digest string) {
	raw = RawToolArguments(call)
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

// PlanModelToolBatch 先检查整步结构（≤32 调用、≤128KB 总参、唯一非空 ID、白名单工具名），
// 再逐调用分类策略拒绝（含 apply_canvas_batch 子工具穿透检查）与参数问题（超 32KB / JSON 非法 / 非对象）。
func PlanModelToolBatch(calls []agentdto.BridgeToolCall, decisions map[string]Decision) BatchPlan {
	plan := BatchPlan{Calls: make([]BatchCallIssue, len(calls))}
	if len(calls) > agentservice.MaxToolCallsPerStep {
		plan.Structural = &BatchFailure{
			Code:    "invalid_tool_calls",
			Message: fmt.Sprintf("模型单步返回 %d 个工具调用，超过 %d 个上限，已整步拒绝", len(calls), agentservice.MaxToolCallsPerStep),
		}
		return plan
	}
	seen := map[string]bool{}
	total := 0
	for _, call := range calls {
		raw, _, _ := ToolCallArgumentsState(call)
		total += len(raw)
		if total > agentservice.MaxToolArgumentsTotalBytes {
			plan.Structural = &BatchFailure{
				Code:    "invalid_tool_calls",
				Message: fmt.Sprintf("模型单步工具参数总量超过 %d 字节上限，已整步拒绝", agentservice.MaxToolArgumentsTotalBytes),
			}
			return plan
		}
	}
	for _, call := range calls {
		id := strings.TrimSpace(call.ID)
		if id == "" || len(id) > 160 || !utf8.ValidString(id) || invalidToolCallID(id) {
			plan.Structural = &BatchFailure{Code: "invalid_tool_calls", Message: "模型返回的工具调用 ID 无效，无法可靠配对回执，已整步拒绝"}
			return plan
		}
		if seen[id] {
			plan.Structural = &BatchFailure{Code: "invalid_tool_calls", Message: "模型同批工具调用包含重复 ID，无法可靠配对回执，已整步拒绝"}
			return plan
		}
		seen[id] = true
		name := strings.TrimSpace(call.Name)
		if name == "" || len(name) > 80 || !utf8.ValidString(name) || !agentservice.IsAllowedTool(name) {
			plan.Structural = &BatchFailure{Code: "invalid_tool_calls", Message: "模型返回了无效工具名，已整步拒绝"}
			return plan
		}
	}
	disabledSet := make(map[string]bool)
	for name, decision := range decisions {
		if !decision.Allowed && decision.Reason == RejectReasonDisabled {
			disabledSet[name] = true
		}
	}
	for index, call := range calls {
		name := strings.TrimSpace(call.Name)
		raw, errorKind, _ := ToolCallArgumentsState(call)
		decision, known := decisions[name]
		if !known || !decision.Allowed {
			issue := BatchCallIssue{Kind: "policy", Conditions: decision.Conditions}
			if decision.Reason == RejectReasonDisabled {
				issue.Code = "tool_disabled"
				issue.Message = "该工具已被管理员禁用"
			} else {
				issue.Code = "tool_unavailable"
				issue.Message = "该工具当前运行条件未满足"
				if labels := ConditionLabelText(decision.Conditions); labels != "" {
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
			continue
		}
		if name == "apply_canvas_batch" && len(raw) > 0 {
			var parsed map[string]any
			if json.Unmarshal([]byte(raw), &parsed) == nil && parsed != nil {
				if rej := CheckInvocation(name, []byte(raw), parsed, decisions, disabledSet); rej != nil {
					plan.Calls[index] = BatchCallIssue{
						Kind:       "policy",
						Code:       rej.Code,
						Message:    rej.Message,
						ChildTool:  rej.ChildTool,
						Conditions: rej.Conditions,
					}
				}
			}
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

func parameterIssue(errorKind, code, message, field, issue, expected, guidance string) BatchCallIssue {
	return BatchCallIssue{
		Kind: "parameter", Code: code, Message: message, Field: field, Issue: issue,
		Expected: expected, Guidance: guidance, ErrorKind: errorKind,
	}
}

// MalformedArgumentsIssue 将参数解析错误类型映射为统一结构化问题。
func MalformedArgumentsIssue(errorKind string) BatchCallIssue {
	return malformedArgumentsIssue(errorKind)
}

func malformedArgumentsIssue(errorKind string) BatchCallIssue {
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

// ArgsParseErrorResult 为无法绑定 callId 或参数无法解析的调用生成结构化纠偏回执（不执行任何工具）。
func ArgsParseErrorResult(name, message string) map[string]any {
	return ParameterReceipt(name, "", BatchCallIssue{
		Kind: "parameter", Code: "invalid_arguments", Message: message,
		Issue: "invalid_arguments", Guidance: "请检查原始参数与调用 ID 后以新的调用 ID 重新提交",
	}, nil)
}

// ParameterReceipt 把批次参数问题转换为绑定原 callId 的结构化纠偏回执。
func ParameterReceipt(name, callID string, issue BatchCallIssue, exposed map[string]map[string]any) map[string]any {
	result := agentservice.ToolValidationFailureResult(name, issue.Code, issue.Message, issue.Field, issue.Issue, issue.Expected, issue.Guidance, nil)
	result["reason"] = agentdto.InvalidArgumentsReason
	result["taskSubmitted"] = false
	if callID != "" {
		result["callId"] = callID
	}
	result["issues"] = []map[string]any{{
		"field": issue.Field, "issue": issue.Issue, "expected": issue.Expected, "guidance": issue.Guidance,
	}}
	AttachExposedToolContract(result, name, exposed)
	return result
}

// PolicyRejectReceipt 把策略拒绝转换为结构化工具错误回执。
func PolicyRejectReceipt(issue BatchCallIssue) map[string]any {
	result := agentservice.ToolErrorResult(issue.Code, issue.Message, agentdto.ErrorClassAdmissionFailure, agentdto.RequiredActionReportToUser)
	result["taskSubmitted"] = false
	if issue.ChildTool != "" {
		result["childTool"] = issue.ChildTool
	}
	return result
}

// ValidateToolResultReceipt 为服务端 Schema 校验失败补齐跨端一致字段，只附加本轮暴露工具的 schema。
// baseResult 由调用方传入（例如 validation.Result("invalid_arguments")），避免本包反向依赖 tools。
func ValidateToolResultReceipt(name, callID string, baseResult map[string]any, exposed map[string]map[string]any) map[string]any {
	var result map[string]any
	if baseResult != nil {
		result = make(map[string]any, len(baseResult)+4)
		for key, value := range baseResult {
			result[key] = value
		}
	} else {
		result = agentservice.ToolValidationFailureResult(name, "invalid_arguments", "工具参数校验失败", "", "invalid_arguments", "", "请按本轮工具参数契约修正后以新的调用 ID 重新提交", nil)
	}
	result["reason"] = agentdto.InvalidArgumentsReason
	result["taskSubmitted"] = false
	if callID != "" {
		result["callId"] = callID
	}
	AttachExposedToolContract(result, name, exposed)
	return result
}

// ToolCallCanonicalForIssue 让预写回执身份与 Pi /tool-validation、/tool 回调计算保持一致。
func ToolCallCanonicalForIssue(call agentdto.BridgeToolCall, issue BatchCallIssue) string {
	raw := RawToolArguments(call)
	kind := issue.ErrorKind
	if kind == "" {
		_, parseKind, _ := ToolCallArgumentsState(call)
		kind = parseKind
		if kind == "" && len(raw) > agentservice.MaxToolArgumentBytes {
			kind = "too_long"
		}
	}
	if kind != "" {
		return agentservice.InvalidArgumentsCanonical(kind, agentservice.ToolArgumentsDigest(raw))
	}
	canonical, _, malformed, parseKind := ToolCallCanonical(call)
	if malformed {
		return agentservice.InvalidArgumentsCanonical(parseKind, agentservice.ToolArgumentsDigest(raw))
	}
	if canonical == "" {
		canonical = "{}"
	}
	return canonical
}

// BridgeRequestCanonical 统一 HandleTool 与 HandleToolValidation 的调用身份计算。
// 参数非法/非对象时按错误类型 + 原始文本摘要生成稳定 canonical，不把坏参数当合法空对象。
func BridgeRequestCanonical(rawArguments json.RawMessage, rawError, rawDigest string) (canonical string, args map[string]any, malformed bool, errorKind string) {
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

// ToolCallCanonical 从已解析的上游调用得到与 Bridge 请求一致的 canonical 和规范化参数。
func ToolCallCanonical(call agentdto.BridgeToolCall) (canonical string, args map[string]any, malformed bool, errorKind string) {
	raw, kind, digest := ToolCallArgumentsState(call)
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
