package dto

// ExternalDirectBudgetConversationID 为外部受信任直通通道（未显式配置会话权限）共享的画布级固定预算作用域键，
// 防止外部客户端通过更换随机 conversationId 重置默认 200 积分安全护栏。
const ExternalDirectBudgetConversationID = "__external_direct__"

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
	// TrustedDirectChannel 仅可由服务端已鉴权的 MCP / Bridge 内部网关适配器置位，严禁从客户端 JSON 反序列化。
	TrustedDirectChannel bool `json:"-"`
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
