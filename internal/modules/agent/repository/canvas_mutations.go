package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	agentmodel "mfncanvas/internal/modules/agent/model"
)

// CreateCanvasMutation 持久化一条 Agent 单步画布变更记录。
func CreateCanvasMutation(ctx context.Context, db *gorm.DB, item *agentmodel.AgentCanvasMutation) error {
	if db == nil {
		return errors.New("数据库连接未初始化")
	}
	if item == nil {
		return errors.New("画布变更记录不能为空")
	}
	return db.WithContext(ctx).Create(item).Error
}

// FindLatestCanvasMutationByRun 读取指定用户与 Run 最近落库的一条画布变更记录。
func FindLatestCanvasMutationByRun(ctx context.Context, db *gorm.DB, userID, runID string) (*agentmodel.AgentCanvasMutation, bool, error) {
	if db == nil {
		return nil, false, errors.New("数据库连接未初始化")
	}
	var row agentmodel.AgentCanvasMutation
	err := db.WithContext(ctx).
		Where("user_id = ? AND run_id = ?", strings.TrimSpace(userID), strings.TrimSpace(runID)).
		Order("created_at DESC, id DESC").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &row, true, nil
}

// ListCanvasMutationsByRun 按时间正序列出指定用户与 Run 的全部画布变更记录，供快照投影还原 undo 状态。
func ListCanvasMutationsByRun(ctx context.Context, db *gorm.DB, userID, runID string) ([]agentmodel.AgentCanvasMutation, error) {
	if db == nil {
		return nil, errors.New("数据库连接未初始化")
	}
	var rows []agentmodel.AgentCanvasMutation
	err := db.WithContext(ctx).
		Where("user_id = ? AND run_id = ?", strings.TrimSpace(userID), strings.TrimSpace(runID)).
		Order("created_at ASC, id ASC").
		Limit(500).
		Find(&rows).Error
	return rows, err
}

// MarkCanvasMutationUndoneCAS 以 applied → undone 条件 CAS 标记变更记录为已撤销，
// 并原子持久化落库清洗后的实际撤销快照哈希 undoneSnapshotHash，确保断链剥离或运行态清洗后超时重放仍可精确幂等对账。
func MarkCanvasMutationUndoneCAS(ctx context.Context, db *gorm.DB, id, undoneSnapshotHash string, undoneAt time.Time) (bool, error) {
	if db == nil {
		return false, errors.New("数据库连接未初始化")
	}
	res := db.WithContext(ctx).
		Model(&agentmodel.AgentCanvasMutation{}).
		Where("id = ? AND status = ?", strings.TrimSpace(id), agentmodel.CanvasMutationStatusApplied).
		Updates(map[string]any{
			"status":               agentmodel.CanvasMutationStatusUndone,
			"undone_snapshot_hash": strings.TrimSpace(undoneSnapshotHash),
			"undone_at":            undoneAt.UTC(),
		})
	if res.Error != nil {
		return false, res.Error
	}
	return res.RowsAffected == 1, nil
}

func (s *Store) CreateCanvasMutation(ctx context.Context, item *agentmodel.AgentCanvasMutation) error {
	return CreateCanvasMutation(ctx, s.db, item)
}

func (s *Store) FindLatestCanvasMutationByRun(ctx context.Context, userID, runID string) (*agentmodel.AgentCanvasMutation, bool, error) {
	return FindLatestCanvasMutationByRun(ctx, s.db, userID, runID)
}

func (s *Store) ListCanvasMutationsByRun(ctx context.Context, userID, runID string) ([]agentmodel.AgentCanvasMutation, error) {
	return ListCanvasMutationsByRun(ctx, s.db, userID, runID)
}

func (s *Store) MarkCanvasMutationUndoneCAS(ctx context.Context, id, undoneSnapshotHash string, undoneAt time.Time) (bool, error) {
	return MarkCanvasMutationUndoneCAS(ctx, s.db, id, undoneSnapshotHash, undoneAt)
}
