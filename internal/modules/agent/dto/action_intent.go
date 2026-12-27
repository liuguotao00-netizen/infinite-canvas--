package dto

import (
	"encoding/json"
	"time"
)

// ActionIntent 是操作意图的对外 DTO（嵌入 ActionCard；持久化表模型归属 agent/model）。
type ActionIntent struct {
	StepID            string `json:"stepId,omitempty"`
	StepVersion       int64  `json:"stepVersion,omitempty"`
	PermissionVersion int64  `json:"permissionVersion"`
	InputHash         string `json:"-"`
	ID                string `json:"intentId"`
	ActionKey         string `json:"actionKey"`
	UserID            string `json:"-"`
	ProjectID         string `json:"projectId"`
	ConversationID    string `json:"conversationId"`
	Runtime           string `json:"runtime"`
	RunID             string `json:"runId"`
	CallID            string `json:"callId"`
	Tool              string `json:"tool"`
	Stage             string `json:"stage"`
	Version           int64  `json:"version"`
	Revision          int64  `json:"revision"`
	PolicyRevision    int64  `json:"policyRevision"`
	Command           string `json:"command"`
	Digest            string `json:"digest"`
	// 审批后续跑持久领取/租约：同一授权只有一个续跑者，失联由过期接管。
	FollowupOwner     string     `json:"-"`
	FollowupEpoch     int64      `json:"-"`
	FollowupExpiresAt *time.Time `json:"-"`
	CreatedAt         time.Time  `json:"createdAt"`
}

// MediaAuthorizationBinding 是冻结在媒体命令 authorization 中的授权/预算/执行范围快照，
// 供消费事务内原子核对租约、等待指针、预算版本与金额上限。
type MediaAuthorizationBinding struct {
	Source                          string    `json:"source"`
	QuotedAmountMicrocredits        int64     `json:"quotedAmountMicrocredits"`
	ReservedAmountMicrocredits      int64     `json:"reservedAmountMicrocredits"`
	AuthorizedHoldLimitMicrocredits int64     `json:"authorizedHoldLimitMicrocredits"`
	ChargeLimitMicrocredits         int64     `json:"chargeLimitMicrocredits"`
	PriceVersion                    int64     `json:"priceVersion"`
	PricePolicy                     string    `json:"pricePolicy,omitempty"`
	TurnID                          string    `json:"turnId,omitempty"`
	MaxCreditsMicrocredits          int64     `json:"maxCreditsMicrocredits,omitempty"`
	MaxGenerationTasks              int       `json:"maxGenerationTasks,omitempty"`
	MaxVideoSeconds                 int       `json:"maxVideoSeconds,omitempty"`
	VideoSeconds                    int       `json:"videoSeconds,omitempty"`
	PermissionVersion               int64     `json:"permissionVersion"`
	BudgetScopeKey                  string    `json:"budgetScopeKey,omitempty"`
	BudgetVersion                   int64     `json:"budgetVersion,omitempty"`
	ExecutionID                     string    `json:"executionId,omitempty"`
	RunID                           string    `json:"runId,omitempty"`
	LeaseOwner                      string    `json:"leaseOwner,omitempty"`
	LeaseEpoch                      int64     `json:"leaseEpoch,omitempty"`
	ExpiresAt                       time.Time `json:"expiresAt"`
}

// DecodeMediaAuthorizationBinding 解析冻结命令中的授权范围；损坏或非媒体命令返回 false。
func DecodeMediaAuthorizationBinding(command string) (MediaAuthorizationBinding, bool) {
	var wrapper struct {
		Authorization MediaAuthorizationBinding `json:"authorization"`
	}
	if err := json.Unmarshal([]byte(command), &wrapper); err != nil {
		return MediaAuthorizationBinding{}, false
	}
	return wrapper.Authorization, wrapper.Authorization.Source != "" || wrapper.Authorization.BudgetScopeKey != "" || wrapper.Authorization.ReservedAmountMicrocredits > 0
}

// Approval 是审批记录的对外 DTO（嵌入 ActionCard；持久化表模型归属 agent/model）。
type Approval struct {
	ID          string     `json:"approvalId"`
	IntentID    string     `json:"intentId"`
	State       string     `json:"state"`
	ExpiresAt   time.Time  `json:"expiresAt"`
	DecidedAt   *time.Time `json:"decidedAt,omitempty"`
	Actor       string     `json:"actor,omitempty"`
	DecisionKey string     `json:"-"`
	Reason      string     `json:"reason,omitempty"`
	// Source 记录逐笔收费授权来源（manual/auto）；由服务端写入，客户端不能指定。
	Source string `json:"source,omitempty"`
}

// ExecutionAttempt 是执行尝试的对外 DTO（嵌入 ActionCard；持久化表模型归属 agent/model）。
type ExecutionAttempt struct {
	StepID      string    `json:"stepId,omitempty"`
	StepVersion int64     `json:"stepVersion,omitempty"`
	ID          string    `json:"attemptId"`
	IntentID    string    `json:"intentId"`
	State       string    `json:"state"`
	Receipt     string    `json:"receipt,omitempty"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// SessionPermission 是会话权限与预算配置的请求/响应 DTO（持久化表模型归属 agent/model）。
// 预算统一语义：
//   - MaxCreditsMicrocredits：本轮积分上限（必填且 > 0，默认 200 积分，上限 1,000,000 积分；仅 read_only 模式允许为 0 表示不消费）；
//   - MaxGenerationTasks / MaxVideoSeconds：0 统一表示不限制，正数（1..9999）表示对应维度的硬上限，外部请求只能进一步收紧；
//   - 需要每次人工确认由显式权限模式 request_approval 负责，不再使用 0 积分作为隐晦退回审批标记；
//   - 权限版本/预算变化通过同一事务同步外部轮次预算记录并使旧授权失效。
type SessionPermission struct {
	UserID                 string `json:"-"`
	ProjectID              string `json:"projectId"`
	ConversationID         string `json:"conversationId"`
	Mode                   string `json:"mode"`
	Version                int64  `json:"version"`
	MaxCreditsMicrocredits int64  `json:"maxCreditsMicrocredits"`
	MaxGenerationTasks     int    `json:"maxGenerationTasks"`
	MaxVideoSeconds        int    `json:"maxVideoSeconds"`
}
