package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	storagedto "mfncanvas/internal/modules/storage/dto"
	"mfncanvas/internal/platform/database"
	sharedassets "mfncanvas/internal/shared/assets"
	"mfncanvas/internal/shared/taskstate"
)

// ActiveTaskResourceIDsTx 在调用方事务内查询候选资源中仍被非终态生成任务（queued/running/text_replay）引用的资源 ID，
// 供强删素材在途任务保护使用，避免删除进行中任务的输入或产物资源。
func ActiveTaskResourceIDsTx(tx *gorm.DB, userID string, resourceIDs []string) ([]string, error) {
	if tx == nil {
		return nil, errors.New("缺失数据库连接")
	}
	cleaned := make([]string, 0, len(resourceIDs))
	seen := make(map[string]struct{}, len(resourceIDs))
	for _, raw := range resourceIDs {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return nil, nil
	}
	terminalStatuses := []taskstate.TaskStatus{
		taskstate.TaskStatusSucceeded,
		taskstate.TaskStatusFailed,
		taskstate.TaskStatusCancelled,
	}
	query := tx.Table("resource_references AS r").
		Distinct("r.resource_id").
		Joins("JOIN tasks AS t ON t.id = r.owner_id").
		Where("r.owner_type = ? AND r.resource_id IN ? AND t.status NOT IN ?",
			storagedto.ResourceReferenceOwnerTask, cleaned, terminalStatuses)
	if trimmedUser := strings.TrimSpace(userID); trimmedUser != "" {
		query = query.Where("t.user_id = ?", trimmedUser)
	}
	var activeIDs []string
	if err := query.Order("r.resource_id ASC").Pluck("r.resource_id", &activeIDs).Error; err != nil {
		return nil, err
	}
	return activeIDs, nil
}

func syncTaskResourceReferencesTx(tx *gorm.DB, task *generationdto.Task) error {
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return nil
	}
	ids := sharedassets.ExtractResourceIDsFromTexts(task.InputJSON, task.ResultJSON, task.TextDraft)
	createdAt := task.UpdatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	return database.SyncResourceReferencesTx(tx, storagedto.ResourceReferenceOwnerTask, task.ID, task.UserID, ids, createdAt)
}

func syncTaskResourceReferencesByIDTx(tx *gorm.DB, taskID string) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil
	}
	var row generationmodel.Task
	err := tx.Select("id", "user_id", "input_json", "result_json", "text_draft", "updated_at").
		Where("id = ?", taskID).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return database.DeleteResourceReferencesByOwnerTx(tx, storagedto.ResourceReferenceOwnerTask, taskID)
	}
	if err != nil {
		return err
	}
	dto := generationdto.Task(row)
	return syncTaskResourceReferencesTx(tx, &dto)
}

func taskFieldsTouchResourceRefs(fields map[string]any) bool {
	if len(fields) == 0 {
		return false
	}
	_, hasInput := fields["input_json"]
	_, hasResult := fields["result_json"]
	_, hasDraft := fields["text_draft"]
	return hasInput || hasResult || hasDraft
}
