package service

import (
	"errors"
	"strings"

	"mfncanvas/internal/model"
	"mfncanvas/internal/repository"

	"gorm.io/gorm"
)

// ListTasksPublic 按类型/来源列出当前用户统一任务。
func ListTasksPublic(userID string, types []string, sources []string, limit int) ([]TaskSummary, error) {
	userID = strings.TrimSpace(userID)
	cleanedTypes := cleanTaskQueryValues(types)
	if len(cleanedTypes) == 0 {
		cleanedTypes = []string{"canvas_image", "canvas_video", "video", "canvas_audio", "canvas_text"}
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := repository.ListUserTasksByTypes(userID, cleanedTypes, limit)
	if err != nil {
		return nil, err
	}
	wantSources := map[string]bool{}
	for _, source := range cleanTaskQueryValues(sources) {
		wantSources[source] = true
	}
	result := make([]TaskSummary, 0, len(rows))
	for _, item := range TaskSummariesForOutput(rows) {
		if len(wantSources) > 0 {
			src := strings.TrimSpace(item.Source)
			// 无 source 的历史行仍返回；有 source 时必须命中过滤集。
			if src != "" && !wantSources[src] {
				continue
			}
		}
		result = append(result, item)
	}
	return result, nil
}

// BatchTasksPublic 按 ID 批量读取当前用户统一任务。
func BatchTasksPublic(userID string, ids []string) ([]TaskSummary, error) {
	rows, err := repository.BatchUserTasks(strings.TrimSpace(userID), ids)
	if err != nil {
		return nil, err
	}
	return TaskSummariesForOutput(rows), nil
}

// GetUserTask 读取当前用户的统一任务。
func GetUserTask(userID, id string) (*model.Task, bool, error) {
	return repository.GetTaskForUser(strings.TrimSpace(userID), strings.TrimSpace(id))
}

// DeleteTaskPublic 删除当前用户统一任务。
func DeleteTaskPublic(userID, id string) error {
	userID = strings.TrimSpace(userID)
	id = strings.TrimSpace(id)
	if id == "" {
		return BadAuthRequest("缺少任务 ID")
	}
	if err := repository.DeleteTaskForUser(userID, id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return BadAuthRequest("任务不存在")
		}
		return err
	}
	return nil
}

func cleanTaskQueryValues(values []string) []string {
	out := make([]string, 0, len(values))
	seen := map[string]bool{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}
