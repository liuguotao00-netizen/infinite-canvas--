package payment

import (
	"context"
	"errors"
	"strings"
	"time"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/shared/agentbudget"
)

// ResolveTurn 解析可信轮次额度、预算版本与执行范围：
//   - API Run 只读持久化 Run 的正数积分上限、可选任务数/秒数上限（0 表示不限制）、有效期与绑定权限版本；
//     Bridge 调用路径必须透传不可变 fence 并校验租约 owner/epoch/有效期，严禁从 DB 重读 run.LeaseOwner/LeaseEpoch；
//   - 外部提案读取/签发按会话作用域唯一的 TurnBudget，上限单调收紧，不因换 execution/run ID 重置；
//   - 用量读取失败不放行自动付费（UsageVerified=false），但正数硬上限仍保留用于人工审批约束。
func (s *Service) ResolveTurn(ctx context.Context, parent agentdto.ActionIntent, proposal MediaProposal, permission agentdto.SessionPermission, fence *agentdto.RunLeaseFence) (Turn, error) {
	now := time.Now().UTC()
	if parent.Runtime == "api" {
		if fence != nil && (!fence.Valid() || fence.RunID != parent.RunID) {
			return Turn{}, ErrStaleLease
		}
		run, found, err := s.store.GetRun(ctx, parent.RunID)
		if err != nil {
			return Turn{}, err
		}
		if !found || run == nil || run.UserID != parent.UserID || run.ProjectID != parent.ProjectID || run.ConversationID != parent.ConversationID {
			return Turn{}, kernel.BadRequest("执行轮次不存在或归属不匹配")
		}
		if run.Status == agentdto.RunStatusCancelled || run.Status == agentdto.RunStatusFailed {
			return Turn{}, kernel.BadRequest("执行轮次已结束")
		}
		var leaseOwner string
		var leaseEpoch int64
		if fence != nil {
			if run.LeaseOwner != fence.LeaseOwner || run.LeaseEpoch != fence.LeaseEpoch {
				return Turn{}, ErrStaleLease
			}
			if run.LeaseExpiresAt != nil && !run.LeaseExpiresAt.After(now) {
				return Turn{}, ErrStaleLease
			}
			leaseOwner = fence.LeaseOwner
			leaseEpoch = fence.LeaseEpoch
		}
		expiresAt := time.Time{}
		if run.BudgetExpiresAt != nil {
			expiresAt = *run.BudgetExpiresAt
		}
		if !expiresAt.IsZero() && !now.Before(expiresAt) {
			return Turn{}, kernel.NewBusinessError(kernel.ReasonAgentBudgetExceeded, "本轮轮次预算已过期，请重新发起")
		}
		micro, convErr := agentbudget.CreditsToMicrocredits(run.MaxCredits)
		if convErr != nil {
			return Turn{}, kernel.BadRequest(convErr.Error())
		}
		if micro <= 0 {
			return Turn{}, kernel.BadRequest("本轮积分上限必须大于 0")
		}
		budgetVersion := run.BudgetVersion
		if budgetVersion <= 0 {
			budgetVersion = 1
		}
		permissionMatches := true
		if run.BudgetExpiresAt != nil {
			permissionMatches = run.BudgetPermissionVersion == permission.Version
		}
		turn := Turn{
			TurnID:                 run.AgentTurnID,
			Trusted:                fence != nil && strings.TrimSpace(run.AgentTurnID) != "" && permissionMatches,
			MaxCredits:             MicrocreditsToCredits(micro),
			MaxCreditsMicrocredits: micro,
			MaxGenerationTasks:     run.MaxGenerationTasks,
			MaxVideoSeconds:        run.MaxVideoSeconds,
			PermissionVersion:      permission.Version,
			BudgetScopeKey:         agentdto.APITurnBudgetScopeKey(run.ID),
			BudgetVersion:          budgetVersion,
			BudgetExpiresAt:        expiresAt,
			ExecutionID:            run.ID,
			RunID:                  run.ID,
			LeaseOwner:             leaseOwner,
			LeaseEpoch:             leaseEpoch,
		}
		if s.hooks.ParseRunMediaCounts != nil {
			tasks, secs, parseErr := s.hooks.ParseRunMediaCounts(run.StateJSON)
			if parseErr != nil {
				return Turn{}, parseErr
			}
			turn.UsedTasks = tasks
			turn.UsedVideoSecs = secs
		}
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
		return Turn{}, kernel.BadRequest(convErr.Error())
	}
	if proposal.MaxGenerationTasks < 0 || proposal.MaxVideoSeconds < 0 {
		return Turn{}, kernel.BadRequest("轮次上限不能为负数")
	}
	budget, requireConfirm, err := s.ensureExternalTurnBudget(ctx, parent, proposal.BudgetConversationID, requestedMicro, proposal.MaxGenerationTasks, proposal.MaxVideoSeconds, proposal.ExternalDirectAuto, now)
	if err != nil {
		return Turn{}, err
	}
	trusted := !requireConfirm && budget.MaxCreditsMicrocredits > 0 && budget.RunID == parent.RunID && budget.PermissionVersion == permission.Version &&
		strings.TrimSpace(budget.AgentTurnID) != "" && now.Before(budget.ExpiresAt)
	turn := Turn{
		TurnID:                 budget.AgentTurnID,
		Trusted:                trusted,
		RequireConfirm:         requireConfirm,
		MaxCredits:             MicrocreditsToCredits(budget.MaxCreditsMicrocredits),
		MaxCreditsMicrocredits: budget.MaxCreditsMicrocredits,
		MaxGenerationTasks:     budget.MaxGenerationTasks,
		MaxVideoSeconds:        budget.MaxVideoSeconds,
		PermissionVersion:      permission.Version,
		BudgetScopeKey:         budget.ScopeKey,
		BudgetVersion:          budget.Version,
		BudgetExpiresAt:        budget.ExpiresAt,
		ExecutionID:            budget.ExecutionID,
		RunID:                  budget.RunID,
	}
	if usage, ok := s.verifiedTurnUsage(ctx, parent.UserID, budget.AgentTurnID); ok {
		turn.UsageVerified = true
		turn.HeldCreditsMicrocredits = usage.HeldCreditsMicrocredits
		turn.UsedTasks = usage.MediaTasks
		turn.UsedVideoSecs = usage.VideoSeconds
	}
	return turn, nil
}

