package repository

import (
	"encoding/json"
	"errors"
	database "mfncanvas/internal/platform/database"
	kernel "mfncanvas/internal/platform/kernel"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"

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
	var task generationmodel.Task
	if err := db.First(&task, "id = ?", id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	out := generationdto.Task(task)
	return &out, nil
}

func (store *Store) GetTaskForUser(userID, id string) (*generationdto.Task, bool, error) {
	db := store.DB()
	var err error
	var task generationmodel.Task
	err = db.First(&task, "id = ? AND user_id = ?", strings.TrimSpace(id), strings.TrimSpace(userID)).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out := generationdto.Task(task)
	return &out, true, nil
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
	task.StorageBytes = computeTaskStorageBytes(task)
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create((*generationmodel.Task)(task)).Error; err != nil {
			return err
		}
		return syncTaskResourceReferencesTx(tx, task)
	})
}

// MarkTaskRecoveredFromFailedWithEvidence 在人工恢复成功时同时写入计费证据快照。
func (store *Store) MarkTaskRecoveredFromFailedWithEvidence(taskID, userID, resultJSON, settlementEvidenceJSON string, completedAt time.Time) (bool, error) {
	db := store.DB()
	res := db.Model(&generationmodel.Task{}).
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
	if res.Error != nil {
		return false, res.Error
	}
	if res.RowsAffected == 0 {
		return false, nil
	}
	if err := recomputeTaskStorageBytes(db, taskID); err != nil {
		return false, err
	}
	if err := syncTaskResourceReferencesByIDTx(db, taskID); err != nil {
		return false, err
	}
	return true, nil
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
	var task generationmodel.Task
	now := time.Now()
	leaseExpiresAt := now.Add(leaseDuration)
	err = db.Transaction(func(tx *gorm.DB) error {
		query := tx.Where("execution_kind = ? OR execution_kind = '' OR execution_kind IS NULL", generationdto.ExecutionKindStandard).
			Where("provider NOT IN ?", taskstate.WorkflowProviders()).
			Where("(status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))) AND (next_poll_at IS NULL OR next_poll_at <= ?)",
				taskstate.TaskStatusQueued, taskstate.TaskStatusRunning, now, now).
			Order("created_at asc").Limit(1).
			Clauses(database.SkipLockedClause(tx))
		// 已显式 Limit(1)，按 created_at 顺序领取单条任务。
		result := query.Find(&task)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			task = generationmodel.Task{}
			return nil
		}
		claim := tx.Model(&generationmodel.Task{}).Where("id = ?", task.ID).
			Where("(status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?))) AND (next_poll_at IS NULL OR next_poll_at <= ?)",
				taskstate.TaskStatusQueued, taskstate.TaskStatusRunning, now, now)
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
			task = generationmodel.Task{}
			return nil
		}
		return tx.First(&task, "id = ?", task.ID).Error
	})
	if err != nil || task.ID == "" {
		return nil, err
	}
	out := generationdto.Task(task)
	return &out, nil
}

func (store *Store) RenewTaskLease(id, owner string, leaseDuration time.Duration) error {
	db := store.DB()
	if leaseDuration <= 0 {
		leaseDuration = TaskLease
	}
	result := db.Model(&generationmodel.Task{}).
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

func (store *Store) DeferRunningTaskForProviderPoll(id, owner, stage string, delay time.Duration) error {
	db := store.DB()
	now := time.Now()
	if delay < 0 {
		delay = 0
	}
	result := db.Model(&generationmodel.Task{}).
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
	return recomputeTaskStorageBytes(db, id)
}

func (store *Store) ReleaseTaskLease(id, owner string) error {
	db := store.DB()
	now := time.Now()
	return db.Model(&generationmodel.Task{}).
		Where("id = ? AND lease_owner = ?", id, owner).
		Updates(map[string]any{
			"lease_owner": "", "lease_expires_at": nil, "updated_at": now,
		}).Error
}

func (store *Store) UpdateTaskProgressForLease(id, owner, stage string, progress int) error {
	db := store.DB()
	result := db.Model(&generationmodel.Task{}).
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

// MarkTaskSucceeded 在租约仍有效且任务仍在运行时写入成功终态（旧代次 CAS 不命中）。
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
	query := taskLeaseWriter(db.Model(&generationmodel.Task{}).Where("id = ? AND status = ?", id, taskstate.TaskStatusRunning), owner)
	result := query.Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	if err := recomputeTaskStorageBytes(db, id); err != nil {
		return err
	}
	return syncTaskResourceReferencesByIDTx(db, id)
}

// MarkTaskFailedWithEvidence 在同一 CAS 更新中写入失败终态、执行诊断与计费证据快照：
// 租约 owner 非空时必须严格匹配且租约未过期（旧代次不能写终态）；owner 为空仅允许无租约任务（如清理）。
func (store *Store) MarkTaskFailedWithEvidence(id, owner, message, diagnosticJSON, settlementEvidenceJSON string) error {
	return store.MarkTaskFailedWithEvidenceAndDispatchState(id, owner, message, diagnosticJSON, settlementEvidenceJSON, "")
}

// MarkTaskFailedWithEvidenceAndDispatchState 在失败终态 CAS 中同步写入发送状态（如 sending 无回执转 unknown）。
func (store *Store) MarkTaskFailedWithEvidenceAndDispatchState(id, owner, message, diagnosticJSON, settlementEvidenceJSON, dispatchState string) error {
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
	if strings.TrimSpace(dispatchState) != "" {
		updates["provider_dispatch_state"] = strings.TrimSpace(dispatchState)
	}
	if strings.TrimSpace(diagnosticJSON) != "" {
		updates["execution_diagnostic_json"] = diagnosticJSON
	}
	query := db.Model(&generationmodel.Task{}).Where("id = ? AND status IN ?", id, []taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning})
	if strings.TrimSpace(owner) != "" {
		query = taskLeaseWriter(query, owner)
	} else {
		query = query.Where("(lease_owner = '' OR lease_owner IS NULL)")
	}
	result := query.Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	return recomputeTaskStorageBytes(db, id)
}

