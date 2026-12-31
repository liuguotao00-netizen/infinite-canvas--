package repository

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/platform/kernel"
	"time"
)

// RecoveryCards 精准选取四类待恢复卡片（不碰有活跃 WaitingCall 的过期 pending 审批，杜绝与 expireDueWaitingCalls 抢跑）：
//  1. attempt=ready 且 approval=approved（已批准崩溃重放）；
//  2. attempt IN (claimed, unconfirmed) 且超 15s（提交边界未知核对）；
//  3. attempt=running 且超 5s（异步媒体进行中，重启后快速续接 Waiter 或静默回写）；
//  4. attempt=waiting 且 approval=pending 已过期且无活跃 WaitingCall（仅收尾孤立过期审批）。
func (s *Store) RecoveryCards(ctx context.Context, now time.Time) ([]dto.ActionCard, error) {
	db := s.db.WithContext(ctx)
	var attempts []agentmodel.ExecutionAttempt
	approved := db.Model(&agentmodel.Approval{}).Select("intent_id").Where("state=?", "approved")
	activeWaits := db.Model(&agentmodel.WaitingCall{}).Select("form_id").Where("runtime=? AND status=?", "api", dto.WaitingCallStatusWaiting)
	orphanExpired := db.Model(&agentmodel.Approval{}).Select("intent_id").
		Where("state=? AND expires_at<=? AND id NOT IN (?)", "pending", now, activeWaits)
	if err := db.Where(
		"(state IN ? AND updated_at<?) OR (state=? AND updated_at<?) OR (state=? AND intent_id IN (?)) OR (state=? AND intent_id IN (?))",
		[]string{dto.AttemptStateClaimed, dto.AttemptStateUnconfirmed}, now.Add(-15*time.Second),
		dto.AttemptStateRunning, now.Add(-5*time.Second),
		dto.AttemptStateReady, approved,
		dto.AttemptStateWaiting, orphanExpired,
	).Order("updated_at ASC").Limit(40).Find(&attempts).Error; err != nil {
		return nil, err
	}
	if len(attempts) == 0 {
		return []dto.ActionCard{}, nil
	}
	claimed := make([]agentmodel.ExecutionAttempt, 0, len(attempts))
	intentIDs := make([]string, 0, len(attempts))
	seenIntent := make(map[string]struct{}, len(attempts))
	for _, attempt := range attempts {
		r := db.Model(&agentmodel.ExecutionAttempt{}).Where("id=? AND state=? AND updated_at=?", attempt.ID, attempt.State, attempt.UpdatedAt).Update("updated_at", now)
		if r.Error != nil {
			return nil, r.Error
		}
		if r.RowsAffected != 1 {
			continue
		}
		claimed = append(claimed, attempt)
		if _, dup := seenIntent[attempt.IntentID]; !dup {
			seenIntent[attempt.IntentID] = struct{}{}
			intentIDs = append(intentIDs, attempt.IntentID)
		}
	}
	if len(claimed) == 0 {
		return []dto.ActionCard{}, nil
	}
	// 批量按 intent_id 一次加载意图与审批，替代循环内逐条 2 次查询（消除 2N+1）。
	var intents []agentmodel.ActionIntent
	if err := db.Where("id IN ?", intentIDs).Find(&intents).Error; err != nil {
		return nil, err
	}
	var approvals []agentmodel.Approval
	if err := db.Where("intent_id IN ?", intentIDs).Find(&approvals).Error; err != nil {
		return nil, err
	}
	intentByID := make(map[string]dto.ActionIntent, len(intents))
	for _, intent := range intents {
		intentByID[intent.ID] = dto.ActionIntent(intent)
	}
	approvalByIntent := make(map[string]dto.Approval, len(approvals))
	for _, approval := range approvals {
		if _, exists := approvalByIntent[approval.IntentID]; !exists {
			approvalByIntent[approval.IntentID] = dto.Approval(approval)
		}
	}
	out := make([]dto.ActionCard, 0, len(claimed))
	for _, attempt := range claimed {
		intent, okIntent := intentByID[attempt.IntentID]
		approval, okApproval := approvalByIntent[attempt.IntentID]
		if !okIntent || !okApproval {
			return nil, gorm.ErrRecordNotFound
		}
		out = append(out, dto.ActionCard{Intent: intent, Approval: approval, Attempt: dto.ExecutionAttempt(attempt)})
	}
	return out, nil
}

