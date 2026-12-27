package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
)

func memoryUpdateResult(status, revisionID, summary string, changes []agentdto.MemoryChangeView, charCount, capacity int, revision int64, duplicates int) map[string]any {
	if changes == nil {
		changes = []agentdto.MemoryChangeView{}
	}
	result := map[string]any{
		"ok": true, "status": status, "usage": fmt.Sprintf("%d/%d", charCount, capacity),
		"changes": changes,
	}
	if revisionID != "" {
		result["revisionId"] = revisionID
	}
	if revision > 0 {
		result["revision"] = revision
	}
	if summary != "" {
		result["summary"] = summary
	}
	if duplicates > 0 {
		result["duplicates"] = duplicates
	}
	switch status {
	case "applied":
		result["text"] = "已写入长期记忆，下一轮对话起出现在记忆快照里；本轮快照不会刷新，以本结果为准。用户可以在设置页或聊天卡片撤销。"
	case "pending_review":
		result["text"] = "已提交给用户确认，确认前不会生效；不要对用户说已经记住。"
	default:
		result["text"] = "没有变化：这些内容已经在记忆里。"
	}
	return result
}

// UpdateMemory 实现 dto.MemoryToolPort：自行开启事务，供用户级工具调用与测试直接使用。
func (s *Service) UpdateMemory(ctx context.Context, toolCtx agentdto.MemoryToolContext, input agentdto.MemoryUpdateInput) (map[string]any, *agentdto.MemoryUpdatedPayload, error) {
	var result map[string]any
	var event *agentdto.MemoryUpdatedPayload
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		var updateErr error
		result, event, updateErr = s.UpdateMemoryInStore(ctx, tx, toolCtx, input)
		return updateErr
	})
	if err != nil {
		s.record("agent_update", "error")
		return nil, nil, err
	}
	s.recordMemoryUpdate(toolCtx, event)
	return result, event, nil
}

