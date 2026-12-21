package repository

import (
	"encoding/json"
	"errors"
	database "mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"

	generationdto "mfncanvas/internal/modules/generation/dto"

	taskstate "mfncanvas/internal/shared/taskstate"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const TaskLease = 45 * time.Second

var (
	ErrTaskStateConflict                = errors.New("任务状态冲突")
	ErrTaskProviderCancellationConflict = errors.New("任务正在取消中，请稍后查看")
)

func (store *Store) GetTask(id string) (*generationdto.Task, error) {
	db := store.DB()
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, nil
	}
	var task generationdto.Task
	if err := db.First(&task, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &task, nil
}

func (store *Store) GetTaskForUser(userID, id string) (*generationdto.Task, bool, error) {
	db := store.DB()
	var err error
	var task generationdto.Task
	err = db.First(&task, "id = ? AND user_id = ?", strings.TrimSpace(id), strings.TrimSpace(userID)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &task, true, nil
}

func (store *Store) CreateTask(task *generationdto.Task) error {
	db := store.DB()
	if task == nil {
		return errors.New("缺少任务")
	}
	now := time.Now()
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	}
	task.UpdatedAt = now
	if task.Status == "" {
		task.Status = taskstate.TaskStatusQueued
	}
	if task.CreatedAtEpoch == 0 {
		task.CreatedAtEpoch = task.CreatedAt.Unix()
	}
	if strings.TrimSpace(task.Source) == "" {
		task.Source = taskSourceFromInputJSON(task.InputJSON)
	}
	generationdto.FillTaskIdentityDefaults(task)
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(task).Error; err != nil {
			return err
		}
		return recomputeTaskStorageBytes(tx, task.ID)
	})
}

func (store *Store) SaveTask(task *generationdto.Task) error {
	db := store.DB()
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return errors.New("缺少任务")
	}
	task.UpdatedAt = time.Now()
	if task.CreatedAtEpoch == 0 {
		if task.CreatedAt.IsZero() {
			task.CreatedAtEpoch = time.Now().Unix()
		} else {
			task.CreatedAtEpoch = task.CreatedAt.Unix()
		}
	}
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Save(task).Error; err != nil {
			return err
		}
		return recomputeTaskStorageBytes(tx, task.ID)
	})
}

// MarkTaskRecoveredFromFailed 以 CAS 把失败任务一次性标记为成功，防止并发恢复重复结算。
func (store *Store) MarkTaskRecoveredFromFailed(taskID, userID, resultJSON string, completedAt time.Time) (bool, error) {
	return store.MarkTaskRecoveredFromFailedWithEvidence(taskID, userID, resultJSON, "", completedAt)
}

// MarkTaskRecoveredFromFailedWithEvidence 在人工恢复成功时同时写入计费证据快照。
func (store *Store) MarkTaskRecoveredFromFailedWithEvidence(taskID, userID, resultJSON, settlementEvidenceJSON string, completedAt time.Time) (bool, error) {
	db := store.DB()
	res := db.Model(&generationdto.Task{}).
		Where("id = ? AND user_id = ? AND status = ?", taskID, userID, taskstate.TaskStatusFailed).
		Updates(map[string]any{
			"status":                   taskstate.TaskStatusSucceeded,
			"result_json":              resultJSON,
			"settlement_evidence_json": settlementEvidenceJSON,
			"error":                    "",
			"progress":                 100,
			"completed_at":             completedAt,
			"updated_at":               completedAt,
		})
	if res.Error == nil && res.RowsAffected > 0 {
		_ = recomputeTaskStorageBytes(db, taskID)
	}
	return res.RowsAffected > 0, res.Error
}

