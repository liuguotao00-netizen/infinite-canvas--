package application

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/platform/kernel"
)

// ReviseAction 只修改待审批的媒体操作参数并生成新意图版本；价格、预算、预检由服务端重新计算。
func (s *Service) ReviseAction(ctx context.Context, user string, d dto.ActionEditRequest) (dto.ActionCard, error) {
	var zero dto.ActionCard
	if user == "" || d.ProjectID == "" || d.ConversationID == "" || d.ApprovalID == "" || d.Version < 1 || d.Digest == "" {
		return zero, kernel.BadRequest("缺少审批版本信息")
	}
	if err := s.requireActiveAccount(ctx, user); err != nil {
		return zero, err
	}
	p, err := s.ports.Canvas.GetProject(ctx, user, d.ProjectID)
	if err != nil || p.ID != d.ProjectID {
		return zero, kernel.BadRequest("画布不可用")
	}
	cards, err := s.store.ActionCards(ctx, user, d.ProjectID, d.ConversationID, d.ApprovalID)
	if err != nil {
		return zero, err
	}
	if len(cards) != 1 || cards[0].Intent.Version != d.Version || cards[0].Intent.Digest != d.Digest {
		return zero, kernel.BadRequest("审批版本或归属不匹配")
	}
	old := cards[0]
	if old.Approval.State != "pending" || (old.Attempt.State != "waiting" && old.Attempt.State != "ready") {
		return zero, kernel.BadRequest("当前操作已不能修改，请刷新")
	}
	permission, err := s.store.Permission(ctx, user, d.ProjectID, d.ConversationID)
	if err != nil {
		return zero, err
	}
	if permission.Mode == "read_only" || permission.Version != old.Intent.PermissionVersion {
		return zero, kernel.BadRequest("会话权限已变化，请刷新")
	}
	policy, err := s.loadToolPolicy(ctx, old.Intent.RunID, user, "approval")
	if err != nil {
		return zero, err
	}
	if policy.Revision != old.Intent.PolicyRevision {
		return zero, kernel.BadRequest("工具策略已变化，请刷新")
	}
	now := time.Now().UTC()
	parent := old.Intent
	parent.Version = old.Intent.Version + 1
	parent.Command = ""
	var next dto.ActionCard
	switch old.Intent.Stage {
	case "media":
		var cmd paymentCommand
		if json.Unmarshal([]byte(old.Intent.Command), &cmd) != nil || len(cmd.Operations) == 0 || cmd.Request.NodeID == "" {
			return zero, kernel.BadRequest("冻结报价已损坏")
		}
		args := mediaArgsFromFrozen(cmd, p)
		for key, value := range d.Args {
			args[key] = value
		}
		if _, ok := args["nodeId"]; !ok || strings.TrimSpace(stringValue(args["nodeId"])) == "" {
			args["nodeId"] = cmd.Request.NodeID
		}
		selection := cmd.Request.Selection
		if d.Selection != nil {
			selection = *d.Selection
			if selection.LogicalModelID != "" {
				args["logicalModelId"] = selection.LogicalModelID
				delete(args, "channelId")
				delete(args, "modelKey")
			} else if selection.ChannelID != "" || selection.ModelKey != "" {
				args["channelId"] = selection.ChannelID
				args["modelKey"] = selection.ModelKey
				delete(args, "logicalModelId")
			}
		}
		requestedCredits := cmd.Budget
		if cmd.Authorization.MaxCreditsMicrocredits > 0 {
			requestedCredits = microcreditsToCredits(cmd.Authorization.MaxCreditsMicrocredits)
		}
		maxTasks := cmd.Authorization.MaxGenerationTasks
		if maxTasks <= 0 {
			maxTasks = cmd.Request.MaxGenerationTasks
		}
		maxSecs := cmd.Authorization.MaxVideoSeconds
		if maxSecs <= 0 {
			maxSecs = cmd.Request.MaxVideoSeconds
		}
		// 外部提案重报价时保持当前已确认 TurnBudget 三维度上限，避免旧卡数值低于当前确认上限而意外收紧。
		if old.Intent.Runtime == "external" {
			if budget, found, readErr := s.store.GetTurnBudget(ctx, dto.ExternalTurnBudgetScopeKey(user, d.ProjectID, d.ConversationID)); readErr == nil && found && budget != nil {
				if budget.MaxCreditsMicrocredits > 0 {
					requestedCredits = microcreditsToCredits(budget.MaxCreditsMicrocredits)
				}
				if budget.MaxGenerationTasks > 0 {
					maxTasks = budget.MaxGenerationTasks
				}
				if budget.MaxVideoSeconds > 0 {
					maxSecs = budget.MaxVideoSeconds
				}
			}
		}
		proposal := mediaProposal{
			Args:               args,
			Selection:          selection,
			Turn:               cmd.Turn,
			Requested:          requestedCredits,
			MaxGenerationTasks: maxTasks,
			MaxVideoSeconds:    maxSecs,
		}
		next, _, err = s.preparePayment(ctx, parent, proposal, nil)
		if err != nil {
			return zero, err
		}
	default:
		return zero, kernel.BadRequest("只有媒体生成操作支持重新报价")
	}
	if err := s.store.SupersedeAction(ctx, old, next, "用户修改了操作参数，旧版本已失效", now); err != nil {
		return zero, err
	}
	// 同步刷新 agent_tool_calls 的 pending 回执与 SSE 事件（tool_pending + waiting_call），指向新 approvalId/formVersion。
	if old.Intent.Runtime == "api" && strings.TrimSpace(old.Intent.RunID) != "" {
		s.updateWaitingStagePending(ctx, old.Intent.RunID, &next, now)
	}
	return next, nil
}

func mediaArgsFromFrozen(cmd paymentCommand, p dto.CanvasProjectSnapshot) map[string]any {
	args := cloneObjectMap(cmd.Args)
	if args == nil {
		args = map[string]any{}
	}
	args["nodeId"] = cmd.Request.NodeID
	args["prompt"] = cmd.Request.Prompt
	for _, key := range []string{"size", "quality", "imageResolution", "count", "seconds", "vquality", "generateAudio", "voice", "instructions", "videoOperation"} {
		if value, ok := cmd.Request.Options[key]; ok && value != nil {
			args[key] = value
		}
	}
	if _, exists := args["sourceNodeIds"]; !exists {
		sources := make([]string, 0)
		for _, conn := range p.Connections {
			if stringValue(conn["toNodeId"]) == cmd.Request.NodeID {
				if from := stringValue(conn["fromNodeId"]); from != "" {
					sources = append(sources, from)
				}
			}
		}
		args["sourceNodeIds"] = sources
	}
	return args
}