// UpdateTaskSettlementEvidenceInTx 在终态事务内写入计费证据快照（用于取消终态等未走 MarkTaskSucceeded/Failed 的路径）。
func UpdateTaskSettlementEvidenceInTx(tx *gorm.DB, taskID, evidenceJSON string) error {
	return tx.Model(&generationmodel.Task{}).Where("id = ?", strings.TrimSpace(taskID)).
		Updates(map[string]any{"settlement_evidence_json": evidenceJSON, "updated_at": time.Now()}).Error
}

// ReleaseTaskForWorkerShutdown 在 worker 关停时中止执行但不写用户取消：
// 只有确认尚未发送（无上游任务号且 dispatch 为空/pending）的任务释放租约回到 queued；
// 已取得上游任务号或发送状态为 sending/accepted/unknown 的任务保持 running 并设置立即恢复标记，
// 重启后由统一 worker 按幂等键/回执核对，禁止重新排队导致重复发送上游。
func (store *Store) ReleaseTaskForWorkerShutdown(id, owner string) error {
	db := store.DB()
	now := time.Now()
	var task generationmodel.Task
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
		dispatch := strings.TrimSpace(task.ProviderDispatchState)
		maySubmitted := strings.TrimSpace(task.ProviderRequestID) != "" ||
			dispatch == generationdto.ProviderDispatchSending ||
			dispatch == generationdto.ProviderDispatchAccepted ||
			dispatch == generationdto.ProviderDispatchUnknown
		if !maySubmitted {
			updates["status"] = taskstate.TaskStatusQueued
			updates["stage"] = "等待重新调度"
			updates["progress"] = 0
			updates["next_poll_at"] = nil
		} else {
			// 已向上游提交或结果未知：保持 running，下一次领取进入回执核对/回查，绝不重排重发。
			updates["stage"] = "等待恢复核对"
			updates["next_poll_at"] = now
		}
		result := tx.Model(&generationmodel.Task{}).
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

// CancelTaskForUser 取消用户任务。changed=true 表示本次从排队/运行切到取消；
// previousStatus 为取消前状态，供调用方结合 dispatch state 做提交分类（仅 queued 且未发出请求才可直接退款）。
func (store *Store) CancelTaskForUser(userID, id, actorID string) (task *generationdto.Task, previousStatus taskstate.TaskStatus, changed bool, err error) {
	db := store.DB()
	now := time.Now()
	var row generationmodel.Task
	changed = false
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.First(&row, "id = ? AND user_id = ?", strings.TrimSpace(id), strings.TrimSpace(userID)).Error; err != nil {
			return err
		}
		switch row.Status {
		case taskstate.TaskStatusSucceeded, taskstate.TaskStatusFailed, taskstate.TaskStatusCancelled:
			return nil
		}
		previousStatus = row.Status
		result := tx.Model(&generationmodel.Task{}).
			Where("id = ? AND status = ? AND provider_request_id = ? AND COALESCE(provider_dispatch_state, '') = ?", row.ID, row.Status, row.ProviderRequestID, row.ProviderDispatchState).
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
		var refreshed generationmodel.Task
		if err := tx.First(&refreshed, "id = ?", row.ID).Error; err != nil {
			return err
		}
		row = refreshed
		return nil
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, "", false, nil
		}
		return nil, "", false, err
	}
	out := generationdto.Task(row)
	return &out, previousStatus, changed, nil
}

// CountActiveTasksUsingChannelKey 统计仍绑定指定渠道密钥且处于在途（queued/running）状态的任务数，
// 供删除渠道 API Key 时的 409 占用守卫使用，避免删掉正在轮询或排队任务依赖的凭据。
func CountActiveTasksUsingChannelKey(store *gorm.DB, keyID string) (int64, error) {
	keyID = strings.TrimSpace(keyID)
	if store == nil || keyID == "" {
		return 0, nil
	}
	var count int64
	err := store.Model(&generationmodel.Task{}).
		Where("channel_key_id = ? AND status IN ?", keyID, []taskstate.TaskStatus{
			taskstate.TaskStatusQueued,
			taskstate.TaskStatusRunning,
		}).
		Count(&count).Error
	return count, err
}

// UpdateTaskChannelKeyIDForLease 在当前运行租约下原子持久化任务选定的渠道 API Key ID（可选同步刷新 protocol_binding_json），
// 保证异步任务后续轮询、上游取消与视频样片升成片严格复用同一把 Key，且同渠道未提交换 Key 时连接指纹保持一致。
func (store *Store) UpdateTaskChannelKeyIDForLease(taskID, leaseOwner, channelKeyID, protocolBindingJSON string) error {
	taskID = strings.TrimSpace(taskID)
	leaseOwner = strings.TrimSpace(leaseOwner)
	channelKeyID = strings.TrimSpace(channelKeyID)
	if taskID == "" || leaseOwner == "" || channelKeyID == "" {
		return nil
	}
	updates := map[string]any{"channel_key_id": channelKeyID}
	if strings.TrimSpace(protocolBindingJSON) != "" {
		updates["protocol_binding_json"] = strings.TrimSpace(protocolBindingJSON)
	}
	return store.DB().Model(&generationmodel.Task{}).
		Where("id = ? AND lease_owner = ?", taskID, leaseOwner).
		Updates(updates).Error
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