// StageAction 与调用记录由调用方放入同一事务；同一逻辑键只能创建一次。
func (s *Store) StageAction(ctx context.Context, c *dto.ActionCard) error {
	return withOptionalTransaction(ctx, s.db, func(tx *gorm.DB) error {
		if err := ensureConversationNotDeletedTx(ctx, tx, c.Intent.UserID, c.Intent.ProjectID, c.Intent.ConversationID); err != nil {
			return err
		}
		db := tx.WithContext(ctx)
		for _, row := range []any{(*agentmodel.ActionIntent)(&c.Intent), (*agentmodel.Approval)(&c.Approval), (*agentmodel.ExecutionAttempt)(&c.Attempt)} {
			if err := db.Create(row).Error; err != nil {
				return err
			}
		}
		return nil
	})
}
func (s *Store) ActionCards(ctx context.Context, user, project, conversation, id string) ([]dto.ActionCard, error) {
	db := s.db.WithContext(ctx)
	q := db.Model(&agentmodel.ActionIntent{}).Where("user_id=? AND project_id=? AND conversation_id=?", user, project, conversation)
	if id != "" {
		q = q.Where("id IN (?)", db.Model(&agentmodel.Approval{}).Select("intent_id").Where("id=?", id))
	}
	var intents []agentmodel.ActionIntent
	if err := q.Order("created_at DESC").Limit(100).Find(&intents).Error; err != nil {
		return nil, err
	}
	return loadActionCardsForIntents(db, intents)
}

// loadActionCardsForIntents 按 intent ID 列表固定 2 次 IN 查询批量组装审批与尝试，消除循环 N+1。
func loadActionCardsForIntents(db *gorm.DB, intents []agentmodel.ActionIntent) ([]dto.ActionCard, error) {
	if len(intents) == 0 {
		return []dto.ActionCard{}, nil
	}
	ids := make([]string, 0, len(intents))
	for _, i := range intents {
		ids = append(ids, i.ID)
	}
	var approvals []agentmodel.Approval
	if err := db.Where("intent_id IN ?", ids).Find(&approvals).Error; err != nil {
		return nil, err
	}
	var attempts []agentmodel.ExecutionAttempt
	if err := db.Where("intent_id IN ?", ids).Find(&attempts).Error; err != nil {
		return nil, err
	}
	approvalByIntent := make(map[string]dto.Approval, len(approvals))
	for _, a := range approvals {
		if _, exists := approvalByIntent[a.IntentID]; !exists {
			approvalByIntent[a.IntentID] = dto.Approval(a)
		}
	}
	attemptByIntent := make(map[string]dto.ExecutionAttempt, len(attempts))
	for _, a := range attempts {
		if _, exists := attemptByIntent[a.IntentID]; !exists {
			attemptByIntent[a.IntentID] = dto.ExecutionAttempt(a)
		}
	}
	out := make([]dto.ActionCard, 0, len(intents))
	for _, i := range intents {
		approval, okApproval := approvalByIntent[i.ID]
		attempt, okAttempt := attemptByIntent[i.ID]
		if !okApproval || !okAttempt {
			// 与原逐条 First() 语义一致：缺少关联记录视为数据损坏，显式报错而非静默丢卡。
			return nil, gorm.ErrRecordNotFound
		}
		out = append(out, dto.ActionCard{Intent: dto.ActionIntent(i), Approval: approval, Attempt: attempt})
	}
	return out, nil
}

