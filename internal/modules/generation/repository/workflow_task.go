package repository

import (
	"errors"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	taskstate "mfncanvas/internal/shared/taskstate"
)

func isWorkflowTaskMutableField(key string) bool {
	switch key {
	case "status", "stage", "progress", "provider_request_id", "poll_stage",
		"result_json", "error", "completed_at", "started_at", "next_poll_at",
		"lease_owner", "lease_expires_at", "settlement_evidence_json", "execution_diagnostic_json",
		"updated_at", "media_recovery_json", "media_stage", "provider_cancel_status",
		"provider_cancel_error", "provider_cancel_attempts", "provider_cancel_requested_at",
		"provider_cancelled_at", "provider_cancel_next_check_at":
		return true
	default:
		return false
	}
}

// UpdateWorkflowTaskFields 只按字段 patch 更新任务指定列并带预期状态 CAS，不整行 Save，避免覆盖未投影字段。
func (store *Store) UpdateWorkflowTaskFields(tx *gorm.DB, taskID, userID, expectedStatus string, fields map[string]any) error {
	if tx == nil {
		tx = store.DB()
	}
	updates := make(map[string]any, len(fields)+1)
	for key, value := range fields {
		if !isWorkflowTaskMutableField(key) {
			return errors.New("不允许更新任务字段: " + key)
		}
		updates[key] = value
	}
	if _, ok := updates["updated_at"]; !ok {
		updates["updated_at"] = time.Now()
	}
	query := tx.Model(&generationmodel.Task{}).Where("id = ?", strings.TrimSpace(taskID))
	if userID = strings.TrimSpace(userID); userID != "" {
		query = query.Where("user_id = ?", userID)
	}
	if expectedStatus = strings.TrimSpace(expectedStatus); expectedStatus != "" {
		query = query.Where("status = ?", expectedStatus)
	}
	result := query.Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	if taskFieldsTouchResourceRefs(updates) {
		if err := syncTaskResourceReferencesByIDTx(tx, taskID); err != nil {
			return err
		}
	}
	return nil
}

