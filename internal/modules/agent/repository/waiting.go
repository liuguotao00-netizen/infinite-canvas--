package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

// CreateWaitingCall 持久化等待调用；唯一约束阻止同 run+call（按执行范围隔离）或同表单的重复登记。
func (s *Store) CreateWaitingCall(ctx context.Context, w *agentmodel.WaitingCall) error {
	if w != nil {
		switch strings.TrimSpace(w.Kind) {
		case dto.WaitingCallKindForm, dto.WaitingCallKindApproval, dto.WaitingCallKindMedia, dto.WaitingCallKindMediaBatch:
		case "":
			if strings.HasPrefix(strings.TrimSpace(w.FormID), "apv-") {
				w.Kind = dto.WaitingCallKindApproval
			} else {
				w.Kind = dto.WaitingCallKindForm
			}
		default:
			return errors.New("无效的 waiting_call kind")
		}
	}
	return s.Transaction(ctx, func(tx *Store) error {
		if err := ensureConversationNotDeletedTx(ctx, tx.db, w.UserID, w.ProjectID, w.ConversationID); err != nil {
			return err
		}
		return tx.db.WithContext(ctx).Create(w).Error
	})
}

func (s *Store) GetWaitingCallByForm(ctx context.Context, user, project, conversation, formID string) (*agentmodel.WaitingCall, bool, error) {
	var w agentmodel.WaitingCall
	err := s.db.WithContext(ctx).Where("user_id=? AND project_id=? AND conversation_id=? AND form_id=?", user, project, conversation, formID).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &w, true, nil
}

func (s *Store) GetWaitingCallByRunCall(ctx context.Context, runID, callID string) (*agentmodel.WaitingCall, bool, error) {
	var w agentmodel.WaitingCall
	err := s.db.WithContext(ctx).Where("run_id=? AND call_id=?", runID, callID).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &w, true, nil
}

func (s *Store) GetWaitingCallByID(ctx context.Context, id string) (*agentmodel.WaitingCall, bool, error) {
	var w agentmodel.WaitingCall
	err := s.db.WithContext(ctx).Where("id=?", id).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &w, true, nil
}

// WaitingCallMatchesRunPointer 校验指定等待调用是否与 Run 的当前等待指针一致：
//   - 直接命中 runWaitingCallID == targetWaitingCallID 时立即放行；
//   - 多等待屏障下允许同 Run 并存多个活跃 waiting_calls（例如 W1 媒体等待占据队首、W2 审批卡并列等待）：
//     仅当 runWaitingCallID 指向同 Run 另一条真实存在且尚未终结的兄弟等待调用时才放行，
//     若指针指向不存在、跨 Run 或已终结的孤儿 ID 则严格拒绝。
func (s *Store) WaitingCallMatchesRunPointer(ctx context.Context, runID, runWaitingCallID, targetWaitingCallID string) (bool, error) {
	runID = strings.TrimSpace(runID)
	runWaitingCallID = strings.TrimSpace(runWaitingCallID)
	targetWaitingCallID = strings.TrimSpace(targetWaitingCallID)
	if runID == "" || targetWaitingCallID == "" {
		return false, nil
	}
	if runWaitingCallID == targetWaitingCallID {
		return true, nil
	}
	if runWaitingCallID == "" {
		return false, nil
	}
	head, ok, err := s.GetWaitingCallByID(ctx, runWaitingCallID)
	if err != nil {
		return false, err
	}
	if !ok || head == nil || head.RunID != runID {
		return false, nil
	}
	return head.Status == dto.WaitingCallStatusWaiting ||
		head.Status == dto.WaitingCallStatusReady ||
		head.Status == dto.WaitingCallStatusResuming, nil
}

// GetWaitingCallsByIDs 批量按 ID 查询等待调用（上限 500 条），消除循环逐条 GetWaitingCallByID。
func (s *Store) GetWaitingCallsByIDs(ctx context.Context, ids []string) (map[string]*agentmodel.WaitingCall, error) {
	cleaned := make([]string, 0, len(ids))
	seen := make(map[string]struct{}, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return map[string]*agentmodel.WaitingCall{}, nil
	}
	var rows []agentmodel.WaitingCall
	if err := s.db.WithContext(ctx).Where("id IN ?", cleaned).Limit(500).Find(&rows).Error; err != nil {
		return nil, err
	}
	result := make(map[string]*agentmodel.WaitingCall, len(rows))
	for i := range rows {
		row := rows[i]
		result[row.ID] = &row
	}
	return result, nil
}

