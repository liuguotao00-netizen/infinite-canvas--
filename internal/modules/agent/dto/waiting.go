package dto

import (
	"encoding/json"
	"time"
)

// WaitingCall 状态机：waiting（等待表单结果）→ ready（答案/拒绝已原子提交，等待继续）
// → resuming（正在恢复原调用）→ resumed（已恢复并携带真实结果）；并发/取消时进入 cancelled/expired。
// API Run 的恢复由恢复 worker 领取原 Run lease 完成；Codex 由前端按 claim/complete/release 领取。
const (
	WaitingCallStatusWaiting   = "waiting"
	WaitingCallStatusReady     = "ready"
	WaitingCallStatusResuming  = "resuming"
	WaitingCallStatusResumed   = "resumed"
	WaitingCallStatusCancelled = "cancelled"
	WaitingCallStatusExpired   = "expired"

	// WaitingCallKind 显式区分四类阻塞等待，禁止用工具名或表单前缀猜测等待语义。
	WaitingCallKindForm       = "form"
	WaitingCallKindApproval   = "approval"
	WaitingCallKindMedia      = "media"
	WaitingCallKindMediaBatch = "media_batch"
)

// WaitingResumeEnvelope 是等待调用恢复注入 Pi 会话的纯 DTO 载荷，彻底解耦 waiting 子包对 runtime 的依赖。
type WaitingResumeEnvelope struct {
	CallID     string         `json:"callId"`
	CustomType string         `json:"customType"`
	Content    string         `json:"content"`
	Details    map[string]any `json:"details,omitempty"`
}

// WorkResumePayload 是等待调用恢复时携带的真实用户结果；不含任何授权或完成声明。
type WorkResumePayload struct {
	WaitingCallID string                     `json:"waitingCallId"`
	CallID        string                     `json:"callId"`
	Tool          string                     `json:"tool"`
	Kind          string                     `json:"kind,omitempty"`
	FormID        string                     `json:"formId"`
	FormVersion   int64                      `json:"formVersion"`
	WorkVersion   int64                      `json:"workVersion,omitempty"`
	Answers       map[string]json.RawMessage `json:"answers,omitempty"`
	Rejected      bool                       `json:"rejected"`
	Reason        string                     `json:"reason,omitempty"`
	Approval      *ApprovalResumePayload     `json:"approval,omitempty"`
}

// ApprovalResumePayload 是审批决定与真实执行结果的恢复载荷；模型只将其作为事实，不视为新的授权。
type ApprovalResumePayload struct {
	ApprovalID   string         `json:"approvalId"`
	IntentID     string         `json:"intentId"`
	Tool         string         `json:"tool"`
	Stage        string         `json:"stage"`
	Decision     string         `json:"decision"`
	Executed     bool           `json:"executed"`
	Outcome      string         `json:"outcome,omitempty"`
	Reason       string         `json:"reason,omitempty"`
	ErrorClass   string         `json:"errorClass,omitempty"`
	Result       map[string]any `json:"result,omitempty"`
	NodeID       string         `json:"nodeId,omitempty"`
	TaskID       string         `json:"taskId,omitempty"`
	ClientTaskID string         `json:"clientTaskId,omitempty"`
	MutationID   string         `json:"mutationId,omitempty"`
	Revision     int64          `json:"revision,omitempty"`
	Billing      map[string]any `json:"billing,omitempty"`
	TaskFacts    map[string]any `json:"taskFacts,omitempty"`
	UserTaskID   string         `json:"userTaskId,omitempty"`
}

// WorkWaitingView 是等待调用面向界面的投影；resume 仅在调用方刚领取恢复权时返回。
type WorkWaitingView struct {
	ID          string             `json:"id"`
	Runtime     string             `json:"runtime"`
	Kind        string             `json:"kind,omitempty"`
	RunID       string             `json:"runId"`
	CallID      string             `json:"callId"`
	Tool        string             `json:"tool"`
	FormID      string             `json:"formId"`
	FormVersion int64              `json:"formVersion"`
	TaskID      string             `json:"taskId,omitempty"`
	BatchID     string             `json:"batchId,omitempty"`
	Status      string             `json:"status"`
	CanResume   bool               `json:"canResume"`
	ResumeEpoch int64              `json:"resumeEpoch,omitempty"`
	Resume      *WorkResumePayload `json:"resume,omitempty"`
	UpdatedAt   time.Time          `json:"updatedAt"`
}

// ProjectCheckpointView 是检查点的公开投影（无时间字段，内容确定可复算）。
type ProjectCheckpointView struct {
	Version         int64                    `json:"version"`
	Hash            string                   `json:"hash"`
	CanvasRevision  int64                    `json:"canvasRevision"`
	Objects         []CheckpointObject       `json:"objects,omitempty"`
	Decisions       []CheckpointDecision     `json:"decisions,omitempty"`
	PendingTodos    []CheckpointTodo         `json:"pendingTodos,omitempty"`
	UnansweredForms []CheckpointForm         `json:"unansweredForms,omitempty"`
	TaskIDs         []CheckpointTask         `json:"taskIds,omitempty"`
	WaitingCalls    []CheckpointWaitingCall  `json:"waitingCalls,omitempty"`
	Confirmed       []CheckpointConfirmation `json:"confirmed,omitempty"`
}

type CheckpointObject struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Status  string `json:"status,omitempty"`
	TaskID  string `json:"taskId,omitempty"`
	Version string `json:"version"`
}

type CheckpointDecision struct {
	IntentID   string `json:"intentId"`
	ApprovalID string `json:"approvalId"`
	Tool       string `json:"tool"`
	Stage      string `json:"stage"`
	Decision   string `json:"decision"`
	State      string `json:"state"`
	Revision   int64  `json:"revision"`
	Node       string `json:"node,omitempty"`
	TaskID     string `json:"taskId,omitempty"`
	Current    bool   `json:"current"`
	ActionKey  string `json:"actionKey"`
}

type CheckpointConfirmation struct {
	IntentID   string `json:"intentId"`
	ApprovalID string `json:"approvalId"`
	Actor      string `json:"actor,omitempty"`
	Decision   string `json:"decision"`
	Reason     string `json:"reason,omitempty"`
	DecidedAt  string `json:"decidedAt,omitempty"`
}

type CheckpointTodo struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	State       string   `json:"state"`
	Tool        string   `json:"tool"`
	Stage       string   `json:"stage"`
	Depends     []string `json:"depends,omitempty"`
	Node        string   `json:"nodeId,omitempty"`
	IntentID    string   `json:"intentId,omitempty"`
	Product     string   `json:"product,omitempty"`
	TaskID      string   `json:"taskId,omitempty"`
	StepVersion int64    `json:"stepVersion"`
}

type CheckpointForm struct {
	ID      string   `json:"id"`
	Version int64    `json:"version"`
	State   string   `json:"state"`
	Fields  []string `json:"fields,omitempty"`
	Expires string   `json:"expires"`
}

type CheckpointTask struct {
	TaskID   string `json:"taskId"`
	IntentID string `json:"intentId,omitempty"`
	Node     string `json:"nodeId,omitempty"`
	State    string `json:"state,omitempty"`
	Decision string `json:"decision,omitempty"`
	Stage    string `json:"stage,omitempty"`
	Current  bool   `json:"current"`
}

type CheckpointWaitingCall struct {
	ID          string `json:"id"`
	Runtime     string `json:"runtime"`
	CallID      string `json:"callId"`
	FormID      string `json:"formId"`
	FormVersion int64  `json:"formVersion"`
	Status      string `json:"status"`
}
