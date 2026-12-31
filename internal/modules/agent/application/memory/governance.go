package memory

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

func defaultCanvasMemorySettingsView(canvasID string) agentdto.CanvasMemorySettingsView {
	return agentdto.CanvasMemorySettingsView{
		CanvasID:                 strings.TrimSpace(canvasID),
		CandidateCardsEnabled:    true,
		CanvasProfileEnabled:     true,
		CrossCanvasRecallEnabled: true,
		Revision:                 1,
	}
}

func canvasSettingsViewFromModel(row *agentmodel.AgentCanvasMemorySettings, canvasID string) agentdto.CanvasMemorySettingsView {
	if row == nil {
		return defaultCanvasMemorySettingsView(canvasID)
	}
	rev := row.Revision
	if rev < 1 {
		rev = 1
	}
	return agentdto.CanvasMemorySettingsView{
		CanvasID:                 strings.TrimSpace(row.CanvasID),
		CandidateCardsEnabled:    row.CandidateCardsEnabled,
		CanvasProfileEnabled:     row.CanvasProfileEnabled,
		CrossCanvasRecallEnabled: row.CrossCanvasRecallEnabled,
		Revision:                 rev,
		UpdatedAt:                row.UpdatedAt,
	}
}

func candidateViewFromModel(row agentmodel.AgentMemoryCandidate) agentdto.MemoryCandidateView {
	return agentdto.MemoryCandidateView{
		ID:             row.ID,
		CanvasID:       row.CanvasID,
		ConversationID: row.ConversationID,
		RunID:          row.RunID,
		Scope:          row.Scope,
		Section:        row.Section,
		Text:           row.Text,
		Reason:         row.Reason,
		Status:         row.Status,
		CreatedAt:      row.CreatedAt,
		DecidedAt:      row.DecidedAt,
	}
}

func (s *Service) checkCanvasAccess(ctx context.Context, userID, canvasID string) error {
	canvasID = strings.TrimSpace(canvasID)
	if canvasID == "" {
		return kernel.BadRequest("缺少 canvasId")
	}
	if s.canvasAccess != nil {
		if err := s.canvasAccess.CheckProjectAccess(ctx, strings.TrimSpace(userID), canvasID); err != nil {
			return kernel.NotFound("画布不存在或无权访问")
		}
	}
	return nil
}

// CanvasSettings 无锁读取指定画布的记忆治理三开关配置；未建行时返回默认全开视图。
func (s *Service) CanvasSettings(ctx context.Context, userID, canvasID string) (agentdto.CanvasMemorySettingsView, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return agentdto.CanvasMemorySettingsView{}, kernel.Unauthorized("未登录或权限不足")
	}
	canvasID = strings.TrimSpace(canvasID)
	if err := s.checkCanvasAccess(ctx, userID, canvasID); err != nil {
		return agentdto.CanvasMemorySettingsView{}, err
	}
	row, found, err := s.store.GetCanvasMemorySettings(ctx, userID, canvasID)
	if err != nil {
		return agentdto.CanvasMemorySettingsView{}, err
	}
	if !found || row == nil {
		return defaultCanvasMemorySettingsView(canvasID), nil
	}
	return canvasSettingsViewFromModel(row, canvasID), nil
}

// readCanvasSettingsInternal 内部读取画布治理配置（不触发外部画布访问检查，供 Run 内部热路径使用）。
func (s *Service) readCanvasSettingsInternal(ctx context.Context, userID, canvasID string) (agentdto.CanvasMemorySettingsView, error) {
	canvasID = strings.TrimSpace(canvasID)
	if canvasID == "" {
		return defaultCanvasMemorySettingsView(""), nil
	}
	row, found, err := s.store.GetCanvasMemorySettings(ctx, strings.TrimSpace(userID), canvasID)
	if err != nil {
		return agentdto.CanvasMemorySettingsView{}, err
	}
	if !found || row == nil {
		return defaultCanvasMemorySettingsView(canvasID), nil
	}
	return canvasSettingsViewFromModel(row, canvasID), nil
}

