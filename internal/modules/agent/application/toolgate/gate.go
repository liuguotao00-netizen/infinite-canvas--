// Package toolgate 提供零数据库依赖的工具策略评估、调用门禁、批量结构校验与错误分类能力。
// 本包严禁依赖 application 根包、tools 子包及任何数据库/存储层。
package toolgate

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/modules/agent/toolcatalog"
)

const (
	// RejectReasonDisabled 表示工具已被管理员显式禁用。
	RejectReasonDisabled = "disabled"
	// RejectReasonConditionUnmet 表示工具所需的运行时前置条件未满足。
	RejectReasonConditionUnmet = "condition_unmet"
	// RejectReasonPolicyUnavailable 表示工具策略读取失败导致拒绝放行（fail-closed）。
	RejectReasonPolicyUnavailable = "policy_unavailable"
)

// Decision 表示单个工具在当前运行上下文与管理员策略下的准入判定结果。
type Decision struct {
	Name       string
	Allowed    bool
	Reason     string
	Conditions []toolcatalog.Condition
}

// Rejection 表示单次工具调用在门禁层被拦截的结构化原因。
type Rejection struct {
	Code           string
	Reason         string
	Message        string
	ErrorClass     string
	RequiredAction string
	Field          string
	Issue          string
	Expected       string
	Guidance       string
	Conditions     []toolcatalog.Condition
	ChildTool      string
}

// ToResult 将门禁拒绝转换为前后端与模型统一识别的结构化工具错误回执。
func (r *Rejection) ToResult(toolName, callID string) map[string]any {
	if r == nil {
		return nil
	}
	if r.ErrorClass == agentdto.ErrorClassInvalidArguments || r.Issue == "too_long" {
		result := agentservice.ToolValidationFailureResult(
			toolName, r.Code, r.Message, r.Field, r.Issue, r.Expected, r.Guidance, nil,
		)
		result["reason"] = agentdto.InvalidArgumentsReason
		result["taskSubmitted"] = false
		if callID != "" {
			result["callId"] = callID
		}
		if r.Field != "" || r.Issue != "" {
			result["issues"] = []map[string]any{{
				"field":    r.Field,
				"issue":    r.Issue,
				"expected": r.Expected,
				"guidance": r.Guidance,
			}}
		}
		return result
	}
	result := agentservice.ToolErrorResult(r.Code, r.Message, r.ErrorClass, r.RequiredAction)
	result["taskSubmitted"] = false
	if callID != "" {
		result["callId"] = callID
	}
	if r.ChildTool != "" {
		result["childTool"] = r.ChildTool
	}
	return result
}

// defaultToolPolicy 返回默认开启全部目录工具的初始策略。
func defaultToolPolicy() agentdto.ToolPolicy {
	return agentdto.ToolPolicy{Revision: 1, DisabledTools: []string{}}
}

// NormalizeToolPolicy 对策略做版本号兜底、白名单过滤、去重与稳定排序。
func NormalizeToolPolicy(policy agentdto.ToolPolicy) agentdto.ToolPolicy {
	if policy.Revision < 1 {
		policy.Revision = 1
	}
	seen := make(map[string]bool, len(policy.DisabledTools))
	disabled := make([]string, 0, len(policy.DisabledTools))
	for _, name := range policy.DisabledTools {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] || !toolcatalog.IsAllowed(name) {
			continue
		}
		seen[name] = true
		disabled = append(disabled, name)
	}
	sort.Strings(disabled)
	policy.DisabledTools = disabled
	return policy
}

// DisabledSet 将策略中的禁用列表转换为便于 O(1) 判定的只读集合。
func DisabledSet(policy agentdto.ToolPolicy) map[string]bool {
	out := make(map[string]bool, len(policy.DisabledTools))
	for _, name := range policy.DisabledTools {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			out[trimmed] = true
		}
	}
	return out
}

