package payment

import (
	"errors"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
)

const (
	AuthorizationManual = "manual"
	AuthorizationAuto   = "auto"
)

var (
	// ErrStaleLease 表示 API Run 租约已失效、失租或 epoch 不匹配（与 agentdto.ErrStaleLease 同一哨兵实例）。
	ErrStaleLease = agentdto.ErrStaleLease
	// ErrConversationDeleted 表示目标会话已删除。
	ErrConversationDeleted = errors.New("conversation deleted")
)

// BudgetError 表示服务端硬额度拒绝；由调用方映射为稳定工具错误码，不创建审批卡或任务。
type BudgetError struct {
	Code    string
	Message string
}

func (e *BudgetError) Error() string { return e.Message }

// PreflightError 表示媒体预检返回了结构化业务失败，保留纠偏字段供上层模型自动纠正或前端展示。
type PreflightError struct {
	Result  map[string]any
	Message string
}

func (e *PreflightError) Error() string {
	if strings.TrimSpace(e.Message) != "" {
		return e.Message
	}
	if e.Result != nil {
		if msg := stringValue(e.Result["message"]); msg != "" {
			return msg
		}
	}
	return "媒体预检失败"
}

// MediaProposal 是发起单笔媒体生成或重报价时的提案入参。
type MediaProposal struct {
	Args               map[string]any          `json:"args"`
	Selection          agentdto.ModelSelection `json:"selection"`
	Turn               string                  `json:"turn,omitempty"`
	Requested          float64                 `json:"requested,omitempty"`
	MaxGenerationTasks int                     `json:"maxGenerationTasks,omitempty"`
	MaxVideoSeconds    int                     `json:"maxVideoSeconds,omitempty"`
	// ExternalDirectAuto 仅由服务端在未显式配置会话权限的受信任外部直通通道（/api/bridge/v1）置位，
	// 严禁从客户端 JSON 反序列化传入。
	ExternalDirectAuto bool `json:"-"`
	// BudgetConversationID 可选的服务端预算作用域会话键（直通默认通道收口为画布级固定键，防换随机 conversationId 重置 200 积分上限）。
	BudgetConversationID string `json:"-"`
}

// MediaPreviewInput 是调用媒体预检执行器的输入。
type MediaPreviewInput struct {
	Parent             agentdto.ActionIntent
	Tool               string
	Args               map[string]any
	Selection          agentdto.ModelSelection
	TurnID             string
	MaxCredits         float64
	MaxGenerationTasks int
	MaxVideoSeconds    int
	UsedTasks          int
	UsedVideoSecs      int
}

// MediaPreviewOutput 是媒体预检执行器的输出，包含待占用画布操作与规范化建单请求。
type MediaPreviewOutput struct {
	Revision   int64
	Operations []map[string]any
	Request    agentdto.MediaTaskRequest
	Result     map[string]any
}