// UpdateCanvasSettings 在写事务内局部更新指定画布的记忆治理三开关配置。
func (s *Service) UpdateCanvasSettings(ctx context.Context, userID string, req agentdto.CanvasMemorySettingsPatchRequest) (agentdto.CanvasMemorySettingsView, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return agentdto.CanvasMemorySettingsView{}, kernel.Unauthorized("未登录或权限不足")
	}
	canvasID := strings.TrimSpace(req.CanvasID)
	if err := s.checkCanvasAccess(ctx, userID, canvasID); err != nil {
		return agentdto.CanvasMemorySettingsView{}, err
	}
	if req.CandidateCardsEnabled == nil && req.CanvasProfileEnabled == nil && req.CrossCanvasRecallEnabled == nil {
		return agentdto.CanvasMemorySettingsView{}, kernel.BadRequest("至少需要提供一个待更新的开关字段")
	}
	var saved *agentmodel.AgentCanvasMemorySettings
	err := s.store.Transaction(ctx, func(tx Store) error {
		now := nowUTC()
		existing, found, err := tx.GetCanvasMemorySettingsForUpdate(ctx, userID, canvasID)
		if err != nil {
			return err
		}
		if !found || existing == nil {
			row := &agentmodel.AgentCanvasMemorySettings{
				ID:                       uuid.NewString(),
				UserID:                   userID,
				CanvasID:                 canvasID,
				CandidateCardsEnabled:    true,
				CanvasProfileEnabled:     true,
				CrossCanvasRecallEnabled: true,
				Revision:                 1,
				CreatedAt:                now,
				UpdatedAt:                now,
			}
			if req.CandidateCardsEnabled != nil {
				row.CandidateCardsEnabled = *req.CandidateCardsEnabled
			}
			if req.CanvasProfileEnabled != nil {
				row.CanvasProfileEnabled = *req.CanvasProfileEnabled
			}
			if req.CrossCanvasRecallEnabled != nil {
				row.CrossCanvasRecallEnabled = *req.CrossCanvasRecallEnabled
			}
			if err := tx.CreateCanvasMemorySettings(ctx, row); err != nil {
				if isUniqueViolation(err) {
					return conflict("画布记忆策略已被其他操作更新，请重试")
				}
				return err
			}
			saved = row
			return nil
		}
		if req.CandidateCardsEnabled != nil {
			existing.CandidateCardsEnabled = *req.CandidateCardsEnabled
		}
		if req.CanvasProfileEnabled != nil {
			existing.CanvasProfileEnabled = *req.CanvasProfileEnabled
		}
		if req.CrossCanvasRecallEnabled != nil {
			existing.CrossCanvasRecallEnabled = *req.CrossCanvasRecallEnabled
		}
		existing.Revision++
		existing.UpdatedAt = now
		if err := tx.SaveCanvasMemorySettings(ctx, existing); err != nil {
			return err
		}
		saved = existing
		return nil
	})
	if err != nil {
		s.record("canvas_settings", "error")
		return agentdto.CanvasMemorySettingsView{}, err
	}
	s.record("canvas_settings", "ok")
	return canvasSettingsViewFromModel(saved, canvasID), nil
}

