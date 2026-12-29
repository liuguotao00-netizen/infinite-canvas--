package application

import (
	"context"
	"errors"
	"sort"
	"strings"

	"mfncanvas/internal/modules/agent/application/tools"
	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/toolcatalog"
	"mfncanvas/internal/platform/kernel"
)

const (
	toolRejectReasonDisabled          = "disabled"
	toolRejectReasonConditionUnmet    = "condition_unmet"
	toolRejectReasonPolicyUnavailable = "policy_unavailable"
)

func defaultToolPolicy() agentdto.ToolPolicy {
	return agentdto.ToolPolicy{Revision: 1, DisabledTools: []string{}}
}

func normalizeToolPolicy(policy agentdto.ToolPolicy) agentdto.ToolPolicy {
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

func toolRuntimeContext(state *runState) toolcatalog.RuntimeContext {
	ctx := toolcatalog.RuntimeContext{}
	if state == nil {
		return ctx
	}
	ctx.EnableVideoAnalysis = state.EnableVideoAnalysis
	ctx.MemoryEnabled = strings.TrimSpace(state.MemoryMode) != agentdto.AgentMemoryModeOff
	ctx.SupportsVision = state.Model.SupportsImages && state.Model.MaxImages > 0
	ctx.HasAvailableSkills = len(state.SkillPool) > 0
	ctx.HasAvailableKnowledge = state.Knowledge.Available
	return ctx
}

type toolDecision struct {
	Name       string
	Allowed    bool
	Reason     string
	Conditions []toolcatalog.Condition
}

// evaluateTools 是模型暴露、起始装配与 Bridge 执行共用的唯一工具判定函数。
func evaluateTools(runtimeCtx toolcatalog.RuntimeContext, policy agentdto.ToolPolicy) ([]toolcatalog.Definition, map[string]toolDecision) {
	disabled := make(map[string]bool, len(policy.DisabledTools))
	for _, name := range policy.DisabledTools {
		disabled[strings.TrimSpace(name)] = true
	}
	allowed := make([]toolcatalog.Definition, 0, toolcatalog.Count())
	decisions := make(map[string]toolDecision, toolcatalog.Count())
	for _, definition := range toolcatalog.All() {
		decision := toolDecision{Name: definition.Name, Allowed: true}
		if disabled[definition.Name] {
			decision.Allowed = false
			decision.Reason = toolRejectReasonDisabled
		} else if !definition.Available(runtimeCtx) {
			decision.Allowed = false
			decision.Reason = toolRejectReasonConditionUnmet
			decision.Conditions = toolcatalog.ConditionDetails(definition)
		}
		decisions[definition.Name] = decision
		if decision.Allowed {
			allowed = append(allowed, definition)
		}
	}
	return allowed, decisions
}

func toolSpecsFromDefinitions(definitions []toolcatalog.Definition) []tools.ToolSpec {
	specs := make([]tools.ToolSpec, 0, len(definitions))
	for _, definition := range definitions {
		specs = append(specs, tools.ToolSpec{
			Name: definition.Name, Description: definition.Description, Parameters: definition.InputSchema,
		})
	}
	return specs
}

func toolNameFromOpenAIItem(item map[string]any) string {
	if fn, ok := item["function"].(map[string]any); ok {
		return strings.TrimSpace(stringValue(fn["name"]))
	}
	return strings.TrimSpace(stringValue(item["name"]))
}

func filterOpenAIToolsByDecision(items []map[string]any, decisions map[string]toolDecision) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		name := toolNameFromOpenAIItem(item)
		decision, known := decisions[name]
		if !known || !decision.Allowed {
			continue
		}
		out = append(out, item)
	}
	return out
}