// DecideAction 只有一个决定能赢得 CAS；决定和可认领状态同事务提交（默认人工来源）。
func (s *Store) DecideAction(ctx context.Context, user string, d dto.ActionDecision, state string, now time.Time) error {
	return s.DecideActionWithSource(ctx, user, d, state, "manual", now)
}

// DecideActionWithSource 记录服务端确认的授权来源（manual/auto），客户端不能通过请求指定来源。
func (s *Store) DecideActionWithSource(ctx context.Context, user string, d dto.ActionDecision, state, source string, now time.Time) error {
	return s.decideActionWithSource(ctx, user, d, state, source, now, nil)
}

// DecideActionWithSourceChecked 在同一决策事务内先执行调用方复核（租约/等待指针/权限/预算版本），
// 再以 pending CAS 写入决定；任一复核失败不改变审批与尝试状态。
func (s *Store) DecideActionWithSourceChecked(ctx context.Context, user string, d dto.ActionDecision, state, source string, now time.Time, check func(tx *Store, intent *dto.ActionIntent, approval *dto.Approval) error) error {
	return s.decideActionWithSource(ctx, user, d, state, source, now, check)
}

func (s *Store) decideActionWithSource(ctx context.Context, user string, d dto.ActionDecision, state, source string, now time.Time, check func(tx *Store, intent *dto.ActionIntent, approval *dto.Approval) error) error {
	return s.Transaction(ctx, func(tx *Store) error {
		db := tx.db.WithContext(ctx)
		if check != nil {
			var intent agentmodel.ActionIntent
			findErr := db.Where("user_id=? AND project_id=? AND conversation_id=? AND version=? AND digest=?",
				user, d.ProjectID, d.ConversationID, d.Version, d.Digest).Take(&intent).Error
			if findErr != nil {
				return findErr
			}
			var approval agentmodel.Approval
			if err := db.Where("id=? AND intent_id=?", d.ApprovalID, intent.ID).Take(&approval).Error; err != nil {
				return err
			}
			if approval.State == "pending" {
				if err := check(tx, (*dto.ActionIntent)(&intent), (*dto.Approval)(&approval)); err != nil {
					return err
				}
			}
		}
		scope := db.Model(&agentmodel.ActionIntent{}).Select("id").Where("user_id=? AND project_id=? AND conversation_id=? AND version=? AND digest=?", user, d.ProjectID, d.ConversationID, d.Version, d.Digest)
		q := db.Model(&agentmodel.Approval{}).Where("id=? AND intent_id IN (?) AND state=?", d.ApprovalID, scope, "pending")
		if state == "expired" {
			q = q.Where("expires_at<=?", now)
		} else {
			q = q.Where("expires_at>?", now)
		}
		updates := map[string]any{"state": state, "decided_at": now, "actor": user, "reason": d.Reason, "decision_key": d.Key}
		if source != "" {
			updates["source"] = source
		}
		r := q.Updates(updates)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		next := "closed"
		if state == "approved" {
			next = "ready"
		}
		r = db.Model(&agentmodel.ExecutionAttempt{}).Where("intent_id IN (?) AND state=?", db.Model(&agentmodel.Approval{}).Select("intent_id").Where("id=?", d.ApprovalID), "waiting").Update("state", next)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return errors.New("尝试状态冲突")
		}
		return nil
	})
}

// ExpirePendingApprovalTx 在调用方事务内把到期仍未决定的审批 CAS 置 expired 并关闭等待尝试；
// 与 DecideActionWithSource 的 pending CAS 串行化，避免等待过期后又出现可执行授权。
func (s *Store) ExpirePendingApprovalTx(ctx context.Context, approvalID, intentID, reason string, now time.Time) (bool, error) {
	db := s.db.WithContext(ctx)
	r := db.Model(&agentmodel.Approval{}).Where("id=? AND intent_id=? AND state=? AND expires_at<=?", approvalID, intentID, "pending", now).
		Updates(map[string]any{"state": "expired", "decided_at": now, "actor": "system", "reason": reason})
	if r.Error != nil {
		return false, r.Error
	}
	if r.RowsAffected != 1 {
		return false, nil
	}
	if err := db.Model(&agentmodel.ExecutionAttempt{}).Where("intent_id=? AND state=?", intentID, "waiting").Update("state", "closed").Error; err != nil {
		return false, err
	}
	return true, nil
}