// StageCandidates 对模型最终回复尾部提取出的记忆候选草稿执行治理开关校验、安全过滤与多源去重后暂存落库。
func (s *Service) StageCandidates(
	ctx context.Context,
	userID, canvasID, conversationID, runID string,
	drafts []agentdto.MemoryCandidateDraft,
) (int, error) {
	userID = strings.TrimSpace(userID)
	canvasID = strings.TrimSpace(canvasID)
	if userID == "" || canvasID == "" || len(drafts) == 0 {
		return 0, nil
	}
	docView, err := s.Document(ctx, userID)
	if err != nil {
		return 0, err
	}
	if agentservice.NormalizeMemoryMode(docView.Mode) == agentdto.AgentMemoryModeOff {
		return 0, nil
	}
	settings, err := s.readCanvasSettingsInternal(ctx, userID, canvasID)
	if err != nil {
		return 0, err
	}
	if !settings.CandidateCardsEnabled {
		return 0, nil
	}
	canvasProfileText := ""
	if profile, found, profileErr := s.store.GetProfile(ctx, userID, agentdto.AgentProfileScopeCanvas, canvasID); profileErr == nil && found && profile != nil {
		canvasProfileText = profile.Content
	}
	existingFPs, err := s.store.ListMemoryCandidateFingerprints(ctx, userID, canvasID, []string{
		agentdto.MemoryCandidateStatusPending,
		agentdto.MemoryCandidateStatusDismissed,
	})
	if err != nil {
		return 0, err
	}
	fpSet := make(map[string]bool, len(existingFPs))
	for _, fp := range existingFPs {
		fpSet[fp] = true
	}
	sanitized := agentservice.FilterMemoryCandidates(drafts, docView.Entries, canvasProfileText, fpSet)
	if len(sanitized) == 0 {
		return 0, nil
	}
	now := nowUTC()
	rows := make([]agentmodel.AgentMemoryCandidate, 0, len(sanitized))
	for _, item := range sanitized {
		scope := item.Scope
		// 当本画布禁用了画布偏好档案时，不强推仅本画布作用域，自动回落为全局记忆候选供用户选择。
		if !settings.CanvasProfileEnabled && scope == agentdto.MemoryCandidateScopeCanvas {
			scope = agentdto.MemoryCandidateScopeGlobal
		}
		rows = append(rows, agentmodel.AgentMemoryCandidate{
			ID:             uuid.NewString(),
			UserID:         userID,
			CanvasID:       canvasID,
			ConversationID: strings.TrimSpace(conversationID),
			RunID:          strings.TrimSpace(runID),
			Scope:          scope,
			Section:        item.Section,
			Text:           item.Text,
			Fingerprint:    item.Fingerprint,
			Reason:         item.Reason,
			Status:         agentdto.MemoryCandidateStatusPending,
			CreatedAt:      now,
		})
	}
	if err := s.store.Transaction(ctx, func(tx Store) error {
		if err := tx.CreateMemoryCandidates(ctx, rows); err != nil {
			return err
		}
		return tx.TrimPendingMemoryCandidates(ctx, userID, canvasID, agentservice.MemoryCandidatePendingMax)
	}); err != nil {
		s.record("stage_candidates", "error")
		return 0, err
	}
	s.record("stage_candidates", "ok")
	return len(rows), nil
}

// ListCandidates 返回指定画布当前待确认的记忆候选列表；画布关闭候选卡开关时直接返回空列表。
func (s *Service) ListCandidates(ctx context.Context, userID, canvasID string) (agentdto.MemoryCandidateListResponse, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return agentdto.MemoryCandidateListResponse{}, kernel.Unauthorized("未登录或权限不足")
	}
	canvasID = strings.TrimSpace(canvasID)
	if err := s.checkCanvasAccess(ctx, userID, canvasID); err != nil {
		return agentdto.MemoryCandidateListResponse{}, err
	}
	settings, err := s.readCanvasSettingsInternal(ctx, userID, canvasID)
	if err != nil {
		return agentdto.MemoryCandidateListResponse{}, err
	}
	if !settings.CandidateCardsEnabled {
		return agentdto.MemoryCandidateListResponse{CanvasID: canvasID, Candidates: []agentdto.MemoryCandidateView{}}, nil
	}
	rows, err := s.store.ListMemoryCandidates(ctx, userID, canvasID, agentdto.MemoryCandidateStatusPending, agentservice.MemoryCandidatePendingMax)
	if err != nil {
		return agentdto.MemoryCandidateListResponse{}, err
	}
	views := make([]agentdto.MemoryCandidateView, 0, len(rows))
	for _, row := range rows {
		views = append(views, candidateViewFromModel(row))
	}
	return agentdto.MemoryCandidateListResponse{CanvasID: canvasID, Candidates: views}, nil
}

