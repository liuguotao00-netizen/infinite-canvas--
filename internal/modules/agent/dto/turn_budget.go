package dto

import (
	"crypto/sha256"
	"encoding/hex"
)

const (
	TurnBudgetRuntimeAPI      = "api"
	TurnBudgetRuntimeExternal = "external"
	TurnBudgetSourceAPIRun    = "api_run"
	TurnBudgetSourceExternal  = "external_proposal"
)

// ExternalTurnBudgetScopeKey 返回外部执行按会话聚合的预算作用域键。
func ExternalTurnBudgetScopeKey(userID, projectID, conversationID string) string {
	return "external:" + userID + ":" + projectID + ":" + conversationID
}

// APITurnBudgetScopeKey 返回 API Run 的预算作用域键；预算字段保存在对应 Run 行。
func APITurnBudgetScopeKey(runID string) string { return "api:" + runID }

// ExternalAgentTurnID 在同一外部会话作用域内保持稳定，切换 execution/run ID 仍累计同一轮次用量。
func ExternalAgentTurnID(userID, projectID, conversationID string) string {
	sum := sha256.Sum256([]byte(ExternalTurnBudgetScopeKey(userID, projectID, conversationID)))
	return "external-" + hex.EncodeToString(sum[:24])
}
