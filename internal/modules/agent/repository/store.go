// Package repository 只负责 agent 相关持久化表的 SQL/GORM 访问，不包含业务状态机或权限判断。
package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/platform/database"
)

const maxUserScopedRunListLimit = 500

type Store struct {
	db *gorm.DB
}

func New(db *gorm.DB) *Store {
	return &Store{db: db}
}

func (s *Store) DB() *gorm.DB { return s.db }

// WithContext 返回绑定指定上下文的仓储副本，确保客户端断连或超时后及时取消在途 SQL。
func (s *Store) WithContext(ctx context.Context) *Store {
	if s == nil || s.db == nil || ctx == nil {
		return s
	}
	return &Store{db: s.db.WithContext(ctx)}
}

func (s *Store) Transaction(ctx context.Context, fn func(tx *Store) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return fn(&Store{db: tx})
	})
}

// WithOptionalTransaction 若调用方已处于数据库事务中则直接复用当前事务，否则开启新事务保证锁与 CAS 原子性。
func (s *Store) WithOptionalTransaction(ctx context.Context, fn func(tx *Store) error) error {
	return withOptionalTransaction(ctx, s.db, func(tx *gorm.DB) error {
		return fn(&Store{db: tx})
	})
}

func (s *Store) CreateRun(ctx context.Context, run *agentdto.AgentRun) error {
	// 新会话 Run 建立前校验该会话未处于删除中/已删除墓碑，彻底禁止复用已删 conversation_id。
	return withOptionalTransaction(ctx, s.db, func(tx *gorm.DB) error {
		if err := ensureConversationNotDeletedTx(ctx, tx, run.UserID, run.ProjectID, run.ConversationID); err != nil {
			return err
		}
		return tx.WithContext(ctx).Create((*agentmodel.AgentRun)(run)).Error
	})
}

// withOptionalTransaction 在调用方已处于事务时直接使用原事务（不另开 savepoint），否则开启事务保证多语句原子性。
func withOptionalTransaction(ctx context.Context, db *gorm.DB, fn func(tx *gorm.DB) error) error {
	if db != nil && db.Statement != nil {
		if _, ok := db.Statement.ConnPool.(gorm.TxCommitter); ok {
			return fn(db)
		}
	}
	return db.WithContext(ctx).Transaction(fn)
}

func (s *Store) GetRun(ctx context.Context, id string) (*agentdto.AgentRun, bool, error) {
	var run agentmodel.AgentRun
	err := s.db.WithContext(ctx).Where("id = ?", strings.TrimSpace(id)).First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out := agentdto.AgentRun(run)
	return &out, true, nil
}

func (s *Store) GetRunForUser(ctx context.Context, userID, id string) (*agentdto.AgentRun, bool, error) {
	var run agentmodel.AgentRun
	err := s.db.WithContext(ctx).Where("id = ? AND user_id = ?", strings.TrimSpace(id), strings.TrimSpace(userID)).First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out := agentdto.AgentRun(run)
	return &out, true, nil
}