// UpdateMemoryInStore 在调用方事务内写文档与修订，并返回 memory_updated payload，
// 供父级 fenced Run 事务将记忆写入、修订与 Run 事件原子提交。
func (s *Service) UpdateMemoryInStore(ctx context.Context, tx *repository.Store, toolCtx agentdto.MemoryToolContext, input agentdto.MemoryUpdateInput) (map[string]any, *agentdto.MemoryUpdatedPayload, error) {
	if agentservice.NormalizeMemoryMode(toolCtx.MemoryMode) == agentdto.AgentMemoryModeOff && strings.TrimSpace(toolCtx.MemoryMode) != "" {
		return nil, nil, kernel.BadRequest(agentservice.MemoryDisabledError)
	}
	if len(input.Operations) == 0 {
		return nil, nil, kernel.BadRequest("operations 不能为空")
	}
	if len(input.Operations) > agentservice.MemoryOpsMaxPerCall {
		return nil, nil, kernel.BadRequest(fmt.Sprintf("单次最多 %d 个记忆操作", agentservice.MemoryOpsMaxPerCall))
	}
	reason := ""
	if trimmed := strings.TrimSpace(input.Reason); trimmed != "" {
		if utf8.RuneCountInString(trimmed) > agentservice.MemoryReasonMaxRunes {
			return nil, nil, kernel.BadRequest(fmt.Sprintf("reason 不超过 %d 字", agentservice.MemoryReasonMaxRunes))
		}
		validated, err := agentservice.ValidateMemoryText(trimmed, "reason")
		if err != nil {
			return nil, nil, badRequest(err)
		}
		reason = validated
	}
	ops := make([]agentservice.MemoryOperation, 0, len(input.Operations))
	for _, op := range input.Operations {
		ops = append(ops, agentservice.MemoryOperation{Action: op.Action, ID: op.ID, Section: op.Section, Text: op.Text})
	}
	doc, err := s.ensureDocument(ctx, tx, toolCtx.UserID)
	if err != nil {
		return nil, nil, err
	}
	if existing, found, err := tx.FindMemoryRevisionByCall(ctx, toolCtx.UserID, toolCtx.RunID, toolCtx.CallID); err != nil {
		return nil, nil, err
	} else if found && existing != nil {
		status := "applied"
		if existing.Status == agentdto.AgentMemoryRevisionPending {
			status = "pending_review"
		} else if existing.Status == agentdto.AgentMemoryRevisionRejected {
			status = "unchanged"
		}
		after, _ := decodeSnapshot(existing.AfterJSON)
		changes := decodeChanges(existing.ChangesJSON)
		charCount := agentservice.MemoryCharCount(after.Entries)
		result := memoryUpdateResult(status, existing.ID, existing.Summary, changes, charCount, doc.Capacity, existing.Revision, 0)
		event := &agentdto.MemoryUpdatedPayload{
			Status: status, RevisionID: existing.ID, Summary: existing.Summary, Changes: changes,
			CharCount: charCount, Capacity: doc.Capacity, Revision: existing.Revision,
		}
		return result, event, nil
	}
	if strings.TrimSpace(toolCtx.RunID) != "" {
		callCount, err := tx.CountMemoryRevisionsForRun(ctx, toolCtx.UserID, toolCtx.RunID)
		if err != nil {
			return nil, nil, err
		}
		if callCount >= agentservice.MemoryCallsPerRun {
			return nil, nil, kernel.BadRequest(fmt.Sprintf("本轮修改记忆已达 %d 次上限；需要的修改请合并到一次调用里", agentservice.MemoryCallsPerRun))
		}
	}
	mode := agentservice.NormalizeMemoryMode(doc.Mode)
	if mode == agentdto.AgentMemoryModeOff {
		return nil, nil, kernel.BadRequest(agentservice.MemoryDisabledError)
	}
	entries, err := parseMemoryEntries(doc.EntriesJSON)
	if err != nil {
		return nil, nil, err
	}
	now := nowUTC()
	applyResult, err := agentservice.ApplyMemoryOperations(entries, doc.NextEntrySeq, doc.Capacity, ops, agentdto.AgentMemoryActorAgent, toolCtx.RunID, now)
	if err != nil {
		return nil, nil, badRequest(err)
	}
	summary := reason
	if summary == "" {
		summary = "Agent 更新长期记忆"
	}
	if len(applyResult.Changes) == 0 {
		result := memoryUpdateResult("unchanged", "", "", nil, agentservice.MemoryCharCount(entries), doc.Capacity, doc.Revision, applyResult.Duplicates)
		return result, nil, nil
	}
	beforeJSON := encodeSnapshot(entries, doc.NextEntrySeq)
	afterJSON := encodeSnapshot(applyResult.Entries, applyResult.NextSeq)
	opsRaw, _ := json.Marshal(ops)
	changesJSON := encodeChanges(applyResult.Changes)
	changes := changeViews(applyResult.Changes)
	if mode == agentdto.AgentMemoryModeReview {
		pending, err := tx.CountPendingMemoryRevisions(ctx, doc.UserID)
		if err != nil {
			return nil, nil, err
		}
		if pending >= agentservice.MemoryPendingMax {
			return nil, nil, kernel.Conflict("待确认的记忆修改过多，请先在设置中处理")
		}
		revision := &agentmodel.AgentMemoryRevision{
			ID: uuid.NewString(), UserID: doc.UserID, BaseRevision: doc.Revision, Revision: doc.Revision + 1,
			Actor: agentdto.AgentMemoryActorAgent, RunID: toolCtx.RunID, CallID: toolCtx.CallID,
			Status: agentdto.AgentMemoryRevisionPending, Summary: summary,
			OpsJSON: string(opsRaw), BeforeJSON: beforeJSON, AfterJSON: afterJSON, ChangesJSON: changesJSON, CreatedAt: now,
		}
		if err := tx.CreateMemoryRevision(ctx, revision); err != nil {
			return nil, nil, err
		}
		if err := tx.TrimMemoryRevisions(ctx, doc.UserID, agentservice.MemoryRevisionKeep); err != nil {
			return nil, nil, err
		}
		result := memoryUpdateResult("pending_review", revision.ID, summary, changes, applyResult.CharCount, doc.Capacity, revision.Revision, applyResult.Duplicates)
		event := &agentdto.MemoryUpdatedPayload{
			Status: "pending_review", RevisionID: revision.ID, Summary: summary, Changes: changes,
			CharCount: applyResult.CharCount, Capacity: doc.Capacity, Revision: revision.Revision,
		}
		return result, event, nil
	}
	doc.EntriesJSON = encodeMemoryEntries(applyResult.Entries)
	doc.NextEntrySeq = applyResult.NextSeq
	doc.Revision++
	doc.Hash = agentservice.HashMemoryEntries(applyResult.Entries)
	doc.CharCount = applyResult.CharCount
	doc.UpdatedAt = now
	if err := tx.SaveMemoryDocument(ctx, doc); err != nil {
		return nil, nil, err
	}
	revision := &agentmodel.AgentMemoryRevision{
		ID: uuid.NewString(), UserID: doc.UserID, BaseRevision: doc.Revision - 1, Revision: doc.Revision,
		Actor: agentdto.AgentMemoryActorAgent, RunID: toolCtx.RunID, CallID: toolCtx.CallID,
		Status: agentdto.AgentMemoryRevisionApplied, Summary: summary,
		OpsJSON: string(opsRaw), BeforeJSON: beforeJSON, AfterJSON: afterJSON, ChangesJSON: changesJSON, CreatedAt: now,
	}
	if err := tx.CreateMemoryRevision(ctx, revision); err != nil {
		return nil, nil, err
	}
	if err := tx.TrimMemoryRevisions(ctx, doc.UserID, agentservice.MemoryRevisionKeep); err != nil {
		return nil, nil, err
	}
	result := memoryUpdateResult("applied", revision.ID, summary, changes, applyResult.CharCount, doc.Capacity, revision.Revision, applyResult.Duplicates)
	event := &agentdto.MemoryUpdatedPayload{
		Status: "applied", RevisionID: revision.ID, Summary: summary, Changes: changes,
		CharCount: applyResult.CharCount, Capacity: doc.Capacity, Revision: revision.Revision,
	}
	return result, event, nil
}

