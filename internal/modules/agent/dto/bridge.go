package dto

import "encoding/json"

// Bridge 协议版本；Node 运行时与 Go Bridge 启动时校验一致。
const BridgeProtocolVersion = 1

// RunLeaseFence 是在 Run 领取/接管租约时创建并永久绑定至该 Bridge 会话的不可变租约围栏。
// 所有 Bridge 回调（/model、/tool、/tool-validation、/event）、快照落库与预算停止必须严格使用此围栏执行 CAS，
// 严禁从数据库重读最新 lease_owner/lease_epoch 绕过 Fencing。
type RunLeaseFence struct {
	RunID      string `json:"runId"`
	LeaseOwner string `json:"leaseOwner"`
	LeaseEpoch int64  `json:"leaseEpoch"`
}

// Valid 判断围栏是否完整有效（RunID、LeaseOwner 非空且 LeaseEpoch > 0）。
func (f RunLeaseFence) Valid() bool {
	return f.RunID != "" && f.LeaseOwner != "" && f.LeaseEpoch > 0
}

// BridgeErrorResponse 是 Bridge HTTP 端点的显式错误响应 DTO。
type BridgeErrorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// BridgeOKResponse 是 Bridge /event 等成功端点的显式响应 DTO。
type BridgeOKResponse struct {
	OK bool `json:"ok"`
}

// BridgeModelInfo 是 Node 运行时透传的虚拟模型信息。
type BridgeModelInfo struct {
	Provider      string `json:"provider,omitempty"`
	ID            string `json:"id,omitempty"`
	Name          string `json:"name,omitempty"`
	Reasoning     bool   `json:"reasoning,omitempty"`
	ContextWindow int    `json:"contextWindow,omitempty"`
	MaxTokens     int    `json:"maxTokens,omitempty"`
	BaseURL       string `json:"baseUrl,omitempty"`
}

// BridgeModelRequest 是 Pi 虚拟 Provider 发起的一次模型步请求。
type BridgeModelRequest struct {
	ProtocolVersion int               `json:"protocolVersion"`
	RunID           string            `json:"runId"`
	Model           BridgeModelInfo   `json:"model"`
	ThinkingLevel   string            `json:"thinkingLevel,omitempty"`
	SystemPrompt    string            `json:"systemPrompt,omitempty"`
	Messages        []json.RawMessage `json:"messages"`
	Tools           []map[string]any  `json:"tools,omitempty"`
	ToolChoice      any               `json:"toolChoice,omitempty"`
	ResponseFormat  map[string]any    `json:"responseFormat,omitempty"`
	Step            int               `json:"step,omitempty"`
}

type BridgeToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
	// ArgumentsRaw 是上游原始参数文本（非法 JSON 时无法放入 RawMessage），仅服务端内部使用。
	ArgumentsRaw     string `json:"-"`
	ArgumentsError   string `json:"argumentsError,omitempty"`
	ArgumentsDigest  string `json:"argumentsDigest,omitempty"`
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
}

// BridgeModelResponse 是 Bridge /model 的响应。
type BridgeModelResponse struct {
	Text          string           `json:"text,omitempty"`
	Reasoning     string           `json:"reasoning,omitempty"`
	ToolCalls     []BridgeToolCall `json:"toolCalls,omitempty"`
	ResponseItems []map[string]any `json:"responseItems,omitempty"`
	Usage         map[string]any   `json:"usage,omitempty"`
	ErrorCode     string           `json:"errorCode,omitempty"`
	Error         string           `json:"error,omitempty"`
	Retryable     bool             `json:"retryable,omitempty"`
	TaskID        string           `json:"taskId,omitempty"`
	TaskFacts     map[string]any   `json:"taskFacts,omitempty"`
	Billing       map[string]any   `json:"billing,omitempty"`
	ThinkingLevel string           `json:"thinkingLevel,omitempty"`
	RouteID       string           `json:"routeId,omitempty"`
}

// BridgeToolRequest 是 Pi custom tool execute 发起的工具调用。
type BridgeToolRequest struct {
	ProtocolVersion int             `json:"protocolVersion"`
	RunID           string          `json:"runId"`
	CallID          string          `json:"callId"`
	Name            string          `json:"name"`
	Arguments       json.RawMessage `json:"arguments,omitempty"`
	// ArgumentsError/ArgumentsDigest 由 Pi 在原始参数无法作为合法 JSON 对象传输时回报，
	// 仅用于匹配预写回执身份，不得被当作合法空对象执行。
	ArgumentsError  string `json:"argumentsError,omitempty"`
	ArgumentsDigest string `json:"argumentsDigest,omitempty"`
}

type BridgeContent struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}

// BridgeToolResponse 采用 Pi AgentToolResult 形状。
type BridgeToolResponse struct {
	Content   []BridgeContent `json:"content"`
	Details   map[string]any  `json:"details,omitempty"`
	IsError   bool            `json:"isError,omitempty"`
	Terminate bool            `json:"terminate,omitempty"`
}

// BridgeToolValidationRequest 是 Pi 在调用 /tool 前本地 Schema 校验失败的回报；不构成执行或授权。
type BridgeToolValidationRequest struct {
	ProtocolVersion int                   `json:"protocolVersion"`
	RunID           string                `json:"runId"`
	CallID          string                `json:"callId"`
	Name            string                `json:"name"`
	Arguments       json.RawMessage       `json:"arguments,omitempty"`
	ArgumentsError  string                `json:"argumentsError,omitempty"`
	ArgumentsDigest string                `json:"argumentsDigest,omitempty"`
	Code            string                `json:"code,omitempty"`
	Message         string                `json:"message,omitempty"`
	Issues          []ToolValidationIssue `json:"issues,omitempty"`
}

// BridgeEventRequest 是 Pi 会话事件回传。
type BridgeEventRequest struct {
	ProtocolVersion int             `json:"protocolVersion"`
	RunID           string          `json:"runId"`
	Event           json.RawMessage `json:"event"`
}