// InvalidatePendingApprovalTx 在调用方事务内把 pending 审批条件置 invalidated 并关闭未执行尝试。
func (s *Store) InvalidatePendingApprovalTx(ctx context.Context, approvalID, intentID, reason string, now time.Time) (bool, error) {
	db := s.db.WithContext(ctx)
	r := db.Model(&agentmodel.Approval{}).Where("id=? AND intent_id=? AND state=?", approvalID, intentID, "pending").
		Updates(map[string]any{"state": "invalidated", "decided_at": now, "reason": reason})
	if r.Error != nil {
		return false, r.Error
	}
	if r.RowsAffected != 1 {
		return false, nil
	}
	if err := db.Model(&agentmodel.ExecutionAttempt{}).Where("intent_id=? AND state IN ?", intentID, []string{"waiting", "ready"}).
		Updates(map[string]any{"state": "closed", "updated_at": now}).Error; err != nil {
		return false, err
	}
	return true, nil
}

// ExpireApprovedAction 关闭已批准但授权已过期的未执行尝试；不消费授权、不重放副作用。
func (s *Store) ExpireApprovedAction(ctx context.Context, approvalID, intentID string, now time.Time) error {
	return s.Transaction(ctx, func(tx *Store) error {
		db := tx.db.WithContext(ctx)
		r := db.Model(&agentmodel.Approval{}).Where("id=? AND intent_id=? AND state=? AND expires_at<=?", approvalID, intentID, "approved", now).
			Update("state", "expired")
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return db.Model(&agentmodel.ExecutionAttempt{}).Where("intent_id=? AND state=?", intentID, "ready").Update("state", "closed").Error
	})
}

// InvalidateApprovedAction 关闭已批准但尚未执行且授权已失效的尝试，不消费授权、不重放副作用。
func (s *Store) InvalidateApprovedAction(ctx context.Context, approvalID, intentID, reason string, now time.Time) error {
	return s.Transaction(ctx, func(tx *Store) error {
		db := tx.db.WithContext(ctx)
		r := db.Model(&agentmodel.Approval{}).Where("id=? AND intent_id=? AND state=?", approvalID, intentID, "approved").
			Updates(map[string]any{"state": "invalidated", "decided_at": now, "reason": reason})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		return db.Model(&agentmodel.ExecutionAttempt{}).Where("intent_id=? AND state=?", intentID, "ready").Updates(map[string]any{"state": "closed", "updated_at": now}).Error
	})
}

