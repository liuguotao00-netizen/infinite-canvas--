// Package dto 定义 bridge 模块对外 HTTP/WSS 显式契约与跨模块正交端口接口（零 gorm 标签、零持久化模型耦合）。
package dto

import (
	"context"
	"encoding/json"
)

// ExternalToolPolicy 描述对外暴露给 mfn-bridge CLI / stdio MCP 的平台工具执行属性。
type ExternalToolPolicy struct {
	ReadOnly      bool     `json:"readOnly"`
	Write         bool     `json:"write"`
	Billing       bool     `json:"billing"`
	AlwaysApprove bool     `json:"alwaysApprove"`
	Undoable      bool     `json:"undoable"`
	Prepare       bool     `json:"prepare,omitempty"`
	Vision        bool     `json:"vision,omitempty"`
	Scope         string   `json:"scope"`
	Environments  []string `json:"environments"`
}

// ExternalToolDefinition 是服务端单源 toolcatalog 中支持 external 环境且未被管理员禁用的工具 Schema。
type ExternalToolDefinition struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Domain      string             `json:"domain"`
	Risk        string             `json:"risk"`
	Conditions  []string           `json:"conditions,omitempty"`
	Policy      ExternalToolPolicy `json:"policy"`
	InputSchema map[string]any     `json:"inputSchema"`
}

// ExternalToolListResponse 是 GET /api/bridge/v1/tools 的显式响应。
type ExternalToolListResponse struct {
	Tools []ExternalToolDefinition `json:"tools"`
	Total int                      `json:"total"`
}

// ExternalMediaPreference 映射外部平台调用可选的模型偏好。
type ExternalMediaPreference struct {
	LogicalModelID      string   `json:"logicalModelId,omitempty"`
	ChannelID           string   `json:"channelId,omitempty"`
	ModelKey            string   `json:"modelKey,omitempty"`
	Quality             string   `json:"quality,omitempty"`
	Size                string   `json:"size,omitempty"`
	Vquality            string   `json:"vquality,omitempty"`
	Seconds             int      `json:"seconds,omitempty"`
	GenerateAudio       *bool    `json:"generateAudio,omitempty"`
	PromptExtend        *bool    `json:"promptExtend,omitempty"`
	OutputFormat        string   `json:"outputFormat,omitempty"`
	CameraFixed         *bool    `json:"cameraFixed,omitempty"`
	ReturnLastFrame     *bool    `json:"returnLastFrame,omitempty"`
	Voice               string   `json:"voice,omitempty"`
	AudioFormat         string   `json:"audioFormat,omitempty"`
	AudioSpeed          string   `json:"audioSpeed,omitempty"`
	ThinkingLevel       string   `json:"thinkingLevel,omitempty"`
	EnableVideoAnalysis *bool    `json:"enableVideoAnalysis,omitempty"`
	EnableSystemSkill   *bool    `json:"enableSystemSkill,omitempty"`
	EnableSystemKnow    *bool    `json:"enableSystemKnowledge,omitempty"`
	PinnedKnowledgeIDs  []string `json:"pinnedKnowledgeIds,omitempty"`
}

// ExternalModelSelection 承载外部平台工具查询与提案的模型选择上下文。
type ExternalModelSelection struct {
	LogicalModelID string                             `json:"logicalModelId,omitempty"`
	ChannelID      string                             `json:"channelId,omitempty"`
	ModelKey       string                             `json:"modelKey,omitempty"`
	TextModel      string                             `json:"textModel,omitempty"`
	Media          map[string]ExternalMediaPreference `json:"media,omitempty"`
}

