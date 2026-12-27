// Package memory 实现 Agent 长期记忆、分层偏好与历史工作回忆的应用用例。
// 该子包只依赖 dto、领域 service、repository 与平台错误/可观测能力，
// 不得导入父级 application、tools、handler 或 runtime，避免反向耦合。
package memory

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/modules/agent/repository"
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

type Service struct {
	store   *repository.Store
	logger  *slog.Logger
	metrics *observability.Metrics
}

func New(store *repository.Store, logger *slog.Logger, metrics *observability.Metrics) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{store: store, logger: logger, metrics: metrics}
}

func (s *Service) record(action, result string) {
	if s.metrics != nil && s.metrics.AgentMemoryActions != nil {
		s.metrics.AgentMemoryActions.WithLabelValues(action, result).Inc()
	}
}

func badRequest(err error) error {
	if err == nil {
		return nil
	}
	return kernel.BadRequest(err.Error())
}

func conflict(message string) error {
	return kernel.Conflict(message)
}

func nowUTC() time.Time { return time.Now().UTC() }

func (s *Service) ensureDocument(ctx context.Context, tx *repository.Store, userID string) (*agentmodel.AgentMemoryDocument, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, kernel.Unauthorized("未登录或权限不足")
	}
	now := nowUTC()
	if err := tx.EnsureMemoryDocument(ctx, userID, now); err != nil {
		return nil, err
	}
	doc, found, err := tx.GetMemoryDocumentForUpdate(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !found || doc == nil {
		return nil, errors.New("记忆文档创建失败")
	}
	if doc.Revision <= 0 {
		doc.Revision = 1
	}
	if doc.Capacity <= 0 {
		doc.Capacity = agentservice.MemoryDefaultCapacity
	}
	doc.Mode = agentservice.NormalizeMemoryMode(doc.Mode)
	if strings.TrimSpace(doc.EntriesJSON) == "" {
		doc.EntriesJSON = "[]"
	}
	return doc, nil
}

func parseMemoryEntries(raw string) ([]agentdto.AgentMemoryEntry, error) {
	entries := []agentdto.AgentMemoryEntry{}
	if strings.TrimSpace(raw) == "" {
		return entries, nil
	}
	if err := json.Unmarshal([]byte(raw), &entries); err != nil {
		return nil, errors.New("长期记忆条目格式无效")
	}
	if entries == nil {
		entries = []agentdto.AgentMemoryEntry{}
	}
	return entries, nil
}

func encodeMemoryEntries(entries []agentdto.AgentMemoryEntry) string {
	if entries == nil {
		entries = []agentdto.AgentMemoryEntry{}
	}
	raw, _ := json.Marshal(entries)
	return string(raw)
}

func snapshotFromEntries(entries []agentdto.AgentMemoryEntry, nextSeq int64) agentservice.MemorySnapshot {
	if entries == nil {
		entries = []agentdto.AgentMemoryEntry{}
	}
	return agentservice.MemorySnapshot{Entries: entries, NextSeq: nextSeq}
}

func encodeSnapshot(entries []agentdto.AgentMemoryEntry, nextSeq int64) string {
	raw, _ := json.Marshal(snapshotFromEntries(entries, nextSeq))
	return string(raw)
}

func decodeSnapshot(raw string) (agentservice.MemorySnapshot, error) {
	snapshot := agentservice.MemorySnapshot{Entries: []agentdto.AgentMemoryEntry{}}
	if strings.TrimSpace(raw) == "" {
		return snapshot, nil
	}
	if err := json.Unmarshal([]byte(raw), &snapshot); err != nil {
		return agentservice.MemorySnapshot{}, errors.New("记忆修订快照格式无效")
	}
	if snapshot.Entries == nil {
		snapshot.Entries = []agentdto.AgentMemoryEntry{}
	}
	return snapshot, nil
}

func changeViews(changes []agentservice.MemoryChange) []agentdto.MemoryChangeView {
	out := make([]agentdto.MemoryChangeView, 0, len(changes))
	for _, change := range changes {
		out = append(out, agentdto.MemoryChangeView{Kind: change.Kind, ID: change.ID, Section: change.Section, Before: change.Before, After: change.After})
	}
	return out
}

func encodeChanges(changes []agentservice.MemoryChange) string {
	raw, _ := json.Marshal(changeViews(changes))
	return string(raw)
}

func decodeChanges(raw string) []agentdto.MemoryChangeView {
	changes := []agentdto.MemoryChangeView{}
	if strings.TrimSpace(raw) == "" {
		return changes
	}
	_ = json.Unmarshal([]byte(raw), &changes)
	if changes == nil {
		changes = []agentdto.MemoryChangeView{}
	}
	return changes
}