// BeginWorkflowProviderDispatch 在工作流发起上游请求前以严格一次性 CAS 持久化 submitKey 与 sending：
// 仅允许 status=queued、provider_request_id=” 且 provider_dispatch_state IN (”, 'pending') 的任务成功抢占；
// 任务已处于 sending/accepted/unknown 或已取消/终态时返回 ErrTaskStateConflict，调用方必须中止，绝不发起上游请求或并发双发。
func (store *Store) BeginWorkflowProviderDispatch(taskID, submitKey string) error {
	taskID = strings.TrimSpace(taskID)
	submitKey = strings.TrimSpace(submitKey)
	if taskID == "" || submitKey == "" {
		return errors.New("缺少提交键")
	}
	result := store.DB().Model(&generationmodel.Task{}).
		Where("id = ? AND status = ? AND provider_request_id = '' AND COALESCE(provider_dispatch_state, '') IN ?",
			taskID, taskstate.TaskStatusQueued, []string{"", generationdto.ProviderDispatchPending}).
		Updates(map[string]any{
			"provider_submit_key":     submitKey,
			"provider_dispatch_state": generationdto.ProviderDispatchSending,
			"updated_at":              time.Now(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	return nil
}

// MarkWorkflowTaskRunning 仅允许 status=queued 且 provider_request_id=” 的任务登记上游任务 ID；
// 冲突后重新读取状态：已 running 且 ID 一致按幂等成功，终态或参数不一致返回状态冲突，绝不覆盖。
func (store *Store) MarkWorkflowTaskRunning(taskID, userID, upstreamID string) error {
	db := store.DB()
	taskID = strings.TrimSpace(taskID)
	userID = strings.TrimSpace(userID)
	upstreamID = strings.TrimSpace(upstreamID)
	if taskID == "" || upstreamID == "" {
		return ErrTaskStateConflict
	}
	now := time.Now()
	result := db.Model(&generationmodel.Task{}).
		Where("id = ? AND user_id = ? AND status = ? AND provider_request_id = ''", taskID, userID, taskstate.TaskStatusQueued).
		Updates(map[string]any{
			"status":              taskstate.TaskStatusRunning,
			"stage":               "工作流执行中",
			"progress":            10,
			"provider_request_id": upstreamID,
			"poll_stage":          "poll",
			"started_at":          gorm.Expr("COALESCE(started_at, ?)", now),
			"updated_at":          now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 1 {
		return nil
	}
	var latest generationmodel.Task
	if err := db.First(&latest, "id = ?", taskID).Error; err != nil {
		return err
	}
	if latest.Status == taskstate.TaskStatusRunning && strings.TrimSpace(latest.ProviderRequestID) == upstreamID {
		return nil
	}
	return ErrTaskStateConflict
}

// CompleteWorkflowTaskInTx 在调用方事务内把工作流任务写入统一 tasks 终态并持久化计费证据；
// 仅允许从 queued/running CAS 迁移，重复终态幂等返回 changed=false。
// dispatchState 非空时与终态同事务写入 provider_dispatch_state（unknown=提交结果未知，pending=确认未受理）。
func (store *Store) CompleteWorkflowTaskInTx(tx *gorm.DB, taskID, status, resultJSON, failure, settlementEvidenceJSON, dispatchState string) (*generationdto.Task, bool, error) {
	if tx == nil {
		return nil, false, errors.New("缺少事务")
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return nil, false, errors.New("工作流任务 ID 无效")
	}
	var task generationmodel.Task
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&task, "id = ?", taskID).Error; err != nil {
		return nil, false, err
	}
	switch task.Status {
	case taskstate.TaskStatusSucceeded, taskstate.TaskStatusFailed, taskstate.TaskStatusCancelled:
		return nil, false, nil
	}
	now := time.Now()
	updates := map[string]any{
		"updated_at":       now,
		"completed_at":     now,
		"progress":         100,
		"lease_owner":      "",
		"lease_expires_at": nil,
		"next_poll_at":     nil,
	}
	if strings.TrimSpace(settlementEvidenceJSON) != "" {
		updates["settlement_evidence_json"] = settlementEvidenceJSON
	}
	if strings.TrimSpace(dispatchState) != "" {
		updates["provider_dispatch_state"] = strings.TrimSpace(dispatchState)
	}
	normalized := strings.TrimSpace(status)
	if normalized == "completed" || normalized == "succeeded" {
		updates["status"] = taskstate.TaskStatusSucceeded
		updates["stage"] = "完成"
		updates["error"] = ""
		if strings.TrimSpace(resultJSON) != "" {
			updates["result_json"] = resultJSON
		}
	} else {
		updates["status"] = taskstate.TaskStatusFailed
		updates["stage"] = "失败"
		updates["error"] = strings.TrimSpace(failure)
		if updates["error"] == "" {
			updates["error"] = "工作流任务失败"
		}
	}
	update := tx.Model(&generationmodel.Task{}).
		Where("id = ? AND status IN ?", task.ID, []taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}).
		Updates(updates)
	if update.Error != nil {
		return nil, false, update.Error
	}
	if update.RowsAffected == 0 {
		return nil, false, nil
	}
	if err := recomputeTaskStorageBytes(tx, task.ID); err != nil {
		return nil, false, err
	}
	if err := tx.First(&task, "id = ?", task.ID).Error; err != nil {
		return nil, false, err
	}
	out := generationdto.Task(task)
	if err := syncTaskResourceReferencesTx(tx, &out); err != nil {
		return nil, false, err
	}
	return &out, true, nil
}

// CompletePreparedWorkflowTaskFailedInTx 锁行后仅当任务仍为 queued 且上游任务 ID 为空时写入预建中断失败终态，
// 防止覆盖已提交 running 或终态任务；失败文案与证据由 build 基于锁内最新投影（含 dispatch state）决定。
func (store *Store) CompletePreparedWorkflowTaskFailedInTx(tx *gorm.DB, taskID string, build func(task generationdto.Task) (failure, settlementEvidenceJSON string)) (*generationdto.Task, bool, error) {
	if tx == nil {
		return nil, false, errors.New("缺少事务")
	}
	taskID = strings.TrimSpace(taskID)
	var locked generationmodel.Task
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&locked, "id = ?", taskID).Error; err != nil {
		return nil, false, err
	}
	if locked.Status != taskstate.TaskStatusQueued || strings.TrimSpace(locked.ProviderRequestID) != "" {
		return nil, false, nil
	}
	failure, settlementEvidenceJSON := build(generationdto.Task(locked))
	now := time.Now()
	message := strings.TrimSpace(failure)
	if message == "" {
		message = "工作流任务失败"
	}
	updates := map[string]any{
		"status":           taskstate.TaskStatusFailed,
		"stage":            "失败",
		"progress":         100,
		"error":            message,
		"completed_at":     now,
		"lease_owner":      "",
		"lease_expires_at": nil,
		"next_poll_at":     nil,
		"updated_at":       now,
	}
	if strings.TrimSpace(settlementEvidenceJSON) != "" {
		updates["settlement_evidence_json"] = settlementEvidenceJSON
	}
	result := tx.Model(&generationmodel.Task{}).
		Where("id = ? AND status = ? AND provider_request_id = ''", taskID, taskstate.TaskStatusQueued).
		Updates(updates)
	if result.Error != nil {
		return nil, false, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, false, nil
	}
	if err := recomputeTaskStorageBytes(tx, taskID); err != nil {
		return nil, false, err
	}
	var task generationmodel.Task
	if err := tx.First(&task, "id = ?", taskID).Error; err != nil {
		return nil, false, err
	}
	out := generationdto.Task(task)
	return &out, true, nil
}

// ListRecoverablePreparedWorkflowTasks 在 SQL 中以 NOT EXISTS 排除已有 Comfy Bridge 请求的任务，
// 按 (created_at,id) 游标升序分页，避免大量 Bridge 任务占满窗口造成补偿饥饿。
// bridgeTaskIDs 必须是 workflows 表所有者提供的 task_id 只读子查询，禁止本仓储直读 comfy_bridge_requests。
func (store *Store) ListRecoverablePreparedWorkflowTasks(bridgeTaskIDs *gorm.DB, createdBefore time.Time, afterCreatedAt time.Time, afterID string, limit int) ([]generationdto.Task, error) {
	if bridgeTaskIDs == nil {
		return nil, errors.New("预建工作流补偿缺少 Bridge 请求只读投影")
	}
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	db := store.DB()
	query := db.Model(&generationmodel.Task{}).
		Where("provider IN ? AND status = ? AND provider_request_id = '' AND created_at < ?",
			taskstate.WorkflowProviders(), taskstate.TaskStatusQueued, createdBefore).
		Where("NOT EXISTS (SELECT 1 FROM (?) AS bridge_task_ids WHERE bridge_task_ids.task_id = tasks.id)", bridgeTaskIDs)
	if !afterCreatedAt.IsZero() || strings.TrimSpace(afterID) != "" {
		query = query.Where("(created_at > ? OR (created_at = ? AND id > ?))", afterCreatedAt, afterCreatedAt, strings.TrimSpace(afterID))
	}
	var rows []generationmodel.Task
	err := query.Order("created_at asc, id asc").Limit(limit).Find(&rows).Error
	return tasksToDTO(rows), err
}