// SupersedeAction 用不可变参数版本替换待审批动作：旧批准失效但保留审计，新版本等待用户重新确认。
func (s *Store) SupersedeAction(ctx context.Context, old, next dto.ActionCard, reason string, now time.Time) error {
	return s.Transaction(ctx, func(tx *Store) error {
		db := tx.db.WithContext(ctx)
		r := db.Model(&agentmodel.Approval{}).Where("id=? AND state=? AND intent_id=?", old.Approval.ID, "pending", old.Intent.ID).
			Updates(map[string]any{"state": "invalidated", "decided_at": now, "reason": reason})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return gorm.ErrRecordNotFound
		}
		if err := db.Model(&agentmodel.ExecutionAttempt{}).Where("intent_id=? AND state IN ?", old.Intent.ID, []string{"waiting", "ready"}).Update("state", "closed").Error; err != nil {
			return err
		}
		if err := tx.StageAction(ctx, &next); err != nil {
			return err
		}
		waiting, found, err := tx.GetWaitingCallByApproval(ctx, old.Approval.ID)
		if err != nil {
			return err
		}
		if found && waiting != nil && waiting.Status == dto.WaitingCallStatusWaiting {
			if _, err := tx.MoveApprovalWaitingCall(ctx, waiting.ID, old.Approval.ID, old.Intent.Version, next.Approval.ID, next.Intent.Version, next.Intent.Tool, next.Intent.Command, next.Approval.ExpiresAt, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// ConsumePayment 在调用方已经打开的业务事务中消费明确授权；失败使预留和任务同时回滚。
// 事务内复核权限版本、账号作用域、预算版本与执行范围：
//   - auto 授权必须仍持有冻结时的有效 Run 租约；
//   - 停驻等待释放租约后的人工审批按持久等待指针/授权版本/尝试代次复核，不要求活跃 Run 租约；
//   - 外部授权核对当前预算版本、执行身份与有效期；预算/权限变化后旧授权不能消费。
func (s *Store) ConsumePayment(ctx context.Context, unit any, c dto.ActionCard) error {
	db, ok := unit.(*gorm.DB)
	if !ok || db == nil {
		return errors.New("未提供任务事务")
	}
	if _, ok := db.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return errors.New("授权消费需要事务")
	}
	db = db.WithContext(ctx)
	txStore := &Store{db: db}
	i := c.Intent
	now := time.Now().UTC()
	// 当前权限必须与冻结版本严格一致；不存在权限行仅表示默认 request_approval/version=0。
	var permission agentmodel.SessionPermission
	permErr := db.Where("user_id=? AND project_id=? AND conversation_id=?", i.UserID, i.ProjectID, i.ConversationID).Take(&permission).Error
	if errors.Is(permErr, gorm.ErrRecordNotFound) {
		permission = agentmodel.SessionPermission{UserID: i.UserID, ProjectID: i.ProjectID, ConversationID: i.ConversationID, Mode: "request_approval", Version: 0}
	} else if permErr != nil {
		return permErr
	}
	if permission.Mode == "read_only" || permission.Version != i.PermissionVersion {
		return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：会话权限已变化")
	}
	var approvalRow agentmodel.Approval
	if err := db.Where("id=? AND intent_id=?", c.Approval.ID, i.ID).Take(&approvalRow).Error; err != nil {
		return kernel.NewBusinessError(kernel.ReasonConflict, "授权记录不存在")
	}
	if approvalRow.State != "approved" || approvalRow.Source != "manual" && approvalRow.Source != "auto" || !now.Before(approvalRow.ExpiresAt) {
		return kernel.NewBusinessError(kernel.ReasonConflict, "授权已消费、取消或过期")
	}
	binding, hasBinding := dto.DecodeMediaAuthorizationBinding(i.Command)
	if i.Runtime == "api" {
		if err := txStore.LockRunForEvents(ctx, i.RunID); err != nil {
			return err
		}
		var run agentmodel.AgentRun
		if err := db.Where("id=? AND user_id=? AND project_id=? AND conversation_id=?", i.RunID, i.UserID, i.ProjectID, i.ConversationID).Take(&run).Error; err != nil {
			return kernel.NewBusinessError(kernel.ReasonConflict, "Run 不存在或归属不匹配")
		}
		if run.Status == dto.RunStatusCancelled || run.Status == dto.RunStatusFailed {
			return kernel.NewBusinessError(kernel.ReasonConflict, "Run 已结束")
		}
		if run.BudgetVersion > 0 && binding.BudgetVersion > 0 && run.BudgetVersion != binding.BudgetVersion {
			return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：轮次预算版本已变化")
		}
		if binding.TurnID != "" && run.AgentTurnID != "" && binding.TurnID != run.AgentTurnID {
			return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：轮次身份不匹配")
		}
		if run.BudgetExpiresAt != nil && !now.Before(*run.BudgetExpiresAt) {
			return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：轮次预算已过期")
		}
		switch approvalRow.Source {
		case "auto":
			if binding.LeaseOwner == "" || binding.LeaseEpoch <= 0 || run.LeaseOwner != binding.LeaseOwner || run.LeaseEpoch != binding.LeaseEpoch ||
				run.LeaseExpiresAt == nil || !now.Before(*run.LeaseExpiresAt) || !isActiveRunStatus(run.Status) {
				return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：Run 租约已丢失或过期")
			}
		case "manual":
			waiting, found, waitErr := txStore.GetWaitingCallByApproval(ctx, approvalRow.ID)
			if waitErr != nil {
				return waitErr
			}
			var pointerOK bool
			if found && waiting != nil {
				var ptrErr error
				pointerOK, ptrErr = txStore.WaitingCallMatchesRunPointer(ctx, run.ID, run.WaitingCallID, waiting.ID)
				if ptrErr != nil {
					return ptrErr
				}
			}
			if !found || waiting == nil || waiting.RunID != run.ID || waiting.FormID != approvalRow.ID || waiting.FormVersion != i.Version ||
				waiting.UserID != i.UserID || waiting.ProjectID != i.ProjectID || waiting.ConversationID != i.ConversationID ||
				!pointerOK || !now.Before(waiting.ExpiresAt) ||
				(waiting.Status != dto.WaitingCallStatusWaiting && waiting.Status != dto.WaitingCallStatusReady && waiting.Status != dto.WaitingCallStatusResuming) {
				return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：等待指针或授权版本不匹配")
			}
			parked := run.Status == dto.RunStatusWaitingApproval || run.Status == dto.RunStatusWaitingInput || run.Status == dto.RunStatusWaitingMedia
			activeLeaseValid := run.LeaseOwner != "" && run.LeaseEpoch > 0 &&
				run.LeaseExpiresAt != nil && now.Before(*run.LeaseExpiresAt)
			// 重报价新卡（binding.LeaseOwner == ""）在有效等待指针且 Run 非终态下允许消费，对齐 decision_guard.go（P1-3）。
			if hasBinding && binding.LeaseOwner != "" {
				activeLeaseValid = activeLeaseValid && binding.LeaseEpoch > 0 &&
					run.LeaseOwner == binding.LeaseOwner && run.LeaseEpoch == binding.LeaseEpoch
			}
			if !parked && !activeLeaseValid {
				return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：Run 租约已丢失或过期")
			}
		}
	} else if hasBinding && binding.BudgetScopeKey != "" {
		budget, found, budgetErr := txStore.GetTurnBudgetForUpdate(ctx, binding.BudgetScopeKey)
		if budgetErr != nil {
			return budgetErr
		}
		convMatched := budget.ConversationID == i.ConversationID ||
			(i.PermissionVersion == 0 && budget.ConversationID == dto.ExternalDirectBudgetConversationID)
		if !found || budget == nil || budget.UserID != i.UserID || budget.ProjectID != i.ProjectID || !convMatched ||
			budget.Runtime != dto.TurnBudgetRuntimeExternal {
			return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：轮次预算不存在")
		}
		if budget.Version != binding.BudgetVersion || budget.PermissionVersion != i.PermissionVersion {
			return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：预算或权限已变化")
		}
		if budget.ExecutionID != binding.ExecutionID || budget.RunID != binding.RunID || binding.RunID != i.RunID {
			return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：执行范围已变化")
		}
		if binding.TurnID != "" && binding.TurnID != budget.AgentTurnID {
			return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：轮次身份不匹配")
		}
		if !now.Before(budget.ExpiresAt) {
			return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：轮次预算已过期")
		}
		if binding.MaxCreditsMicrocredits != budget.MaxCreditsMicrocredits ||
			binding.MaxGenerationTasks != budget.MaxGenerationTasks || binding.MaxVideoSeconds != budget.MaxVideoSeconds {
			return kernel.NewBusinessError(kernel.ReasonConflict, "授权已失效：冻结预算上限与当前预算不一致")
		}
	}
	valid := db.Model(&agentmodel.ActionIntent{}).Select("id").Where("id=? AND user_id=? AND project_id=? AND action_key=? AND digest=? AND version=? AND stage=?", i.ID, i.UserID, i.ProjectID, i.ActionKey, i.Digest, i.Version, "media")
	approved := db.Model(&agentmodel.Approval{}).Select("intent_id").Where("id=? AND actor=? AND state=? AND source IN ? AND expires_at>? AND intent_id IN (?)", c.Approval.ID, i.UserID, "approved", []string{"manual", "auto"}, now, valid)
	q := db.Model(&agentmodel.ExecutionAttempt{}).Where("id=? AND intent_id IN (?) AND state=?", i.ActionKey, approved, "ready")
	if i.Runtime == "api" {
		active := db.Model(&agentmodel.AgentRun{}).Select("id").Where("id=? AND user_id=? AND project_id=? AND conversation_id=? AND status NOT IN ?", i.RunID, i.UserID, i.ProjectID, i.ConversationID, []string{"cancelled", "failed"})
		q = q.Where("EXISTS (?)", active)
	}
	// 权限收紧或版本变化后不得消费旧批准：存在权限行时必须仍非只读且版本与冻结意图一致；
	// 无权限行仅允许冻结版本为 0（默认 request_approval），避免删除权限行复活旧授权。
	q = q.Where("(EXISTS (?) OR (? = 0 AND NOT EXISTS (?)))",
		db.Model(&agentmodel.SessionPermission{}).Select("1").Where("user_id=? AND project_id=? AND conversation_id=? AND mode<>? AND version=?", i.UserID, i.ProjectID, i.ConversationID, "read_only", i.PermissionVersion),
		i.PermissionVersion,
		db.Model(&agentmodel.SessionPermission{}).Select("1").Where("user_id=? AND project_id=? AND conversation_id=?", i.UserID, i.ProjectID, i.ConversationID))
	r := q.Update("state", "claimed")
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return kernel.NewBusinessError(kernel.ReasonConflict, "授权已消费、取消或过期")
	}
	return nil
}

func isActiveRunStatus(status string) bool {
	return status == dto.RunStatusQueued || status == dto.RunStatusRunning
}

func (s *Store) MarkObserved(ctx context.Context, id, state, raw string) error {
	r := s.db.WithContext(ctx).Model(&agentmodel.ExecutionAttempt{}).Where("id=? AND state IN ?", id, []string{dto.AttemptStateClaimed, dto.AttemptStateRunning, dto.AttemptStateUnconfirmed}).Updates(map[string]any{"state": state, "receipt": raw, "updated_at": time.Now().UTC()})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
func (s *Store) ClaimAction(ctx context.Context, c dto.ActionCard, now time.Time) (bool, error) {
	db := s.db.WithContext(ctx)
	approved := db.Model(&agentmodel.Approval{}).Select("intent_id").Where("id=? AND state=? AND expires_at>?", c.Approval.ID, "approved", now)
	r := db.Model(&agentmodel.ExecutionAttempt{}).Where("id=? AND intent_id IN (?) AND state=?", c.Attempt.ID, approved, "ready").Update("state", "claimed")
	return r.RowsAffected == 1, r.Error
}

func (s *Store) FinishAction(ctx context.Context, id, state, receipt string) error {
	r := s.db.WithContext(ctx).Model(&agentmodel.ExecutionAttempt{}).Where("id=? AND state IN ?", id, []string{dto.AttemptStateClaimed, dto.AttemptStateRunning, dto.AttemptStateUnconfirmed}).Updates(map[string]any{"state": state, "receipt": receipt, "updated_at": time.Now().UTC()})
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// ClaimActionFollowup 为已批准但尚未执行/未终结的授权发放持久续跑租约，同一阶段只允许一个续跑者。
func (s *Store) ClaimActionFollowup(ctx context.Context, intentID, owner string, now time.Time, ttl time.Duration) (int64, bool, error) {
	var epoch int64
	var claimed bool
	err := s.Transaction(ctx, func(tx *Store) error {
		db := tx.db.WithContext(ctx)
		approved := db.Model(&agentmodel.Approval{}).Select("intent_id").Where("intent_id=? AND state=?", intentID, "approved")
		activeAttempt := db.Model(&agentmodel.ExecutionAttempt{}).Select("intent_id").Where("intent_id=? AND state IN ?", intentID, []string{dto.AttemptStateReady, dto.AttemptStateClaimed, dto.AttemptStateRunning, dto.AttemptStateUnconfirmed})
		var current agentmodel.ActionIntent
		if err := db.Where("id=? AND id IN (?) AND id IN (?)", intentID, approved, activeAttempt).Take(&current).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		nextEpoch := current.FollowupEpoch + 1
		res := db.Model(&agentmodel.ActionIntent{}).
			Where("id=? AND followup_epoch=? AND (followup_owner='' OR followup_expires_at IS NULL OR followup_expires_at<=?)", intentID, current.FollowupEpoch, now).
			Updates(map[string]any{"followup_owner": owner, "followup_epoch": nextEpoch, "followup_expires_at": now.Add(ttl)})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 1 {
			epoch = nextEpoch
			claimed = true
		}
		return nil
	})
	return epoch, claimed, err
}

func (s *Store) ReleaseActionFollowup(ctx context.Context, intentID string, epoch int64, now time.Time) error {
	return s.db.WithContext(ctx).Model(&agentmodel.ActionIntent{}).
		Where("id=? AND followup_epoch=?", intentID, epoch).
		Updates(map[string]any{"followup_owner": "", "followup_expires_at": now}).Error
}

// SupersedeApprovalByNode 以 pending CAS 将匹配的媒体审批关闭为 superseded_by_node，并关闭未执行尝试。
func (s *Store) SupersedeApprovalByNode(ctx context.Context, approvalID, intentID, reason string, now time.Time) (bool, error) {
	var changed bool
	err := s.Transaction(ctx, func(tx *Store) error {
		ok, err := tx.SupersedeApprovalByNodeInTx(ctx, approvalID, intentID, []string{"pending"}, reason, now)
		changed = ok
		return err
	})
	return changed, err
}

// SupersedeApprovalByNodeInTx 在调用方事务内以指定前置状态 CAS 关闭审批并关闭尚未执行的尝试。
func (s *Store) SupersedeApprovalByNodeInTx(ctx context.Context, approvalID, intentID string, fromStates []string, reason string, now time.Time) (bool, error) {
	if len(fromStates) == 0 {
		return false, nil
	}
	db := s.db.WithContext(ctx)
	r := db.Model(&agentmodel.Approval{}).Where("id=? AND intent_id=? AND state IN ?", approvalID, intentID, fromStates).
		Updates(map[string]any{"state": "superseded_by_node", "decided_at": now, "reason": reason})
	if r.Error != nil {
		return false, r.Error
	}
	if r.RowsAffected != 1 {
		return false, nil
	}
	if err := db.Model(&agentmodel.ExecutionAttempt{}).Where("intent_id=? AND state IN ?", intentID, []string{"waiting", "ready"}).Updates(map[string]any{"state": "closed", "updated_at": now}).Error; err != nil {
		return false, err
	}
	return true, nil
}

// MediaApprovalCardsForScope 返回账号+画布下处于指定审批状态的媒体动作卡，供手动提交同节点时核对占用。
func (s *Store) MediaApprovalCardsForScope(ctx context.Context, userID, projectID string, approvalStates []string) ([]dto.ActionCard, error) {
	if len(approvalStates) == 0 {
		return nil, nil
	}
	db := s.db.WithContext(ctx)
	approvedIntents := db.Model(&agentmodel.Approval{}).Select("intent_id").Where("state IN ?", approvalStates)
	var intents []agentmodel.ActionIntent
	if err := db.Where("user_id=? AND project_id=? AND stage=?", userID, projectID, "media").
		Where("id IN (?)", approvedIntents).Order("created_at ASC").Limit(100).Find(&intents).Error; err != nil {
		return nil, err
	}
	return loadActionCardsForIntents(db, intents)
}
