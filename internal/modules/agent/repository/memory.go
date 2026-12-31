package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
)

func (s *Store) EnsureMemoryDocument(ctx context.Context, userID string, now time.Time) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return errors.New("userID 不能为空")
	}
	item := &agentmodel.AgentMemoryDocument{
		UserID: userID, EntriesJSON: "[]", NextEntrySeq: 0, Revision: 1, Hash: "",
		CharCount: 0, Mode: agentdto.AgentMemoryModeAuto, Capacity: 5000, CreatedAt: now, UpdatedAt: now,
	}
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoNothing: true,
	}).Create(item).Error
}

func (s *Store) GetMemoryDocumentForUpdate(ctx context.Context, userID string) (*agentmodel.AgentMemoryDocument, bool, error) {
	var doc agentmodel.AgentMemoryDocument
	err := s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ?", strings.TrimSpace(userID)).First(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &doc, true, nil
}

func (s *Store) GetMemoryDocument(ctx context.Context, userID string) (*agentmodel.AgentMemoryDocument, bool, error) {
	var doc agentmodel.AgentMemoryDocument
	err := s.db.WithContext(ctx).Where("user_id = ?", strings.TrimSpace(userID)).First(&doc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &doc, true, nil
}

func (s *Store) SaveMemoryDocument(ctx context.Context, doc *agentmodel.AgentMemoryDocument) error {
	if doc == nil {
		return errors.New("记忆文档不能为空")
	}
	return s.db.WithContext(ctx).Model(&agentmodel.AgentMemoryDocument{}).
		Where("user_id = ?", doc.UserID).
		Updates(map[string]any{
			"entries_json": doc.EntriesJSON, "next_entry_seq": doc.NextEntrySeq,
			"revision": doc.Revision, "hash": doc.Hash, "char_count": doc.CharCount,
			"mode": doc.Mode, "capacity": doc.Capacity, "updated_at": doc.UpdatedAt,
		}).Error
}

func (s *Store) UpdateMemoryDocumentMode(ctx context.Context, userID, mode string, now time.Time) error {
	return s.db.WithContext(ctx).Model(&agentmodel.AgentMemoryDocument{}).
		Where("user_id = ?", strings.TrimSpace(userID)).
		Updates(map[string]any{"mode": mode, "updated_at": now}).Error
}

func (s *Store) CreateMemoryRevision(ctx context.Context, revision *agentmodel.AgentMemoryRevision) error {
	if revision == nil {
		return errors.New("记忆修订不能为空")
	}
	return s.db.WithContext(ctx).Create(revision).Error
}

func (s *Store) SaveMemoryRevision(ctx context.Context, revision *agentmodel.AgentMemoryRevision) error {
	if revision == nil {
		return errors.New("记忆修订不能为空")
	}
	return s.db.WithContext(ctx).Model(&agentmodel.AgentMemoryRevision{}).
		Where("id = ? AND user_id = ?", revision.ID, revision.UserID).
		Updates(map[string]any{
			"base_revision": revision.BaseRevision, "revision": revision.Revision,
			"status": revision.Status, "summary": revision.Summary,
			"before_json": revision.BeforeJSON, "after_json": revision.AfterJSON,
			"changes_json": revision.ChangesJSON, "decided_at": revision.DecidedAt,
			"restored_at": revision.RestoredAt,
		}).Error
}

func (s *Store) GetMemoryRevision(ctx context.Context, userID, id string) (*agentmodel.AgentMemoryRevision, bool, error) {
	var revision agentmodel.AgentMemoryRevision
	err := s.db.WithContext(ctx).Where("id = ? AND user_id = ?", strings.TrimSpace(id), strings.TrimSpace(userID)).First(&revision).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &revision, true, nil
}

func (s *Store) FindMemoryRevisionByCall(ctx context.Context, userID, runID, callID string) (*agentmodel.AgentMemoryRevision, bool, error) {
	if strings.TrimSpace(runID) == "" || strings.TrimSpace(callID) == "" {
		return nil, false, nil
	}
	var revision agentmodel.AgentMemoryRevision
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND run_id = ? AND call_id = ?", strings.TrimSpace(userID), strings.TrimSpace(runID), strings.TrimSpace(callID)).
		Order("created_at DESC").First(&revision).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &revision, true, nil
}

func (s *Store) ListMemoryRevisions(ctx context.Context, userID, status string, limit int) ([]agentmodel.AgentMemoryRevision, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := s.db.WithContext(ctx).Where("user_id = ?", strings.TrimSpace(userID))
	if strings.TrimSpace(status) != "" {
		query = query.Where("status = ?", strings.TrimSpace(status))
	}
	var revisions []agentmodel.AgentMemoryRevision
	err := query.Order("created_at DESC").Order("id DESC").Limit(limit).Find(&revisions).Error
	return revisions, err
}

func (s *Store) CountPendingMemoryRevisions(ctx context.Context, userID string) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&agentmodel.AgentMemoryRevision{}).
		Where("user_id = ? AND status = ?", strings.TrimSpace(userID), agentdto.AgentMemoryRevisionPending).
		Count(&count).Error
	return count, err
}