// Evaluate 是模型暴露、起始装配与 Bridge 执行共用的唯一工具准入判定函数。
func Evaluate(runtimeCtx toolcatalog.RuntimeContext, policy agentdto.ToolPolicy) ([]toolcatalog.Definition, map[string]Decision) {
	disabled := DisabledSet(policy)
	allowed := make([]toolcatalog.Definition, 0, toolcatalog.Count())
	decisions := make(map[string]Decision, toolcatalog.Count())
	for _, definition := range toolcatalog.All() {
		decision := Decision{Name: definition.Name, Allowed: true}
		if disabled[definition.Name] {
			decision.Allowed = false
			decision.Reason = RejectReasonDisabled
		} else if !definition.Available(runtimeCtx) {
			decision.Allowed = false
			decision.Reason = RejectReasonConditionUnmet
			decision.Conditions = toolcatalog.ConditionDetails(definition)
		}
		decisions[definition.Name] = decision
		if decision.Allowed {
			allowed = append(allowed, definition)
		}
	}
	return allowed, decisions
}

// CheckInvocation 在工具进入实际执行或审批前执行统一安全复核：
// 1. 工具名白名单与策略准入判定（decisions 与 disabledSet 双保险）；
// 2. 原始参数长度不得超过 agentservice.MaxToolArgumentBytes（32KB），超限返回 too_long；
// 3. apply_canvas_batch 必须穿透检查全部子工具，封堵通过批量包装绕过禁用策略的漏洞。
func CheckInvocation(name string, rawArgs []byte, args map[string]any, decisions map[string]Decision, disabledSet map[string]bool) *Rejection {
	toolName := strings.TrimSpace(name)
	if toolName == "" || !toolcatalog.IsAllowed(toolName) {
		return &Rejection{
			Code:           "unsupported_tool",
			Reason:         "unsupported_tool",
			Message:        "模型返回了不允许的工具 " + toolName,
			ErrorClass:     agentdto.ErrorClassInvalidArguments,
			RequiredAction: agentdto.RequiredActionFixArguments,
		}
	}
	if disabledSet[toolName] {
		return &Rejection{
			Code:           "tool_disabled",
			Reason:         RejectReasonDisabled,
			Message:        "该工具已被管理员禁用",
			ErrorClass:     agentdto.ErrorClassAdmissionFailure,
			RequiredAction: agentdto.RequiredActionReportToUser,
		}
	}
	if len(decisions) > 0 {
		decision, known := decisions[toolName]
		if !known || !decision.Allowed {
			if decision.Reason == RejectReasonDisabled {
				return &Rejection{
					Code:           "tool_disabled",
					Reason:         RejectReasonDisabled,
					Message:        "该工具已被管理员禁用",
					ErrorClass:     agentdto.ErrorClassAdmissionFailure,
					RequiredAction: agentdto.RequiredActionReportToUser,
				}
			}
			msg := "该工具当前运行条件未满足"
			if labels := ConditionLabelText(decision.Conditions); labels != "" {
				msg += "：" + labels
			}
			return &Rejection{
				Code:           "tool_unavailable",
				Reason:         RejectReasonConditionUnmet,
				Message:        msg,
				ErrorClass:     agentdto.ErrorClassAdmissionFailure,
				RequiredAction: agentdto.RequiredActionReportToUser,
				Conditions:     decision.Conditions,
			}
		}
	}
	if len(rawArgs) > agentservice.MaxToolArgumentBytes {
		return &Rejection{
			Code:           "invalid_arguments",
			Reason:         agentdto.InvalidArgumentsReason,
			Message:        fmt.Sprintf("arguments 超过 %d 字节上限，请拆分调用", agentservice.MaxToolArgumentBytes),
			ErrorClass:     agentdto.ErrorClassInvalidArguments,
			RequiredAction: agentdto.RequiredActionFixArguments,
			Field:          "arguments",
			Issue:          "too_long",
			Expected:       fmt.Sprintf("不超过 %d 字节", agentservice.MaxToolArgumentBytes),
			Guidance:       "长文本请拆分为多次调用，例如先创建结构再逐段补充；本次调用未执行，请以新的调用 ID 重新提交",
		}
	}
	if toolName == "apply_canvas_batch" {
		effectiveArgs := args
		if effectiveArgs == nil && len(rawArgs) > 0 {
			var parsed map[string]any
			if json.Unmarshal(rawArgs, &parsed) == nil {
				effectiveArgs = parsed
			}
		}
		if rej := CheckBatchChildren(effectiveArgs, disabledSet); rej != nil {
			return rej
		}
		if len(decisions) > 0 {
			for _, child := range ExtractBatchChildTools(effectiveArgs) {
				if decision, known := decisions[child]; known && !decision.Allowed {
					if decision.Reason == RejectReasonDisabled {
						return &Rejection{
							Code:           "tool_disabled",
							Reason:         RejectReasonDisabled,
							Message:        "批量动作包含已被管理员禁用的工具：" + child,
							ErrorClass:     agentdto.ErrorClassAdmissionFailure,
							RequiredAction: agentdto.RequiredActionReportToUser,
							ChildTool:      child,
						}
					}
					msg := "批量动作包含当前运行条件未满足的工具：" + child
					if labels := ConditionLabelText(decision.Conditions); labels != "" {
						msg += "（" + labels + "）"
					}
					return &Rejection{
						Code:           "tool_unavailable",
						Reason:         RejectReasonConditionUnmet,
						Message:        msg,
						ErrorClass:     agentdto.ErrorClassAdmissionFailure,
						RequiredAction: agentdto.RequiredActionReportToUser,
						Conditions:     decision.Conditions,
						ChildTool:      child,
					}
				}
			}
		}
	}
	return nil
}

