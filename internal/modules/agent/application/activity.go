package application

import (
	"context"
	"errors"
	"strings"

	"gorm.io/gorm"

	agentdto "mfncanvas/internal/modules/agent/dto"
	"mfncanvas/internal/modules/agent/repository"
)

// ProjectActivity 描述某个画布上正在运行或收尾中的 Agent 活动摘要。
type ProjectActivity struct {
	RunID          string
	Status         string
	CleanupPending bool
}

func agentActiveStatuses() []string {
	return []string{
		agentdto.RunStatusQueued,
		agentdto.RunStatusRunning,
		agentdto.RunStatusWaitingApproval,
		agentdto.RunStatusWaitingInput,
	}
}

func agentTerminalStatuses() []string {
	return []string{
		agentdto.RunStatusCompleted,
		agentdto.RunStatusFailed,
		agentdto.RunStatusCancelled,
	}
}

// ProjectActivity 查询单个画布上的 Agent 活动（活跃或待收尾），查询失败返回错误而不伪装成空闲。
func (s *Service) ProjectActivity(ctx context.Context, userID, projectID string) (ProjectActivity, bool, error) {
	if s == nil || s.store == nil {
		return ProjectActivity{}, false, errors.New("Agent 活动查询未配置")
	}
	userID = strings.TrimSpace(userID)
	projectID = strings.TrimSpace(projectID)
	if userID == "" || projectID == "" {
		return ProjectActivity{}, false, nil
	}
	active, err := s.store.ListActiveProjectRuns(ctx, userID, []string{projectID}, agentActiveStatuses(), 1)
	if err != nil {
		return ProjectActivity{}, false, err
	}
	if len(active) > 0 && active[0].ID != "" {
		return ProjectActivity{RunID: active[0].ID, Status: active[0].Status, CleanupPending: false}, true, nil
	}
	cleaning, err := s.store.ListCleanupProjectRuns(ctx, userID, []string{projectID}, agentTerminalStatuses(), 1)
	if err != nil {
		return ProjectActivity{}, false, err
	}
	if len(cleaning) > 0 && cleaning[0].ID != "" {
		return ProjectActivity{RunID: cleaning[0].ID, Status: cleaning[0].Status, CleanupPending: true}, true, nil
	}
	return ProjectActivity{}, false, nil
}

// BusyProjectsInTx 在画布删除等事务内重新检查活跃/收尾中的 Agent 活动。
func (s *Service) BusyProjectsInTx(ctx context.Context, unit any, userID string, projectIDs []string) (map[string]ProjectActivity, error) {
	txDB, ok := unit.(*gorm.DB)
	if !ok || txDB == nil {
		if s == nil || s.store == nil {
			return nil, errors.New("Agent 活动查询未配置")
		}
		return queryBusyProjects(ctx, s.store, userID, projectIDs)
	}
	return queryBusyProjects(ctx, repository.New(txDB), userID, projectIDs)
}

func queryBusyProjects(ctx context.Context, store *repository.Store, userID string, projectIDs []string) (map[string]ProjectActivity, error) {
	userID = strings.TrimSpace(userID)
	ids := uniqueTrimmedIDs(projectIDs)
	if userID == "" || len(ids) == 0 {
		return nil, nil
	}
	out := map[string]ProjectActivity{}
	activeRows, err := store.ListActiveProjectRuns(ctx, userID, ids, agentActiveStatuses(), 0)
	if err != nil {
		return nil, err
	}
	for _, row := range activeRows {
		if _, exists := out[row.ProjectID]; exists {
			continue
		}
		out[row.ProjectID] = ProjectActivity{RunID: row.ID, Status: row.Status, CleanupPending: false}
	}
	missing := make([]string, 0, len(ids))
	for _, id := range ids {
		if _, exists := out[id]; !exists {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return out, nil
	}
	cleanupRows, err := store.ListCleanupProjectRuns(ctx, userID, missing, agentTerminalStatuses(), 0)
	if err != nil {
		return nil, err
	}
	for _, row := range cleanupRows {
		if _, exists := out[row.ProjectID]; exists {
			continue
		}
		out[row.ProjectID] = ProjectActivity{RunID: row.ID, Status: row.Status, CleanupPending: true}
	}
	return out, nil
}

func uniqueTrimmedIDs(values []string) []string {
	result := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			result = append(result, v)
		}
	}
	return result
}