func (s *Store) GetWaitingCallByApproval(ctx context.Context, approvalID string) (*agentmodel.WaitingCall, bool, error) {
	var w agentmodel.WaitingCall
	err := s.db.WithContext(ctx).Where("form_id=?", approvalID).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &w, true, nil
}

// GetActiveWaitingCallByBatch 按 batch_id 查询当前活跃（waiting/ready/resuming）的最新等待行，
// 确保 media_batch_control(continue/retry) 新建等待行后能准确唤醒而非命中旧的 batch.CallID。
func (s *Store) GetActiveWaitingCallByBatch(ctx context.Context, batchID string) (*agentmodel.WaitingCall, bool, error) {
	batchID = strings.TrimSpace(batchID)
	if batchID == "" {
		return nil, false, nil
	}
	var w agentmodel.WaitingCall
	err := s.db.WithContext(ctx).
		Where("batch_id=? AND status IN ?", batchID, []string{
			dto.WaitingCallStatusWaiting, dto.WaitingCallStatusReady, dto.WaitingCallStatusResuming,
		}).
		Order("created_at DESC, id DESC").
		First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &w, true, nil
}

func (s *Store) ListWaitingCallsForRun(ctx context.Context, runID string) ([]agentmodel.WaitingCall, error) {
	var rows []agentmodel.WaitingCall
	err := s.db.WithContext(ctx).Where("run_id=?", runID).Order("created_at ASC, id ASC").Limit(200).Find(&rows).Error
	return rows, err
}

// ListActiveWaitingCallsForRun 按 (created_at ASC, id ASC) 返回指定 Run 当前仍处于 status="waiting" 的活跃等待列表，
// 供同 Run 多媒体等待屏障（Multi-Wait Barrier）判定是否全部脱离等待态及选举下一个队首活跃等待指针。
func (s *Store) ListActiveWaitingCallsForRun(ctx context.Context, runID string) ([]agentmodel.WaitingCall, error) {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return nil, nil
	}
	var rows []agentmodel.WaitingCall
	err := s.db.WithContext(ctx).
		Where("run_id=? AND status=?", runID, dto.WaitingCallStatusWaiting).
		Order("created_at ASC, id ASC").
		Limit(200).
		Find(&rows).Error
	return rows, err
}

// ListUnconsumedReadyWaitingCallsForRun 按 (created_at ASC, id ASC) 返回指定 Run 下已脱离 waiting 但尚未完成消费（consumed_at IS NULL）的等待回执列表。
func (s *Store) ListUnconsumedReadyWaitingCallsForRun(ctx context.Context, runID string) ([]agentmodel.WaitingCall, error) {
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return nil, nil
	}
	var rows []agentmodel.WaitingCall
	err := s.db.WithContext(ctx).
		Where("run_id=? AND status IN ? AND consumed_at IS NULL", runID, []string{
			dto.WaitingCallStatusReady,
			dto.WaitingCallStatusResuming,
		}).
		Order("created_at ASC, id ASC").
		Limit(200).
		Find(&rows).Error
	return rows, err
}

// ListResumingWaitingCallsForEpoch 按 (created_at ASC, id ASC) 返回指定 Run 在给定 resume_epoch 下已领取的恢复批次。
func (s *Store) ListResumingWaitingCallsForEpoch(ctx context.Context, runID string, epoch int64) ([]agentmodel.WaitingCall, error) {
	runID = strings.TrimSpace(runID)
	if runID == "" || epoch <= 0 {
		return nil, nil
	}
	var rows []agentmodel.WaitingCall
	err := s.db.WithContext(ctx).
		Where("run_id=? AND status=? AND resume_epoch=?", runID, dto.WaitingCallStatusResuming, epoch).
		Order("created_at ASC, id ASC").
		Limit(200).
		Find(&rows).Error
	return rows, err
}