func (s *Store) FindRunByIdempotency(ctx context.Context, userID, key string) (*agentdto.AgentRun, bool, error) {
	var run agentmodel.AgentRun
	err := s.db.WithContext(ctx).Where("user_id = ? AND idempotency_key = ?", strings.TrimSpace(userID), strings.TrimSpace(key)).First(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out := agentdto.AgentRun(run)
	return &out, true, nil
}

func (s *Store) ListRunsByConversation(ctx context.Context, userID, projectID, conversationID string, limit int) ([]agentdto.AgentRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	query := s.db.WithContext(ctx).Where("user_id = ?", strings.TrimSpace(userID))
	if projectID != "" {
		query = query.Where("project_id = ?", strings.TrimSpace(projectID))
	}
	if conversationID != "" {
		query = query.Where("conversation_id = ?", strings.TrimSpace(conversationID))
	}
	var runs []agentmodel.AgentRun
	err := query.Order("created_at DESC").Limit(limit).Find(&runs).Error
	return runsToDTO(runs), err
}

// CountRunsByStatus 统计指定状态的 Run 数量，用于刷新活跃 Run Gauge。
func (s *Store) CountRunsByStatus(ctx context.Context, statuses []string) (map[string]int64, error) {
	if len(statuses) == 0 {
		return map[string]int64{}, nil
	}
	type row struct {
		Status string
		Count  int64
	}
	var rows []row
	if err := s.db.WithContext(ctx).Model(&agentmodel.AgentRun{}).
		Select("status, count(*) AS count").Where("status IN ?", statuses).Group("status").Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := map[string]int64{}
	for _, item := range rows {
		out[item.Status] = item.Count
	}
	return out, nil
}

func (s *Store) ListActiveRuns(ctx context.Context, limit int) ([]agentdto.AgentRun, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	var runs []agentmodel.AgentRun
	err := s.db.WithContext(ctx).
		Where("status IN ?", []string{agentdto.RunStatusQueued, agentdto.RunStatusRunning}).
		Order("created_at ASC").Limit(limit).Find(&runs).Error
	return runsToDTO(runs), err
}

// UpdateRunCAS 按 revision 做乐观并发更新；updates 必须包含 revision 与新字段。
func (s *Store) UpdateRunCAS(ctx context.Context, id string, expectedRevision int64, updates map[string]any) (bool, error) {
	tx := s.db.WithContext(ctx).Model(&agentmodel.AgentRun{}).
		Where("id = ? AND revision = ?", strings.TrimSpace(id), expectedRevision).
		Updates(updates)
	if tx.Error != nil {
		return false, tx.Error
	}
	return tx.RowsAffected > 0, nil
}

// UpdateRunFenced 要求 lease_owner + lease_epoch 与数据库当前值一致，拒绝旧实例迟到写入。
func (s *Store) UpdateRunFenced(ctx context.Context, id string, expectedRevision int64, owner string, epoch int64, updates map[string]any) (bool, error) {
	tx := s.db.WithContext(ctx).Model(&agentmodel.AgentRun{}).
		Where("id = ? AND revision = ? AND lease_owner = ? AND lease_epoch = ?", strings.TrimSpace(id), expectedRevision, strings.TrimSpace(owner), epoch).
		Updates(updates)
	if tx.Error != nil {
		return false, tx.Error
	}
	return tx.RowsAffected > 0, nil
}

// ClaimRunLease 以条件 UPDATE 抢占过期租约或 queued Run，递增 fencing epoch。
func (s *Store) ClaimRunLease(ctx context.Context, id, owner string, now time.Time, ttl time.Duration, nextStatus string) (*agentdto.AgentRun, bool, error) {
	var claimed *agentdto.AgentRun
	found := false
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		store := &Store{db: tx}
		run, exists, err := store.GetRun(ctx, id)
		if err != nil || !exists {
			return err
		}
		if run.Status != agentdto.RunStatusQueued && run.Status != agentdto.RunStatusRunning {
			return nil
		}
		if run.LeaseOwner != "" && run.LeaseExpiresAt != nil && run.LeaseExpiresAt.After(now) && run.LeaseEpoch > 0 {
			return nil
		}
		epoch := run.LeaseEpoch + 1
		expires := now.Add(ttl)
		started := now
		updates := map[string]any{
			"status":           nextStatus,
			"lease_owner":      owner,
			"lease_epoch":      epoch,
			"lease_expires_at": expires,
			"heartbeat_at":     now,
			"owner_started_at": started,
			"revision":         run.Revision + 1,
			"updated_at":       now,
		}
		res := tx.WithContext(ctx).Model(&agentmodel.AgentRun{}).
			Where("id = ? AND revision = ? AND status IN ?", run.ID, run.Revision, []string{agentdto.RunStatusQueued, agentdto.RunStatusRunning}).
			Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		loaded, ok, err := store.GetRun(ctx, run.ID)
		if err != nil || !ok {
			return err
		}
		claimed = loaded
		found = true
		return nil
	})
	return claimed, found, err
}

