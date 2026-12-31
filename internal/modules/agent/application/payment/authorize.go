package payment

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/agentbudget"
)

// DecideAuthorization 是唯一媒体授权决策入口：
//   - 只读会话不产生收费授权；
//   - 本轮积分上限必填且严格 > 0；
//   - 免单模式（price.IsFree()）合法放行 0 积分报价；非免单严格要求三金额（Amount/ReservedAmount/ChargeLimit）> 0
//     且 AuthorizedHoldLimit >= ReservedAmount；
//   - 自动模式在已核实的剩余积分（免单不扣积分）与可选任务数/视频秒数硬上限内生成逐笔自动授权；
//   - 额度未核实、预算/权限变更待重新确认、请求审批模式或剩余不足一律回到人工审批卡。
func DecideAuthorization(permission agentdto.SessionPermission, turn Turn, price agentdto.MediaPrice) (AuthorizationDecision, error) {
	if permission.Mode == "read_only" {
		return AuthorizationDecision{}, kernel.BadRequest("当前会话只读")
	}
	if turn.MaxCreditsMicrocredits <= 0 {
		return AuthorizationDecision{}, kernel.BadRequest("本轮积分上限必须大于 0")
	}
	normalized := price.Normalize()
	if strings.TrimSpace(normalized.Model) == "" {
		return AuthorizationDecision{}, kernel.BadRequest("报价不可用")
	}
	if !normalized.IsFree() {
		if normalized.Amount <= 0 || normalized.ReservedAmount <= 0 || normalized.ChargeLimit <= 0 {
			return AuthorizationDecision{}, kernel.BadRequest("报价不可用")
		}
		if normalized.AuthorizedHoldLimit < normalized.ReservedAmount {
			return AuthorizationDecision{}, kernel.NewBusinessError(kernel.ReasonConflict, "报价授权冻结上限不足")
		}
	} else {
		if normalized.Amount < 0 || normalized.ReservedAmount < 0 || normalized.ChargeLimit < 0 || normalized.AuthorizedHoldLimit < 0 {
			return AuthorizationDecision{}, kernel.BadRequest("报价不可用")
		}
	}
	if permission.Mode != "auto" {
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "request_approval"}, nil
	}
	switch {
	case turn.RequireConfirm:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "budget_reconfirm"}, nil
	case !turn.Trusted:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "untrusted_turn"}, nil
	case !turn.UsageVerified:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "usage_unverified"}, nil
	case turn.HeldCreditsMicrocredits < 0:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "usage_unverified"}, nil
	case !normalized.IsFree() && turn.HeldCreditsMicrocredits+normalized.ReservedAmount > turn.MaxCreditsMicrocredits:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "budget_insufficient"}, nil
	case turn.MaxGenerationTasks > 0 && turn.UsedTasks >= turn.MaxGenerationTasks:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "generation_budget_exceeded"}, nil
	case turn.MaxVideoSeconds > 0 && turn.UsedVideoSecs >= turn.MaxVideoSeconds:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "video_seconds_budget_exceeded"}, nil
	}
	return AuthorizationDecision{Source: AuthorizationAuto, AutoExecute: true}, nil
}

// EvaluateBatchAuthorization 复用与单笔媒体完全一致的权限、可信度与真实已用额度规则，
// 裁决批量并发媒体生成是否可自动放行：
//   - 只读会话直接拒绝；正数本轮积分上限必填；
//   - 整批封顶（按 ReservedAmountMicrocredits × (1+maxRetries) 汇总）、最大生成任务数与最大视频总秒数
//     均须落在已核实剩余轮次预算内；任一未核实或超出即回退人工审批卡。
func EvaluateBatchAuthorization(
	permission agentdto.SessionPermission,
	turn Turn,
	capMicrocredits int64,
	batchMaxTasks int,
	batchMaxVideoSecs int,
) (AuthorizationDecision, error) {
	if permission.Mode == "read_only" {
		return AuthorizationDecision{}, kernel.BadRequest("当前会话只读")
	}
	if turn.MaxCreditsMicrocredits <= 0 {
		return AuthorizationDecision{}, kernel.BadRequest("本轮积分上限必须大于 0")
	}
	if capMicrocredits < 0 || batchMaxTasks < 0 || batchMaxVideoSecs < 0 {
		return AuthorizationDecision{}, kernel.BadRequest("批量预算参数无效")
	}
	if permission.Mode != "auto" {
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "request_approval"}, nil
	}
	switch {
	case turn.RequireConfirm:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "budget_reconfirm"}, nil
	case !turn.Trusted:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "untrusted_turn"}, nil
	case !turn.UsageVerified:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "usage_unverified"}, nil
	case turn.HeldCreditsMicrocredits < 0:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "usage_unverified"}, nil
	case capMicrocredits > 0 && turn.HeldCreditsMicrocredits+capMicrocredits > turn.MaxCreditsMicrocredits:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "budget_insufficient"}, nil
	case turn.MaxGenerationTasks > 0 && turn.UsedTasks+batchMaxTasks > turn.MaxGenerationTasks:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "generation_budget_exceeded"}, nil
	case turn.MaxVideoSeconds > 0 && batchMaxVideoSecs > 0 && turn.UsedVideoSecs+batchMaxVideoSecs > turn.MaxVideoSeconds:
		return AuthorizationDecision{Source: AuthorizationManual, Reason: "video_seconds_budget_exceeded"}, nil
	}
	return AuthorizationDecision{Source: AuthorizationAuto, AutoExecute: true}, nil
}

