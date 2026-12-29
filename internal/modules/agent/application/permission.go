package application

import (
	"context"
	"errors"

	"gorm.io/gorm"

	"mfncanvas/internal/modules/agent/application/payment"
	"mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
	service "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// SessionAccess 只能由用户接口修改。工具传入的模式不参与决策。
// 写模式必须复核账号活跃且会话未进入删除墓碑；权限变更使旧审批失效后，同步关闭关联 waiting 并唤醒停驻 Run。
func (s *Service) SessionAccess(ctx context.Context, user string, p dto.SessionPermission, save bool) (dto.SessionPermission, error) {
	if user == "" || p.ProjectID == "" || p.ConversationID == "" {
		return p, kernel.BadRequest("缺少会话范围")
	}
	if save {
		if err := s.requireActiveAccount(ctx, user); err != nil {
			return p, err
		}
		if p.Mode != "read_only" && p.Mode != "auto" && p.Mode != "request_approval" {
			return p, kernel.BadRequest("无效权限")
		}
		// 统一预算语义：仅 read_only 允许 0（不消费），其余模式本轮积分上限必填且严格 > 0；
		// 任务数与视频秒数 0 表示不限制，正数最大 9999。
		if p.Mode == "read_only" {
			if p.MaxCreditsMicrocredits < 0 || p.MaxCreditsMicrocredits > service.MaxSessionBudgetMicrocredits {
				return p, kernel.BadRequest("无效会话预算")
			}
		} else {
			if p.MaxCreditsMicrocredits <= 0 || p.MaxCreditsMicrocredits > service.MaxSessionBudgetMicrocredits {
				return p, kernel.BadRequest("本轮积分上限必须大于 0 且不超过 1000000")
			}
		}
		if p.MaxGenerationTasks < 0 || p.MaxGenerationTasks > service.MaxSessionGenerationTasks ||
			p.MaxVideoSeconds < 0 || p.MaxVideoSeconds > service.MaxSessionVideoSeconds {
			return p, kernel.BadRequest("无效会话任务或视频上限")
		}
	}
	if err := s.checkProjectAccess(ctx, user, p.ProjectID); err != nil {
		return p, err
	}
	p.UserID = user
	if save {
		invalidatedApprovalIDs, e := s.store.SetPermission(ctx, p)
		if e != nil {
			if errors.Is(e, repository.ErrConversationDeleted) {
				return p, conversationDeletedError()
			}
			// 仅版本 CAS 乐观锁未命中返 409；底层 DB 故障如实向上返回 500，不误报冲突。
			if errors.Is(e, gorm.ErrRecordNotFound) {
				return p, kernel.NewBusinessError(kernel.ReasonIdempotencyKeyConflict, "权限已变化，请刷新")
			}
			return p, e
		}
		// 权限变更使旧审批失效后，收敛其 waiting_call 并唤醒停驻在 waiting_approval 的 API Run。
		for _, approvalID := range invalidatedApprovalIDs {
			cards, readErr := s.store.ActionCards(ctx, user, p.ProjectID, p.ConversationID, approvalID)
			if readErr != nil || len(cards) != 1 {
				continue
			}
			card := cards[0]
			s.finishApprovalWaiting(ctx, &card, "invalidated", false, "invalidated", map[string]any{
				"decision": "invalidated",
				"message":  "会话权限已变更，旧审批已失效",
			})
		}
	}
	return s.store.Permission(ctx, user, p.ProjectID, p.ConversationID)
}

// canvasWriteRequiresApproval：只读模式已在入口拦截；自动模式（auto）下全部画布操作直接执行；
// 审批模式（request_approval）下画布写入与单卡媒体生成均需确认（用户可在审批卡一键切「本会话自动允许」）。
func canvasWriteRequiresApproval(mode, _ string) bool {
	return mode != "auto"
}

func (s *Service) autoCanvas(ctx context.Context, c dto.ActionCard) (dto.ActionCard, error) {
	i := c.Intent
	if i.Stage != "canvas" {
		return c, kernel.BadRequest("付费操作必须走媒体授权通道")
	}
	return s.decideAction(ctx, i.UserID, dto.ActionDecision{ProjectID: i.ProjectID, ConversationID: i.ConversationID, Version: i.Version, Digest: i.Digest, ApprovalID: c.Approval.ID, Decision: "approved", Key: "auto-" + c.Approval.ID}, payment.AuthorizationAuto)
}

// autoMedia 仅在会话开启 auto 且单次报价在预算护栏内时调用，仍走完整 DecideAction + 单事务建单。
func (s *Service) autoMedia(ctx context.Context, c dto.ActionCard) (dto.ActionCard, error) {
	i := c.Intent
	if i.Stage != "media" {
		return c, kernel.BadRequest("非媒体操作")
	}
	return s.decideAction(ctx, i.UserID, dto.ActionDecision{ProjectID: i.ProjectID, ConversationID: i.ConversationID, Version: i.Version, Digest: i.Digest, ApprovalID: c.Approval.ID, Decision: "approved", Key: "auto-media-" + c.Approval.ID}, payment.AuthorizationAuto)
}