// CheckBatchChildren 检查 apply_canvas_batch 的子动作列表中是否包含管理员已禁用的工具。
func CheckBatchChildren(args map[string]any, disabledSet map[string]bool) *Rejection {
	if len(args) == 0 || len(disabledSet) == 0 {
		return nil
	}
	for _, child := range ExtractBatchChildTools(args) {
		if disabledSet[child] {
			return &Rejection{
				Code:           "tool_disabled",
				Reason:         RejectReasonDisabled,
				Message:        "批量动作包含已被管理员禁用的工具：" + child,
				ErrorClass:     agentdto.ErrorClassAdmissionFailure,
				RequiredAction: agentdto.RequiredActionReportToUser,
				ChildTool:      child,
			}
		}
	}
	return nil
}

// ExtractBatchChildTools 从 apply_canvas_batch 参数中提取去重保序的全部子工具名。
func ExtractBatchChildTools(args map[string]any) []string {
	if len(args) == 0 {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	appendTool := func(action map[string]any) {
		if action == nil {
			return
		}
		name, _ := action["tool"].(string)
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	switch actions := args["actions"].(type) {
	case []any:
		for _, item := range actions {
			if action, ok := item.(map[string]any); ok {
				appendTool(action)
			}
		}
	case []map[string]any:
		for _, action := range actions {
			appendTool(action)
		}
	}
	return out
}

// ExtractFrozenBatchChildTools 从审批冻结命令 JSON 中提取 apply_canvas_batch 的全部子工具名，
// 用于审批通过后执行前再次核对最新管理员策略，防止审批等待期间被禁用的子工具借批量命令绕过。
func ExtractFrozenBatchChildTools(frozenCommandJSON string) []string {
	trimmed := strings.TrimSpace(frozenCommandJSON)
	if trimmed == "" {
		return nil
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(trimmed), &payload); err != nil || payload == nil {
		return nil
	}
	if persisted := extractStringSliceField(payload["batchTools"]); len(persisted) > 0 {
		return persisted
	}
	if direct := ExtractBatchChildTools(payload); len(direct) > 0 {
		return direct
	}
	for _, key := range []string{"arguments", "args", "input", "command"} {
		if nested, ok := payload[key].(map[string]any); ok && nested != nil {
			if children := ExtractBatchChildTools(nested); len(children) > 0 {
				return children
			}
		}
		if nestedStr, ok := payload[key].(string); ok && strings.TrimSpace(nestedStr) != "" {
			var nested map[string]any
			if json.Unmarshal([]byte(nestedStr), &nested) == nil && nested != nil {
				if children := ExtractBatchChildTools(nested); len(children) > 0 {
					return children
				}
			}
		}
	}
	return nil
}

func extractStringSliceField(raw any) []string {
	var out []string
	seen := map[string]bool{}
	appendName := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	switch items := raw.(type) {
	case []string:
		for _, item := range items {
			appendName(item)
		}
	case []any:
		for _, item := range items {
			if name, ok := item.(string); ok {
				appendName(name)
			}
		}
	}
	return out
}

// ConditionLabelText 拼接工具未满足条件的可读中文标签。
func ConditionLabelText(conditions []toolcatalog.Condition) string {
	if len(conditions) == 0 {
		return ""
	}
	labels := make([]string, 0, len(conditions))
	for _, condition := range conditions {
		if condition.Label != "" {
			labels = append(labels, condition.Label)
		}
	}
	return strings.Join(labels, "、")
}

// buildAdminToolPolicyView 构造管理端工具目录与当前启用状态视图。
func buildAdminToolPolicyView(policy agentdto.ToolPolicy) agentdto.AdminToolPolicyView {
	policy = NormalizeToolPolicy(policy)
	disabled := DisabledSet(policy)
	items := make([]agentdto.AdminToolItem, 0, toolcatalog.Count())
	for _, definition := range toolcatalog.All() {
		conditionDetails := toolcatalog.ConditionDetails(definition)
		conditions := make([]agentdto.ToolCondition, 0, len(conditionDetails))
		for _, condition := range conditionDetails {
			conditions = append(conditions, agentdto.ToolCondition{
				Key:         string(condition.Key),
				Label:       condition.Label,
				Description: condition.Description,
				Source:      condition.Source,
			})
		}
		items = append(items, agentdto.AdminToolItem{
			Name:        definition.Name,
			Description: definition.Description,
			Domain:      definition.Domain,
			Risk:        definition.Risk,
			Conditions:  conditions,
			Enabled:     !disabled[definition.Name],
		})
	}
	disabledTools := append([]string(nil), policy.DisabledTools...)
	return agentdto.AdminToolPolicyView{
		Revision:      policy.Revision,
		DisabledTools: disabledTools,
		Tools:         items,
	}
}

// ToolNameFromOpenAIItem 从 OpenAI function tool 结构中提取工具名。
func ToolNameFromOpenAIItem(item map[string]any) string {
	if fn, ok := item["function"].(map[string]any); ok {
		name, _ := fn["name"].(string)
		return strings.TrimSpace(name)
	}
	name, _ := item["name"].(string)
	return strings.TrimSpace(name)
}

// filterOpenAITools 仅保留策略判定允许暴露的工具条目。
func filterOpenAITools(items []map[string]any, decisions map[string]Decision) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		name := ToolNameFromOpenAIItem(item)
		decision, known := decisions[name]
		if !known || !decision.Allowed {
			continue
		}
		out = append(out, item)
	}
	return out
}