// Prepare 在真实工具预检路径截取原子占用操作，不写节点、不扣款。
// 若预检返回结构化业务失败，返回 *PreflightError 完整保留纠偏字段供上层消费。
func (s *Service) Prepare(ctx context.Context, parent agentdto.ActionIntent, proposal MediaProposal, fence *agentdto.RunLeaseFence) (agentdto.ActionCard, AuthorizationDecision, error) {
	var zero agentdto.ActionCard
	var zeroDecision AuthorizationDecision
	if s.executor == nil || s.media == nil || s.hooks.FreezeStep == nil {
		return zero, zeroDecision, kernel.NewAppError(503, "媒体支付服务尚未就绪")
	}
	permission, err := s.store.Permission(ctx, parent.UserID, parent.ProjectID, parent.ConversationID)
	if err != nil {
		return zero, zeroDecision, err
	}
	if permission.Mode == "read_only" {
		return zero, zeroDecision, kernel.BadRequest("当前会话只读")
	}
	parent.PermissionVersion = permission.Version
	turn, err := s.ResolveTurn(ctx, parent, proposal, permission, fence)
	if err != nil {
		return zero, zeroDecision, err
	}
	if code, message := turn.ExhaustedCode(); code != "" {
		return zero, zeroDecision, &BudgetError{Code: code, Message: message}
	}
	args := cloneObjectMap(proposal.Args)
	if _, exists := args["sourceNodeIds"]; !exists && s.canvas != nil {
		if nodeID := stringValue(args["nodeId"]); nodeID != "" {
			if p, readErr := s.canvas.GetProject(ctx, parent.UserID, parent.ProjectID); readErr == nil {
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
	preview, err := s.executor.PreviewMedia(ctx, MediaPreviewInput{
		Parent:             parent,
		Tool:               parent.Tool,
		Args:               args,
		Selection:          proposal.Selection,
		TurnID:             turn.TurnID,
		MaxCredits:         turn.MaxCredits,
		MaxGenerationTasks: turn.MaxGenerationTasks,
		MaxVideoSeconds:    turn.MaxVideoSeconds,
		UsedTasks:          turn.UsedTasks,
		UsedVideoSecs:      turn.UsedVideoSecs,
	})
	if err != nil {
		return zero, zeroDecision, err
	}
	if code := stringValue(preview.Result["code"]); code == "generation_budget_exceeded" || code == "video_seconds_budget_exceeded" || code == "agent_budget_exceeded" {
		return zero, zeroDecision, &BudgetError{Code: code, Message: stringValue(preview.Result["message"])}
	}
	if preview.Request.NodeID == "" || len(preview.Operations) == 0 {
		if len(preview.Result) > 0 {
			return zero, zeroDecision, &PreflightError{
				Result:  cloneObjectMap(preview.Result),
				Message: stringValue(preview.Result["message"]),
			}
		}
		return zero, zeroDecision, kernel.BadRequest("无法准备生成：预检未返回有效节点或操作")
	}
	if preview.Revision != parent.Revision {
		return zero, zeroDecision, kernel.BadRequest("画布已变化，请刷新")
	}
	price, err := s.media.QuoteMedia(ctx, preview.Request)
	if err != nil {
		return zero, zeroDecision, err
	}
	price = price.Normalize()
	effectivePermission := permission
	if proposal.ExternalDirectAuto && permission.Version == 0 {
		// 外部直通创作通道在用户未显式配置会话审批模式时允许在硬预算与账号真实余额内直接扣费建单；
		// 若超出外部传入的正预算收紧上限，立即返回预算超限业务错误，绝不挂起审批卡。
		if !price.IsFree() && turn.MaxCreditsMicrocredits > 0 && turn.HeldCreditsMicrocredits+price.ReservedAmount > turn.MaxCreditsMicrocredits {
			return zero, zeroDecision, &BudgetError{Code: string(kernel.ReasonAgentBudgetExceeded), Message: "本轮 Agent 积分预算不足"}
		}
		effectivePermission.Mode = "auto"
	}
	decision, err := DecideAuthorization(effectivePermission, turn, price)
	if err != nil {
		return zero, zeroDecision, err
	}
	now := time.Now().UTC()
	expiresAt := agentservice.ApprovalExpiresAt(now)
	price.ExpiresAt = expiresAt
	cmd := Command{
		Operations: preview.Operations,
		Request:    preview.Request,
		Price:      price,
		Args:       cloneObjectMap(args),
		Turn:       turn.TurnID,
		Budget:     MicrocreditsToCredits(turn.MaxCreditsMicrocredits),
	}
	cmd.Request.AgentTurnID = turn.TurnID
	cmd.Request.MaxCredits = turn.MaxCredits
	cmd.Request.MaxGenerationTasks = turn.MaxGenerationTasks
	cmd.Request.MaxVideoSeconds = turn.MaxVideoSeconds
	cmd.Authorization = MediaAuthorization{
		Source:                          decision.Source,
		QuotedAmountMicrocredits:        price.Amount,
		ReservedAmountMicrocredits:      price.ReservedAmount,
		AuthorizedHoldLimitMicrocredits: price.AuthorizedHoldLimit,
		ChargeLimitMicrocredits:         price.ChargeLimit,
		Free:                            price.IsFree(),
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
	card, err := s.hooks.FreezeStep(ctx, parent, now)
	return card, decision, err
}

// Verify 在执行冻结媒体命令前复核授权完整性、有效期、画布操作前置条件、实时报价一致性与轮次硬上限。
func (s *Service) Verify(ctx context.Context, card agentdto.ActionCard, project agentdto.CanvasProjectSnapshot) (Command, error) {
	var cmd Command
	intent := card.Intent
	if json.Unmarshal([]byte(intent.Command), &cmd) != nil || cmd.Request.UserID != intent.UserID || cmd.Request.ProjectID != intent.ProjectID || cmd.Request.RunID != intent.RunID || cmd.Request.NodeID == "" || len(cmd.Operations) == 0 {
		return cmd, errors.New("冻结请求损坏")
	}
	price := cmd.Price.Normalize()
	auth := cmd.Authorization
	if strings.TrimSpace(price.Model) == "" {
		return cmd, errors.New("授权信息损坏")
	}
	if !price.IsFree() {
		if price.Amount <= 0 || price.ReservedAmount <= 0 || price.ChargeLimit <= 0 || price.AuthorizedHoldLimit < price.ReservedAmount {
			return cmd, errors.New("授权信息损坏")
		}
	}
	if auth.Source != AuthorizationManual && auth.Source != AuthorizationAuto {
		return cmd, errors.New("授权信息损坏")
	}
	if auth.PermissionVersion != intent.PermissionVersion || auth.TurnID == "" || auth.BudgetScopeKey == "" ||
		auth.QuotedAmountMicrocredits != price.Amount || auth.ReservedAmountMicrocredits != price.ReservedAmount ||
		auth.AuthorizedHoldLimitMicrocredits != price.AuthorizedHoldLimit || auth.ChargeLimitMicrocredits != price.ChargeLimit ||
		auth.PriceVersion != price.Version || auth.PricePolicy != price.PricePolicy {
		return cmd, errors.New("授权信息损坏")
	}
	if auth.ExpiresAt.IsZero() || !time.Now().UTC().Before(auth.ExpiresAt) {
		return cmd, errors.New("授权已过期")
	}
	if err := agentservice.ValidateCanvasOperations(cmd.Operations, project.Nodes, project.Connections); err != nil {
		return cmd, err
	}
	current, err := s.media.QuoteMedia(ctx, cmd.Request)
	if err != nil {
		return cmd, err
	}
	if !SameMediaPriceQuote(current, cmd.Price) {
		return cmd, errors.New("报价已变化")
	}
	if err := s.verifyHardLimits(ctx, intent, cmd); err != nil {
		return cmd, err
	}
	return cmd, nil
}

// verifyHardLimits 复核当前预算记录与正数硬上限（积分/任务数/视频秒数）；预算/权限/执行范围变化直接判失效。
func (s *Service) verifyHardLimits(ctx context.Context, intent agentdto.ActionIntent, cmd Command) error {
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
		if run.Status == agentdto.RunStatusCancelled || run.Status == agentdto.RunStatusFailed {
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
		if auth.Source == AuthorizationAuto {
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
		convMatched := budget.ConversationID == intent.ConversationID ||
			(intent.PermissionVersion == 0 && budget.ConversationID == agentdto.ExternalDirectBudgetConversationID)
		if !found || budget == nil || budget.UserID != intent.UserID || budget.ProjectID != intent.ProjectID || !convMatched || budget.Runtime != agentdto.TurnBudgetRuntimeExternal {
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
	if !price.IsFree() && usage.HeldCreditsMicrocredits+price.ReservedAmount > limitMicro {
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
