// Package memory 实现 Agent 长期记忆、分层偏好与历史工作回忆的应用用例。
// 该子包只依赖 dto、model、领域 service 与本包窄 Store 接口，
// 禁止导入父级 application、repository、gorm、handler 或 runtime，避免反向耦合。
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
	agentservice "mfncanvas/internal/modules/agent/service"
	"mfncanvas/internal/platform/kernel"
	"mfncanvas/internal/platform/observability"
)

// Service 提供长期记忆、分层偏好与历史工作回忆用例。
type Service struct {
	store        Store
	canvasAccess agentdto.CanvasAccessPort
	logger       *slog.Logger
	metrics      *observability.Metrics
}

// New 构造 memory.Service；可选传入窄 CanvasAccessPort 用于画布级偏好归属校验。
func New(store Store, logger *slog.Logger, metrics *observability.Metrics, canvasAccess ...agentdto.CanvasAccessPort) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	var access agentdto.CanvasAccessPort
	if len(canvasAccess) > 0 {
		access = canvasAccess[0]
	}
	return &Service{store: store, canvasAccess: access, logger: logger, metrics: metrics}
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

func normalizeDocumentDefaults(userID string, doc *agentmodel.AgentMemoryDocument) *agentmodel.AgentMemoryDocument {
	if doc == nil {
		return &agentmodel.AgentMemoryDocument{
			UserID:      userID,
			EntriesJSON: "[]",
			Revision:    1,
			Mode:        agentdto.AgentMemoryModeAuto,
			Capacity:    agentservice.MemoryDefaultCapacity,
		}
	}
	copied := *doc
	if copied.Revision <= 0 {
		copied.Revision = 1
	}
	if copied.Capacity <= 0 {
		copied.Capacity = agentservice.MemoryDefaultCapacity
	}
	copied.Mode = agentservice.NormalizeMemoryMode(copied.Mode)
	if strings.TrimSpace(copied.EntriesJSON) == "" {
		copied.EntriesJSON = "[]"
	}
	return &copied
}

// readDocument 无锁读取用户记忆文档；不存在时返回默认内存快照而不触发写锁或建行。
func (s *Service) readDocument(ctx context.Context, userID string) (*agentmodel.AgentMemoryDocument, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, kernel.Unauthorized("未登录或权限不足")
	}
	doc, found, err := s.store.GetMemoryDocument(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !found || doc == nil {
		return normalizeDocumentDefaults(userID, nil), nil
	}
	return normalizeDocumentDefaults(userID, doc), nil
}

// ensureDocument 在写事务内确保记忆文档存在并加 FOR UPDATE 行锁。
func (s *Service) ensureDocument(ctx context.Context, tx Store, userID string) (*agentmodel.AgentMemoryDocument, error) {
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
	return normalizeDocumentDefaults(userID, doc), nil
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

func (s *Service) documentView(ctx context.Context, reader Store, doc *agentmodel.AgentMemoryDocument) (agentdto.MemoryDocumentView, error) {
	if doc == nil {
		return agentdto.MemoryDocumentView{}, nil
	}
	entries, err := parseMemoryEntries(doc.EntriesJSON)
	if err != nil {
		return agentdto.MemoryDocumentView{}, err
	}
	pending, err := reader.CountPendingMemoryRevisions(ctx, doc.UserID)
	if err != nil {
		return agentdto.MemoryDocumentView{}, err
	}
	return agentdto.MemoryDocumentView{
		Entries: entries, Revision: doc.Revision, Hash: doc.Hash, CharCount: doc.CharCount,
		Capacity: doc.Capacity, Mode: agentservice.NormalizeMemoryMode(doc.Mode),
		PendingCount: pending, UpdatedAt: doc.UpdatedAt,
	}, nil
}

// Document 无锁读取用户长期记忆视图；未建行时返回默认空文档视图，不触发写锁。
func (s *Service) Document(ctx context.Context, userID string) (agentdto.MemoryDocumentView, error) {
	doc, err := s.readDocument(ctx, userID)
	if err != nil {
		return agentdto.MemoryDocumentView{}, err
	}
	return s.documentView(ctx, s.store, doc)
}

// validateUniqueUserEntryIDs 校验用户输入条目中不得出现重复的非空 ID。
func validateUniqueUserEntryIDs(inputs []agentdto.MemoryEntryInput) error {
	seenIDs := make(map[string]struct{}, len(inputs))
	for _, input := range inputs {
		id := strings.TrimSpace(input.ID)
		if id == "" {
			continue
		}
		if _, dup := seenIDs[id]; dup {
			return kernel.BadRequest("存在重复记忆条目 ID：" + id)
		}
		seenIDs[id] = struct{}{}
	}
	return nil
}

// SaveEntries 保存用户在设置页提交的完整长期记忆列表，按 expectedRevision 乐观锁校验。
func (s *Service) SaveEntries(ctx context.Context, userID string, expectedRevision int64, inputs []agentdto.MemoryEntryInput) (agentdto.MemoryDocumentView, error) {
	if expectedRevision < 1 {
		return agentdto.MemoryDocumentView{}, kernel.BadRequest("expectedRevision 无效")
	}
	if err := validateUniqueUserEntryIDs(inputs); err != nil {
		s.record("user_edit", "error")
		return agentdto.MemoryDocumentView{}, err
	}
	var view agentdto.MemoryDocumentView
	err := s.store.Transaction(ctx, func(tx Store) error {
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

// UpdateMode 切换长期记忆模式（auto / review / off）。
func (s *Service) UpdateMode(ctx context.Context, userID, mode string) (agentdto.MemoryDocumentView, error) {
	if !agentservice.ValidMemoryMode(mode) {
		return agentdto.MemoryDocumentView{}, kernel.BadRequest("记忆模式无效")
	}
	mode = agentservice.NormalizeMemoryMode(mode)
	var view agentdto.MemoryDocumentView
	err := s.store.Transaction(ctx, func(tx Store) error {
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
