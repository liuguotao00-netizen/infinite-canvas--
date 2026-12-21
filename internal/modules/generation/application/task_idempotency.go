package application

import (
	"strings"

	"gorm.io/gorm"

	generationrepository "mfncanvas/internal/modules/generation/repository"
	generationsvc "mfncanvas/internal/modules/generation/service"
	settingssvc "mfncanvas/internal/modules/settings/service"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// replayExistingTask 在选模与预占前按账号+操作键查回执。
// 同指纹返回原任务；不同指纹 409；隐藏或过期不另建单。
func (svc Service) replayExistingTask(store *gorm.DB, userID, key, requestHash, taskType string) (*generationsvc.CreateTaskResult, bool, error) {
	existing, found, err := generationrepository.NewStore(store).GetTaskByIdempotency(userID, key)
	if err != nil {
		return nil, false, err
	}
	if !found || existing == nil {
		return nil, false, nil
	}
	if strings.TrimSpace(existing.RequestHash) != strings.TrimSpace(requestHash) {
		return nil, true, generationsvc.IdempotencyKeyConflict()
	}
	if existing.ExecutionKind == "agent_draft" {
		return nil, true, settingssvc.BadRequest("该操作键已用于工作流草稿")
	}
	summaryType := existing.Type
	if strings.TrimSpace(taskType) != "" {
		summaryType = taskType
	}
	if existing.UserHiddenAt != nil || existing.ContentPurgedAt != nil {
		return &generationsvc.CreateTaskResult{
			Type: summaryType,
			Task: generationsvc.TaskSummary{ID: existing.ID, Type: existing.Type, Status: existing.Status},
		}, true, nil
	}
	if existing.Status == "" {
		existing.Status = taskstate.TaskStatusQueued
	}
	resultType := existing.Type
	if strings.TrimSpace(resultType) == "" {
		resultType = summaryType
	}
	return &generationsvc.CreateTaskResult{Type: resultType, Task: svc.TaskSummaryForOutput(existing)}, true, nil
}