func (s *Service) documentView(ctx context.Context, tx *repository.Store, doc *agentmodel.AgentMemoryDocument) (agentdto.MemoryDocumentView, error) {
	if doc == nil {
		return agentdto.MemoryDocumentView{}, nil
	}
	entries, err := parseMemoryEntries(doc.EntriesJSON)
	if err != nil {
		return agentdto.MemoryDocumentView{}, err
	}
	pending, err := tx.CountPendingMemoryRevisions(ctx, doc.UserID)
	if err != nil {
		return agentdto.MemoryDocumentView{}, err
	}
	return agentdto.MemoryDocumentView{
		Entries: entries, Revision: doc.Revision, Hash: doc.Hash, CharCount: doc.CharCount,
		Capacity: doc.Capacity, Mode: agentservice.NormalizeMemoryMode(doc.Mode),
		PendingCount: pending, UpdatedAt: doc.UpdatedAt,
	}, nil
}

func (s *Service) Document(ctx context.Context, userID string) (agentdto.MemoryDocumentView, error) {
	var view agentdto.MemoryDocumentView
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		doc, err := s.ensureDocument(ctx, tx, userID)
		if err != nil {
			return err
		}
		view, err = s.documentView(ctx, tx, doc)
		return err
	})
	if err != nil {
		return agentdto.MemoryDocumentView{}, err
	}
	return view, nil
}

func (s *Service) SaveEntries(ctx context.Context, userID string, expectedRevision int64, inputs []agentdto.MemoryEntryInput) (agentdto.MemoryDocumentView, error) {
	if expectedRevision < 1 {
		return agentdto.MemoryDocumentView{}, kernel.BadRequest("expectedRevision 无效")
	}
	var view agentdto.MemoryDocumentView
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		doc, err := s.ensureDocument(ctx, tx, userID)
		if err != nil {
			return err
		}
		if doc.Revision != expectedRevision {
			return conflict("长期记忆已被其他操作修改，请刷新后重试")
		}
		existing, err := parseMemoryEntries(doc.EntriesJSON)
		if err != nil {
			return err
		}
		now := nowUTC()
		result, err := agentservice.NormalizeUserEntries(inputs, existing, doc.NextEntrySeq, doc.Capacity, now)
		if err != nil {
			return badRequest(err)
		}
		before := encodeSnapshot(existing, doc.NextEntrySeq)
		after := encodeSnapshot(result.Entries, result.NextSeq)
		doc.EntriesJSON = encodeMemoryEntries(result.Entries)
		doc.NextEntrySeq = result.NextSeq
		doc.Revision++
		doc.Hash = agentservice.HashMemoryEntries(result.Entries)
		doc.CharCount = result.CharCount
		doc.UpdatedAt = now
		if err := tx.SaveMemoryDocument(ctx, doc); err != nil {
			return err
		}
		revision := &agentmodel.AgentMemoryRevision{
			ID: uuid.NewString(), UserID: doc.UserID, BaseRevision: doc.Revision - 1, Revision: doc.Revision,
			Actor: agentdto.AgentMemoryActorUser, Status: agentdto.AgentMemoryRevisionApplied,
			Summary: "用户编辑长期记忆", OpsJSON: "[]", BeforeJSON: before, AfterJSON: after,
			ChangesJSON: encodeChanges(result.Changes), CreatedAt: now,
		}
		if err := tx.CreateMemoryRevision(ctx, revision); err != nil {
			return err
		}
		if err := tx.TrimMemoryRevisions(ctx, doc.UserID, agentservice.MemoryRevisionKeep); err != nil {
			return err
		}
		view, err = s.documentView(ctx, tx, doc)
		return err
	})
	if err != nil {
		s.record("user_edit", "error")
		return agentdto.MemoryDocumentView{}, err
	}
	s.record("user_edit", "ok")
	s.logger.Info("agent memory saved", "user_id", userID, "revision", view.Revision, "entry_count", len(view.Entries))
	return view, nil
}

func (s *Service) UpdateMode(ctx context.Context, userID, mode string) (agentdto.MemoryDocumentView, error) {
	if !agentservice.ValidMemoryMode(mode) {
		return agentdto.MemoryDocumentView{}, kernel.BadRequest("记忆模式无效")
	}
	mode = agentservice.NormalizeMemoryMode(mode)
	var view agentdto.MemoryDocumentView
	err := s.store.Transaction(ctx, func(tx *repository.Store) error {
		doc, err := s.ensureDocument(ctx, tx, userID)
		if err != nil {
			return err
		}
		now := nowUTC()
		if err := tx.UpdateMemoryDocumentMode(ctx, doc.UserID, mode, now); err != nil {
			return err
		}
		doc.Mode = mode
		doc.UpdatedAt = now
		view, err = s.documentView(ctx, tx, doc)
		return err
	})
	if err != nil {
		s.record("mode", "error")
		return agentdto.MemoryDocumentView{}, err
	}
	s.record("mode", "ok")
	s.logger.Info("agent memory mode updated", "user_id", userID, "mode", mode)
	return view, nil
}