// RenewRunLease 续租；lease_owner/epoch 不匹配时返回 false，调用方必须停止本地 Node。
func (s *Store) RenewRunLease(ctx context.Context, id, owner string, epoch int64, expiresAt, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.AgentRun{}).
		Where("id = ? AND lease_owner = ? AND lease_epoch = ? AND status IN ?", strings.TrimSpace(id), strings.TrimSpace(owner), epoch, []string{agentdto.RunStatusQueued, agentdto.RunStatusRunning}).
		Updates(map[string]any{"lease_expires_at": expiresAt, "heartbeat_at": now, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected > 0, nil
}

// ReleaseRunLease 释放本地租约但保留运行状态（优雅关停时由新实例接管恢复）。
func (s *Store) ReleaseRunLease(ctx context.Context, id, owner string, epoch int64) error {
	return s.db.WithContext(ctx).Model(&agentmodel.AgentRun{}).
		Where("id = ? AND lease_owner = ? AND lease_epoch = ? AND status IN ?", strings.TrimSpace(id), strings.TrimSpace(owner), epoch, []string{agentdto.RunStatusQueued, agentdto.RunStatusRunning}).
		Updates(map[string]any{"lease_owner": "", "lease_expires_at": nil, "updated_at": time.Now().UTC()}).Error
}

func (s *Store) CreatePiSession(ctx context.Context, session *agentmodel.AgentPiSession) error {
	return s.db.WithContext(ctx).Create(session).Error
}

func (s *Store) LatestPiSessionByConversation(ctx context.Context, userID, projectID, conversationID string) (*agentmodel.AgentPiSession, bool, error) {
	var session agentmodel.AgentPiSession
	err := s.db.WithContext(ctx).
		Where("conversation_id = ? AND run_id IN (?)", strings.TrimSpace(conversationID), s.db.WithContext(ctx).Model(&agentmodel.AgentRun{}).Select("id").Where("user_id = ? AND project_id = ? AND conversation_id = ?", userID, projectID, conversationID)).
		Order("created_at DESC, revision DESC, id DESC").First(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &session, true, nil
}

func (s *Store) LatestPiSessionByRun(ctx context.Context, runID string) (*agentmodel.AgentPiSession, bool, error) {
	var session agentmodel.AgentPiSession
	err := s.db.WithContext(ctx).Where("run_id = ?", strings.TrimSpace(runID)).Order("revision DESC").First(&session).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &session, true, nil
}

// SetRunWaitingPointer 在等待登记事务内设置 Run 当前唯一阻塞指针；不改变终态。
func (s *Store) SetRunWaitingPointer(ctx context.Context, runID, waitingCallID string, now time.Time) (bool, error) {
	res := s.db.WithContext(ctx).Model(&agentmodel.AgentRun{}).
		Where("id = ? AND status IN ?", strings.TrimSpace(runID), []string{
			agentdto.RunStatusQueued, agentdto.RunStatusRunning, agentdto.RunStatusWaitingInput, agentdto.RunStatusWaitingApproval,
		}).
		Updates(map[string]any{"waiting_call_id": waitingCallID, "updated_at": now})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (s *Store) ListTerminalRunsBefore(ctx context.Context, before time.Time, limit int) ([]agentdto.AgentRun, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	var runs []agentmodel.AgentRun
	err := s.db.WithContext(ctx).
		Where("status IN ? AND updated_at < ?", []string{agentdto.RunStatusCompleted, agentdto.RunStatusFailed, agentdto.RunStatusCancelled}, before).
		Order("updated_at ASC").Limit(limit).Find(&runs).Error
	return runsToDTO(runs), err
}

// ClearRunState 清理归档 Run 的正文状态（保留最小审计摘要）。
func (s *Store) ClearRunState(ctx context.Context, runIDs []string) error {
	if len(runIDs) == 0 {
		return nil
	}
	return s.db.WithContext(ctx).Model(&agentmodel.AgentRun{}).Where("id IN ?", runIDs).
		Updates(map[string]any{"state_json": "", "updated_at": time.Now().UTC()}).Error
}

// ListActiveRunsByUserScope 返回某用户匹配 project/conversation 范围的 queued/running Run（空条件表示不限）。
func (s *Store) ListActiveRunsByUserScope(ctx context.Context, userID, projectID, conversationID string) ([]agentdto.AgentRun, error) {
	query := s.db.WithContext(ctx).
		Where("user_id = ? AND status IN ?", strings.TrimSpace(userID), []string{agentdto.RunStatusQueued, agentdto.RunStatusRunning})
	if strings.TrimSpace(projectID) != "" {
		query = query.Where("project_id = ?", strings.TrimSpace(projectID))
	}
	if strings.TrimSpace(conversationID) != "" {
		query = query.Where("conversation_id = ?", strings.TrimSpace(conversationID))
	}
	var runs []agentmodel.AgentRun
	err := query.Order("created_at ASC").Limit(maxUserScopedRunListLimit).Find(&runs).Error
	return runsToDTO(runs), err
}

// ListOpenRunsByUser 返回某用户全部非终态 Run（排队/运行/等待输入/等待审批），按创建时间升序。
func (s *Store) ListOpenRunsByUser(ctx context.Context, userID string) ([]agentdto.AgentRun, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, nil
	}
	var runs []agentmodel.AgentRun
	err := s.db.WithContext(ctx).
		Where("user_id = ? AND status IN ?", userID, []string{
			agentdto.RunStatusQueued, agentdto.RunStatusRunning,
			agentdto.RunStatusWaitingInput, agentdto.RunStatusWaitingApproval,
		}).
		Order("created_at ASC").Limit(maxUserScopedRunListLimit).Find(&runs).Error
	return runsToDTO(runs), err
}

func isUniqueViolation(err error) bool {
	return database.IsUniqueViolation(err)
}