func (s *Store) CountMemoryRevisionsForRun(ctx context.Context, userID, runID string) (int64, error) {
	var count int64
	err := s.db.WithContext(ctx).Model(&agentmodel.AgentMemoryRevision{}).
		Where("user_id = ? AND run_id = ? AND actor = ?", strings.TrimSpace(userID), strings.TrimSpace(runID), agentdto.AgentMemoryActorAgent).
		Count(&count).Error
	return count, err
}

func (s *Store) TrimMemoryRevisions(ctx context.Context, userID string, keep int) error {
	if keep <= 0 {
		keep = 100
	}
	uid := strings.TrimSpace(userID)
	var ids []string
	if err := s.db.WithContext(ctx).Model(&agentmodel.AgentMemoryRevision{}).
		Where("user_id = ? AND status <> ?", uid, agentdto.AgentMemoryRevisionPending).
		Order("created_at DESC").Order("id DESC").Limit(keep).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return s.db.WithContext(ctx).
		Where("user_id = ? AND status <> ? AND id NOT IN ?", uid, agentdto.AgentMemoryRevisionPending, ids).
		Delete(&agentmodel.AgentMemoryRevision{}).Error
}

func (s *Store) GetProfile(ctx context.Context, userID, scope, canvasID string) (*agentmodel.AgentProfile, bool, error) {
	var profile agentmodel.AgentProfile
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND scope = ? AND canvas_id = ?", strings.TrimSpace(userID), strings.TrimSpace(scope), strings.TrimSpace(canvasID)).
		First(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &profile, true, nil
}

func (s *Store) GetProfileForUpdate(ctx context.Context, userID, scope, canvasID string) (*agentmodel.AgentProfile, bool, error) {
	var profile agentmodel.AgentProfile
	err := s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND scope = ? AND canvas_id = ?", strings.TrimSpace(userID), strings.TrimSpace(scope), strings.TrimSpace(canvasID)).
		First(&profile).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &profile, true, nil
}

func (s *Store) CreateProfile(ctx context.Context, profile *agentmodel.AgentProfile) error {
	if profile == nil {
		return errors.New("Profile 不能为空")
	}
	return s.db.WithContext(ctx).Create(profile).Error
}

func (s *Store) SaveProfile(ctx context.Context, profile *agentmodel.AgentProfile) error {
	if profile == nil {
		return errors.New("Profile 不能为空")
	}
	return s.db.WithContext(ctx).Model(&agentmodel.AgentProfile{}).
		Where("id = ? AND user_id = ?", profile.ID, profile.UserID).
		Updates(map[string]any{"content": profile.Content, "revision": profile.Revision, "hash": profile.Hash, "updated_at": profile.UpdatedAt}).Error
}

func (s *Store) ListProfiles(ctx context.Context, userID string) ([]agentmodel.AgentProfile, error) {
	var profiles []agentmodel.AgentProfile
	err := s.db.WithContext(ctx).Where("user_id = ?", strings.TrimSpace(userID)).Order("scope ASC, canvas_id ASC").Limit(500).Find(&profiles).Error
	return profiles, err
}

func (s *Store) CreateRunContext(ctx context.Context, runCtx *agentmodel.AgentRunContext) error {
	if runCtx == nil {
		return errors.New("Run 上下文不能为空")
	}
	return s.db.WithContext(ctx).Create(runCtx).Error
}

func (s *Store) GetRunContext(ctx context.Context, runID string) (*agentmodel.AgentRunContext, bool, error) {
	var runCtx agentmodel.AgentRunContext
	err := s.db.WithContext(ctx).Where("run_id = ?", strings.TrimSpace(runID)).First(&runCtx).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &runCtx, true, nil
}

func (s *Store) ListRecentCompletedRuns(ctx context.Context, userID, excludeRunID string, limit int) ([]agentdto.AgentRun, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	query := s.db.WithContext(ctx).Where("user_id = ? AND status = ?", strings.TrimSpace(userID), agentdto.RunStatusCompleted)
	if strings.TrimSpace(excludeRunID) != "" {
		query = query.Where("id <> ?", strings.TrimSpace(excludeRunID))
	}
	var runs []agentmodel.AgentRun
	err := query.Order("completed_at DESC").Order("created_at DESC").Limit(limit).Find(&runs).Error
	return runsToDTO(runs), err
}

// ListMemoryDocuments 按更新时间倒序分页查询用户长期记忆文档，返回当前页数据、总数及规范化页码/页大小。
func (s *Store) ListMemoryDocuments(ctx context.Context, userID string, page, pageSize int) ([]agentmodel.AgentMemoryDocument, int64, int, int, error) {
	if page < 1 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 20
	}
	if pageSize > 200 {
		pageSize = 200
	}
	query := s.db.WithContext(ctx).Model(&agentmodel.AgentMemoryDocument{})
	if trimmed := strings.TrimSpace(userID); trimmed != "" {
		query = query.Where("user_id = ?", trimmed)
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, page, pageSize, err
	}
	var docs []agentmodel.AgentMemoryDocument
	offset := (page - 1) * pageSize
	err := query.Order("updated_at DESC").Order("user_id ASC").Offset(offset).Limit(pageSize).Find(&docs).Error
	return docs, total, page, pageSize, err
}