// MoveApprovalWaitingCall 用旧阶段（id + formId + formVersion + waiting）CAS 推进到下一阶段审批；
// 换报价/草稿转付款复用原等待 ID，旧决定、迟到过期扫描或旧表单都只能无操作返回。
func (s *Store) MoveApprovalWaitingCall(ctx context.Context, id, oldFormID string, oldFormVersion int64, nextFormID string, nextFormVersion int64, toolName, argumentsJSON string, expiresAt, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND form_id=? AND form_version=? AND status=?", id, oldFormID, oldFormVersion, dto.WaitingCallStatusWaiting).
		Updates(map[string]any{
			"kind": dto.WaitingCallKindApproval, "task_id": "", "batch_id": "",
			"form_id": nextFormID, "form_version": nextFormVersion, "tool_name": toolName,
			"arguments_json": argumentsJSON, "expires_at": expiresAt, "updated_at": now,
			"resume_json": "", "resume_epoch": 0, "injected_at": nil, "injected_session_revision": 0, "consumed_at": nil, "close_reason": "",
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// PromoteApprovalWaitingToMediaTx 在审批批准并提交异步媒体（或批量媒体）后，原位将 waiting_call 晋升为 media/media_batch 阻塞态。
func (s *Store) PromoteApprovalWaitingToMediaTx(ctx context.Context, id, formID string, formVersion int64, kind, taskID, batchID string, expiresAt, now time.Time) (bool, error) {
	if kind != dto.WaitingCallKindMedia && kind != dto.WaitingCallKindMediaBatch {
		return false, errors.New("仅允许晋升为 media 或 media_batch 等待类型")
	}
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND form_id=? AND form_version=? AND status=? AND kind=?", id, formID, formVersion, dto.WaitingCallStatusWaiting, dto.WaitingCallKindApproval).
		Updates(map[string]any{
			"kind":       kind,
			"task_id":    strings.TrimSpace(taskID),
			"batch_id":   strings.TrimSpace(batchID),
			"expires_at": expiresAt,
			"updated_at": now,
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (s *Store) WaitingCallsForScope(ctx context.Context, user, project, conversation string, limit int) ([]agentmodel.WaitingCall, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var rows []agentmodel.WaitingCall
	err := s.db.WithContext(ctx).Where("user_id=? AND project_id=? AND conversation_id=?", user, project, conversation).Order("created_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// ActiveWaitingCallsForScope 只返回当前可参与交互的等待调用，历史 resumed/cancelled/expired 仅作回执，不再驱动 UI。
func (s *Store) ActiveWaitingCallsForScope(ctx context.Context, user, project, conversation string, limit int) ([]agentmodel.WaitingCall, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	var rows []agentmodel.WaitingCall
	err := s.db.WithContext(ctx).
		Where("user_id=? AND project_id=? AND conversation_id=? AND status IN ?", user, project, conversation,
			[]string{dto.WaitingCallStatusWaiting, dto.WaitingCallStatusReady, dto.WaitingCallStatusResuming}).
		Order("updated_at DESC, created_at DESC, id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

func (s *Store) GetWaitingCallForScope(ctx context.Context, user, project, conversation, id string) (*agentmodel.WaitingCall, bool, error) {
	var w agentmodel.WaitingCall
	err := s.db.WithContext(ctx).Where("id=? AND user_id=? AND project_id=? AND conversation_id=?", id, user, project, conversation).First(&w).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &w, true, nil
}

// MarkWaitingCallReady 按阶段（id + formId + formVersion + waiting）一次性消费为 ready；重复答案幂等重放不重复写。
func (s *Store) MarkWaitingCallReady(ctx context.Context, id, formID string, formVersion int64, resumeJSON string, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND form_id=? AND form_version=? AND status=?", id, formID, formVersion, dto.WaitingCallStatusWaiting).
		Updates(map[string]any{"status": dto.WaitingCallStatusReady, "resume_json": resumeJSON, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// ClaimWaitingCallResume 以 epoch 领取当前阶段的恢复权；旧 epoch 不能重复领取，已 resumed 不可再领取。
func (s *Store) ClaimWaitingCallResume(ctx context.Context, id, formID string, formVersion int64, epoch int64, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND form_id=? AND form_version=? AND (status=? OR (status=? AND resume_epoch < ?))",
			id, formID, formVersion, dto.WaitingCallStatusReady, dto.WaitingCallStatusResuming, epoch).
		Updates(map[string]any{"status": dto.WaitingCallStatusResuming, "resume_epoch": epoch, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// ClaimWaitingCallForCodex 以 CAS 发放 Codex 恢复租约；旧 resuming 超过 staleBefore 视为失租可重领。
func (s *Store) ClaimWaitingCallForCodex(ctx context.Context, id string, now, staleBefore time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND (status=? OR (status=? AND updated_at<=?))", id, dto.WaitingCallStatusReady, dto.WaitingCallStatusResuming, staleBefore).
		Updates(map[string]any{"status": dto.WaitingCallStatusResuming, "resume_epoch": gorm.Expr("resume_epoch + 1"), "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// MarkWaitingCallInjected 记录有效会话快照已包含恢复阶段标识；只证明已注入，不代表模型已消费。
func (s *Store) MarkWaitingCallInjected(ctx context.Context, id, formID string, formVersion int64, epoch int64, sessionRevision int64, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND form_id=? AND form_version=? AND status=? AND resume_epoch=?", id, formID, formVersion, dto.WaitingCallStatusResuming, epoch).
		Updates(map[string]any{
			"injected_at":               gorm.Expr("COALESCE(injected_at, ?)", now),
			"injected_session_revision": gorm.Expr("CASE WHEN injected_session_revision = 0 THEN ? ELSE injected_session_revision END", sessionRevision),
			"updated_at":                now,
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// MarkWaitingCallConsumed 以对应后续模型步的持久记录确认恢复载荷已消费。
func (s *Store) MarkWaitingCallConsumed(ctx context.Context, id, formID string, formVersion int64, epoch int64, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND form_id=? AND form_version=? AND status=? AND resume_epoch=? AND injected_at IS NOT NULL", id, formID, formVersion, dto.WaitingCallStatusResuming, epoch).
		Updates(map[string]any{"consumed_at": gorm.Expr("COALESCE(consumed_at, ?)", now), "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// UpdateWaitingCallResume 在等待尚未被领取时用真实业务回执更新恢复载荷（不改变状态）。
func (s *Store) UpdateWaitingCallResume(ctx context.Context, id, formID string, formVersion int64, resumeJSON string, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND form_id=? AND form_version=? AND status=?", id, formID, formVersion, dto.WaitingCallStatusReady).
		Updates(map[string]any{"resume_json": resumeJSON, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (s *Store) CompleteWaitingCallResume(ctx context.Context, id, formID string, formVersion int64, epoch int64, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND form_id=? AND form_version=? AND status=? AND resume_epoch=?", id, formID, formVersion, dto.WaitingCallStatusResuming, epoch).
		Updates(map[string]any{"status": dto.WaitingCallStatusResumed, "resolved_at": now, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (s *Store) ReleaseWaitingCallResume(ctx context.Context, id, formID string, formVersion int64, epoch int64, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND form_id=? AND form_version=? AND status=? AND resume_epoch=?", id, formID, formVersion, dto.WaitingCallStatusResuming, epoch).
		Updates(map[string]any{"status": dto.WaitingCallStatusReady, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

// ExpireWaitingCall 按阶段关闭已到期未答表单；必须同时满足当前时间已到期，旧阶段、未到期或重复过期幂等返回 false。
func (s *Store) ExpireWaitingCall(ctx context.Context, id, formID string, formVersion int64, reason string, dueBefore time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND form_id=? AND form_version=? AND status=? AND expires_at<=?", id, formID, formVersion, dto.WaitingCallStatusWaiting, dueBefore).
		Updates(map[string]any{"status": dto.WaitingCallStatusExpired, "close_reason": reason, "updated_at": dueBefore})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (s *Store) CancelWaitingCall(ctx context.Context, id string, status, reason string, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("id=? AND status IN ?", id, []string{dto.WaitingCallStatusWaiting, dto.WaitingCallStatusReady, dto.WaitingCallStatusResuming}).
		Updates(map[string]any{"status": status, "close_reason": reason, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (s *Store) CancelWaitingCallsForRun(ctx context.Context, runID, status, reason string, now time.Time) (int64, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.WaitingCall{}).
		Where("run_id=? AND status IN ?", runID, []string{dto.WaitingCallStatusWaiting, dto.WaitingCallStatusReady, dto.WaitingCallStatusResuming}).
		Updates(map[string]any{"status": status, "close_reason": reason, "updated_at": now})
	return res.RowsAffected, res.Error
}

// WaitingScanLimit 是等待扫描单页大小；调用方按游标分页，过期与活跃候选分开扫描。
const WaitingScanLimit = 100

// ExpiredWaitingCalls 按同一到期边界分页返回已过期未答表单候选，按 (expires_at, id) 升序游标推进。
// 与 PendingWaitingCalls 的 expires_at>now 严格互斥，避免同一行被两类扫描同时抢占或永久遗漏。
func (s *Store) ExpiredWaitingCalls(ctx context.Context, now, afterExpiresAt time.Time, afterID string, limit int) ([]agentmodel.WaitingCall, error) {
	if limit <= 0 || limit > 200 {
		limit = WaitingScanLimit
	}
	var rows []agentmodel.WaitingCall
	query := s.db.WithContext(ctx).Where("status=? AND expires_at<=?", dto.WaitingCallStatusWaiting, now)
	if !afterExpiresAt.IsZero() || afterID != "" {
		query = query.Where("(expires_at > ? OR (expires_at = ? AND id > ?))", afterExpiresAt, afterExpiresAt, afterID)
	}
	err := query.Order("expires_at ASC, id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

// PendingWaitingCalls 按恢复扫描窗口分页返回活跃候选：API ready/resuming 与未到期 waiting；
// 已过期 waiting 只由 ExpiredWaitingCalls 处理，不占恢复窗口，外部 ready/resuming 由 Codex claim 负责。
func (s *Store) PendingWaitingCalls(ctx context.Context, now, afterUpdatedAt time.Time, afterID string, limit int) ([]agentmodel.WaitingCall, error) {
	if limit <= 0 || limit > 200 {
		limit = WaitingScanLimit
	}
	var rows []agentmodel.WaitingCall
	query := s.db.WithContext(ctx).
		Where("((runtime=? AND status IN ?) OR (status=? AND expires_at>?))",
			"api", []string{dto.WaitingCallStatusReady, dto.WaitingCallStatusResuming}, dto.WaitingCallStatusWaiting, now)
	if !afterUpdatedAt.IsZero() || afterID != "" {
		query = query.Where("(updated_at > ? OR (updated_at = ? AND id > ?))", afterUpdatedAt, afterUpdatedAt, afterID)
	}
	err := query.Order("updated_at ASC, id ASC").Limit(limit).Find(&rows).Error
	return rows, err
}

// SaveProjectCheckpoint 以 UPSERT 递增版本；payload/hash 由调用方确定性生成。
func (s *Store) SaveProjectCheckpoint(ctx context.Context, user, project, conversation, payload, hash string, now time.Time) error {
	row := agentmodel.ProjectCheckpoint{UserID: user, ProjectID: project, ConversationID: conversation, Version: 1, Hash: hash, PayloadJSON: payload, UpdatedAt: now}
	return s.Transaction(ctx, func(tx *Store) error {
		if err := ensureConversationNotDeletedTx(ctx, tx.db, user, project, conversation); err != nil {
			return err
		}
		return tx.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "user_id"}, {Name: "project_id"}, {Name: "conversation_id"}},
			DoUpdates: clause.Assignments(map[string]any{
				"version": gorm.Expr("agent_project_checkpoints.version + 1"), "hash": hash, "payload_json": payload, "updated_at": now,
			}),
		}).Create(&row).Error
	})
}

func (s *Store) GetProjectCheckpoint(ctx context.Context, user, project, conversation string) (*agentmodel.ProjectCheckpoint, bool, error) {
	var row agentmodel.ProjectCheckpoint
	err := s.db.WithContext(ctx).Where("user_id=? AND project_id=? AND conversation_id=?", user, project, conversation).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &row, true, nil
}