// ExternalToolQueryRequest 是 POST /api/bridge/v1/tools/query 的显式请求体。
type ExternalToolQueryRequest struct {
	ProjectID          string                 `json:"projectId,omitempty"`
	CanvasID           string                 `json:"canvasId,omitempty"`
	ConversationID     string                 `json:"conversationId,omitempty"`
	Execution          string                 `json:"execution,omitempty"`
	CallID             string                 `json:"callId,omitempty"`
	Name               string                 `json:"name"`
	Args               map[string]any         `json:"args,omitempty"`
	Selection          ExternalModelSelection `json:"selection,omitempty"`
	SelectedNodeIDs    []string               `json:"selectedNodeIds,omitempty"`
	Budget             float64                `json:"budget,omitempty"`
	MaxSteps           int                    `json:"maxSteps,omitempty"`
	MaxGenerationTasks int                    `json:"maxGenerationTasks,omitempty"`
	MaxVideoSeconds    int                    `json:"maxVideoSeconds,omitempty"`
}

// ExternalToolProposeRequest 是 POST /api/bridge/v1/tools/propose 的显式请求体。
type ExternalToolProposeRequest struct {
	ProjectID          string                 `json:"projectId,omitempty"`
	CanvasID           string                 `json:"canvasId,omitempty"`
	ConversationID     string                 `json:"conversationId,omitempty"`
	Execution          string                 `json:"execution,omitempty"`
	CallID             string                 `json:"callId,omitempty"`
	Name               string                 `json:"name"`
	Args               map[string]any         `json:"args,omitempty"`
	Selection          ExternalModelSelection `json:"selection,omitempty"`
	Budget             float64                `json:"budget,omitempty"`
	MaxSteps           int                    `json:"maxSteps,omitempty"`
	MaxGenerationTasks int                    `json:"maxGenerationTasks,omitempty"`
	MaxVideoSeconds    int                    `json:"maxVideoSeconds,omitempty"`
}

// ExternalWorkStep 映射外部会话计划步骤。
type ExternalWorkStep struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Depends []string `json:"depends,omitempty"`
	Inputs  []string `json:"inputs,omitempty"`
	Tool    string   `json:"tool"`
	Stage   string   `json:"stage"`
	Node    string   `json:"nodeId,omitempty"`
}

// ExternalWorkField 映射外部会话待用户填写的表单项。
type ExternalWorkField struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	Options []string `json:"options,omitempty"`
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
}

// ExternalWorkRequest 是 GET/POST /api/bridge/v1/tools/work 的显式请求契约。
type ExternalWorkRequest struct {
	Operation      string                     `json:"op,omitempty"`
	ProjectID      string                     `json:"projectId,omitempty"`
	CanvasID       string                     `json:"canvasId,omitempty"`
	ConversationID string                     `json:"conversationId,omitempty"`
	Version        int64                      `json:"version,omitempty"`
	AgentState     map[string]any             `json:"agentState,omitempty"`
	Steps          []ExternalWorkStep         `json:"steps,omitempty"`
	Fields         []ExternalWorkField        `json:"fields,omitempty"`
	WaitingCallID  string                     `json:"waitingCallId,omitempty"`
	FormID         string                     `json:"formId,omitempty"`
	FormVersion    int64                      `json:"formVersion,omitempty"`
	Answers        map[string]json.RawMessage `json:"answers,omitempty"`
	Reject         bool                       `json:"reject,omitempty"`
	Reason         string                     `json:"reason,omitempty"`
	StepID         string                     `json:"stepId,omitempty"`
	Runtime        string                     `json:"runtime,omitempty"`
	Execution      string                     `json:"execution,omitempty"`
	CallID         string                     `json:"callId,omitempty"`
}

// ExternalAgentToolPort 由 bootstrap/agentadapters 实现并注入 bridge 模块，
// 使 bridge 模块与 agent 模块零互导，同时无损复用单源 external 平台工具引擎。
// 当未装配 Agent 时（ExternalAgentToolPort == nil），相关端点返回 503 unavailable。
type ExternalAgentToolPort interface {
	ListExternalTools(ctx context.Context) ([]ExternalToolDefinition, error)
	QueryPlatformTool(ctx context.Context, userID string, req ExternalToolQueryRequest) (json.RawMessage, error)
	StagePlatformCall(ctx context.Context, userID string, req ExternalToolProposeRequest) (json.RawMessage, error)
	ConversationWork(ctx context.Context, userID string, req ExternalWorkRequest, op string) (json.RawMessage, error)
}
