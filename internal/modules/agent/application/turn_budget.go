package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	service "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/agentbudget"
)

// resolveMediaTurn 解析可信轮次额度、预算版本与执行范围：
//   - API Run 只读持久化 Run 的正数积分上限、可选任务数/秒数上限（0 表示不限制）、有效期与绑定权限版本；
//     Bridge 调用路径必须透传不可变 fence 并校验租约 owner/epoch/有效期，严禁从 DB 重读 run.LeaseOwner/LeaseEpoch；
//   - 外部提案读取/签发按会话作用域唯一的 TurnBudget：
//     积分上限必填且 > 0，唯一来源是服务端确认的 SessionPermission.MaxCreditsMicrocredits（外部只能收紧，0 不覆盖正上限）；
//     任务数与视频秒数 0 统一表示不限制（与 API Run 完全一致），正数表示硬上限且已收紧后不可回升；
//   - 换 execution/run ID、权限变化、预算变化或过期均要求重新确认（不再自动执行）；
//   - 用量读取失败不放行自动付费（UsageVerified=false），但正数硬上限仍保留用于人工审批约束。
func (s *Service) resolveMediaTurn(ctx context.Context, parent dto.ActionIntent, proposal mediaProposal, permission dto.SessionPermission, fence *dto.RunLeaseFence) (mediaTurn, error) {
	now := time.Now().UTC()
	if parent.Runtime == "api" {
		if fence != nil && (!fence.Valid() || fence.RunID != parent.RunID) {
			return mediaTurn{}, ErrStaleLease
		}
		run, found, err := s.store.GetRun(ctx, parent.RunID)
		if err != nil {
			return mediaTurn{}, err
		}
		if !found || run == nil || run.UserID != parent.UserID || run.ProjectID != parent.ProjectID || run.ConversationID != parent.ConversationID {
			return mediaTurn{}, kernel.BadRequest("执行轮次不存在或归属不匹配")
		}
		if run.Status == dto.RunStatusCancelled || run.Status == dto.RunStatusFailed {
			return mediaTurn{}, kernel.BadRequest("执行轮次已结束")
		}
		var leaseOwner string
		var leaseEpoch int64
		if fence != nil {
			if run.LeaseOwner != fence.LeaseOwner || run.LeaseEpoch != fence.LeaseEpoch {
				return mediaTurn{}, ErrStaleLease
			}
			if run.LeaseExpiresAt != nil && !run.LeaseExpiresAt.After(now) {
				return mediaTurn{}, ErrStaleLease
			}
			leaseOwner = fence.LeaseOwner
			leaseEpoch = fence.LeaseEpoch
		}
		expiresAt := time.Time{}
		if run.BudgetExpiresAt != nil {
			expiresAt = *run.BudgetExpiresAt
		}
		if !expiresAt.IsZero() && !now.Before(expiresAt) {
			return mediaTurn{}, kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮轮次预算已过期，请重新发起")
		}
		micro, convErr := agentbudget.CreditsToMicrocredits(run.MaxCredits)
		if convErr != nil {
			return mediaTurn{}, kernel.BadRequest(convErr.Error())
		}
		if micro <= 0 {
			return mediaTurn{}, kernel.BadRequest("本轮积分上限必须大于 0")
		}
		budgetVersion := run.BudgetVersion
		if budgetVersion <= 0 {
			budgetVersion = 1
		}
		permissionMatches := true
		if run.BudgetExpiresAt != nil {
			permissionMatches = run.BudgetPermissionVersion == permission.Version
		}
		turn := mediaTurn{
			TurnID: run.AgentTurnID, Trusted: fence != nil && strings.TrimSpace(run.AgentTurnID) != "" && permissionMatches,
			MaxCredits: microcreditsToCredits(micro), MaxCreditsMicrocredits: micro,
			MaxGenerationTasks: run.MaxGenerationTasks, MaxVideoSeconds: run.MaxVideoSeconds,
			PermissionVersion: permission.Version, BudgetScopeKey: dto.APITurnBudgetScopeKey(run.ID),
			BudgetVersion: budgetVersion, BudgetExpiresAt: expiresAt, ExecutionID: run.ID, RunID: run.ID,
			LeaseOwner: leaseOwner, LeaseEpoch: leaseEpoch,
		}
		state, parseErr := parseRunState(run.StateJSON)
		if parseErr != nil {
			return mediaTurn{}, parseErr
		}
		turn.UsedTasks = state.GeneratedMediaTasks
		turn.UsedVideoSecs = state.GeneratedVideoSecs
		if usage, ok := s.verifiedTurnUsage(ctx, parent.UserID, turn.TurnID); ok {
			turn.UsageVerified = true
			turn.HeldCreditsMicrocredits = usage.HeldCreditsMicrocredits
			if usage.MediaTasks > turn.UsedTasks {
				turn.UsedTasks = usage.MediaTasks
			}
			if usage.VideoSeconds > turn.UsedVideoSecs {
				turn.UsedVideoSecs = usage.VideoSeconds
			}
		}
		return turn, nil
	}

	requestedMicro, convErr := agentbudget.CreditsToMicrocredits(proposal.Requested)
	if convErr != nil {
		return mediaTurn{}, kernel.BadRequest(convErr.Error())
	}
	if proposal.MaxGenerationTasks < 0 || proposal.MaxVideoSeconds < 0 {
		return mediaTurn{}, kernel.BadRequest("轮次上限不能为负数")
	}
	budget, requireConfirm, err := s.ensureExternalTurnBudget(ctx, parent, permission, requestedMicro, proposal.MaxGenerationTasks, proposal.MaxVideoSeconds, now)
	if err != nil {
		return mediaTurn{}, err
	}
	trusted := !requireConfirm && budget.MaxCreditsMicrocredits > 0 && budget.RunID == parent.RunID && budget.PermissionVersion == permission.Version &&
		strings.TrimSpace(budget.AgentTurnID) != "" && now.Before(budget.ExpiresAt)
	turn := mediaTurn{
		TurnID: budget.AgentTurnID, Trusted: trusted, RequireConfirm: requireConfirm,
		MaxCredits: microcreditsToCredits(budget.MaxCreditsMicrocredits), MaxCreditsMicrocredits: budget.MaxCreditsMicrocredits,
		MaxGenerationTasks: budget.MaxGenerationTasks, MaxVideoSeconds: budget.MaxVideoSeconds,
		PermissionVersion: permission.Version, BudgetScopeKey: budget.ScopeKey, BudgetVersion: budget.Version,
		BudgetExpiresAt: budget.ExpiresAt, ExecutionID: budget.ExecutionID, RunID: budget.RunID,
	}
	if usage, ok := s.verifiedTurnUsage(ctx, parent.UserID, budget.AgentTurnID); ok {
		turn.UsageVerified = true
		turn.HeldCreditsMicrocredits = usage.HeldCreditsMicrocredits
		turn.UsedTasks = usage.MediaTasks
		turn.UsedVideoSecs = usage.VideoSeconds
	}
	return turn, nil
}