// OpenAIToolNames 提取 OpenAI 工具列表中去重保序的工具名。
func OpenAIToolNames(items []map[string]any) []string {
	names := make([]string, 0, len(items))
	seen := map[string]bool{}
	for _, item := range items {
		name := ToolNameFromOpenAIItem(item)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	return names
}

// ExposedToolSchemas 汇总本轮实际暴露给模型的工具参数契约（仅这些工具可随参数错误回执返回 schema）。
func ExposedToolSchemas(reqTools []map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	for _, item := range reqTools {
		name := ToolNameFromOpenAIItem(item)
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

// ExposedSchemasForRun 返回本轮实际暴露给模型的工具参数契约，严格取交集避免泄露被禁用工具 schema。
func ExposedSchemasForRun(exposedToolNames []string, definitions []toolcatalog.Definition) map[string]map[string]any {
	allowed := make(map[string]map[string]any, len(definitions))
	for _, definition := range definitions {
		if definition.InputSchema != nil {
			allowed[definition.Name] = definition.InputSchema
		}
	}
	if len(exposedToolNames) == 0 {
		return allowed
	}
	exposed := make(map[string]map[string]any, len(exposedToolNames))
	for _, name := range exposedToolNames {
		if schema, ok := allowed[name]; ok {
			exposed[name] = schema
		}
	}
	return exposed
}

// AttachExposedToolContract 仅当工具在本轮已暴露集合内时，将参数 schema 附到纠偏回执中。
func AttachExposedToolContract(result map[string]any, name string, exposed map[string]map[string]any) {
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
