package repository

import (
	"context"
	"errors"
	"strings"

	agentmodel "mfncanvas/internal/modules/agent/model"
	"mfncanvas/internal/platform/database"
)

// ErrPiSessionCapacityExceeded 表示单账号 Pi 会话快照已超出运行时策略配置的历史容量，
// 调用方必须显式失败或拒绝保存，禁止静默截断或当作无限制继续增长。
var ErrPiSessionCapacityExceeded = errors.New("agent history capacity exceeded")

func (s *Store) piSessionLengthExpr() string {
	return database.OctetLengthExpr("session_jsonl")
}

// EnsurePiSessionCapacity 按每账号历史容量上限清理最旧会话快照，为即将写入的新快照预留空间。
// 排除 keepRunID（其旧 revision 将在新快照写入后清理）；剩余空间仍不足（含单快照超限）返回 ErrPiSessionCapacityExceeded。
func (s *Store) EnsurePiSessionCapacity(ctx context.Context, userID, keepRunID string, maxBytes, incomingBytes int64) error {
	if incomingBytes < 0 {
		incomingBytes = 0
	}
	if maxBytes <= 0 || incomingBytes > maxBytes {
		return ErrPiSessionCapacityExceeded
	}
	userID = strings.TrimSpace(userID)
	keepRunID = strings.TrimSpace(keepRunID)
	const userRunFilter = "run_id IN (SELECT id FROM agent_runs WHERE user_id = ?) AND run_id <> ?"
	type sizeRow struct {
		ID   string
		Size int64
	}
	var total int64
	if err := s.db.WithContext(ctx).Model(&agentmodel.AgentPiSession{}).
		Where(userRunFilter, userID, keepRunID).
		Select("COALESCE(SUM(" + s.piSessionLengthExpr() + "), 0)").Scan(&total).Error; err != nil {
		return err
	}
	for total+incomingBytes > maxBytes {
		rows := []sizeRow{}
		if err := s.db.WithContext(ctx).Model(&agentmodel.AgentPiSession{}).
			Select("id, "+s.piSessionLengthExpr()+" AS size").
			Where(userRunFilter, userID, keepRunID).
			Order("created_at ASC, id ASC").Limit(200).Scan(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			// 达到容量预算后立即停止淘汰，避免一次性误删同批其余历史快照。
			if total+incomingBytes <= maxBytes {
				break
			}
			ids = append(ids, row.ID)
			total -= row.Size
		}
		if len(ids) == 0 {
			break
		}
		if err := s.db.WithContext(ctx).Where("id IN ?", ids).Delete(&agentmodel.AgentPiSession{}).Error; err != nil {
			return err
		}
		if total < 0 {
			total = 0
		}
	}
	if total+incomingBytes > maxBytes {
		return ErrPiSessionCapacityExceeded
	}
	return nil
}

// DeletePiSessionRevisionsForRun 清理同一 Run 的旧 revision 快照：恢复只使用最新快照，避免历史容量被重复副本占满。
func (s *Store) DeletePiSessionRevisionsForRun(ctx context.Context, runID string) error {
	return s.db.WithContext(ctx).Where("run_id = ?", strings.TrimSpace(runID)).Delete(&agentmodel.AgentPiSession{}).Error
}
