package service

import (
	"time"

	"mfncanvas/internal/shared/agentbudget"
)

const (
	// ExternalTurnBudgetTTL 是外部轮次预算记录的有效期；预算或权限变化需重新确认。
	ExternalTurnBudgetTTL = 24 * time.Hour
	// MaxSessionBudgetMicrocredits 是用户通过会话权限 API 可设置的最大本轮积分上限（与 Run 上限一致：1,000,000 积分）。
	MaxSessionBudgetMicrocredits int64 = agentbudget.MaxCredits * agentbudget.CreditScale
	// MaxSessionGenerationTasks / MaxSessionVideoSeconds 是每轮生成任务数与视频秒数的最大正数上限（0 统一表示不限制）。
	MaxSessionGenerationTasks = 9999
	MaxSessionVideoSeconds    = 9999
)
