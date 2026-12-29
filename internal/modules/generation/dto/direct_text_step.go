package dto

import "mfncanvas/internal/shared/protocol"

// DirectTextOptions 是同步直连文本步的思考档位与文本扩展选项。
type DirectTextOptions struct {
	ThinkingLevel string `json:"thinkingLevel,omitempty"`
}

// DirectTextToolCall 是同步直连文本步消息历史中的单次工具调用。
type DirectTextToolCall struct {
	ID               string `json:"id"`
	Name             string `json:"name"`
	Arguments        any    `json:"arguments"`
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
}

// DirectTextMessage 是同步直连文本步的强类型消息项（支持文本或多模态内容分片与工具调用历史）。
type DirectTextMessage struct {
	Role             string               `json:"role"`
	Content          any                  `json:"content"`
	ToolCalls        []DirectTextToolCall `json:"toolCalls,omitempty"`
	ToolCallID       string               `json:"toolCallId,omitempty"`
	Name             string               `json:"name,omitempty"`
	ReasoningContent string               `json:"reasoningContent,omitempty"`
	ResponseItems    []map[string]any     `json:"responseItems,omitempty"`
}

// DirectTextStepRequest 是 Agent 同步流式文本步（不创建 tasks / task_text_delta 行）的强类型入参契约。
type DirectTextStepRequest struct {
	// IdempotencyKey 绑定账单幂等键（(user_id, idempotency_key) 唯一），防止并发或重放双扣。
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
	// ClientTaskID 保留幂等/批次追踪标识（如视频分析批次），用于日志与诊断，不落 tasks 表。
	ClientTaskID string `json:"clientTaskId,omitempty"`
	// ProjectID 关联画布项目 ID，用于上下文追踪。
	ProjectID string `json:"projectId,omitempty"`
	// Operation 操作语义标识，如 "agent_text" / "video_analysis"；留空默认 "agent_text"。
	Operation string `json:"operation,omitempty"`
	// AgentTurnID 关联 Agent 轮次预算账本。
	AgentTurnID string `json:"agentTurnId,omitempty"`
	// MaxCreditsMicrocredits 本轮 Agent 正数微积分预算上限（0 表示不设额外轮次上限，仅受账户余额约束）。
	MaxCreditsMicrocredits int64 `json:"maxCreditsMicrocredits,omitempty"`
	// LogicalModelID 逻辑模型 ID（前台模型模式选路与同价备线故障转移使用）。
	LogicalModelID string `json:"logicalModelId,omitempty"`
	// Model 渠道模型 Key（系统渠道直选时可选填，为空时从 Config.model 读取）。
	Model string `json:"model,omitempty"`
	// ChannelID 系统渠道 ID（系统渠道直选时可选填，为空时从 Config.channelId 读取）。
	ChannelID string `json:"channelId,omitempty"`
	// ThinkingLevel 思考深度档位（如 "off"/"low"/"medium"/"high"），非空时覆盖 TextOptions.ThinkingLevel。
	ThinkingLevel string `json:"thinkingLevel,omitempty"`
	// Prompt 规范主提示词。
	Prompt string `json:"prompt,omitempty"`
	// SystemPrompt 系统提示词。
	SystemPrompt string `json:"systemPrompt,omitempty"`
	// Messages 强类型对话消息历史。
	Messages []DirectTextMessage `json:"messages,omitempty"`
	// Tools 工具定义列表。
	Tools []map[string]any `json:"tools,omitempty"`
	// ToolChoice 工具选择策略。
	ToolChoice any `json:"toolChoice,omitempty"`
	// ResponseFormat 结构化输出 JSON Schema。
	ResponseFormat map[string]any `json:"responseFormat,omitempty"`
	// TextOptions 文本生成选项。
	TextOptions *DirectTextOptions `json:"textOptions,omitempty"`
	// PromptCacheKey 提示词缓存键。
	PromptCacheKey string `json:"promptCacheKey,omitempty"`
	// MaxOutputTokens 本步期望最大输出 Token（正数生效，且受服务端单步上限裁剪）。
	MaxOutputTokens int `json:"maxOutputTokens,omitempty"`
	// BoostOutputBudget 为 true 时（仅用于空输出升级重试）放宽单步输出上限至安全硬顶内；单步超时严禁开启。
	BoostOutputBudget bool `json:"boostOutputBudget,omitempty"`
	// Metadata 扩展元数据。
	Metadata map[string]any `json:"metadata,omitempty"`
	// Config 模型/路由控制面配置（如 count 等）。
	Config map[string]any `json:"config,omitempty"`
}

// DirectTextStepResult 是 Agent 同步流式文本步的执行输出与账单/诊断投影。
// BillingOrderID 明确表示计费账单身份，不冒充异步任务 TaskID。
type DirectTextStepResult struct {
	Text            string                   `json:"text,omitempty"`
	Reasoning       string                   `json:"reasoning,omitempty"`
	ToolCalls       []protocol.AgentToolCall `json:"toolCalls,omitempty"`
	ResponseItems   []map[string]any         `json:"responseItems,omitempty"`
	Usage           map[string]any           `json:"usage,omitempty"`
	ThinkingLevel   string                   `json:"thinkingLevel,omitempty"`
	Wire            string                   `json:"wire,omitempty"`
	ContextWindow   int                      `json:"contextWindow,omitempty"`
	MaxOutputTokens int                      `json:"maxOutputTokens,omitempty"`
	InputTokens     *int64                   `json:"inputTokens,omitempty"`
	Execution       map[string]any           `json:"execution,omitempty"`
	RouteID         string                   `json:"routeId,omitempty"`
	ChannelID       string                   `json:"channelId,omitempty"`
	BillingOrderID  string                   `json:"billingOrderId,omitempty"`
	Billing         map[string]any           `json:"billing,omitempty"`
	TaskFacts       map[string]any           `json:"taskFacts,omitempty"`
	ErrorCode       string                   `json:"errorCode,omitempty"`
	Error           string                   `json:"error,omitempty"`
	Retryable       bool                     `json:"retryable,omitempty"`
}
