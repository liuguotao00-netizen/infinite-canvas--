package repository

import (
	"context"

	agentmodel "mfncanvas/internal/modules/agent/model"
)

// ProjectActivityRow 是只读活动投影所需的最小字段（不加载 state_json/会话正文）。
type ProjectActivityRow struct {
	ID        string
	ProjectID string
	Status    string
}

// ListActiveProjectRuns 查询指定画布集合中处于活跃状态的 Run，按最近更新倒序。
func (s *Store) ListActiveProjectRuns(ctx context.Context, userID string, projectIDs []string, statuses []string, limit int) ([]ProjectActivityRow, error) {
	if len(projectIDs) == 0 || len(statuses) == 0 {
		return nil, nil
	}
	var rows []ProjectActivityRow
	q := s.db.WithContext(ctx).Model(&agentmodel.AgentRun{}).
		Select("id, project_id, status").
		Where("user_id = ? AND project_id IN ? AND status IN ?", userID, projectIDs, statuses).
		Order("updated_at DESC, id DESC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	err := q.Scan(&rows).Error
	return rows, err
}

// ListCleanupProjectRuns 查询指定画布集合中已进入终态但仍有未收尾工具调用/等待调用的 Run。
func (s *Store) ListCleanupProjectRuns(ctx context.Context, userID string, projectIDs []string, terminalStatuses []string, limit int) ([]ProjectActivityRow, error) {
	if len(projectIDs) == 0 || len(terminalStatuses) == 0 {
		return nil, nil
	}
	var rows []ProjectActivityRow
	q := s.db.WithContext(ctx).Model(&agentmodel.AgentRun{}).
		Select("id, project_id, status").
		Where("user_id = ? AND project_id IN ? AND status IN ?", userID, projectIDs, terminalStatuses).
		Where("EXISTS (SELECT 1 FROM agent_tool_calls c WHERE c.run_id = agent_runs.id AND c.status IN ('running', 'pending')) OR EXISTS (SELECT 1 FROM agent_waiting_calls w WHERE w.run_id = agent_runs.id AND w.status IN ('ready', 'resuming'))").
		Order("updated_at DESC, id DESC")
	if limit > 0 {
		q = q.Limit(limit)
	}
	err := q.Scan(&rows).Error
	return rows, err
}
