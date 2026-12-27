package dto

import (
	"encoding/json"
	"time"
)

type WorkStep struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Depends []string `json:"depends,omitempty"`
	Inputs  []string `json:"inputs,omitempty"`
	Tool    string   `json:"tool"`
	Stage   string   `json:"stage"`
	Node    string   `json:"nodeId,omitempty"`
}
type WorkProgress struct {
	StepVersion int64 `json:"stepVersion"`
	WorkStep
	State          string     `json:"state"`
	Intent         string     `json:"intentId,omitempty"`
	Product        string     `json:"product,omitempty"`
	Task           string     `json:"taskId,omitempty"`
	AcknowledgedAt *time.Time `json:"acknowledgedAt,omitempty"`
}
type WorkField struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"`
	Options []string `json:"options,omitempty"`
	Min     *float64 `json:"min,omitempty"`
	Max     *float64 `json:"max,omitempty"`
}
type WorkForm struct {
	ID          string                     `json:"id"`
	Version     int64                      `json:"version"`
	Fingerprint string                     `json:"fingerprint,omitempty"`
	Fields      []WorkField                `json:"fields"`
	Expires     time.Time                  `json:"expires"`
	State       string                     `json:"state"`
	Answers     map[string]json.RawMessage `json:"answers,omitempty"`
}

// WorkConfirmation 记录已经消费过的确认点；相同问题不会在后续轮次被原样反复询问。
type WorkConfirmation struct {
	Key         string                     `json:"key"`
	Fingerprint string                     `json:"fingerprint"`
	FormID      string                     `json:"formId"`
	State       string                     `json:"state"`
	Answers     map[string]json.RawMessage `json:"answers,omitempty"`
	Reason      string                     `json:"reason,omitempty"`
	At          time.Time                  `json:"at"`
}

// WorkFacts 为可重建的跨轮事实，既不保存完整提示也不能用于授权。
type WorkFacts struct {
	Revision  int64          `json:"revision"`
	Decisions []WorkDecision `json:"decisions,omitempty"`
}
type WorkDecision struct {
	Intent   string `json:"intent"`
	Decision string `json:"decision"`
	State    string `json:"state"`
	Revision int64  `json:"revision"`
	Node     string `json:"node,omitempty"`
	Task     string `json:"task,omitempty"`
	Current  bool   `json:"current"`
}
type WorkSnapshot struct {
	Facts         *WorkFacts             `json:"facts,omitempty"`
	Version       int64                  `json:"version"`
	AgentState    map[string]any         `json:"agentState,omitempty"`
	Steps         []WorkProgress         `json:"steps,omitempty"`
	Form          *WorkForm              `json:"form,omitempty"`
	Confirmations []WorkConfirmation     `json:"confirmations,omitempty"`
	Since         time.Time              `json:"since"`
	Waiting       *WorkWaitingView       `json:"waiting,omitempty"`
	Checkpoint    *ProjectCheckpointView `json:"checkpoint,omitempty"`
	LastKey       string                 `json:"-"`
}
type WorkRequest struct {
	Project       string                     `json:"projectId"`
	Conversation  string                     `json:"conversationId"`
	Version       int64                      `json:"version"`
	AgentState    map[string]any             `json:"agentState,omitempty"`
	Steps         []WorkStep                 `json:"steps,omitempty"`
	Fields        []WorkField                `json:"fields,omitempty"`
	WaitingCallID string                     `json:"waitingCallId"`
	FormID        string                     `json:"formId"`
	FormVersion   int64                      `json:"formVersion"`
	Answers       map[string]json.RawMessage `json:"answers"`
	Reject        bool                       `json:"reject"`
	Reason        string                     `json:"reason,omitempty"`
	StepID        string                     `json:"stepId,omitempty"`
	// Runtime/Execution/CallID 仅由 Codex 前端平台调用用于登记等待调用；API 模式由服务端内部注入。
	Runtime   string `json:"runtime,omitempty"`
	Execution string `json:"execution,omitempty"`
	CallID    string `json:"callId,omitempty"`
}

// WorkResumeRequest 是 Codex 等待调用恢复权的 CAS 命令；action 为 claim/complete/release。
type WorkResumeRequest struct {
	Project       string `json:"projectId"`
	Conversation  string `json:"conversationId"`
	WaitingCallID string `json:"waitingCallId"`
	Action        string `json:"action"`
	ResumeEpoch   int64  `json:"resumeEpoch,omitempty"`
}