// ensureExternalTurnBudget 在事务内按会话作用域签发/收紧唯一外部预算记录；并发首次提案由唯一主键与行锁串行化。
// 统一预算语义：
//   - 积分上限（MaxCreditsMicrocredits）：必填且严格 > 0，唯一来源是服务端持久化 SessionPermission；
//     外部请求只能在确认/已登记正上限内收紧，请求 0 不覆盖已有正上限，试图超限抬高触发人工确认；
//   - 任务数与视频秒数（MaxGenerationTasks / MaxVideoSeconds）：0 统一表示不限制（与 API Run 完全一致），
//     正数表示硬上限；用户在会话中未限制（0）时外部可主动收紧正数上限，但已收紧正上限不可抬高或归零解除；
//   - 换 execution/run ID、权限/预算变化或过期重新确认且不重置或放大上限。
//
// 返回 requireConfirm 表示本次预算/权限/执行范围或有效期刚发生变化，需要人工重新确认，不能自动执行。
func (s *Service) ensureExternalTurnBudget(ctx context.Context, parent dto.ActionIntent, permission dto.SessionPermission, requestedMicro int64, reqTasks, reqSeconds int, now time.Time) (*agentmodel.TurnBudget, bool, error) {
	scopeKey := dto.ExternalTurnBudgetScopeKey(parent.UserID, parent.ProjectID, parent.ConversationID)
	reqTasks = normalizeOptionalLimit(reqTasks, service.MaxSessionGenerationTasks)
	reqSeconds = normalizeOptionalLimit(reqSeconds, service.MaxSessionVideoSeconds)
	var result *agentmodel.TurnBudget
	requireConfirm := false
	for attempt := 0; attempt < 4; attempt++ {
		result, requireConfirm = nil, false
		err := s.store.Transaction(ctx, func(tx *repository.Store) error {
			currentPermission, permErr := tx.Permission(ctx, parent.UserID, parent.ProjectID, parent.ConversationID)
			if permErr != nil {
				return permErr
			}
			if currentPermission.Mode == "read_only" {
				return kernel.BadRequest("当前会话只读")
			}
			confirmedMicro := currentPermission.MaxCreditsMicrocredits
			if confirmedMicro <= 0 {
				return kernel.BadRequest("本轮积分上限必须大于 0")
			}
			confirmedTasks := normalizeOptionalLimit(currentPermission.MaxGenerationTasks, service.MaxSessionGenerationTasks)
			confirmedSecs := normalizeOptionalLimit(currentPermission.MaxVideoSeconds, service.MaxSessionVideoSeconds)
			existing, found, readErr := tx.GetTurnBudgetForUpdate(ctx, scopeKey)
			if readErr != nil {
				return readErr
			}
			if !found {
				budget := &agentmodel.TurnBudget{
					ScopeKey: scopeKey, UserID: parent.UserID, ProjectID: parent.ProjectID, ConversationID: parent.ConversationID,
					Runtime: dto.TurnBudgetRuntimeExternal, ExecutionID: parent.RunID, RunID: parent.RunID,
					AgentTurnID:       dto.ExternalAgentTurnID(parent.UserID, parent.ProjectID, parent.ConversationID),
					PermissionVersion: currentPermission.Version, Version: 1, Source: dto.TurnBudgetSourceExternal,
					ExpiresAt: now.Add(service.ExternalTurnBudgetTTL), CreatedAt: now, UpdatedAt: now,
				}
				microLimit, _, needMicro := mergeExternalCreditsLimit(0, confirmedMicro, requestedMicro)
				taskLimit, _, needTasks := mergeExternalOptionalLimit(0, int64(confirmedTasks), int64(reqTasks))
				secLimit, _, needSecs := mergeExternalOptionalLimit(0, int64(confirmedSecs), int64(reqSeconds))
				budget.MaxCreditsMicrocredits = microLimit
				budget.MaxGenerationTasks = int(taskLimit)
				budget.MaxVideoSeconds = int(secLimit)
				// 任一维度外部自报超过用户确认上限时都需要人工确认。
				requireConfirm = needMicro || needTasks || needSecs
				created, createErr := tx.CreateTurnBudgetIfAbsent(ctx, budget)
				if createErr != nil {
					return createErr
				}
				if created {
					copied := *budget
					result = &copied
					return nil
				}
				existing, found, readErr = tx.GetTurnBudgetForUpdate(ctx, scopeKey)
				if readErr != nil {
					return readErr
				}
				if !found || existing == nil {
					return errors.New("轮次预算并发创建冲突，请重试")
				}
			}
			updated := *existing
			changed := false
			microLimit, microChanged, needMicro := mergeExternalCreditsLimit(updated.MaxCreditsMicrocredits, confirmedMicro, requestedMicro)
			if microChanged {
				updated.MaxCreditsMicrocredits = microLimit
				changed = true
			}
			taskLimit, taskChanged, needTasks := mergeExternalOptionalLimit(int64(updated.MaxGenerationTasks), int64(confirmedTasks), int64(reqTasks))
			if taskChanged {
				updated.MaxGenerationTasks = int(taskLimit)
				changed = true
			}
			secLimit, secChanged, needSecs := mergeExternalOptionalLimit(int64(updated.MaxVideoSeconds), int64(confirmedSecs), int64(reqSeconds))
			if secChanged {
				updated.MaxVideoSeconds = int(secLimit)
				changed = true
			}
			if needMicro || needTasks || needSecs {
				requireConfirm = true
			}
			if updated.PermissionVersion != currentPermission.Version {
				updated.PermissionVersion = currentPermission.Version
				changed = true
				requireConfirm = true // 权限改变重新确认
			}
			if updated.RunID != parent.RunID {
				updated.ExecutionID = parent.RunID
				updated.RunID = parent.RunID
				changed = true
				requireConfirm = true // 更换 execution/run ID 不得自动套用或重置上限
			}
			if !now.Before(updated.ExpiresAt) {
				updated.ExpiresAt = now.Add(service.ExternalTurnBudgetTTL)
				changed = true
				requireConfirm = true
			}
			if !changed {
				copied := *existing
				result = &copied
				return nil
			}
			updated.Version = existing.Version + 1
			updated.UpdatedAt = now
			updates := map[string]any{
				"version": updated.Version, "execution_id": updated.ExecutionID, "run_id": updated.RunID,
				"permission_version": updated.PermissionVersion, "max_credits_microcredits": updated.MaxCreditsMicrocredits,
				"max_generation_tasks": updated.MaxGenerationTasks, "max_video_seconds": updated.MaxVideoSeconds,
				"expires_at": updated.ExpiresAt, "updated_at": now,
			}
			ok, updateErr := tx.UpdateTurnBudgetCAS(ctx, scopeKey, existing.Version, updates)
			if updateErr != nil {
				return updateErr
			}
			if !ok {
				return errors.New("轮次预算已变化，请重试")
			}
			copied := updated
			result = &copied
			return nil
		})
		if err == nil && result != nil {
			return result, requireConfirm, nil
		}
		if err != nil && strings.Contains(err.Error(), "重试") && attempt < 3 {
			continue
		}
		if err != nil {
			if errors.Is(err, repository.ErrConversationDeleted) {
				return nil, false, conversationDeletedError()
			}
			return nil, false, err
		}
	}
	return nil, false, errors.New("轮次预算并发冲突，请重试")
}