func (s *Service) recordMemoryUpdate(toolCtx agentdto.MemoryToolContext, event *agentdto.MemoryUpdatedPayload) {
	status := "ok"
	if event != nil {
		status = event.Status
	}
	s.record("agent_update", status)
	s.logger.Info("agent memory update handled", "user_id", toolCtx.UserID, "run_id", toolCtx.RunID, "status", status, "revision", eventRevision(event))
}

// RecordMemoryUpdate 供父级 fenced 事务提交成功后记录记忆更新结果指标与日志。
func (s *Service) RecordMemoryUpdate(toolCtx agentdto.MemoryToolContext, event *agentdto.MemoryUpdatedPayload) {
	s.recordMemoryUpdate(toolCtx, event)
}

// RecordMemoryUpdateError 供父级 fenced 事务回滚后记录失败指标。
func (s *Service) RecordMemoryUpdateError() {
	s.record("agent_update", "error")
}

func eventRevision(event *agentdto.MemoryUpdatedPayload) int64 {
	if event == nil {
		return 0
	}
	return event.Revision
}

func (s *Service) Revisions(ctx context.Context, userID, status string, limit int) ([]agentdto.MemoryRevisionView, error) {
	views := []agentdto.MemoryRevisionView{}
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		doc, err := s.ensureDocument(ctx, tx, userID)
		if err != nil {
			return err
		}
		revisions, err := tx.ListMemoryRevisions(ctx, userID, status, limit)
		if err != nil {
			return err
		}
		for _, revision := range revisions {
			views = append(views, memoryRevisionView(revision, doc.Revision))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return views, nil
}

func memoryRevisionView(revision agentmodel.AgentMemoryRevision, currentRevision int64) agentdto.MemoryRevisionView {
	canUndo := revision.Status == agentdto.AgentMemoryRevisionApplied && revision.RestoredAt == nil && revision.Revision == currentRevision
	return agentdto.MemoryRevisionView{
		ID: revision.ID, BaseRevision: revision.BaseRevision, Revision: revision.Revision,
		Actor: revision.Actor, RunID: revision.RunID, Status: revision.Status, Summary: revision.Summary,
		Changes: decodeChanges(revision.ChangesJSON), CreatedAt: revision.CreatedAt,
		DecidedAt: revision.DecidedAt, RestoredAt: revision.RestoredAt, CanUndo: canUndo,
	}
}

func (s *Service) Undo(ctx context.Context, userID, revisionID string) (agentdto.MemoryDocumentView, error) {
	revisionID = strings.TrimSpace(revisionID)
	if revisionID == "" {
		return agentdto.MemoryDocumentView{}, kernel.BadRequest("revisionId 不能为空")
	}
	var view agentdto.MemoryDocumentView
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		doc, err := s.ensureDocument(ctx, tx, userID)
		if err != nil {
			return err
		}
		revision, found, err := tx.GetMemoryRevision(ctx, userID, revisionID)
		if err != nil {
			return err
		}
		if !found || revision == nil {
			return kernel.NotFound("记忆修订不存在")
		}
		if revision.Status != agentdto.AgentMemoryRevisionApplied || revision.RestoredAt != nil {
			return conflict("只能撤销已生效且尚未撤销的记忆修改")
		}
		if doc.Revision != revision.Revision {
			return conflict("只能撤销当前最新一次记忆修改；已有后续修改")
		}
		currentEntries, err := parseMemoryEntries(doc.EntriesJSON)
		if err != nil {
			return err
		}
		before, err := decodeSnapshot(revision.BeforeJSON)
		if err != nil {
			return err
		}
		now := nowUTC()
		beforeJSON := encodeSnapshot(currentEntries, doc.NextEntrySeq)
		nextSeq := doc.NextEntrySeq
		if before.NextSeq > nextSeq {
			nextSeq = before.NextSeq
		}
		afterJSON := encodeSnapshot(before.Entries, nextSeq)
		doc.EntriesJSON = encodeMemoryEntries(before.Entries)
		doc.NextEntrySeq = nextSeq
		doc.Revision++
		doc.Hash = agentservice.HashMemoryEntries(before.Entries)
		doc.CharCount = agentservice.MemoryCharCount(before.Entries)
		doc.UpdatedAt = now
		if err := tx.SaveMemoryDocument(ctx, doc); err != nil {
			return err
		}
		revision.RestoredAt = &now
		if err := tx.SaveMemoryRevision(ctx, revision); err != nil {
			return err
		}
		restoreRevision := &agentmodel.AgentMemoryRevision{
			ID: uuid.NewString(), UserID: doc.UserID, BaseRevision: doc.Revision - 1, Revision: doc.Revision,
			Actor: agentdto.AgentMemoryActorRestore, Status: agentdto.AgentMemoryRevisionApplied,
			Summary: "撤销记忆修改", OpsJSON: "[]", BeforeJSON: beforeJSON, AfterJSON: afterJSON, ChangesJSON: "[]", CreatedAt: now,
		}
		if err := tx.CreateMemoryRevision(ctx, restoreRevision); err != nil {
			return err
		}
		if err := tx.TrimMemoryRevisions(ctx, doc.UserID, agentservice.MemoryRevisionKeep); err != nil {
			return err
		}
		view, err = s.documentView(ctx, tx, doc)
		return err
	})
	if err != nil {
		s.record("undo", "error")
		return agentdto.MemoryDocumentView{}, err
	}
	s.record("undo", "ok")
	s.logger.Info("agent memory revision undone", "user_id", userID, "revision_id", revisionID)
	return view, nil
}

