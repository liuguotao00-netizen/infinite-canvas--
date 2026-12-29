package dto

// 工具错误分类、结果状态与纠正动作的统一契约；Go、Pi、Codex、MCP 与前端共用同一组稳定值。
const (
	ToolStatusRunning   = "running"
	ToolStatusPending   = "pending"
	ToolStatusCompleted = "completed"
	ToolStatusFailed    = "failed"
	ToolStatusDeferred  = "deferred"
	// ToolStatusInterrupted 仅说明失租，是非终态；恢复前不得当作成功或失败回放。
	ToolStatusInterrupted = "interrupted"

	ToolOutcomeCompleted    = "completed"
	ToolOutcomeExecuted     = "executed"
	ToolOutcomeDraftCreated = "draft_created"
	ToolOutcomeSubmitted    = "submitted"
	ToolOutcomeMaterialized = "materialized"
	ToolOutcomeAnswered     = "answered"

	ToolPendingWaitingApproval = "waiting_approval"
	ToolPendingWaitingInput    = "waiting_input"
	ToolPendingWaitingMedia    = "waiting_media"
	ToolPendingNeedsReview     = "needs_review"
	ToolPendingInterrupted     = "interrupted"

	ToolDeferredApprovalDeferred = "approval_deferred"
	ToolDeferredApprovalRejected = "approval_rejected"
	ToolDeferredApprovalExpired  = "approval_expired"
	ToolDeferredApprovalInvalid  = "approval_invalidated"
	ToolDeferredSupersededByNode = "superseded_by_node"
	ToolDeferredTimeout          = "timeout"
	ToolDeferredCancelled        = "cancelled"

	ErrorClassInvalidArguments    = "invalid_arguments"
	ErrorClassStateConflict       = "state_conflict"
	ErrorClassPermissionViolation = "permission_violation"
	ErrorClassUpstreamFailure     = "upstream_failure"
	ErrorClassAdmissionFailure    = "admission_failure"
	ErrorClassContextBudget       = "context_budget_exceeded"
	ErrorClassTimeout             = "timeout"
	ErrorClassCancelled           = "cancelled"
	ErrorClassInternal            = "internal"
	ErrorClassUnknown             = "unknown"

	RequiredActionFixArguments = "fix_arguments"
	RequiredActionRereadCanvas = "reread_canvas"
	RequiredActionRetry        = "retry"
	RequiredActionAskUser      = "ask_user"
	RequiredActionReportToUser = "report_to_user"
	RequiredActionResend       = "resend"
	RequiredActionReview       = "review"

	// 工具参数自动纠偏状态枚举（与前端 CANVAS_AGENT_TOOL_CORRECTION_STATUSES 严格双向对账）。
	ToolCorrectionCorrecting = "correcting"
	ToolCorrectionExhausted  = "exhausted"
	ToolCorrectionRecovered  = "recovered"

	// InvalidArgumentsReason 是参数纠偏回执的稳定 reason（与 ErrorClassInvalidArguments 区分）。
	InvalidArgumentsReason = "invalid_tool_arguments"
)

// ErrorClassLabel 返回面向用户与模型的稳定中文分类标签（低基数）。
func ErrorClassLabel(class string) string {
	switch class {
	case ErrorClassInvalidArguments:
		return "参数错误"
	case ErrorClassStateConflict:
		return "状态冲突"
	case ErrorClassPermissionViolation:
		return "权限不足"
	case ErrorClassUpstreamFailure:
		return "上游失败"
	case ErrorClassAdmissionFailure:
		return "准入拒绝"
	case ErrorClassContextBudget:
		return "上下文超限"
	case ErrorClassTimeout:
		return "执行超时"
	case ErrorClassCancelled:
		return "已取消"
	case ErrorClassInternal:
		return "内部错误"
	default:
		return "未知错误"
	}
}

// ToolResult 是跨端共享的结构化工具结果与错误契约字段的承载约定。
type ToolResult struct {
	OK               *bool          `json:"ok,omitempty"`
	Code             string         `json:"code,omitempty"`
	Message          string         `json:"message,omitempty"`
	ErrorClass       string         `json:"errorClass,omitempty"`
	ErrorClassLabel  string         `json:"errorClassLabel,omitempty"`
	Retryable        *bool          `json:"retryable,omitempty"`
	RequiredAction   string         `json:"requiredAction,omitempty"`
	Field            string         `json:"field,omitempty"`
	Issue            string         `json:"issue,omitempty"`
	Expected         string         `json:"expected,omitempty"`
	Guidance         string         `json:"guidance,omitempty"`
	ExampleArguments map[string]any `json:"exampleArguments,omitempty"`
	DiagnosticID     string         `json:"diagnosticId,omitempty"`
	GroupID          string         `json:"groupId,omitempty"`
	Attempt          int            `json:"attempt,omitempty"`
	MaxAttempts      int            `json:"maxAttempts,omitempty"`
	Status           string         `json:"status,omitempty"`
	WaitingCallID    string         `json:"waitingCallId,omitempty"`
	ApprovalID       string         `json:"approvalId,omitempty"`
	IntentID         string         `json:"intentId,omitempty"`
	TaskID           string         `json:"taskId,omitempty"`
	NodeID           string         `json:"nodeId,omitempty"`
}

// ToolCorrection 记录同一 Run 与工具的有界自动纠正组；中间读取不会重置。
type ToolCorrection struct {
	GroupID     string `json:"groupId"`
	Attempt     int    `json:"attempt"`
	MaxAttempts int    `json:"maxAttempts"`
	Status      string `json:"status"`
	LastCallID  string `json:"lastCallId,omitempty"`
	// LastStep 记录最近一次计入的模型步，同批同工具的多个错误只计一次。
	LastStep int `json:"lastStep,omitempty"`
}
