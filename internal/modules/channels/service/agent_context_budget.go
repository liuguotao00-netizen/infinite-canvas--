package service

// LogicalTextRouteBudget 表示逻辑模型单条候选文本路线的上下文窗口与输出上限声明。
type LogicalTextRouteBudget struct {
	ContextWindow int
	MaxTokens     int
}

// LogicalTextContextBudget 是单渠道或逻辑模型多路线聚合后的安全上下文预算。
type LogicalTextContextBudget struct {
	SafeContextWindow int
	SafeMaxTokens     int
	Configured        bool
	Source            string
}

// ComputeLogicalTextContextBudget 对单条或多条候选文本路线计算安全上下文窗口交集：
//   - 多路线逻辑模型取全部已显式配置路线的 min(ContextWindow) 与 min(MaxTokens)，防止主线切备线后上下文超限；
//   - 仅当至少一条路线显式配置了正数 ContextWindow 时标 Configured=true，避免用假默认值误算占用率。
func ComputeLogicalTextContextBudget(candidates []LogicalTextRouteBudget, isLogical bool) LogicalTextContextBudget {
	source := "channel-model"
	if isLogical && len(candidates) > 1 {
		source = "logical-route-intersection"
	}
	var minWindow, minMaxTokens int
	for _, item := range candidates {
		if item.ContextWindow > 0 && (minWindow == 0 || item.ContextWindow < minWindow) {
			minWindow = item.ContextWindow
		}
		if item.MaxTokens > 0 && (minMaxTokens == 0 || item.MaxTokens < minMaxTokens) {
			minMaxTokens = item.MaxTokens
		}
	}
	return LogicalTextContextBudget{
		SafeContextWindow: minWindow,
		SafeMaxTokens:     minMaxTokens,
		Configured:        minWindow > 0,
		Source:            source,
	}
}

// ApplyContextBudgetToAgentTextModel 将计算得到的安全窗口交集写入 AgentTextModelInfo。
func ApplyContextBudgetToAgentTextModel(info *AgentTextModelInfo, budget LogicalTextContextBudget) {
	if info == nil {
		return
	}
	info.SafeContextWindow = budget.SafeContextWindow
	info.SafeMaxTokens = budget.SafeMaxTokens
	info.ContextWindowConfigured = budget.Configured
	info.BudgetSource = budget.Source
}