// DeleteUserMemoryData 清理账号注销时的记忆/偏好/Run 上下文数据；不删除其他用户数据。
func (s *Store) DeleteUserMemoryData(ctx context.Context, userID string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return errors.New("userID 不能为空")
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var runIDs []string
		if err := tx.Model(&agentmodel.AgentRun{}).Where("user_id = ?", userID).Pluck("id", &runIDs).Error; err != nil {
			return err
		}
		if len(runIDs) > 0 {
			if err := deleteByIDBatches(runIDs, func(batch []string) error {
				return tx.Where("run_id IN ?", batch).Delete(&agentmodel.AgentRunContext{}).Error
			}); err != nil {
				return err
			}
		}
		if err := tx.Where("user_id = ?", userID).Delete(&agentmodel.AgentCanvasMemorySettings{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", userID).Delete(&agentmodel.AgentMemoryCandidate{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", userID).Delete(&agentmodel.AgentProfile{}).Error; err != nil {
			return err
		}
		if err := tx.Where("user_id = ?", userID).Delete(&agentmodel.AgentMemoryRevision{}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", userID).Delete(&agentmodel.AgentMemoryDocument{}).Error
	})
}

// DeleteRunContexts 随会话/归档清理删除对应 Run 冻结上下文。
func (s *Store) DeleteRunContexts(ctx context.Context, runIDs []string) error {
	return deleteByIDBatches(runIDs, func(batch []string) error {
		return s.db.WithContext(ctx).Where("run_id IN ?", batch).Delete(&agentmodel.AgentRunContext{}).Error
	})
}

// GetCanvasMemorySettings 无锁读取指定画布的记忆治理三开关配置。
func (s *Store) GetCanvasMemorySettings(ctx context.Context, userID, canvasID string) (*agentmodel.AgentCanvasMemorySettings, bool, error) {
	var row agentmodel.AgentCanvasMemorySettings
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND canvas_id = ?", strings.TrimSpace(userID), strings.TrimSpace(canvasID)).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &row, true, nil
}

// GetCanvasMemorySettingsForUpdate 在写事务内锁定指定画布的记忆治理三开关配置。
func (s *Store) GetCanvasMemorySettingsForUpdate(ctx context.Context, userID, canvasID string) (*agentmodel.AgentCanvasMemorySettings, bool, error) {
	var row agentmodel.AgentCanvasMemorySettings
	err := s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND canvas_id = ?", strings.TrimSpace(userID), strings.TrimSpace(canvasID)).
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &row, true, nil
}

func (s *Store) CreateCanvasMemorySettings(ctx context.Context, row *agentmodel.AgentCanvasMemorySettings) error {
	if row == nil {
		return errors.New("画布记忆治理配置不能为空")
	}
	// 使用显式 map 插入，彻底避免 GORM 针对带 default:true 标签的 struct 布尔字段跳过 false 零值。
	return s.db.WithContext(ctx).Model(&agentmodel.AgentCanvasMemorySettings{}).Create(map[string]any{
		"id":                          row.ID,
		"user_id":                     row.UserID,
		"canvas_id":                   row.CanvasID,
		"candidate_cards_enabled":     row.CandidateCardsEnabled,
		"canvas_profile_enabled":      row.CanvasProfileEnabled,
		"cross_canvas_recall_enabled": row.CrossCanvasRecallEnabled,
		"revision":                    row.Revision,
		"created_at":                  row.CreatedAt,
		"updated_at":                  row.UpdatedAt,
	}).Error
}

