package service

import "testing"

func TestComputeLogicalTextContextBudget(t *testing.T) {
	t.Run("多路线逻辑模型取显式配置最小值交集", func(t *testing.T) {
		budget := ComputeLogicalTextContextBudget([]LogicalTextRouteBudget{
			{ContextWindow: 200000, MaxTokens: 16384},
			{ContextWindow: 128000, MaxTokens: 8192},
			{ContextWindow: 0, MaxTokens: 0},
		}, true)
		if !budget.Configured {
			t.Fatalf("expected Configured=true")
		}
		if budget.Source != "logical-route-intersection" {
			t.Fatalf("expected logical-route-intersection, got %q", budget.Source)
		}
		if budget.SafeContextWindow != 128000 || budget.SafeMaxTokens != 8192 {
			t.Fatalf("unexpected intersection: %+v", budget)
		}
	})

	t.Run("未显式配置窗口时保持 Configured=false 不以默认值冒充", func(t *testing.T) {
		budget := ComputeLogicalTextContextBudget([]LogicalTextRouteBudget{
			{ContextWindow: 0, MaxTokens: 0},
		}, false)
		if budget.Configured || budget.SafeContextWindow != 0 || budget.SafeMaxTokens != 0 {
			t.Fatalf("expected unconfigured zero budget, got %+v", budget)
		}
		if budget.Source != "channel-model" {
			t.Fatalf("expected channel-model, got %q", budget.Source)
		}
	})
}
