package repository

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	taskstate "mfncanvas/internal/shared/taskstate"
)

// RouteAttemptRouteIDs 返回同一任务执行世代已尝试的线路 ID，供故障切线排除已试线路。
func (store *Store) RouteAttemptRouteIDs(taskID string, routeRun int) ([]string, error) {
	if routeRun <= 0 {
		routeRun = 1
	}
	var rows []generationmodel.RouteAttempt
	if err := store.DB().Select("route_id").Where("task_id = ? AND route_run = ?", strings.TrimSpace(taskID), routeRun).Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	seen := map[string]bool{}
	for _, row := range rows {
		id := strings.TrimSpace(row.RouteID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}

// TaskRouteSwitch 描述确认未提交上游后的同步任务线路切换更新集合。
type TaskRouteSwitch struct {
	Owner                  string
	ExpectedRouteID        string
	RouteID                string
	LogicalModelRevisionID string
	ChannelModelID         string
	InputJSON              string
	ProtocolBindingJSON    string
	SubmitKey              string
	Attempt                *generationmodel.RouteAttempt
}

func createRouteAttemptInTx(tx *gorm.DB, task *generationmodel.Task, attempt *generationmodel.RouteAttempt, now time.Time) error {
	if tx == nil || task == nil || attempt == nil {
		return nil
	}
	routeRun := task.RouteRun
	if routeRun <= 0 {
		routeRun = 1
	}
	var maxAttempt int
	if err := tx.Model(&generationmodel.RouteAttempt{}).
		Where("task_id = ? AND route_run = ?", task.ID, routeRun).
		Select("COALESCE(MAX(attempt_number), 0)").Scan(&maxAttempt).Error; err != nil {
		return err
	}
	if strings.TrimSpace(attempt.ID) == "" {
		attempt.ID = "ra-" + uuid.NewString()
	}
	attempt.TaskID = task.ID
	attempt.RouteRun = routeRun
	attempt.AttemptNumber = maxAttempt + 1
	if attempt.StartedAt.IsZero() {
		attempt.StartedAt = now
	}
	if attempt.CompletedAt == nil {
		completed := now
		attempt.CompletedAt = &completed
	}
	return tx.Create(attempt).Error
}

// LockTaskForRouteSwitchInTx 锁定任务并核对仍可切线：运行中、当前租约 owner、确认未提交上游且原线路未变化。
func (store *Store) LockTaskForRouteSwitchInTx(tx *gorm.DB, taskID, owner, expectedRouteID string) (*generationdto.Task, error) {
	if tx == nil {
		return nil, errors.New("任务线路切换缺少事务")
	}
	var task generationmodel.Task
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&task, "id = ?", strings.TrimSpace(taskID)).Error; err != nil {
		return nil, err
	}
	dispatchState := strings.TrimSpace(task.ProviderDispatchState)
	if task.Status != taskstate.TaskStatusRunning || strings.TrimSpace(task.LeaseOwner) != strings.TrimSpace(owner) ||
		strings.TrimSpace(task.ProviderRequestID) != "" || (dispatchState != "" && dispatchState != generationdto.ProviderDispatchPending) ||
		strings.TrimSpace(task.RouteID) != strings.TrimSpace(expectedRouteID) {
		return nil, ErrTaskStateConflict
	}
	out := generationdto.Task(task)
	return &out, nil
}

// SwitchTaskRouteInTx 在调用方事务内锁定任务并同步切换线路：
// 仅当任务仍由当前 worker 持有运行租约、未取得上游任务号且提交状态仍为未发送时原地更新线路并保持 running + 当前租约，
// 供当前 worker 立刻同步执行下一候选线路；同时追加原线路失败尝试记录；任一条件不满足返回 ErrTaskStateConflict 回滚。
func (store *Store) SwitchTaskRouteInTx(tx *gorm.DB, taskID string, update TaskRouteSwitch) (*generationdto.Task, error) {
	if tx == nil {
		return nil, errors.New("任务线路切换缺少事务")
	}
	taskID = strings.TrimSpace(taskID)
	owner := strings.TrimSpace(update.Owner)
	if taskID == "" || owner == "" {
		return nil, errors.New("任务线路切换缺少身份")
	}
	var task generationmodel.Task
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&task, "id = ?", taskID).Error; err != nil {
		return nil, err
	}
	dispatchState := strings.TrimSpace(task.ProviderDispatchState)
	if task.Status != taskstate.TaskStatusRunning || strings.TrimSpace(task.LeaseOwner) != owner ||
		strings.TrimSpace(task.ProviderRequestID) != "" || (dispatchState != "" && dispatchState != generationdto.ProviderDispatchPending) ||
		strings.TrimSpace(task.RouteID) != strings.TrimSpace(update.ExpectedRouteID) {
		return nil, ErrTaskStateConflict
	}
	now := time.Now()
	if err := createRouteAttemptInTx(tx, &task, update.Attempt, now); err != nil {
		return nil, err
	}
	updates := map[string]any{
		"stage":                   "切换备用线路重试",
		"progress":                15,
		"error":                   "",
		"next_poll_at":            nil,
		"route_id":                strings.TrimSpace(update.RouteID),
		"channel_model_id":        strings.TrimSpace(update.ChannelModelID),
		"channel_key_id":          "",
		"input_json":              update.InputJSON,
		"protocol_binding_json":   strings.TrimSpace(update.ProtocolBindingJSON),
		"provider_submit_key":     strings.TrimSpace(update.SubmitKey),
		"provider_dispatch_state": generationdto.ProviderDispatchPending,
		"updated_at":              now,
	}
	if revisionID := strings.TrimSpace(update.LogicalModelRevisionID); revisionID != "" {
		updates["logical_model_revision_id"] = revisionID
	}
	if task.RouteRun <= 0 {
		updates["route_run"] = 1
	}
	result := tx.Model(&generationmodel.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ? AND route_id = ? AND provider_request_id = ''",
			task.ID, taskstate.TaskStatusRunning, owner, strings.TrimSpace(update.ExpectedRouteID)).
		Updates(updates)
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected != 1 {
		return nil, ErrTaskStateConflict
	}
	var refreshed generationmodel.Task
	if err := tx.First(&refreshed, "id = ?", task.ID).Error; err != nil {
		return nil, err
	}
	out := generationdto.Task(refreshed)
	if err := syncTaskResourceReferencesTx(tx, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