func (s *Service) Decide(ctx context.Context, userID, revisionID, decision string) (agentdto.MemoryDocumentView, error) {
	revisionID = strings.TrimSpace(revisionID)
	decision = strings.ToLower(strings.TrimSpace(decision))
	if revisionID == "" {
		return agentdto.MemoryDocumentView{}, kernel.BadRequest("revisionId 不能为空")
	}
	if decision != "approve" && decision != "reject" {
		return agentdto.MemoryDocumentView{}, kernel.BadRequest("decision 必须为 approve 或 reject")
	}
	var view agentdto.MemoryDocumentView
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		doc, err := s.ensureDocument(ctx, tx, userID)
		if err != nil {
			return err
		}
		revision, found, err := tx.GetMemoryRevision(ctx, userID, revisionID)
		if err != nil {
			return err
		}
		if !found || revision == nil {
			return kernel.NotFound("记忆修订不存在")
		}
		if revision.Status != agentdto.AgentMemoryRevisionPending {
			return conflict("该记忆修订已处理")
		}
		now := nowUTC()
		if decision == "reject" {
			revision.Status = agentdto.AgentMemoryRevisionRejected
			revision.DecidedAt = &now
			if err := tx.SaveMemoryRevision(ctx, revision); err != nil {
				return err
			}
			view, err = s.documentView(ctx, tx, doc)
			return err
		}
		if agentservice.NormalizeMemoryMode(doc.Mode) == agentdto.AgentMemoryModeOff {
			return kernel.BadRequest(agentservice.MemoryDisabledError)
		}
		var ops []agentservice.MemoryOperation
		if err := json.Unmarshal([]byte(revision.OpsJSON), &ops); err != nil || len(ops) == 0 {
			return kernel.NewAppError(500, "待确认记忆操作格式无效")
		}
		currentEntries, err := parseMemoryEntries(doc.EntriesJSON)
		if err != nil {
			return err
		}
		applyResult, err := agentservice.ApplyMemoryOperations(currentEntries, doc.NextEntrySeq, doc.Capacity, ops, agentdto.AgentMemoryActorAgent, revision.RunID, now)
		if err != nil {
			return badRequest(err)
		}
		beforeJSON := encodeSnapshot(currentEntries, doc.NextEntrySeq)
		afterJSON := encodeSnapshot(applyResult.Entries, applyResult.NextSeq)
		doc.EntriesJSON = encodeMemoryEntries(applyResult.Entries)
		doc.NextEntrySeq = applyResult.NextSeq
		doc.Revision++
		doc.Hash = agentservice.HashMemoryEntries(applyResult.Entries)
		doc.CharCount = applyResult.CharCount
		doc.UpdatedAt = now
		if err := tx.SaveMemoryDocument(ctx, doc); err != nil {
			return err
		}
		revision.Status = agentdto.AgentMemoryRevisionApplied
		revision.BaseRevision = doc.Revision - 1
		revision.Revision = doc.Revision
		revision.BeforeJSON = beforeJSON
		revision.AfterJSON = afterJSON
		revision.ChangesJSON = encodeChanges(applyResult.Changes)
		revision.DecidedAt = &now
		if err := tx.SaveMemoryRevision(ctx, revision); err != nil {
			return err
		}
		if err := tx.TrimMemoryRevisions(ctx, doc.UserID, agentservice.MemoryRevisionKeep); err != nil {
			return err
		}
		view, err = s.documentView(ctx, tx, doc)
		return err
	})
	if err != nil {
		s.record("decide", "error")
		return agentdto.MemoryDocumentView{}, err
	}
	s.record("decide", decision)
	s.logger.Info("agent memory revision decided", "user_id", userID, "revision_id", revisionID, "decision", decision)
	return view, nil
}

