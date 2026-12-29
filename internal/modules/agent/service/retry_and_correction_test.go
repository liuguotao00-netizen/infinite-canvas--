package service

import "testing"

func TestClassifyModelRetryPolicy(t *testing.T) {
	emptyDecision := ClassifyModelRetryPolicy("empty_output", "模型没有返回内容", "high")
	if !emptyDecision.DowngradeThinking || !emptyDecision.BoostOutputBudget || emptyDecision.Reason != "empty_output" {
		t.Fatalf("empty_output should downgrade thinking and boost output budget, got %+v", emptyDecision)
	}

	emptyAlreadyOff := ClassifyModelRetryPolicy("empty_output", "", "off")
	if emptyAlreadyOff.DowngradeThinking || !emptyAlreadyOff.BoostOutputBudget {
		t.Fatalf("empty_output when thinking=off should still boost output budget without redundant downgrade, got %+v", emptyAlreadyOff)
	}

	timeoutDecision := ClassifyModelRetryPolicy("step_timeout", "单步超时", "medium")
	if !timeoutDecision.DowngradeThinking || timeoutDecision.BoostOutputBudget || timeoutDecision.Reason != "step_timeout" {
		t.Fatalf("step_timeout must downgrade thinking but forbid boosting output budget, got %+v", timeoutDecision)
	}

	rateLimitDecision := ClassifyModelRetryPolicy("rate_limit", "429 too many requests", "high")
	if rateLimitDecision.DowngradeThinking || rateLimitDecision.BoostOutputBudget {
		t.Fatalf("rate_limit should neither downgrade thinking nor boost output budget, got %+v", rateLimitDecision)
	}
}

func TestToolCorrectionAntiBypassBudget(t *testing.T) {
	// 仅穿插只读查询（无有效写/恢复进展）不得清零连续参数报错计数。
	if ShouldResetConsecutiveInvalidArgumentSteps(false, false) {
		t.Fatalf("read-only step without effective progress must not reset consecutive invalid steps")
	}
	// 上一步有写工具成功或曾错工具恢复且无参数报错才允许重置。
	if !ShouldResetConsecutiveInvalidArgumentSteps(false, true) {
		t.Fatalf("clean step with effective write/recovery progress should reset consecutive invalid steps")
	}
	if ShouldResetConsecutiveInvalidArgumentSteps(true, true) {
		t.Fatalf("step with invalid arguments must never reset counter")
	}
	// 整轮总纠偏步数超过 6 即便轮换工具也必须触发耗尽。
	if !IsToolCorrectionBudgetExhausted(1, 1, MaxTotalToolCorrectionSteps+1) {
		t.Fatalf("total correction steps exceeding %d must exhaust budget", MaxTotalToolCorrectionSteps)
	}
	if IsToolCorrectionBudgetExhausted(2, 2, MaxTotalToolCorrectionSteps) {
		t.Fatalf("within all budgets should not exhaust")
	}
}