// MediaAuthorization 冻结单笔收费授权：独立报价、计价来源/版本/规格、作用范围、各金额上限、有效期、轮次与来源。
// 金额语义分离：QuotedAmount=报价预计金额，ReservedAmount=实际冻结需求，AuthorizedHoldLimit=授权冻结上限，
// ChargeLimit=允许实扣最高；source=manual|auto 由服务端唯一决策入口写入，不能由客户端指定。
type MediaAuthorization struct {
	Source                          string    `json:"source"`
	QuotedAmountMicrocredits        int64     `json:"quotedAmountMicrocredits"`
	ReservedAmountMicrocredits      int64     `json:"reservedAmountMicrocredits"`
	AuthorizedHoldLimitMicrocredits int64     `json:"authorizedHoldLimitMicrocredits"`
	ChargeLimitMicrocredits         int64     `json:"chargeLimitMicrocredits"`
	Free                            bool      `json:"free,omitempty"`
	PriceVersion                    int64     `json:"priceVersion"`
	PricePolicy                     string    `json:"pricePolicy,omitempty"`
	Tier                            string    `json:"tier,omitempty"`
	Channel                         string    `json:"channel,omitempty"`
	Model                           string    `json:"model,omitempty"`
	LogicalModelID                  string    `json:"logicalModelId,omitempty"`
	LogicalModelRevisionID          string    `json:"logicalModelRevisionId,omitempty"`
	BillingMode                     string    `json:"billingMode,omitempty"`
	Quantity                        int64     `json:"quantity,omitempty"`
	BusinessQuantity                int64     `json:"businessQuantity,omitempty"`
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

// Command 是冻结在 ActionIntent.Command 中的单笔媒体付费命令快照。
type Command struct {
	Operations    []map[string]any          `json:"operations"`
	Request       agentdto.MediaTaskRequest `json:"request"`
	Price         agentdto.MediaPrice       `json:"price"`
	Args          map[string]any            `json:"args,omitempty"`
	Turn          string                    `json:"turn,omitempty"`
	Budget        float64                   `json:"budget,omitempty"`
	Authorization MediaAuthorization        `json:"authorization"`
}

// AuthorizationDecision 是唯一媒体授权决策结果；调用方不得自行推断是否可自动付费。
type AuthorizationDecision struct {
	Source      string
	AutoExecute bool
	Reason      string
}

// Turn 是服务端确认的轮次额度、预算记录与执行范围快照；外部请求只能收紧，不能提高或伪造上限。
type Turn struct {
	TurnID                  string
	Trusted                 bool
	UsageVerified           bool
	RequireConfirm          bool
	MaxCredits              float64
	MaxCreditsMicrocredits  int64
	MaxGenerationTasks      int
	MaxVideoSeconds         int
	HeldCreditsMicrocredits int64
	UsedTasks               int
	UsedVideoSecs           int
	PermissionVersion       int64
	BudgetScopeKey          string
	BudgetVersion           int64
	BudgetExpiresAt         time.Time
	ExecutionID             string
	RunID                   string
	LeaseOwner              string
	LeaseEpoch              int64
}

// ExhaustedCode 判断正数硬预算/任务数/视频秒数是否已耗尽，返回稳定停止码（空表示未耗尽）。
func (t Turn) ExhaustedCode() (string, string) {
	if t.MaxCreditsMicrocredits > 0 && t.HeldCreditsMicrocredits >= t.MaxCreditsMicrocredits {
		return "agent_budget_exceeded", "本轮 Agent 积分预算已用尽"
	}
	if t.MaxGenerationTasks > 0 && t.UsedTasks >= t.MaxGenerationTasks {
		return "generation_budget_exceeded", "本轮最多提交的生成任务数已达上限"
	}
	if t.MaxVideoSeconds > 0 && t.UsedVideoSecs >= t.MaxVideoSeconds {
		return "video_seconds_budget_exceeded", "本轮视频生成累计秒数已达上限"
	}
	return "", ""
}

// MicrocreditsToCredits 将微积分转换为浮点积分展示值。
func MicrocreditsToCredits(micro int64) float64 {
	if micro <= 0 {
		return 0
	}
	return float64(micro) / 1_000_000
}

// SameMediaPriceQuote 严格比对两次报价是否在价格口径、版本、模型与用量上保持一致。
func SameMediaPriceQuote(a, b agentdto.MediaPrice) bool {
	x, y := a.Normalize(), b.Normalize()
	if x.IsFree() != y.IsFree() {
		return false
	}
	if x.Amount != y.Amount || x.ReservedAmount != y.ReservedAmount || x.AuthorizedHoldLimit != y.AuthorizedHoldLimit || x.ChargeLimit != y.ChargeLimit {
		return false
	}
	if x.Version != y.Version || x.Tier != y.Tier || x.Channel != y.Channel || x.Model != y.Model ||
		x.PricePolicy != y.PricePolicy || x.LogicalModelID != y.LogicalModelID || x.LogicalModelRevisionID != y.LogicalModelRevisionID {
		return false
	}
	if x.BillingMode != "" && y.BillingMode != "" && x.BillingMode != y.BillingMode {
		return false
	}
	if x.Quantity > 0 && y.Quantity > 0 && x.Quantity != y.Quantity {
		return false
	}
	if x.BusinessQuantity > 0 && y.BusinessQuantity > 0 && x.BusinessQuantity != y.BusinessQuantity {
		return false
	}
	return true
}

func cloneObjectMap(src map[string]any) map[string]any {
	if src == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

func stringValue(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(s)
}

func isEmptyPlaceholderString(value any) bool {
	str, ok := value.(string)
	return ok && strings.TrimSpace(str) == ""
}

func mediaArgsNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	default:
		return 0, false
	}
}

func cloneMediaPreference(in agentdto.MediaPreference) agentdto.MediaPreference {
	out := in
	if in.GenerateAudio != nil {
		val := *in.GenerateAudio
		out.GenerateAudio = &val
	}
	if in.PromptExtend != nil {
		val := *in.PromptExtend
		out.PromptExtend = &val
	}
	if in.CameraFixed != nil {
		val := *in.CameraFixed
		out.CameraFixed = &val
	}
	if in.ReturnLastFrame != nil {
		val := *in.ReturnLastFrame
		out.ReturnLastFrame = &val
	}
	return out
}

func cloneModelSelection(in agentdto.ModelSelection) agentdto.ModelSelection {
	out := in
	if in.Media != nil {
		out.Media = make(map[string]agentdto.MediaPreference, len(in.Media))
		for k, v := range in.Media {
			out.Media[k] = cloneMediaPreference(v)
		}
	}
	return out
}

func isZeroMediaPreference(p agentdto.MediaPreference) bool {
	return strings.TrimSpace(p.LogicalModelID) == "" && strings.TrimSpace(p.ChannelID) == "" &&
		strings.TrimSpace(p.ModelKey) == "" && strings.TrimSpace(p.Size) == "" &&
		strings.TrimSpace(p.Quality) == "" && strings.TrimSpace(p.Vquality) == "" &&
		p.Seconds == 0 && p.GenerateAudio == nil && p.PromptExtend == nil &&
		strings.TrimSpace(p.OutputFormat) == "" && p.CameraFixed == nil &&
		p.ReturnLastFrame == nil && strings.TrimSpace(p.Voice) == "" &&
		strings.TrimSpace(p.Instructions) == "" && strings.TrimSpace(p.AudioFormat) == "" &&
		strings.TrimSpace(p.AudioSpeed) == ""
}