func toolConditionLabelText(conditions []toolcatalog.Condition) string {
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

func (s *Service) loadToolPolicy(ctx context.Context, runID, userID, boundary string) (agentdto.ToolPolicy, error) {
	if s.ports.Governance.ToolPolicy == nil {
		return defaultToolPolicy(), nil
	}
	policy, err := s.ports.Governance.ToolPolicy.ReadToolPolicy(ctx)
	if err != nil {
		s.metricsIncToolPolicyReadFailure(boundary)
		s.logger.Error("agent tool policy read failed", "run_id", runID, "user_id", userID, "boundary", boundary, "err", err)
		return agentdto.ToolPolicy{}, err
	}
	return normalizeToolPolicy(policy), nil
}

func buildAdminToolPolicyView(policy agentdto.ToolPolicy) agentdto.AdminToolPolicyView {
	policy = normalizeToolPolicy(policy)
	disabled := make(map[string]bool, len(policy.DisabledTools))
	for _, name := range policy.DisabledTools {
		disabled[name] = true
	}
	items := make([]agentdto.AdminToolItem, 0, toolcatalog.Count())
	for _, definition := range toolcatalog.All() {
		conditionDetails := toolcatalog.ConditionDetails(definition)
		conditions := make([]agentdto.ToolCondition, 0, len(conditionDetails))
		for _, condition := range conditionDetails {
			conditions = append(conditions, agentdto.ToolCondition{
				Key: string(condition.Key), Label: condition.Label, Description: condition.Description, Source: condition.Source,
			})
		}
		items = append(items, agentdto.AdminToolItem{
			Name: definition.Name, Description: definition.Description, Domain: definition.Domain, Risk: definition.Risk,
			Conditions: conditions, Enabled: !disabled[definition.Name],
		})
	}
	disabledTools := make([]string, 0, len(policy.DisabledTools))
	disabledTools = append(disabledTools, policy.DisabledTools...)
	return agentdto.AdminToolPolicyView{
		Revision: policy.Revision, DisabledTools: disabledTools, Tools: items,
	}
}

// AdminToolPolicy 返回管理端工具目录与当前策略。
func (s *Service) AdminToolPolicy(ctx context.Context) (agentdto.AdminToolPolicyView, error) {
	policy, err := s.loadToolPolicy(ctx, "", "", "admin")
	if err != nil {
		return agentdto.AdminToolPolicyView{}, err
	}
	return buildAdminToolPolicyView(policy), nil
}

// UpdateAdminToolPolicy 校验工具名并按 expectedRevision 保存策略。
func (s *Service) UpdateAdminToolPolicy(ctx context.Context, actorID string, expectedRevision int64, disabledTools []string) (agentdto.AdminToolPolicyView, error) {
	if expectedRevision < 1 {
		return agentdto.AdminToolPolicyView{}, kernel.BadRequest("expectedRevision 无效")
	}
	if disabledTools == nil {
		disabledTools = []string{}
	}
	seen := make(map[string]bool, len(disabledTools))
	normalized := make([]string, 0, len(disabledTools))
	for _, name := range disabledTools {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			continue
		}
		if !toolcatalog.IsAllowed(name) {
			return agentdto.AdminToolPolicyView{}, kernel.BadRequest("未知工具：" + name)
		}
		seen[name] = true
		normalized = append(normalized, name)
	}
	sort.Strings(normalized)
	if s.ports.Governance.ToolPolicy == nil {
		return agentdto.AdminToolPolicyView{}, errors.New("工具策略端口未配置")
	}
	saved, err := s.ports.Governance.ToolPolicy.SaveToolPolicy(ctx, actorID, expectedRevision, normalized)
	if err != nil {
		var appErr *kernel.AppError
		if errors.As(err, &appErr) && appErr.Status == 409 {
			s.metricsIncToolPolicyConflict()
			s.logger.Warn("agent tool policy conflict", "actor_user_id", actorID, "expected_revision", expectedRevision)
		}
		return agentdto.AdminToolPolicyView{}, err
	}
	saved = normalizeToolPolicy(saved)
	s.logger.Info("agent tool policy updated", "actor_user_id", actorID, "revision", saved.Revision, "disabled_tool_count", len(saved.DisabledTools))
	return buildAdminToolPolicyView(saved), nil
}

func (s *Service) metricsIncToolPolicyReadFailure(boundary string) {
	if s.metrics != nil && s.metrics.AgentToolPolicyReadFailures != nil {
		s.metrics.AgentToolPolicyReadFailures.WithLabelValues(boundary).Inc()
	}
}

func normalizeToolRejectReason(reason string) string {
	switch strings.TrimSpace(reason) {
	case toolRejectReasonDisabled:
		return toolRejectReasonDisabled
	case toolRejectReasonConditionUnmet:
		return toolRejectReasonConditionUnmet
	case toolRejectReasonPolicyUnavailable:
		return toolRejectReasonPolicyUnavailable
	default:
		return "other"
	}
}

func (s *Service) metricsIncToolPolicyRejection(toolName, reason string) {
	if s.metrics == nil || s.metrics.AgentToolPolicyRejections == nil {
		return
	}
	toolName = strings.TrimSpace(toolName)
	// 模型幻觉或异常输入可能传入任意工具名，必须按工具白名单归一防止 Prometheus 指标高基数爆炸。
	if toolName == "" || !toolcatalog.IsAllowed(toolName) {
		toolName = "unknown"
	}
	s.metrics.AgentToolPolicyRejections.WithLabelValues(toolName, normalizeToolRejectReason(reason)).Inc()
}

func (s *Service) metricsIncToolPolicyConflict() {
	if s.metrics != nil && s.metrics.AgentToolPolicyConflicts != nil {
		s.metrics.AgentToolPolicyConflicts.Inc()
	}
}
