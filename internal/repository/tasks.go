package repository

import (
	"errors"
	"strings"
	"time"

	"mfncanvas/internal/model"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const TaskLease = 45 * time.Second

var (
	ErrTaskStateConflict                = errors.New("任务状态冲突")
	ErrTaskProviderCancellationConflict = errors.New("任务正在取消中，请稍后查看")
)

func GetTask(id string) (*model.Task, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	var task model.Task
	if err := db.First(&task, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &task, nil
}

func GetTaskForUser(userID, id string) (*model.Task, bool, error) {
	db, err := DB()
	if err != nil {
		return nil, false, err
	}
	var task model.Task
	err = db.First(&task, "id = ? AND user_id = ?", strings.TrimSpace(id), strings.TrimSpace(userID)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &task, true, nil
}

func CreateTask(task *model.Task) error {
	db, err := DB()
	if err != nil {
		return err
	}
	if task == nil {
		return errors.New("缺少任务")
	}
	now := time.Now()
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	task.UpdatedAt = now
	if task.Status == "" {
		task.Status = model.TaskStatusQueued
	}
	return db.Create(task).Error
}

func SaveTask(task *model.Task) error {
	db, err := DB()
	if err != nil {
		return err
	}
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return errors.New("缺少任务")
	}
	task.UpdatedAt = time.Now()
	return db.Save(task).Error
}

// MarkTaskRecoveredFromFailed 以 CAS 把失败任务一次性标记为成功，防止并发恢复重复结算。
func MarkTaskRecoveredFromFailed(taskID, userID, resultJSON string, completedAt time.Time) (bool, error) {
	db, err := DB()
	if err != nil {
		return false, err
	}
	res := db.Model(&model.Task{}).
		Where("id = ? AND user_id = ? AND status = ?", taskID, userID, model.TaskStatusFailed).
		Updates(map[string]any{
			"status":       model.TaskStatusSucceeded,
			"result_json":  resultJSON,
			"error":        "",
			"progress":     100,
			"completed_at": completedAt,
			"updated_at":   completedAt,
		})
	if res.Error == nil && res.RowsAffected > 0 {
		_ = recomputeTaskStorageBytes(db, taskID)
	}
	return res.RowsAffected > 0, res.Error
}

// RevertRecoveredTaskToFailed 在人工恢复结算失败时把成功状态回滚为失败，便于重试。
func RevertRecoveredTaskToFailed(taskID, userID, reason string, updatedAt time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	res := db.Model(&model.Task{}).
		Where("id = ? AND user_id = ? AND status = ?", taskID, userID, model.TaskStatusSucceeded).
		Updates(map[string]any{
			"status":       model.TaskStatusFailed,
			"error":        reason,
			"completed_at": nil,
			"updated_at":   updatedAt,
		})
	if res.Error == nil && res.RowsAffected > 0 {
		_ = recomputeTaskStorageBytes(db, taskID)
	}
	return res.Error
}

// ClaimNextTask 以数据库租约为真相领取下一条可执行任务。
func ClaimNextTask(owner string, leaseDuration time.Duration) (*model.Task, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil, errors.New("缺少租约 owner")
	}
	if leaseDuration <= 0 {
		leaseDuration = TaskLease
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var task model.Task
	now := time.Now()
	leaseExpiresAt := now.Add(leaseDuration)
	err = db.Transaction(func(tx *gorm.DB) error {
		query := tx.Where("(status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))) AND (next_poll_at IS NULL OR next_poll_at <= ?)",
			model.TaskStatusQueued, model.TaskStatusRunning, now, now).
			Order("created_at asc").Limit(1)
		if isPostgres(tx) {
			query = query.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		result := query.Find(&task)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			task = model.Task{}
			return nil
		}
		claim := tx.Model(&model.Task{}).Where("id = ?", task.ID)
		if !isPostgres(tx) {
			claim = claim.Where("(status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))) AND (next_poll_at IS NULL OR next_poll_at <= ?)",
				model.TaskStatusQueued, model.TaskStatusRunning, now, now)
		}
		updated := claim.Updates(map[string]any{
			"status":           model.TaskStatusRunning,
			"stage":            gorm.Expr("CASE WHEN provider_request_id <> '' THEN stage ELSE ? END", "后端接管任务"),
			"progress":         gorm.Expr("CASE WHEN provider_request_id <> '' THEN progress ELSE ? END", 15),
			"attempts":         gorm.Expr("attempts + ?", 1),
			"started_at":       gorm.Expr("COALESCE(started_at, ?)", now),
			"lease_owner":      owner,
			"lease_expires_at": leaseExpiresAt,
			"next_poll_at":     nil,
			"updated_at":       now,
		})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected == 0 {
			task = model.Task{}
			return nil
		}
		return tx.First(&task, "id = ?", task.ID).Error
	})
	if err != nil || task.ID == "" {
		return nil, err
	}
	return &task, nil
}

func RenewTaskLease(id, owner string, leaseDuration time.Duration) error {
	db, err := DB()
	if err != nil {
		return err
	}
	if leaseDuration <= 0 {
		leaseDuration = TaskLease
	}
	result := db.Model(&model.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ? AND lease_expires_at > ?", id, model.TaskStatusRunning, owner, time.Now()).
		Updates(map[string]any{"lease_expires_at": time.Now().Add(leaseDuration), "updated_at": time.Now()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("任务租约已失效")
	}
	return nil
}

func UpdateTaskProviderState(id, providerRequestID, pollStage string, nextPollAt *time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	updates := map[string]any{"poll_stage": pollStage, "next_poll_at": nextPollAt, "updated_at": time.Now()}
	if strings.TrimSpace(providerRequestID) != "" {
		updates["provider_request_id"] = strings.TrimSpace(providerRequestID)
	}
	return db.Model(&model.Task{}).Where("id = ?", id).Updates(updates).Error
}

func DeferRunningTaskForProviderPoll(id, owner, stage string, delay time.Duration) error {
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now()
	if delay < 0 {
		delay = 0
	}
	result := db.Model(&model.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ?", id, model.TaskStatusRunning, owner).
		Updates(map[string]any{
			"stage": stage, "error": "", "completed_at": nil, "next_poll_at": now.Add(delay),
			"lease_owner": "", "lease_expires_at": nil, "updated_at": now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	_ = recomputeTaskStorageBytes(db, id)
	return nil
}

func ReleaseTaskLease(id, owner string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now()
	return db.Model(&model.Task{}).
		Where("id = ? AND lease_owner = ?", id, owner).
		Updates(map[string]any{
			"lease_owner": "", "lease_expires_at": nil, "updated_at": now,
		}).Error
}

func UpdateTaskProgressForLease(id, owner, stage string, progress int) error {
	db, err := DB()
	if err != nil {
		return err
	}
	result := db.Model(&model.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ?", id, model.TaskStatusRunning, owner).
		Updates(map[string]any{
			"stage": stage, "progress": progress, "updated_at": time.Now(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	return nil
}

func MarkTaskSucceeded(id, owner, resultJSON string, progress int) error {
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now()
	if progress <= 0 {
		progress = 100
	}
	updates := map[string]any{
		"status":           model.TaskStatusSucceeded,
		"stage":            "完成",
		"progress":         progress,
		"error":            "",
		"result_json":      resultJSON,
		"completed_at":     now,
		"lease_owner":      "",
		"lease_expires_at": nil,
		"next_poll_at":     nil,
		"updated_at":       now,
	}
	query := db.Model(&model.Task{}).Where("id = ? AND status = ?", id, model.TaskStatusRunning)
	if strings.TrimSpace(owner) != "" {
		query = query.Where("lease_owner = ?", owner)
	}
	result := query.Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	_ = recomputeTaskStorageBytes(db, id)
	return nil
}

func MarkTaskFailed(id, owner, message string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	now := time.Now()
	message = strings.TrimSpace(message)
	if message == "" {
		message = "任务失败"
	}
	updates := map[string]any{
		"status":           model.TaskStatusFailed,
		"stage":            "失败",
		"progress":         100,
		"error":            message,
		"completed_at":     now,
		"lease_owner":      "",
		"lease_expires_at": nil,
		"next_poll_at":     nil,
		"updated_at":       now,
	}
	query := db.Model(&model.Task{}).Where("id = ? AND status IN ?", id, []model.TaskStatus{model.TaskStatusQueued, model.TaskStatusRunning})
	if strings.TrimSpace(owner) != "" {
		query = query.Where("(lease_owner = ? OR lease_owner = '' OR lease_owner IS NULL)", owner)
	}
	result := query.Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	_ = recomputeTaskStorageBytes(db, id)
	return nil
}

// CancelTaskForUser 取消用户任务。changed=true 表示本次从排队/运行切到取消。
func CancelTaskForUser(userID, id, actorID string) (task *model.Task, changed bool, err error) {
	db, err := DB()
	if err != nil {
		return nil, false, err
	}
	now := time.Now()
	var row model.Task
	changed = false
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&row, "id = ? AND user_id = ?", strings.TrimSpace(id), strings.TrimSpace(userID)).Error; err != nil {
			return err
		}
		switch row.Status {
		case model.TaskStatusSucceeded, model.TaskStatusFailed, model.TaskStatusCancelled:
			return nil
		}
		result := tx.Model(&model.Task{}).
			Where("id = ? AND status IN ?", row.ID, []model.TaskStatus{model.TaskStatusQueued, model.TaskStatusRunning}).
			Updates(map[string]any{
				"status":                    model.TaskStatusCancelled,
				"stage":                     "已取消",
				"progress":                  100,
				"cancellation_source":       model.TaskCancellationUserRequest,
				"cancellation_actor_id":     strings.TrimSpace(actorID),
				"cancellation_requested_at": now,
				"completed_at":              now,
				"lease_owner":               "",
				"lease_expires_at":          nil,
				"next_poll_at":              nil,
				"updated_at":                now,
			})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return ErrTaskStateConflict
		}
		changed = true
		return tx.First(&row, "id = ?", row.ID).Error
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return &row, changed, nil
}

func ListUserTasksByTypes(userID string, types []string, limit int) ([]model.Task, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	userID = strings.TrimSpace(userID)
	query := db.Where("user_id = ?", userID)
	if len(types) > 0 {
		query = query.Where("type IN ?", types)
	}
	var rows []model.Task
	err = query.Order("created_at desc").Limit(limit).Find(&rows).Error
	return rows, err
}

func BatchUserTasks(userID string, ids []string) ([]model.Task, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	cleaned := make([]string, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		cleaned = append(cleaned, id)
	}
	if len(cleaned) == 0 {
		return nil, nil
	}
	var rows []model.Task
	err = db.Where("user_id = ? AND id IN ?", strings.TrimSpace(userID), cleaned).Find(&rows).Error
	return rows, err
}

func DeleteTaskForUser(userID, id string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	result := db.Where("id = ? AND user_id = ?", strings.TrimSpace(id), strings.TrimSpace(userID)).Delete(&model.Task{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func CreateRouteAttempt(attempt *model.RouteAttempt) error {
	db, err := DB()
	if err != nil {
		return err
	}
	if attempt == nil {
		return errors.New("缺少路由尝试")
	}
	if attempt.StartedAt.IsZero() {
		attempt.StartedAt = time.Now()
	}
	return db.Create(attempt).Error
}

func ListRouteAttempts(taskID string, routeRun int) ([]model.RouteAttempt, error) {
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var rows []model.RouteAttempt
	err = db.Where("task_id = ? AND route_run = ?", strings.TrimSpace(taskID), routeRun).
		Order("attempt_number asc").Find(&rows).Error
	return rows, err
}

func UpdateRouteAttempt(attempt *model.RouteAttempt) error {
	db, err := DB()
	if err != nil {
		return err
	}
	if attempt == nil || strings.TrimSpace(attempt.ID) == "" {
		return errors.New("缺少路由尝试")
	}
	return db.Save(attempt).Error
}

func taskLeaseWriter(db *gorm.DB, owner string) *gorm.DB {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return db.Where("(lease_owner = '' OR lease_owner IS NULL)")
	}
	return db.Where("lease_owner = ? AND lease_expires_at > ?", owner, time.Now())
}

// UpdateTaskTerminalDiagnostic 在租约仍有效时写入终态和执行诊断。
func UpdateTaskTerminalDiagnostic(task *model.Task, completedAt time.Time) (bool, error) {
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return false, errors.New("缺少任务")
	}
	db, err := DB()
	if err != nil {
		return false, err
	}
	result := taskLeaseWriter(db.Model(&model.Task{}), task.LeaseOwner).
		Where("id = ? AND status = ?", task.ID, model.TaskStatusRunning).
		Updates(map[string]any{
			"status": task.Status, "stage": task.Stage, "error": task.Error, "progress": 100,
			"completed_at": &completedAt, "execution_diagnostic_json": task.ExecutionDiagnosticJSON,
			"cancellation_source": task.CancellationSource, "cancellation_actor_id": task.CancellationActorID,
			"cancellation_requested_at": task.CancellationRequestedAt,
			"lease_owner":               "", "lease_expires_at": nil, "next_poll_at": nil, "updated_at": completedAt,
		})
	if result.Error == nil && result.RowsAffected == 1 {
		_ = recomputeTaskStorageBytes(db, task.ID)
	}
	return result.RowsAffected == 1, result.Error
}

func UpdateTaskExecutionDiagnostic(id, diagnosticJSON string) error {
	db, err := DB()
	if err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("缺少任务")
	}
	result := db.Model(&model.Task{}).Where("id = ?", id).Update("execution_diagnostic_json", diagnosticJSON)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// ClaimTaskProviderCancellation 让并发取消只有一方取得向上游发送取消的权利。
func ClaimTaskProviderCancellation(userID, id string, now time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	result := db.Model(&model.Task{}).
		Where("id = ? AND user_id = ? AND status = ? AND provider_cancel_status = ''", strings.TrimSpace(id), strings.TrimSpace(userID), model.TaskStatusCancelled).
		Updates(map[string]any{
			"provider_cancel_status":        model.ProviderCancelStatusRequested,
			"provider_cancel_attempts":      1,
			"provider_cancel_requested_at":  &now,
			"provider_cancel_next_check_at": now.Add(15 * time.Second),
			"provider_cancel_error":         "",
			"updated_at":                    now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskProviderCancellationConflict
	}
	return nil
}

func UpdateTaskProviderCancellation(id string, expected, status model.ProviderCancelStatus, errorText string, nextCheckAt, cancelledAt *time.Time) error {
	db, err := DB()
	if err != nil {
		return err
	}
	updates := map[string]any{
		"provider_cancel_status":        status,
		"provider_cancel_error":         errorText,
		"provider_cancel_next_check_at": nextCheckAt,
		"lease_owner":                   "",
		"lease_expires_at":              nil,
		"updated_at":                    time.Now(),
	}
	if cancelledAt != nil {
		updates["provider_cancelled_at"] = cancelledAt
	}
	result := db.Model(&model.Task{}).Where("id = ? AND status = ? AND provider_cancel_status = ?", strings.TrimSpace(id), model.TaskStatusCancelled, expected).Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskProviderCancellationConflict
	}
	return nil
}

// ClaimNextTaskProviderCancellation 领取下一条待对账的上游取消。postgres 使用 SKIP LOCKED。
func ClaimNextTaskProviderCancellation(owner string, leaseDuration time.Duration) (*model.Task, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil, errors.New("缺少租约 owner")
	}
	if leaseDuration <= 0 {
		leaseDuration = time.Minute
	}
	db, err := DB()
	if err != nil {
		return nil, err
	}
	var task model.Task
	now := time.Now()
	err = db.Transaction(func(tx *gorm.DB) error {
		query := tx.Where(
			"status = ? AND provider_cancel_status = ? AND (provider_cancel_next_check_at IS NULL OR provider_cancel_next_check_at <= ?) AND (lease_expires_at IS NULL OR lease_expires_at <= ?)",
			model.TaskStatusCancelled, model.ProviderCancelStatusRequested, now, now,
		).Order("provider_cancel_requested_at asc").Limit(1)
		if isPostgres(tx) {
			query = query.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		result := query.Find(&task)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			task = model.Task{}
			return nil
		}
		claim := tx.Model(&model.Task{}).Where(
			"id = ? AND status = ? AND provider_cancel_status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)",
			task.ID, model.TaskStatusCancelled, model.ProviderCancelStatusRequested, now,
		)
		updated := claim.Updates(map[string]any{
			"lease_owner":              owner,
			"lease_expires_at":         now.Add(leaseDuration),
			"provider_cancel_attempts": gorm.Expr("provider_cancel_attempts + 1"),
			"updated_at":               now,
		})
		if updated.Error != nil {
			task = model.Task{}
			return updated.Error
		}
		if updated.RowsAffected == 0 {
			task = model.Task{}
			return nil
		}
		return tx.First(&task, "id = ?", task.ID).Error
	})
	if err != nil || task.ID == "" {
		return nil, err
	}
	return &task, nil
}