func (s *Store) SaveCanvasMemorySettings(ctx context.Context, row *agentmodel.AgentCanvasMemorySettings) error {
	if row == nil {
		return errors.New("画布记忆治理配置不能为空")
	}
	return s.db.WithContext(ctx).Model(&agentmodel.AgentCanvasMemorySettings{}).
		Where("id = ? AND user_id = ?", row.ID, row.UserID).
		Updates(map[string]any{
			"candidate_cards_enabled":     row.CandidateCardsEnabled,
			"canvas_profile_enabled":      row.CanvasProfileEnabled,
			"cross_canvas_recall_enabled": row.CrossCanvasRecallEnabled,
			"revision":                    row.Revision,
			"updated_at":                  row.UpdatedAt,
		}).Error
}

// ListMemoryCandidates 查询指定画布按状态过滤的记忆候选列表（按创建时间倒序）。
func (s *Store) ListMemoryCandidates(ctx context.Context, userID, canvasID, status string, limit int) ([]agentmodel.AgentMemoryCandidate, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	query := s.db.WithContext(ctx).
		Where("user_id = ? AND canvas_id = ?", strings.TrimSpace(userID), strings.TrimSpace(canvasID))
	if trimmed := strings.TrimSpace(status); trimmed != "" {
		query = query.Where("status = ?", trimmed)
	}
	var rows []agentmodel.AgentMemoryCandidate
	err := query.Order("created_at DESC").Order("id DESC").Limit(limit).Find(&rows).Error
	return rows, err
}

// ListMemoryCandidatesForUpdateByIDs 在写事务内锁定指定画布待确认候选行。
func (s *Store) ListMemoryCandidatesForUpdateByIDs(ctx context.Context, userID, canvasID string, ids []string) ([]agentmodel.AgentMemoryCandidate, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var rows []agentmodel.AgentMemoryCandidate
	err := s.db.WithContext(ctx).Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ? AND canvas_id = ? AND status = ? AND id IN ?",
			strings.TrimSpace(userID), strings.TrimSpace(canvasID), agentdto.MemoryCandidateStatusPending, ids).
		Order("created_at ASC").Order("id ASC").
		Find(&rows).Error
	return rows, err
}

// ListMemoryCandidateFingerprints 返回指定画布在给定状态集合下已存在的全部去重指纹。
func (s *Store) ListMemoryCandidateFingerprints(ctx context.Context, userID, canvasID string, statuses []string) ([]string, error) {
	if len(statuses) == 0 {
		return nil, nil
	}
	var fps []string
	err := s.db.WithContext(ctx).Model(&agentmodel.AgentMemoryCandidate{}).
		Where("user_id = ? AND canvas_id = ? AND status IN ?",
			strings.TrimSpace(userID), strings.TrimSpace(canvasID), statuses).
		Pluck("fingerprint", &fps).Error
	return fps, err
}

func (s *Store) CreateMemoryCandidates(ctx context.Context, items []agentmodel.AgentMemoryCandidate) error {
	if len(items) == 0 {
		return nil
	}
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&items).Error
}

func (s *Store) UpdateMemoryCandidatesStatus(ctx context.Context, userID, canvasID string, ids []string, status string, decidedAt time.Time) error {
	if len(ids) == 0 {
		return nil
	}
	return s.db.WithContext(ctx).Model(&agentmodel.AgentMemoryCandidate{}).
		Where("user_id = ? AND canvas_id = ? AND id IN ?",
			strings.TrimSpace(userID), strings.TrimSpace(canvasID), ids).
		Updates(map[string]any{"status": status, "decided_at": decidedAt}).Error
}

// TrimPendingMemoryCandidates 保留指定画布最新 keep 条待确认候选，自动淘汰超出的最旧未决项。
func (s *Store) TrimPendingMemoryCandidates(ctx context.Context, userID, canvasID string, keep int) error {
	if keep <= 0 {
		keep = 12
	}
	uid := strings.TrimSpace(userID)
	cid := strings.TrimSpace(canvasID)
	var keepIDs []string
	if err := s.db.WithContext(ctx).Model(&agentmodel.AgentMemoryCandidate{}).
		Where("user_id = ? AND canvas_id = ? AND status = ?", uid, cid, agentdto.MemoryCandidateStatusPending).
		Order("created_at DESC").Order("id DESC").Limit(keep).Pluck("id", &keepIDs).Error; err != nil {
		return err
	}
	if len(keepIDs) == 0 {
		return nil
	}
	return s.db.WithContext(ctx).
		Where("user_id = ? AND canvas_id = ? AND status = ? AND id NOT IN ?", uid, cid, agentdto.MemoryCandidateStatusPending, keepIDs).
		Delete(&agentmodel.AgentMemoryCandidate{}).Error
}