// RevertRecoveredTaskToFailed 在人工恢复结算失败时把成功状态回滚为失败，便于重试。
func (store *Store) RevertRecoveredTaskToFailed(taskID, userID, reason string, updatedAt time.Time) error {
	db := store.DB()
	res := db.Model(&generationdto.Task{}).
		Where("id = ? AND user_id = ? AND status = ?", taskID, userID, taskstate.TaskStatusSucceeded).
		Updates(map[string]any{
			"status":       taskstate.TaskStatusFailed,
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
func (store *Store) ClaimNextTask(owner string, leaseDuration time.Duration) (*generationdto.Task, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil, errors.New("缺少租约 owner")
	}
	if leaseDuration <= 0 {
		leaseDuration = TaskLease
	}
	db := store.DB()
	var err error
	var task generationdto.Task
	now := time.Now()
	leaseExpiresAt := now.Add(leaseDuration)
	err = db.Transaction(func(tx *gorm.DB) error {
		query := tx.Where("execution_kind = ? OR execution_kind = '' OR execution_kind IS NULL", generationdto.ExecutionKindStandard).
			Where("provider NOT IN ?", taskstate.WorkflowProviders()).
			Where("(status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))) AND (next_poll_at IS NULL OR next_poll_at <= ?)",
				taskstate.TaskStatusQueued, taskstate.TaskStatusRunning, now, now).
			Order("created_at asc").Limit(1)
		if database.IsPostgres(tx) {
			query = query.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
		}
		// 已显式 Limit(1)，按 created_at 顺序领取单条任务。
		result := query.Find(&task)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			task = generationdto.Task{}
			return nil
		}
		claim := tx.Model(&generationdto.Task{}).Where("id = ?", task.ID)
		if !database.IsPostgres(tx) {
			claim = claim.Where("(status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))) AND (next_poll_at IS NULL OR next_poll_at <= ?)",
				taskstate.TaskStatusQueued, taskstate.TaskStatusRunning, now, now)
		}
		updated := claim.Updates(map[string]any{
			"status":           taskstate.TaskStatusRunning,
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
			task = generationdto.Task{}
			return nil
		}
		return tx.First(&task, "id = ?", task.ID).Error
	})
	if err != nil || task.ID == "" {
		return nil, err
	}
	return &task, nil
}

// ListStalePreparedWorkflowTasks 查找已预建但超过指定时间仍未登记的 workflow 任务，用于提交中断补偿。
// 仅返回 provider_request_id 为空且无 Comfy Bridge 绑定判断由调用方结合 bridge 表进一步过滤。
func (store *Store) ListStalePreparedWorkflowTasks(createdBefore time.Time, limit int) ([]generationdto.Task, error) {
	db := store.DB()
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var rows []generationdto.Task
	err := db.Where("(execution_kind = ? OR provider IN ?) AND status = ? AND provider_request_id = '' AND created_at < ?",
		generationdto.ExecutionKindWorkflow, taskstate.WorkflowProviders(), taskstate.TaskStatusQueued, createdBefore).
		Order("created_at asc").Limit(limit).Find(&rows).Error
	return rows, err
}

func (store *Store) RenewTaskLease(id, owner string, leaseDuration time.Duration) error {
	db := store.DB()
	if leaseDuration <= 0 {
		leaseDuration = TaskLease
	}
	result := db.Model(&generationdto.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ? AND lease_expires_at > ?", id, taskstate.TaskStatusRunning, owner, time.Now()).
		Updates(map[string]any{"lease_expires_at": time.Now().Add(leaseDuration), "updated_at": time.Now()})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("任务租约已失效")
	}
	return nil
}

func (store *Store) UpdateTaskProviderState(id, providerRequestID, pollStage string, nextPollAt *time.Time) error {
	db := store.DB()
	updates := map[string]any{"poll_stage": pollStage, "next_poll_at": nextPollAt, "updated_at": time.Now()}
	if strings.TrimSpace(providerRequestID) != "" {
		updates["provider_request_id"] = strings.TrimSpace(providerRequestID)
	}
	return db.Model(&generationdto.Task{}).Where("id = ?", id).Updates(updates).Error
}

func (store *Store) DeferRunningTaskForProviderPoll(id, owner, stage string, delay time.Duration) error {
	db := store.DB()
	now := time.Now()
	if delay < 0 {
		delay = 0
	}
	result := db.Model(&generationdto.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ?", id, taskstate.TaskStatusRunning, owner).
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

func (store *Store) ReleaseTaskLease(id, owner string) error {
	db := store.DB()
	now := time.Now()
	return db.Model(&generationdto.Task{}).
		Where("id = ? AND lease_owner = ?", id, owner).
		Updates(map[string]any{
			"lease_owner": "", "lease_expires_at": nil, "updated_at": now,
		}).Error
}

func (store *Store) UpdateTaskProgressForLease(id, owner, stage string, progress int) error {
	db := store.DB()
	result := db.Model(&generationdto.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ?", id, taskstate.TaskStatusRunning, owner).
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

func (store *Store) MarkTaskSucceeded(id, owner, resultJSON, settlementEvidenceJSON string, progress int) error {
	db := store.DB()
	now := time.Now()
	if progress <= 0 {
		progress = 100
	}
	updates := map[string]any{
		"status":                   taskstate.TaskStatusSucceeded,
		"stage":                    "完成",
		"progress":                 progress,
		"error":                    "",
		"result_json":              resultJSON,
		"settlement_evidence_json": settlementEvidenceJSON,
		"completed_at":             now,
		"lease_owner":              "",
		"lease_expires_at":         nil,
		"next_poll_at":             nil,
		"updated_at":               now,
	}
	query := db.Model(&generationdto.Task{}).Where("id = ? AND status = ?", id, taskstate.TaskStatusRunning)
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

func (store *Store) MarkTaskFailed(id, owner, message string) error {
	return store.MarkTaskFailedWithEvidence(id, owner, message, "", "")
}

// MarkTaskFailedWithEvidence 在同一 CAS 更新中写入失败终态、执行诊断与计费证据快照。
func (store *Store) MarkTaskFailedWithEvidence(id, owner, message, diagnosticJSON, settlementEvidenceJSON string) error {
	db := store.DB()
	now := time.Now()
	message = strings.TrimSpace(message)
	if message == "" {
		message = "任务失败"
	}
	updates := map[string]any{
		"status":                   taskstate.TaskStatusFailed,
		"stage":                    "失败",
		"progress":                 100,
		"error":                    message,
		"settlement_evidence_json": settlementEvidenceJSON,
		"completed_at":             now,
		"lease_owner":              "",
		"lease_expires_at":         nil,
		"next_poll_at":             nil,
		"updated_at":               now,
	}
	if strings.TrimSpace(diagnosticJSON) != "" {
		updates["execution_diagnostic_json"] = diagnosticJSON
	}
	query := db.Model(&generationdto.Task{}).Where("id = ? AND status IN ?", id, []taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning})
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

// UpdateTaskSettlementEvidenceInTx 在终态事务内写入计费证据快照（用于取消终态等未走 MarkTaskSucceeded/Failed 的路径）。
func UpdateTaskSettlementEvidenceInTx(tx *gorm.DB, taskID, evidenceJSON string) error {
	return tx.Model(&generationdto.Task{}).Where("id = ?", strings.TrimSpace(taskID)).
		Updates(map[string]any{"settlement_evidence_json": evidenceJSON, "updated_at": time.Now()}).Error
}

// ReleaseTaskForWorkerShutdown 在 worker 关停时中止执行但不写用户取消：
// 未获得上游任务 ID 的任务释放租约回到 queued；已提交/结果未知的保持 running 并设置立即回查标记待恢复。
func (store *Store) ReleaseTaskForWorkerShutdown(id, owner string) error {
	db := store.DB()
	now := time.Now()
	var task generationdto.Task
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&task, "id = ?", id).Error; err != nil {
			return err
		}
		if task.Status != taskstate.TaskStatusRunning || task.LeaseOwner != owner {
			return ErrTaskStateConflict
		}
		updates := map[string]any{
			"lease_owner":      "",
			"lease_expires_at": nil,
			"updated_at":       now,
		}
		if strings.TrimSpace(task.ProviderRequestID) == "" {
			updates["status"] = taskstate.TaskStatusQueued
			updates["stage"] = "等待重新调度"
			updates["progress"] = 0
			updates["next_poll_at"] = nil
		} else {
			// 已向上游提交或结果未知：保持 running，等待恢复 worker 回查/超时转失败+待核对。
			updates["stage"] = "等待恢复回查"
			updates["next_poll_at"] = now
		}
		result := tx.Model(&generationdto.Task{}).
			Where("id = ? AND status = ? AND lease_owner = ?", id, taskstate.TaskStatusRunning, owner).
			Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrTaskStateConflict
		}
		return nil
	})
	return err
}

// CancelTaskForUser 取消用户任务。changed=true 表示本次从排队/运行切到取消。
func (store *Store) CancelTaskForUser(userID, id, actorID string) (task *generationdto.Task, changed bool, err error) {
	db := store.DB()
	now := time.Now()
	var row generationdto.Task
	changed = false
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&row, "id = ? AND user_id = ?", strings.TrimSpace(id), strings.TrimSpace(userID)).Error; err != nil {
			return err
		}
		switch row.Status {
		case taskstate.TaskStatusSucceeded, taskstate.TaskStatusFailed, taskstate.TaskStatusCancelled:
			return nil
		}
		result := tx.Model(&generationdto.Task{}).
			Where("id = ? AND status IN ?", row.ID, []taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}).
			Updates(map[string]any{
				"status":                    taskstate.TaskStatusCancelled,
				"stage":                     "已取消",
				"progress":                  100,
				"cancellation_source":       taskstate.TaskCancellationUserRequest,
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

// taskSourceFromInputJSON 从输入信封提取任务来源，保证按来源过滤可下推到 source 列。
func taskSourceFromInputJSON(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var envelope struct {
		Source string `json:"source"`
		Exec   struct {
			Source string `json:"source"`
		} `json:"_exec"`
	}
	if json.Unmarshal([]byte(raw), &envelope) != nil {
		return ""
	}
	return kernel.FirstNonBlankRaw(strings.TrimSpace(envelope.Exec.Source), strings.TrimSpace(envelope.Source))
}