// DecideCandidates 原子执行记忆候选的批量勾选确认（分流写入全局记忆或画布偏好档案）或忽略。
func (s *Service) DecideCandidates(ctx context.Context, userID string, req agentdto.MemoryCandidateDecideRequest) (agentdto.MemoryCandidateDecideResponse, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return agentdto.MemoryCandidateDecideResponse{}, kernel.Unauthorized("未登录或权限不足")
	}
	canvasID := strings.TrimSpace(req.CanvasID)
	if err := s.checkCanvasAccess(ctx, userID, canvasID); err != nil {
		return agentdto.MemoryCandidateDecideResponse{}, err
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != "confirm" && action != "dismiss" {
		return agentdto.MemoryCandidateDecideResponse{}, kernel.BadRequest("action 必须是 confirm 或 dismiss")
	}

	confirmedGlobal, confirmedCanvas, dismissedCount := 0, 0, 0
	err := s.store.Transaction(ctx, func(tx Store) error {
		now := nowUTC()
		if action == "dismiss" {
			targetIDs := make([]string, 0, len(req.IDs))
			for _, id := range req.IDs {
				if trimmed := strings.TrimSpace(id); trimmed != "" {
					targetIDs = append(targetIDs, trimmed)
				}
			}
			if len(targetIDs) == 0 {
				pendingRows, listErr := tx.ListMemoryCandidates(ctx, userID, canvasID, agentdto.MemoryCandidateStatusPending, 50)
				if listErr != nil {
					return listErr
				}
				for _, row := range pendingRows {
					targetIDs = append(targetIDs, row.ID)
				}
			}
			if len(targetIDs) == 0 {
				return nil
			}
			locked, lockErr := tx.ListMemoryCandidatesForUpdateByIDs(ctx, userID, canvasID, targetIDs)
			if lockErr != nil {
				return lockErr
			}
			idsToDismiss := make([]string, 0, len(locked))
			for _, row := range locked {
				idsToDismiss = append(idsToDismiss, row.ID)
			}
			if len(idsToDismiss) == 0 {
				return nil
			}
			if err := tx.UpdateMemoryCandidatesStatus(ctx, userID, canvasID, idsToDismiss, agentdto.MemoryCandidateStatusDismissed, now); err != nil {
				return err
			}
			dismissedCount = len(idsToDismiss)
			return nil
		}

		// action == "confirm"
		overrideByID := make(map[string]agentdto.MemoryCandidateConfirmItem, len(req.Items)+len(req.IDs))
		targetIDs := make([]string, 0, len(req.Items)+len(req.IDs))
		for _, item := range req.Items {
			id := strings.TrimSpace(item.ID)
			if id == "" {
				continue
			}
			if _, exists := overrideByID[id]; !exists {
				targetIDs = append(targetIDs, id)
			}
			overrideByID[id] = item
		}
		for _, id := range req.IDs {
			id = strings.TrimSpace(id)
			if id == "" {
				continue
			}
			if _, exists := overrideByID[id]; !exists {
				targetIDs = append(targetIDs, id)
				overrideByID[id] = agentdto.MemoryCandidateConfirmItem{ID: id}
			}
		}
		if len(targetIDs) == 0 {
			return kernel.BadRequest("请至少勾选一条要记住的候选")
		}
		locked, lockErr := tx.ListMemoryCandidatesForUpdateByIDs(ctx, userID, canvasID, targetIDs)
		if lockErr != nil {
			return lockErr
		}
		if len(locked) == 0 {
			return nil
		}

		var globalOps []agentservice.MemoryOperation
		var canvasAdditions []string
		confirmedIDs := make([]string, 0, len(locked))
		for _, row := range locked {
			override := overrideByID[row.ID]
			finalScope := row.Scope
			if strings.TrimSpace(override.Scope) != "" {
				finalScope = agentservice.NormalizeCandidateScope(override.Scope)
			}
			finalSection := row.Section
			if strings.TrimSpace(override.Section) != "" {
				finalSection = agentservice.NormalizeMemorySection(override.Section)
			}
			confirmedIDs = append(confirmedIDs, row.ID)
			if finalScope == agentdto.MemoryCandidateScopeGlobal {
				globalOps = append(globalOps, agentservice.MemoryOperation{
					Action:  "add",
					Section: agentservice.NormalizeMemorySection(finalSection),
					Text:    row.Text,
				})
			} else {
				canvasAdditions = append(canvasAdditions, row.Text)
			}
		}

		// 1) 全局长期记忆：直接复用唯一权威 ApplyMemoryOperations + 写入可撤销 Revision。
		if len(globalOps) > 0 {
			doc, docErr := s.ensureDocument(ctx, tx, userID)
			if docErr != nil {
				return docErr
			}
			entries, parseErr := parseMemoryEntries(doc.EntriesJSON)
			if parseErr != nil {
				return parseErr
			}
			applyRes, applyErr := agentservice.ApplyMemoryOperations(
				entries, doc.NextEntrySeq, doc.Capacity, globalOps,
				agentdto.AgentMemoryActorCandidate, "", now,
			)
			if applyErr != nil {
				return badRequest(applyErr)
			}
			if len(applyRes.Changes) > 0 {
				beforeJSON := encodeSnapshot(entries, doc.NextEntrySeq)
				afterJSON := encodeSnapshot(applyRes.Entries, applyRes.NextSeq)
				opsRaw, _ := json.Marshal(globalOps)
				changesJSON := encodeChanges(applyRes.Changes)
				doc.EntriesJSON = encodeMemoryEntries(applyRes.Entries)
				doc.NextEntrySeq = applyRes.NextSeq
				doc.Revision++
				doc.Hash = agentservice.HashMemoryEntries(applyRes.Entries)
				doc.CharCount = applyRes.CharCount
				doc.UpdatedAt = now
				if err := tx.SaveMemoryDocument(ctx, doc); err != nil {
					return err
				}
				rev := &agentmodel.AgentMemoryRevision{
					ID:           uuid.NewString(),
					UserID:       doc.UserID,
					BaseRevision: doc.Revision - 1,
					Revision:     doc.Revision,
					Actor:        agentdto.AgentMemoryActorCandidate,
					Status:       agentdto.AgentMemoryRevisionApplied,
					Summary:      "确认对话记忆候选",
					OpsJSON:      string(opsRaw),
					BeforeJSON:   beforeJSON,
					AfterJSON:    afterJSON,
					ChangesJSON:  changesJSON,
					CreatedAt:    now,
					DecidedAt:    &now,
				}
				if err := tx.CreateMemoryRevision(ctx, rev); err != nil {
					return err
				}
				if err := tx.TrimMemoryRevisions(ctx, doc.UserID, agentservice.MemoryRevisionKeep); err != nil {
					return err
				}
				confirmedGlobal = len(applyRes.Changes)
			}
		}

		// 2) 本画布专属偏好：单源合并入 agent_profiles (scope=canvas)。
		if len(canvasAdditions) > 0 {
			existing, found, profErr := tx.GetProfileForUpdate(ctx, userID, agentdto.AgentProfileScopeCanvas, canvasID)
			if profErr != nil {
				return profErr
			}
			existingContent := ""
			if found && existing != nil {
				existingContent = existing.Content
			}
			merged, addedCount, mergeErr := agentservice.MergeCanvasProfileLines(existingContent, canvasAdditions)
			if mergeErr != nil {
				return badRequest(mergeErr)
			}
			if addedCount > 0 {
				if !found || existing == nil {
					profile := &agentmodel.AgentProfile{
						ID:        uuid.NewString(),
						UserID:    userID,
						Scope:     agentdto.AgentProfileScopeCanvas,
						CanvasID:  canvasID,
						Content:   merged,
						Revision:  1,
						Hash:      agentservice.HashProfileContent(merged),
						CreatedAt: now,
						UpdatedAt: now,
					}
					if err := tx.CreateProfile(ctx, profile); err != nil {
						if isUniqueViolation(err) {
							return conflict("当前画布偏好已被其他操作创建，请重试")
						}
						return err
					}
				} else {
					existing.Content = merged
					existing.Revision++
					existing.Hash = agentservice.HashProfileContent(merged)
					existing.UpdatedAt = now
					if err := tx.SaveProfile(ctx, existing); err != nil {
						return err
					}
				}
				confirmedCanvas = addedCount
			}
		}

		return tx.UpdateMemoryCandidatesStatus(ctx, userID, canvasID, confirmedIDs, agentdto.MemoryCandidateStatusConfirmed, now)
	})
	if err != nil {
		s.record("decide_candidates", "error")
		return agentdto.MemoryCandidateDecideResponse{}, err
	}
	s.record("decide_candidates", action)
	remaining, listErr := s.ListCandidates(ctx, userID, canvasID)
	if listErr != nil {
		return agentdto.MemoryCandidateDecideResponse{}, listErr
	}
	return agentdto.MemoryCandidateDecideResponse{
		CanvasID:        canvasID,
		ConfirmedGlobal: confirmedGlobal,
		ConfirmedCanvas: confirmedCanvas,
		Dismissed:       dismissedCount,
		Candidates:      remaining.Candidates,
	}, nil
}