// normalizeOptionalLimit 规范化可选正上限：0 表示不限制，正数夹到安全上限 max。
func normalizeOptionalLimit(value, max int) int {
	if value <= 0 {
		return 0
	}
	if value > max {
		return max
	}
	return value
}

// mergeExternalCreditsLimit 合并必填正积分上限（confirmed 必须 > 0；上限只降不升）：
//   - 首次登记（existing<=0）：取 min(confirmed, requested>0)；若 requested > confirmed 截断并触发人工确认；
//   - 已有正上限（existing>0）：上限取 min(existing, confirmed, requested>0)，绝不因外部请求抬高；
//     若上限收紧或外部请求超过当前上限/用户确认上限（requested > limit || requested > confirmed），必触发人工确认；
//     requested==0 表示外部未额外收紧，保留当前正上限且不触发额外确认。
func mergeExternalCreditsLimit(existing, confirmed, requested int64) (limit int64, changed bool, requireConfirm bool) {
	if existing <= 0 {
		limit = confirmed
		if requested > 0 && requested < limit {
			limit = requested
		}
		return limit, limit != existing, requested > confirmed
	}
	limit = existing
	if confirmed < limit {
		limit = confirmed
		changed = true
		requireConfirm = true
	}
	if requested > 0 {
		if requested < limit {
			limit = requested
			changed = true
			requireConfirm = true
		} else if requested > limit || requested > confirmed {
			requireConfirm = true
		}
	}
	return limit, changed, requireConfirm
}

