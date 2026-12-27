package dto

// ActionCard 只显示持久化命令和真实回执，客户端不能写入执行状态。
type ActionCard struct {
	Intent   ActionIntent     `json:"intent"`
	Approval Approval         `json:"approval"`
	Attempt  ExecutionAttempt `json:"attempt"`
}
type PlatformCall struct {
	ProjectID          string         `json:"projectId"`
	ConversationID     string         `json:"conversationId"`
	Execution          string         `json:"execution"`
	CallID             string         `json:"callId"`
	Name               string         `json:"name"`
	Args               map[string]any `json:"args"`
	Selection          ModelSelection `json:"selection"`
	Budget             float64        `json:"budget"`
	MaxSteps           int            `json:"maxSteps"`
	MaxGenerationTasks int            `json:"maxGenerationTasks"`
	MaxVideoSeconds    int            `json:"maxVideoSeconds"`
}

// PlatformQuery 是 Codex/外部 MCP 的只读平台工具查询；服务端重新鉴权、校验策略并以当前画布快照执行。
type PlatformQuery struct {
	ProjectID          string         `json:"projectId"`
	ConversationID     string         `json:"conversationId"`
	Execution          string         `json:"execution"`
	CallID             string         `json:"callId"`
	Name               string         `json:"name"`
	Args               map[string]any `json:"args"`
	Selection          ModelSelection `json:"selection"`
	SelectedNodeIDs    []string       `json:"selectedNodeIds"`
	Budget             float64        `json:"budget"`
	MaxSteps           int            `json:"maxSteps"`
	MaxGenerationTasks int            `json:"maxGenerationTasks"`
	MaxVideoSeconds    int            `json:"maxVideoSeconds"`
}
type ActionDecision struct {
	ApprovalID     string `json:"approvalId"`
	ProjectID      string `json:"projectId"`
	ConversationID string `json:"conversationId"`
	Version        int64  `json:"version"`
	Digest         string `json:"digest"`
	Key            string `json:"idempotencyKey"`
	Decision       string `json:"decision"`
	Reason         string `json:"reason"`
}

// ActionEditRequest 只用于重新报价待审批媒体操作；服务端重新预检、校验并生成新意图版本。
type ActionEditRequest struct {
	ApprovalID     string          `json:"approvalId"`
	ProjectID      string          `json:"projectId"`
	ConversationID string          `json:"conversationId"`
	Version        int64           `json:"version"`
	Digest         string          `json:"digest"`
	Args           map[string]any  `json:"args"`
	Selection      *ModelSelection `json:"selection,omitempty"`
}