// AdminDocuments 返回管理端用户长期记忆只读分页视图，遵循统一 page/pageSize/total 契约。
func (s *Service) AdminDocuments(ctx context.Context, userID string, page, pageSize int) (agentdto.AdminMemoryDocumentListResponse, error) {
	docs, total, normalizedPage, normalizedPageSize, err := s.store.ListMemoryDocuments(ctx, userID, page, pageSize)
	if err != nil {
		return agentdto.AdminMemoryDocumentListResponse{}, err
	}
	views := make([]agentdto.AdminMemoryDocumentView, 0, len(docs))
	for index := range docs {
		doc := docs[index]
		entries, err := parseMemoryEntries(doc.EntriesJSON)
		if err != nil {
			return agentdto.AdminMemoryDocumentListResponse{}, err
		}
		profiles, err := s.store.ListProfiles(ctx, doc.UserID)
		if err != nil {
			return agentdto.AdminMemoryDocumentListResponse{}, err
		}
		profileLayers := make([]agentdto.AgentProfileLayerView, 0, len(profiles))
		for _, profile := range profiles {
			profileLayers = append(profileLayers, agentdto.AgentProfileLayerView{
				Scope: profile.Scope, CanvasID: profile.CanvasID, Content: profile.Content,
				Revision: profile.Revision, Hash: profile.Hash, UpdatedAt: profile.UpdatedAt,
			})
		}
		pending, err := s.store.CountPendingMemoryRevisions(ctx, doc.UserID)
		if err != nil {
			return agentdto.AdminMemoryDocumentListResponse{}, err
		}
		views = append(views, agentdto.AdminMemoryDocumentView{
			UserID: doc.UserID, Mode: agentservice.NormalizeMemoryMode(doc.Mode), Revision: doc.Revision,
			CharCount: doc.CharCount, Capacity: doc.Capacity, Entries: entries, Profiles: profileLayers,
			UpdatedAt: doc.UpdatedAt, PendingCount: pending,
		})
	}
	return agentdto.AdminMemoryDocumentListResponse{
		Documents: views,
		Total:     total,
		Page:      normalizedPage,
		PageSize:  normalizedPageSize,
	}, nil
}

func (s *Service) DeleteUserData(ctx context.Context, userID string) error {
	return s.store.DeleteUserMemoryData(ctx, userID)
}
