package application

import (
	"context"
	"time"

	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	"mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

// ResumeWorkWaiting 是 Codex 等待调用的恢复权 CAS 入口：claim 领取真实答案/拒绝结果，
// complete 结束恢复，release 在失败时放回可重试；不创建任务、不授权付款。
func (s *Service) ResumeWorkWaiting(ctx context.Context, user string, d dto.WorkResumeRequest) (dto.WorkSnapshot, error) {
	var empty dto.WorkSnapshot
	if user == "" || d.Project == "" || d.Conversation == "" || d.WaitingCallID == "" {
		return empty, kernel.BadRequest("缺少等待调用范围")
	}
	if d.Action != "claim" && d.Action != "complete" && d.Action != "release" {
		return empty, kernel.BadRequest("未知恢复操作")
	}
	if err := s.requireActiveAccount(ctx, user); err != nil {
		return empty, err
	}
	p, e := s.ports.Workspace.Canvas.GetProject(ctx, user, d.Project)
	if e != nil {
		return empty, e
	}
	if p.ID != d.Project {
		return empty, kernel.BadRequest("画布范围错误")
	}
	var result dto.WorkSnapshot
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		wc, found, err := tx.GetWaitingCallForScope(ctx, user, d.Project, d.Conversation, d.WaitingCallID)
		if err != nil {
			return err
		}
		if !found || wc == nil {
			return kernel.NotFound("等待调用不存在")
		}
		if wc.Runtime != "external" {
			return kernel.BadRequest("API 模式的等待调用由服务端恢复")
		}
		now := time.Now().UTC()
		claimed := false
		switch d.Action {
		case "claim":
			ok, err := tx.ClaimWaitingCallForCodex(ctx, wc.ID, now, now.Add(-30*time.Second))
			if err != nil {
				return err
			}
			claimed = ok
		case "complete":
			ok, err := tx.CompleteWaitingCallResume(ctx, wc.ID, wc.FormID, wc.FormVersion, d.ResumeEpoch, now)
			if err != nil {
				return err
			}
			if !ok {
				latest, found, readErr := tx.GetWaitingCallForScope(ctx, user, d.Project, d.Conversation, d.WaitingCallID)
				if readErr != nil {
					return readErr
				}
				if !found || latest == nil || latest.Status != dto.WaitingCallStatusResumed {
					return kernel.NewBusinessError("idempotency_key_conflict", "恢复状态已变化，请刷新")
				}
			}
		case "release":
			if _, err := tx.ReleaseWaitingCallResume(ctx, wc.ID, wc.FormID, wc.FormVersion, d.ResumeEpoch, now); err != nil {
				return err
			}
		}
		out, err := readWorkTx(ctx, tx, user, p, d.Project, d.Conversation, now, claimed)
		if err != nil {
			return err
		}
		if d.Action == "complete" && out.Waiting == nil {
			if latest, found, readErr := tx.GetWaitingCallForScope(ctx, user, d.Project, d.Conversation, d.WaitingCallID); readErr == nil && found && latest != nil {
				attachWaiting(&out, []agentmodel.WaitingCall{*latest}, true)
			}
		}
		result = out
		return nil
	})
	if err != nil {
		return empty, err
	}
	return result, nil
}

func readWorkTx(ctx context.Context, tx *repository.Store, user string, p dto.CanvasProjectSnapshot, project, conversation string, now time.Time, includeResume bool) (dto.WorkSnapshot, error) {
	var out dto.WorkSnapshot
	out, err := tx.ReadWork(ctx, user, project, conversation)
	if err != nil {
		return out, err
	}
	cards, err := tx.WorkReceipts(ctx, user, project, conversation, out.Since)
	if err != nil {
		return out, err
	}
	service.ProjectWork(&out, cards, now)
	out.Facts = buildWorkFacts(p, cards)
	waiting, err := tx.ActiveWaitingCallsForScope(ctx, user, project, conversation, 20)
	if err != nil {
		return out, err
	}
	attachWaiting(&out, waiting, includeResume)
	checkpoint := buildCheckpoint(p, cards, out, waiting)
	if row, found, readErr := tx.GetProjectCheckpoint(ctx, user, project, conversation); readErr == nil && found && row != nil {
		checkpoint.Version = row.Version
	}
	out.Checkpoint = &checkpoint
	return out, nil
}