// mergeExternalOptionalLimit 合并任务数/视频秒数等可选上限（0 统一表示不限制，正数表示硬上限）：
//   - confirmed==0（用户未限制该维度）：
//   - existing==0：requested==0 保持 0（不限制）；requested>0 表示外部主动自我收紧并记录，不强拦；
//   - existing>0：沿用单调收紧，requested==0 不抹掉已收紧上限，requested<existing 继续收紧并确认，requested>existing 拒绝抬高并确认；
//   - confirmed>0（用户设置了明确正数硬上限）：
//   - existing==0：取 min(confirmed, requested>0)；requested>confirmed 截断并触发人工确认；
//   - existing>0：取 min(existing, confirmed, requested>0)，上限只降不升；收紧或越界均触发人工确认。
func mergeExternalOptionalLimit(existing, confirmed, requested int64) (limit int64, changed bool, requireConfirm bool) {
	if confirmed <= 0 {
		if existing <= 0 {
			if requested > 0 {
				return requested, true, false
			}
			return 0, false, false
		}
		if requested <= 0 || requested == existing {
			return existing, false, false
		}
		if requested < existing {
			return requested, true, true
		}
		return existing, false, true
	}
	if existing <= 0 {
		limit = confirmed
		if requested > 0 && requested < limit {
			limit = requested
		}
		return limit, limit != existing, requested > confirmed
	}
	limit = existing
	if confirmed < limit {
		limit = confirmed
		changed = true
		requireConfirm = true
	}
	if requested > 0 {
		if requested < limit {
			limit = requested
			changed = true
			requireConfirm = true
		} else if requested > limit || requested > confirmed {
			requireConfirm = true
		}
	}
	return limit, changed, requireConfirm
}
