package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/modules/agent/application/tools"
	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	service "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/agentbudget"
)

const (
	mediaAuthorizationManual = "manual"
	mediaAuthorizationAuto   = "auto"
)

// mediaBudgetError 表示服务端硬额度拒绝；由调用方映射为稳定工具错误码，不创建审批卡或任务。
type mediaBudgetError struct {
	Code    string
	Message string
}

func (e *mediaBudgetError) Error() string { return e.Message }

type mediaProposal struct {
	Args               map[string]any     `json:"args"`
	Selection          dto.ModelSelection `json:"selection"`
	Turn               string             `json:"turn,omitempty"`
	Requested          float64            `json:"requested,omitempty"`
	MaxGenerationTasks int                `json:"maxGenerationTasks,omitempty"`
	MaxVideoSeconds    int                `json:"maxVideoSeconds,omitempty"`
}

// mediaAuthorization 冻结单笔收费授权：独立报价、计价来源/版本/规格、作用范围、各金额上限、有效期、轮次与来源。
// 金额语义分离：QuotedAmount=报价预计金额，ReservedAmount=实际冻结需求，AuthorizedHoldLimit=授权冻结上限，
// ChargeLimit=允许实扣最高；source=manual|auto 由服务端唯一决策入口写入，不能由客户端指定。
type mediaAuthorization struct {
	Source                          string    `json:"source"`
	QuotedAmountMicrocredits        int64     `json:"quotedAmountMicrocredits"`
	ReservedAmountMicrocredits      int64     `json:"reservedAmountMicrocredits"`
	AuthorizedHoldLimitMicrocredits int64     `json:"authorizedHoldLimitMicrocredits"`
	ChargeLimitMicrocredits         int64     `json:"chargeLimitMicrocredits"`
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

type paymentCommand struct {
	Operations    []map[string]any     `json:"operations"`
	Request       dto.MediaTaskRequest `json:"request"`
	Price         dto.MediaPrice       `json:"price"`
	Args          map[string]any       `json:"args,omitempty"`
	Turn          string               `json:"turn,omitempty"`
	Budget        float64              `json:"budget,omitempty"`
	Authorization mediaAuthorization   `json:"authorization"`
}

// mediaAuthorizationDecision 是唯一媒体授权决策结果；调用方不得自行推断是否可自动付费。
type mediaAuthorizationDecision struct {
	Source      string
	AutoExecute bool
	Reason      string
}

// mediaTurn 是服务端确认的轮次额度、预算记录与执行范围快照；外部请求只能收紧，不能提高或伪造上限。
type mediaTurn struct {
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
func (t mediaTurn) ExhaustedCode() (string, string) {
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

func microcreditsToCredits(micro int64) float64 {
	if micro <= 0 {
		return 0
	}
	return float64(micro) / 1_000_000
}

// decideMediaAuthorization 是唯一媒体授权决策入口：
//   - 只读会话不产生收费授权；
//   - 本轮积分上限必填且严格 > 0（不再用 0 作为退回审批的隐晦魔法值；需要每次确认请使用 request_approval 模式）；
//   - 自动模式在已核实的剩余积分与可选任务数/视频秒数硬上限（0 表示不限制）内生成逐笔自动授权；
//   - 额度未核实、预算/权限变更待重新确认、请求审批模式或剩余不足一律回到人工审批卡。
func decideMediaAuthorization(permission dto.SessionPermission, turn mediaTurn, price dto.MediaPrice) (mediaAuthorizationDecision, error) {
	if permission.Mode == "read_only" {
		return mediaAuthorizationDecision{}, kernel.BadRequest("当前会话只读")
	}
	if turn.MaxCreditsMicrocredits <= 0 {
		return mediaAuthorizationDecision{}, kernel.BadRequest("本轮积分上限必须大于 0")
	}
	normalized := price.Normalize()
	if normalized.Amount <= 0 || strings.TrimSpace(normalized.Model) == "" || normalized.ReservedAmount <= 0 || normalized.ChargeLimit <= 0 {
		return mediaAuthorizationDecision{}, kernel.BadRequest("报价不可用")
	}
	if normalized.AuthorizedHoldLimit < normalized.ReservedAmount {
		return mediaAuthorizationDecision{}, kernel.NewBusinessError(kernel.ReasonConflict, "报价授权冻结上限不足")
	}
	if permission.Mode != "auto" {
		return mediaAuthorizationDecision{Source: mediaAuthorizationManual, Reason: "request_approval"}, nil
	}
	switch {
	case turn.RequireConfirm:
		return mediaAuthorizationDecision{Source: mediaAuthorizationManual, Reason: "budget_reconfirm"}, nil
	case !turn.Trusted:
		return mediaAuthorizationDecision{Source: mediaAuthorizationManual, Reason: "untrusted_turn"}, nil
	case !turn.UsageVerified:
		return mediaAuthorizationDecision{Source: mediaAuthorizationManual, Reason: "usage_unverified"}, nil
	case turn.HeldCreditsMicrocredits < 0:
		return mediaAuthorizationDecision{Source: mediaAuthorizationManual, Reason: "usage_unverified"}, nil
	case turn.HeldCreditsMicrocredits+normalized.ReservedAmount > turn.MaxCreditsMicrocredits:
		return mediaAuthorizationDecision{Source: mediaAuthorizationManual, Reason: "budget_insufficient"}, nil
	case turn.MaxGenerationTasks > 0 && turn.UsedTasks >= turn.MaxGenerationTasks:
		return mediaAuthorizationDecision{Source: mediaAuthorizationManual, Reason: "generation_budget_exceeded"}, nil
	case turn.MaxVideoSeconds > 0 && turn.UsedVideoSecs >= turn.MaxVideoSeconds:
		return mediaAuthorizationDecision{Source: mediaAuthorizationManual, Reason: "video_seconds_budget_exceeded"}, nil
	}
	return mediaAuthorizationDecision{Source: mediaAuthorizationAuto, AutoExecute: true}, nil
}

// preparePayment 在真实工具预检路径截取原子占用操作，不写节点，不扣款。
// 它同时解析受信轮次/预算记录、注入预算护栏并生成唯一授权决策，避免审批卡、自动执行与恢复路径各自判断。
// API Bridge 调用路径必须显式传入不可变 fence；外部提案与人工修订重报价路径传 nil（严禁从 DB 重读租约）。
func (s *Service) preparePayment(ctx context.Context, parent dto.ActionIntent, proposal mediaProposal, fence *dto.RunLeaseFence) (dto.ActionCard, mediaAuthorizationDecision, error) {
	var zero dto.ActionCard
	var zeroDecision mediaAuthorizationDecision
	permission, err := s.store.Permission(ctx, parent.UserID, parent.ProjectID, parent.ConversationID)
	if err != nil {
		return zero, zeroDecision, err
	}
	if permission.Mode == "read_only" {
		return zero, zeroDecision, kernel.BadRequest("当前会话只读")
	}
	parent.PermissionVersion = permission.Version
	turn, err := s.resolveMediaTurn(ctx, parent, proposal, permission, fence)
	if err != nil {
		return zero, zeroDecision, err
	}
	if code, message := turn.ExhaustedCode(); code != "" {
		return zero, zeroDecision, &mediaBudgetError{Code: code, Message: message}
	}
	var cmd paymentCommand
	var revision int64
	ec := &tools.ExecContext{
		Ctx: ctx, RunID: parent.RunID, CallID: parent.CallID, ProjectID: parent.ProjectID,
		UserID: parent.UserID, ConversationID: parent.ConversationID, Selection: proposal.Selection,
		AgentTurnID: turn.TurnID, MaxCredits: turn.MaxCredits,
		MaxGenerationTasks: turn.MaxGenerationTasks, MaxVideoSeconds: turn.MaxVideoSeconds,
		MediaBudget: &service.MediaBudget{
			MaxTasks: turn.MaxGenerationTasks, MaxVideoSeconds: turn.MaxVideoSeconds,
			UsedTasks: turn.UsedTasks, UsedVideoSecs: turn.UsedVideoSecs,
		},
	}
	ec.Preview = func(rev int64, ops []map[string]any, _ map[string]any) error {
		revision = rev
		cmd.Operations = ops
		return nil
	}
	ec.PreparePayment = func(req dto.MediaTaskRequest) error { cmd.Request = req; return nil }
	args := cloneObjectMap(proposal.Args)
	if _, exists := args["sourceNodeIds"]; !exists {
		if nodeID := stringValue(args["nodeId"]); nodeID != "" {
			if p, readErr := s.ports.Canvas.GetProject(ctx, parent.UserID, parent.ProjectID); readErr == nil {
				sources := []string{}
				for _, conn := range p.Connections {
					if stringValue(conn["toNodeId"]) == nodeID {
						if from := stringValue(conn["fromNodeId"]); from != "" {
							sources = append(sources, from)
						}
					}
				}
				args["sourceNodeIds"] = sources
			}
		}
	}
	cmd.Args = cloneObjectMap(args)
	result, _, err := s.registry.Execute(ec, parent.Tool, args)
	if err != nil {
		return zero, zeroDecision, err
	}
	if code := stringValue(result["code"]); code == "generation_budget_exceeded" || code == "video_seconds_budget_exceeded" || code == "agent_budget_exceeded" {
		return zero, zeroDecision, &mediaBudgetError{Code: code, Message: stringValue(result["message"])}
	}
	if cmd.Request.NodeID == "" || len(cmd.Operations) == 0 {
		return zero, zeroDecision, kernel.BadRequest("无法准备生成：" + stringValue(result["message"]))
	}
	if revision != parent.Revision {
		return zero, zeroDecision, kernel.BadRequest("画布已变化，请刷新")
	}
	price, err := s.ports.Media.QuoteMedia(ctx, cmd.Request)
	if err != nil {
		return zero, zeroDecision, err
	}
	price = price.Normalize()
	if price.Amount <= 0 || strings.TrimSpace(price.Model) == "" || price.ReservedAmount <= 0 || price.ChargeLimit <= 0 {
		return zero, zeroDecision, kernel.BadRequest("报价不可用")
	}
	if price.AuthorizedHoldLimit < price.ReservedAmount {
		return zero, zeroDecision, kernel.NewBusinessError(kernel.ReasonConflict, "报价授权冻结上限不足")
	}
	decision, err := decideMediaAuthorization(permission, turn, price)
	if err != nil {
		return zero, zeroDecision, err
	}
	now := time.Now().UTC()
	expiresAt := service.ApprovalExpiresAt(now)
	price.ExpiresAt = expiresAt
	cmd.Price = price
	cmd.Turn = turn.TurnID
	cmd.Budget = microcreditsToCredits(turn.MaxCreditsMicrocredits)
	cmd.Request.AgentTurnID = turn.TurnID
	cmd.Request.MaxCredits = turn.MaxCredits
	cmd.Request.MaxGenerationTasks = turn.MaxGenerationTasks
	cmd.Request.MaxVideoSeconds = turn.MaxVideoSeconds
	cmd.Authorization = mediaAuthorization{
		Source:                          decision.Source,
		QuotedAmountMicrocredits:        price.Amount,
		ReservedAmountMicrocredits:      price.ReservedAmount,
		AuthorizedHoldLimitMicrocredits: price.AuthorizedHoldLimit,
		ChargeLimitMicrocredits:         price.ChargeLimit,
		PriceVersion:                    price.Version,
		PricePolicy:                     price.PricePolicy,
		Tier:                            price.Tier,
		Channel:                         price.Channel,
		Model:                           price.Model,
		LogicalModelID:                  price.LogicalModelID,
		LogicalModelRevisionID:          price.LogicalModelRevisionID,
		BillingMode:                     price.BillingMode,
		Quantity:                        price.Quantity,
		BusinessQuantity:                price.BusinessQuantity,
		TurnID:                          turn.TurnID,
		MaxCreditsMicrocredits:          turn.MaxCreditsMicrocredits,
		MaxGenerationTasks:              turn.MaxGenerationTasks,
		MaxVideoSeconds:                 turn.MaxVideoSeconds,
		VideoSeconds:                    cmd.Request.VideoSeconds,
		PermissionVersion:               permission.Version,
		BudgetScopeKey:                  turn.BudgetScopeKey,
		BudgetVersion:                   turn.BudgetVersion,
		ExecutionID:                     turn.ExecutionID,
		RunID:                           turn.RunID,
		LeaseOwner:                      turn.LeaseOwner,
		LeaseEpoch:                      turn.LeaseEpoch,
		ExpiresAt:                       expiresAt,
	}
	raw, err := json.Marshal(cmd)
	if err != nil {
		return zero, zeroDecision, err
	}
	parent.Command = string(raw)
	parent.Stage = "media"
	if parent.Version < 1 {
		parent.Version = 1
	}
	card, err := s.freezeStep(ctx, parent, now)
	return card, decision, err
}

func (s *Service) verifiedTurnUsage(ctx context.Context, userID, turnID string) (dto.TurnUsage, bool) {
	if s.ports.Usage == nil || strings.TrimSpace(turnID) == "" {
		return dto.TurnUsage{}, false
	}
	usage, err := s.ports.Usage.TurnUsage(ctx, userID, turnID)
	if err != nil {
		s.logger.Warn("agent turn usage read failed", "user_id", userID, "turn_id", turnID, "err", err)
		return dto.TurnUsage{}, false
	}
	return usage, true
}

func sameMediaPriceQuote(a, b dto.MediaPrice) bool {
	x, y := a.Normalize(), b.Normalize()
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

func (s *Service) verifyPayment(ctx context.Context, c dto.ActionCard, p dto.CanvasProjectSnapshot) (paymentCommand, error) {
	var cmd paymentCommand
	i := c.Intent
	if json.Unmarshal([]byte(i.Command), &cmd) != nil || cmd.Request.UserID != i.UserID || cmd.Request.ProjectID != i.ProjectID || cmd.Request.RunID != i.RunID || cmd.Request.NodeID == "" || len(cmd.Operations) == 0 {
		return cmd, errors.New("冻结请求损坏")
	}
	price := cmd.Price.Normalize()
	auth := cmd.Authorization
	if price.Amount <= 0 || strings.TrimSpace(price.Model) == "" || price.ReservedAmount <= 0 || price.ChargeLimit <= 0 || price.AuthorizedHoldLimit < price.ReservedAmount {
		return cmd, errors.New("授权信息损坏")
	}
	if auth.Source != mediaAuthorizationManual && auth.Source != mediaAuthorizationAuto {
		return cmd, errors.New("授权信息损坏")
	}
	if auth.PermissionVersion != i.PermissionVersion || auth.TurnID == "" || auth.BudgetScopeKey == "" ||
		auth.QuotedAmountMicrocredits != price.Amount || auth.ReservedAmountMicrocredits != price.ReservedAmount ||
		auth.AuthorizedHoldLimitMicrocredits != price.AuthorizedHoldLimit || auth.ChargeLimitMicrocredits != price.ChargeLimit ||
		auth.PriceVersion != price.Version || auth.PricePolicy != price.PricePolicy {
		return cmd, errors.New("授权信息损坏")
	}
	if auth.ExpiresAt.IsZero() || !time.Now().UTC().Before(auth.ExpiresAt) {
		return cmd, errors.New("授权已过期")
	}
	if err := service.ValidateCanvasOperations(cmd.Operations, p.Nodes, p.Connections); err != nil {
		return cmd, err
	}
	current, e := s.ports.Media.QuoteMedia(ctx, cmd.Request)
	if e != nil {
		return cmd, e
	}
	current = current.Normalize()
	if !sameMediaPriceQuote(current, cmd.Price) {
		return cmd, errors.New("报价已变化")
	}
	if err := s.verifyMediaHardLimits(ctx, i, cmd); err != nil {
		return cmd, err
	}
	return cmd, nil
}

// verifyMediaHardLimits 复核当前预算记录与正数硬上限（积分/任务数/视频秒数），
// 不再因为 Authorization 缺少正上限（0）而跳过；预算/权限/执行范围变化直接判失效。
func (s *Service) verifyMediaHardLimits(ctx context.Context, intent dto.ActionIntent, cmd paymentCommand) error {
	auth := cmd.Authorization
	price := cmd.Price.Normalize()
	if auth.TurnID == "" {
		return errors.New("授权缺少轮次身份")
	}
	now := time.Now().UTC()
	limitMicro := auth.MaxCreditsMicrocredits
	maxTasks := auth.MaxGenerationTasks
	maxSecs := auth.MaxVideoSeconds
	if intent.Runtime == "api" {
		run, found, err := s.store.GetRun(ctx, intent.RunID)
		if err != nil {
			return err
		}
		if !found || run == nil || run.UserID != intent.UserID || run.ProjectID != intent.ProjectID || run.ConversationID != intent.ConversationID {
			return errors.New("授权已失效：执行轮次不存在或归属不匹配")
		}
		if run.Status == dto.RunStatusCancelled || run.Status == dto.RunStatusFailed {
			return errors.New("授权已失效：执行轮次已结束")
		}
		if run.BudgetExpiresAt != nil && !now.Before(*run.BudgetExpiresAt) {
			return errors.New("授权已失效：轮次预算已过期")
		}
		if run.BudgetExpiresAt != nil && run.BudgetPermissionVersion != intent.PermissionVersion {
			return errors.New("授权已失效：权限版本已变化")
		}
		if auth.BudgetVersion > 0 && run.BudgetVersion > 0 && auth.BudgetVersion != run.BudgetVersion {
			return errors.New("授权已失效：轮次预算版本已变化")
		}
		if auth.TurnID != run.AgentTurnID {
			return errors.New("授权已失效：轮次身份不匹配")
		}
		runMicro, convErr := agentbudget.CreditsToMicrocredits(run.MaxCredits)
		if convErr != nil {
			return convErr
		}
		if runMicro != limitMicro || run.MaxGenerationTasks != maxTasks || run.MaxVideoSeconds != maxSecs {
			return errors.New("授权已失效：轮次预算上限已变化")
		}
		limitMicro = runMicro
		if auth.Source == mediaAuthorizationAuto {
			if auth.LeaseOwner == "" || auth.LeaseEpoch <= 0 || run.LeaseOwner != auth.LeaseOwner || run.LeaseEpoch != auth.LeaseEpoch ||
				run.LeaseExpiresAt == nil || !now.Before(*run.LeaseExpiresAt) {
				return errors.New("授权已失效：Run 租约已丢失或过期")
			}
		}
	} else if auth.BudgetScopeKey != "" {
		budget, found, err := s.store.GetTurnBudget(ctx, auth.BudgetScopeKey)
		if err != nil {
			return err
		}
		if !found || budget == nil || budget.UserID != intent.UserID || budget.ProjectID != intent.ProjectID || budget.ConversationID != intent.ConversationID || budget.Runtime != dto.TurnBudgetRuntimeExternal {
			return errors.New("授权已失效：轮次预算不存在")
		}
		if budget.Version != auth.BudgetVersion || budget.PermissionVersion != intent.PermissionVersion {
			return errors.New("授权已失效：预算或权限已变化")
		}
		if budget.ExecutionID != auth.ExecutionID || budget.RunID != auth.RunID || budget.RunID != intent.RunID {
			return errors.New("授权已失效：执行范围已变化")
		}
		if auth.TurnID != budget.AgentTurnID || !now.Before(budget.ExpiresAt) {
			return errors.New("授权已失效：轮次预算已过期")
		}
		if budget.MaxCreditsMicrocredits != limitMicro || budget.MaxGenerationTasks != maxTasks || budget.MaxVideoSeconds != maxSecs {
			return errors.New("授权已失效：预算上限已变化")
		}
		limitMicro = budget.MaxCreditsMicrocredits
	}
	if limitMicro <= 0 {
		return errors.New("授权缺少有效的正数积分上限")
	}
	usage, ok := s.verifiedTurnUsage(ctx, intent.UserID, auth.TurnID)
	if !ok {
		return errors.New("无法核实本轮预算占用，请稍后重试")
	}
	if usage.HeldCreditsMicrocredits < 0 {
		return errors.New("本轮预算占用异常")
	}
	if usage.HeldCreditsMicrocredits+price.ReservedAmount > limitMicro {
		return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮 Agent 积分预算不足")
	}
	if maxTasks > 0 && usage.MediaTasks >= maxTasks {
		return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮最多提交的生成任务数已达上限")
	}
	if maxSecs > 0 && auth.VideoSeconds > 0 && usage.VideoSeconds+auth.VideoSeconds > maxSecs {
		return kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮视频生成累计秒数已达上限")
	}
	return nil
}

// executePayment 的唯一副作用入口由持久化 CAS 保护。未确认的尝试不得用新键重发。
func (s *Service) executePayment(ctx context.Context, c dto.ActionCard, cmd paymentCommand, baseRevision int64) error {
	i := c.Intent
	// 消费和节点前置条件都在建单事务内生效。预检、网络提交和终态补写不在事务内。
	canvas, ok := s.ports.Canvas.(dto.CanvasUnitPort)
	if !ok {
		return errors.New("画布不支持事务占用")
	}
	cmd.Request.Price = &cmd.Price
	cmd.Request.AfterCommit = func() { canvas.NotifyCommitted(ctx, i.UserID, i.ProjectID) }
	cmd.Request.Consume = func(unit any) error {
		if err := s.store.ConsumePayment(ctx, unit, c); err != nil {
			return err
		}
		return canvas.ApplyInUnit(ctx, unit, i.UserID, i.ProjectID, i.ActionKey, baseRevision, cmd.Operations)
	}
	ec := &tools.ExecContext{Ctx: ctx, RunID: i.RunID, CallID: i.CallID, UserID: i.UserID, ProjectID: i.ProjectID, ConversationID: i.ConversationID}
	result, _, err := s.registry.SubmitApproved(ec, i.Tool, cmd.Request)
	if err != nil {
		return s.store.FinishAction(ctx, c.Attempt.ID, "unconfirmed", `{"message":"提交状态待核对"}`)
	}
	// 事务回滚时尝试仍为 ready，不能用未知回执将其标成已提交。
	rows, readErr := s.store.ActionCards(ctx, i.UserID, i.ProjectID, i.ConversationID, c.Approval.ID)
	if readErr != nil {
		return readErr
	}
	if len(rows) != 1 {
		return errors.New("审批已失效")
	}
	if rows[0].Attempt.State == "ready" {
		// 建单事务未提交（额度、报价、权限或故障）：区分确定业务失败与未知结果，不落已提交回执。
		if result != nil && result["submitted"] == false && stringValue(result["message"]) != "" {
			code := stringValue(result["code"])
			if code == string(kernel.ReasonAgentBudgetExceeded) || code == string(kernel.ReasonInsufficientPoolCredits) || code == "account_disabled" {
				return kernel.NewBusinessError(kernel.ErrorReason(code), stringValue(result["message"]))
			}
			return kernel.BadRequest("建单事务未提交，节点和预占已回滚：" + stringValue(result["message"]))
		}
		return kernel.BadRequest("建单事务未提交，节点和预占已回滚，请刷新确认")
	}
	if rows[0].Attempt.State == "completed" {
		return nil
	}
	if rows[0].Attempt.State == "claimed" && stringValue(result["code"]) == "generation_uncertain" && stringValue(result["taskId"]) == "" {
		// 并发接管/恢复重放已消费同一授权时，失败方不得把赢家的尝试改写成 unconfirmed。
		return kernel.NewBusinessError("idempotency_key_conflict", "该授权已被其他执行者消费")
	}
	s.recordMediaMutationNotUndoable(ctx, i)
	return s.persistDelivery(ctx, c, result, cmd)
}

// persistDelivery 只持久化真实业务尝试回执与首次建单计数；工具终态由统一终态写入器在等待 CAS 赢家事务内投影。
func (s *Service) persistDelivery(ctx context.Context, c dto.ActionCard, result map[string]any, cmd paymentCommand) error {
	raw, e := json.Marshal(result)
	if e != nil {
		return e
	}
	state := "unconfirmed"
	stillRunning, _ := result["inProgress"].(bool)
	code := stringValue(result["code"])
	upstreamStatus := stringValue(result["upstreamStatus"])
	switch {
	case stillRunning:
		// 已确认真实建单但生成仍在运行：保留待核对尝试并记录真实回执，由后续观察补写终态。
		state = "unconfirmed"
	case result["ok"] == true:
		// 真实建单/复用已有成品/草稿配置都已有确定业务回执，不再是结果未知。
		state = "completed"
	case code == "generation_failed" || code == "cancelled":
		state = "failed"
	case code == "ownership_changed" || code == "node_removed":
		// 节点已被删除或 clientTaskId 归属已变更时，只要上游任务已终态就必须收敛尝试状态，
		// 防止 attempt 永久滞留在 unconfirmed 反复空转并锁死同节点手动重试（node_agent_busy）。
		switch upstreamStatus {
		case "succeeded":
			state = "completed"
		case "failed", "cancelled":
			state = "failed"
		}
	}
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		if err := tx.MarkObserved(ctx, c.Attempt.ID, state, string(raw)); err != nil {
			return err
		}
		if c.Intent.Runtime == "api" && result["submitted"] == true {
			run, ok, runErr := tx.GetRun(ctx, c.Intent.RunID)
			if runErr != nil {
				return runErr
			}
			if !ok {
				return errors.New("会话已关闭")
			}
			st, parseErr := parseRunState(run.StateJSON)
			if parseErr != nil {
				return parseErr
			}
			st.GeneratedMediaTasks++
			seconds := deliverySeconds(result, cmd)
			if seconds > 0 && c.Intent.Tool == "generate_video" {
				st.GeneratedVideoSecs += seconds
			}
			if err := tx.CommitMediaCount(ctx, run.ID, run.StateJSON, encodeRunState(st)); err != nil {
				return err
			}
		}
		return nil
	})
	if err == nil {
		s.refreshProjectCheckpoint(ctx, c.Intent.UserID, c.Intent.ProjectID, c.Intent.ConversationID)
	}
	return err
}

func deliverySeconds(result map[string]any, cmd paymentCommand) int {
	for _, value := range []any{result["seconds"], cmd.Authorization.VideoSeconds, cmd.Request.VideoSeconds} {
		switch typed := value.(type) {
		case float64:
			if typed > 0 {
				return int(typed)
			}
		case int:
			if typed > 0 {
				return typed
			}
		case int64:
			if typed > 0 {
				return int(typed)
			}
		}
	}
	return 0
}