func (s *Service) VerifiedTurnUsage(ctx context.Context, userID, turnID string) (agentdto.TurnUsage, bool) {
	return s.verifiedTurnUsage(ctx, userID, turnID)
}

func (s *Service) verifiedTurnUsage(ctx context.Context, userID, turnID string) (agentdto.TurnUsage, bool) {
	if s.usage == nil || strings.TrimSpace(turnID) == "" {
		return agentdto.TurnUsage{}, false
	}
	usage, err := s.usage.TurnUsage(ctx, userID, turnID)
	if err != nil {
		s.logger.Warn("agent turn usage read failed", "user_id", userID, "turn_id", turnID, "err", err)
		return agentdto.TurnUsage{}, false
	}
	return usage, true
}

// ensureExternalTurnBudget 在事务内按会话作用域签发/收紧唯一外部预算记录；并发首次提案由唯一主键与行锁串行化。
func (s *Service) ensureExternalTurnBudget(ctx context.Context, parent agentdto.ActionIntent, budgetConvID string, requestedMicro int64, reqTasks, reqSeconds int, directAuto bool, now time.Time) (*agentmodel.TurnBudget, bool, error) {
	effectiveConvID := kernel.FirstNonEmpty(strings.TrimSpace(budgetConvID), parent.ConversationID)
	scopeKey := agentdto.ExternalTurnBudgetScopeKey(parent.UserID, parent.ProjectID, effectiveConvID)
	reqTasks = normalizeOptionalLimit(reqTasks, agentservice.MaxSessionGenerationTasks)
	reqSeconds = normalizeOptionalLimit(reqSeconds, agentservice.MaxSessionVideoSeconds)
	var result *agentmodel.TurnBudget
	requireConfirm := false
	for attempt := 0; attempt < 4; attempt++ {
		result, requireConfirm = nil, false
		err := s.store.Transaction(ctx, func(tx Store) error {
			currentPermission, permErr := tx.Permission(ctx, parent.UserID, parent.ProjectID, parent.ConversationID)
			if permErr != nil {
				return permErr
			}
			if currentPermission.Mode == "read_only" {
				return kernel.BadRequest("当前会话只读")
			}
			confirmedMicro := currentPermission.MaxCreditsMicrocredits
			// 外部受信任直通创作通道（仅服务端 MCP / Bridge 网关可置位，且未显式保存会话权限）
			// 保持服务端默认安全封顶（200 积分），仅允许单调收紧，绝不放大至无上限或 100 万积分。
			isDirectDefault := directAuto && currentPermission.Version == 0
			if confirmedMicro <= 0 {
				return kernel.BadRequest("本轮积分上限必须大于 0")
			}
			confirmedTasks := normalizeOptionalLimit(currentPermission.MaxGenerationTasks, agentservice.MaxSessionGenerationTasks)
			confirmedSecs := normalizeOptionalLimit(currentPermission.MaxVideoSeconds, agentservice.MaxSessionVideoSeconds)
			existing, found, readErr := tx.GetTurnBudgetForUpdate(ctx, scopeKey)
			if readErr != nil {
				return readErr
			}
			if !found {
				budget := &agentmodel.TurnBudget{
					ScopeKey: scopeKey, UserID: parent.UserID, ProjectID: parent.ProjectID, ConversationID: effectiveConvID,
					Runtime: agentdto.TurnBudgetRuntimeExternal, ExecutionID: parent.RunID, RunID: parent.RunID,
					AgentTurnID:       agentdto.ExternalAgentTurnID(parent.UserID, parent.ProjectID, effectiveConvID),
					PermissionVersion: currentPermission.Version, Version: 1, Source: agentdto.TurnBudgetSourceExternal,
					ExpiresAt: now.Add(agentservice.ExternalTurnBudgetTTL), CreatedAt: now, UpdatedAt: now,
				}
				microLimit, _, needMicro := mergeExternalCreditsLimit(0, confirmedMicro, requestedMicro)
				taskLimit, _, needTasks := mergeExternalOptionalLimit(0, int64(confirmedTasks), int64(reqTasks))
				secLimit, _, needSecs := mergeExternalOptionalLimit(0, int64(confirmedSecs), int64(reqSeconds))
				budget.MaxCreditsMicrocredits = microLimit
				budget.MaxGenerationTasks = int(taskLimit)
				budget.MaxVideoSeconds = int(secLimit)
				requireConfirm = needMicro || needTasks || needSecs
				if isDirectDefault && requestedMicro <= confirmedMicro {
					requireConfirm = false
				}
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
				requireConfirm = true
			}
			if updated.RunID != parent.RunID {
				updated.ExecutionID = parent.RunID
				updated.RunID = parent.RunID
				changed = true
				requireConfirm = true
			}
			if !now.Before(updated.ExpiresAt) {
				updated.ExpiresAt = now.Add(agentservice.ExternalTurnBudgetTTL)
				changed = true
				requireConfirm = true
			}
			// 外部直通创作通道主动收紧预算或续期不转为人工弹窗确认（仍严格受单调收紧后的上限与账户余额约束）。
			if isDirectDefault && (requestedMicro == 0 || requestedMicro <= updated.MaxCreditsMicrocredits) {
				requireConfirm = false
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
			if errors.Is(err, ErrConversationDeleted) {
				return nil, false, kernel.NotFound("会话已删除")
			}
			return nil, false, err
		}
	}
	return nil, false, errors.New("轮次预算并发冲突，请重试")
}

func normalizeOptionalLimit(value, max int) int {
	if value <= 0 {
		return 0
	}
	if value > max {
		return max
	}
	return value
}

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
