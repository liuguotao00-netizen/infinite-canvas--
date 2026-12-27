package repository

import (
	"errors"
	"strings"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"
	storagedto "mfncanvas/internal/modules/storage/dto"
	taskstate "mfncanvas/internal/shared/taskstate"

	"gorm.io/gorm"
	database "mfncanvas/internal/platform/database"
)

func userOwnedTaskQuery(db *gorm.DB, userID string) *gorm.DB {
	return db.Where("user_id = ? AND user_hidden_at IS NULL AND execution_kind <> ?", strings.TrimSpace(userID), generationdto.ExecutionKindAgentDraft)
}

func visibleUserTaskQuery(db *gorm.DB, userID string) *gorm.DB {
	return userOwnedTaskQuery(db, userID)
}

// quotaUserTaskQuery 统计账号配额时与用户自有任务一致，排除内部工作流草稿。
func quotaUserTaskQuery(db *gorm.DB, userID string) *gorm.DB {
	return userOwnedTaskQuery(db, userID)
}

// GetOwnedTaskForUser 读取当前用户自己的任务，供 SSE/轮询按 ID 读取。
func (store *Store) GetOwnedTaskForUser(userID, id string) (*generationdto.Task, bool, error) {
	var task generationmodel.Task
	err := userOwnedTaskQuery(store.DB(), userID).Where("id = ?", strings.TrimSpace(id)).First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out := generationdto.Task(task)
	return &out, true, nil
}

// LockUserTaskAdmission 在创建事务内按账号获取事务级咨询锁，串行化配额准入。
func (store *Store) LockUserTaskAdmission(userID string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	return database.AdvisoryXactLock(store.DB(), "generation-task-admit", userID)
}

// GetTaskByIdempotency 按账号与操作键读取回执，含隐藏与内部草稿。
func (store *Store) GetTaskByIdempotency(userID, key string) (*generationdto.Task, bool, error) {
	userID = strings.TrimSpace(userID)
	key = strings.TrimSpace(key)
	if userID == "" || key == "" {
		return nil, false, nil
	}
	var task generationmodel.Task
	err := store.DB().Where("user_id = ? AND idempotency_key = ?", userID, key).First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out := generationdto.Task(task)
	return &out, true, nil
}

// GetTaskByClientTaskID 按账号与前端占位 ID 定位任务。
func (store *Store) GetTaskByClientTaskID(userID, clientTaskID string) (*generationdto.Task, bool, error) {
	userID = strings.TrimSpace(userID)
	clientTaskID = strings.TrimSpace(clientTaskID)
	if userID == "" || clientTaskID == "" {
		return nil, false, nil
	}
	var task generationmodel.Task
	err := store.DB().Where("user_id = ? AND client_task_id = ?", userID, clientTaskID).Order("created_at desc").First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out := generationdto.Task(task)
	return &out, true, nil
}

func IsUniqueConstraintError(err error) bool {
	return database.IsUniqueViolation(err)
}

// PersistProviderSubmitKey 在向上游发送前写入稳定提交键与 sending 阶段（无租约入口，供工作流域预提交使用）。
// 仅允许 queued/running 且尚未发送（pending/空）或同一提交键已在 sending 的任务更新；
// 已 accepted/unknown/终态一律拒绝，写失败由调用方中止发送。
func (store *Store) PersistProviderSubmitKey(taskID, submitKey string) error {
	taskID = strings.TrimSpace(taskID)
	submitKey = strings.TrimSpace(submitKey)
	if taskID == "" || submitKey == "" {
		return errors.New("缺少提交键")
	}
	db := store.DB()
	result := db.Model(&generationmodel.Task{}).
		Where("id = ? AND status IN ? AND provider_request_id = '' AND (COALESCE(provider_dispatch_state, '') IN ? OR (provider_dispatch_state = ? AND provider_submit_key = ?))",
			taskID, []taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning},
			[]string{"", generationdto.ProviderDispatchPending}, generationdto.ProviderDispatchSending, submitKey).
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

// BeginProviderDispatch 在统一任务 worker 向上游发送前以 CAS 持久化 sending 与提交键：
// 任务必须仍由当前租约 owner 持有且租约未过期、未取得上游任务号，且发送阶段仍为未发送（pending/空）
// 或同一提交键的 sending（流式/参数回退重试幂等）。写失败或失租返回 ErrTaskStateConflict，调用方不得继续请求上游。
func (store *Store) BeginProviderDispatch(taskID, owner, submitKey string) error {
	taskID = strings.TrimSpace(taskID)
	owner = strings.TrimSpace(owner)
	submitKey = strings.TrimSpace(submitKey)
	if taskID == "" || owner == "" || submitKey == "" {
		return ErrTaskStateConflict
	}
	now := time.Now()
	result := store.DB().Model(&generationmodel.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ? AND lease_expires_at IS NOT NULL AND lease_expires_at > ? AND provider_request_id = '' AND (COALESCE(provider_dispatch_state, '') IN ? OR (provider_dispatch_state = ? AND provider_submit_key = ?))",
			taskID, taskstate.TaskStatusRunning, owner, now,
			[]string{"", generationdto.ProviderDispatchPending}, generationdto.ProviderDispatchSending, submitKey).
		Updates(map[string]any{
			"provider_submit_key":     submitKey,
			"provider_dispatch_state": generationdto.ProviderDispatchSending,
			"updated_at":              now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	return nil
}

// MarkProviderDispatchRejected 在调用方收到上游明确未受理（4xx 业务拒绝）后，把 sending 回退为 pending，
// 且必须仍持有原租约与原提交键；失租或阶段不符返回 ErrTaskStateConflict，旧代次不得继续切线/退款/写终态。
func (store *Store) MarkProviderDispatchRejected(taskID, owner, submitKey string) error {
	taskID = strings.TrimSpace(taskID)
	owner = strings.TrimSpace(owner)
	submitKey = strings.TrimSpace(submitKey)
	if taskID == "" || owner == "" || submitKey == "" {
		return ErrTaskStateConflict
	}
	now := time.Now()
	result := store.DB().Model(&generationmodel.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ? AND lease_expires_at IS NOT NULL AND lease_expires_at > ? AND provider_request_id = '' AND provider_dispatch_state = ? AND provider_submit_key = ?",
			taskID, taskstate.TaskStatusRunning, owner, now, generationdto.ProviderDispatchSending, submitKey).
		Updates(map[string]any{
			"provider_dispatch_state": generationdto.ProviderDispatchPending,
			"updated_at":              now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	return nil
}

// MarkProviderDispatchRejectedUnleased 供无租约上下文的状态 CAS 回退（仅单测/同步调用），
// 仍要求 sending + 原提交键且未取得上游任务号，已终态/已受理一律拒绝。
func (store *Store) MarkProviderDispatchRejectedUnleased(taskID, submitKey string) error {
	taskID = strings.TrimSpace(taskID)
	submitKey = strings.TrimSpace(submitKey)
	if taskID == "" || submitKey == "" {
		return ErrTaskStateConflict
	}
	result := store.DB().Model(&generationmodel.Task{}).
		Where("id = ? AND status IN ? AND provider_request_id = '' AND provider_dispatch_state = ? AND provider_submit_key = ?",
			taskID, []taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning},
			generationdto.ProviderDispatchSending, submitKey).
		Updates(map[string]any{
			"provider_dispatch_state": generationdto.ProviderDispatchPending,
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

// ResetProviderDispatchForRetry 仅在恢复核对确认上游明确未受理时把 sending 条件回退为 pending 并换新提交键，
// 允许按条件重试或切线；失租/阶段不符返回 ErrTaskStateConflict。
func (store *Store) ResetProviderDispatchForRetry(taskID, owner, oldSubmitKey, newSubmitKey string) error {
	taskID = strings.TrimSpace(taskID)
	owner = strings.TrimSpace(owner)
	oldSubmitKey = strings.TrimSpace(oldSubmitKey)
	newSubmitKey = strings.TrimSpace(newSubmitKey)
	if taskID == "" || owner == "" || newSubmitKey == "" {
		return ErrTaskStateConflict
	}
	now := time.Now()
	query := store.DB().Model(&generationmodel.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ? AND lease_expires_at IS NOT NULL AND lease_expires_at > ? AND provider_request_id = '' AND provider_dispatch_state = ?",
			taskID, taskstate.TaskStatusRunning, owner, now, generationdto.ProviderDispatchSending)
	if oldSubmitKey != "" {
		query = query.Where("provider_submit_key = ?", oldSubmitKey)
	}
	result := query.Updates(map[string]any{
		"provider_submit_key":     newSubmitKey,
		"provider_dispatch_state": generationdto.ProviderDispatchPending,
		"updated_at":              now,
	})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	return nil
}

// MarkProviderDispatchAcceptedForLease 在任务仍由当前租约持有且未终态时绑定真实上游任务号与 accepted：
// 空 ID 忽略；租约失配或任务已有不同上游 ID 返回 ErrTaskStateConflict，旧代次不得覆盖。
func (store *Store) MarkProviderDispatchAcceptedForLease(taskID, owner, providerRequestID string) error {
	taskID = strings.TrimSpace(taskID)
	owner = strings.TrimSpace(owner)
	providerRequestID = strings.TrimSpace(providerRequestID)
	if taskID == "" || providerRequestID == "" {
		return nil
	}
	if owner == "" {
		return ErrTaskStateConflict
	}
	now := time.Now()
	result := store.DB().Model(&generationmodel.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ? AND lease_expires_at IS NOT NULL AND lease_expires_at > ? AND (provider_request_id = '' OR provider_request_id = ?)",
			taskID, taskstate.TaskStatusRunning, owner, now, providerRequestID).
		Updates(map[string]any{
			"provider_dispatch_state": generationdto.ProviderDispatchAccepted,
			"provider_request_id":     providerRequestID,
			"updated_at":              now,
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	return nil
}

// UpdateTaskProviderStateForLease 在持有原租约时更新轮询阶段与上游任务号（CAS，旧代次不得写入）。
func (store *Store) UpdateTaskProviderStateForLease(taskID, owner, providerRequestID, pollStage string, nextPollAt *time.Time) error {
	taskID = strings.TrimSpace(taskID)
	owner = strings.TrimSpace(owner)
	providerRequestID = strings.TrimSpace(providerRequestID)
	if taskID == "" || owner == "" {
		return ErrTaskStateConflict
	}
	now := time.Now()
	updates := map[string]any{"poll_stage": pollStage, "next_poll_at": nextPollAt, "updated_at": now}
	if providerRequestID != "" {
		updates["provider_request_id"] = providerRequestID
		updates["provider_dispatch_state"] = generationdto.ProviderDispatchAccepted
	}
	query := store.DB().Model(&generationmodel.Task{}).
		Where("id = ? AND status = ? AND lease_owner = ? AND lease_expires_at IS NOT NULL AND lease_expires_at > ?",
			taskID, taskstate.TaskStatusRunning, owner, now)
	if providerRequestID != "" {
		query = query.Where("(provider_request_id = '' OR provider_request_id = ?)", providerRequestID)
	}
	result := query.Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	return nil
}

func (store *Store) MarkProviderDispatchAccepted(taskID, providerRequestID string) error {
	updates := map[string]any{
		"provider_dispatch_state": generationdto.ProviderDispatchAccepted,
		"updated_at":              time.Now(),
	}
	if strings.TrimSpace(providerRequestID) != "" {
		updates["provider_request_id"] = strings.TrimSpace(providerRequestID)
	}
	return store.DB().Model(&generationmodel.Task{}).Where("id = ?", strings.TrimSpace(taskID)).Updates(updates).Error
}

// ListAgentDrafts 列出账号下处理中或未过期成功草稿摘要。
func (store *Store) ListAgentDrafts(userID string, now time.Time, offset, limit int) ([]generationdto.Task, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	var rows []generationmodel.Task
	err := store.DB().Where("user_id = ? AND execution_kind = ?", strings.TrimSpace(userID), generationdto.ExecutionKindAgentDraft).
		Where("(status IN ? OR (status = ? AND (content_expires_at IS NULL OR content_expires_at > ?) AND content_purged_at IS NULL))",
			[]taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}, taskstate.TaskStatusSucceeded, now).
		Order("created_at desc, id desc").Offset(offset).Limit(limit).Find(&rows).Error
	return tasksToDTO(rows), err
}

func (store *Store) GetAgentDraftForUser(userID, id string) (*generationdto.Task, bool, error) {
	var task generationmodel.Task
	err := store.DB().Where("id = ? AND user_id = ? AND execution_kind = ?", strings.TrimSpace(id), strings.TrimSpace(userID), generationdto.ExecutionKindAgentDraft).First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out := generationdto.Task(task)
	return &out, true, nil
}

// ClaimAgentDraftExecution 以 CAS 领取同步草稿执行权，避免同键并发二次调用上游。
func (store *Store) ClaimAgentDraftExecution(taskID, owner string, lease time.Duration) (bool, error) {
	now := time.Now()
	if lease <= 0 {
		lease = TaskLease
	}
	result := store.DB().Model(&generationmodel.Task{}).
		Where("id = ? AND execution_kind = ? AND status IN ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)",
			strings.TrimSpace(taskID), generationdto.ExecutionKindAgentDraft,
			[]taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}, now).
		Updates(map[string]any{
			"status": taskstate.TaskStatusRunning, "lease_owner": owner, "lease_expires_at": now.Add(lease),
			"started_at": gorm.Expr("COALESCE(started_at, ?)", now), "updated_at": now,
		})
	return result.RowsAffected == 1, result.Error
}

// ClaimDueWorkflowTasks 在单事务内以 FOR UPDATE SKIP LOCKED 认领到期工作流任务，
// 同事务推进租约（lease_owner / lease_expires_at）与下次轮询时间（next_poll_at），
// 确保多实例并发巡检真实互斥；事务提交后再由调用方在事务外回查上游。
func (store *Store) ClaimDueWorkflowTasks(owner string, lease, pollInterval time.Duration, now time.Time, limit int) ([]generationdto.Task, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil, errors.New("工作流巡检认领缺少 owner")
	}
	if lease <= 0 {
		lease = 30 * time.Second
	}
	if pollInterval <= 0 {
		pollInterval = 5 * time.Second
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []generationmodel.Task
	err := store.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("execution_kind = ? AND status IN ?", generationdto.ExecutionKindWorkflow,
			[]taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}).
			Where("(next_poll_at IS NULL OR next_poll_at <= ?) AND (lease_expires_at IS NULL OR lease_expires_at <= ?)", now, now).
			Order("created_at asc, id asc").Limit(limit).
			Clauses(database.SkipLockedClause(tx)).
			Find(&rows).Error; err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		ids := make([]string, len(rows))
		for i := range rows {
			ids[i] = rows[i].ID
		}
		leaseUntil := now.Add(lease)
		nextPoll := now.Add(pollInterval)
		if err := tx.Model(&generationmodel.Task{}).
			Where("id IN ? AND execution_kind = ? AND status IN ?", ids, generationdto.ExecutionKindWorkflow,
				[]taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}).
			Updates(map[string]any{
				"lease_owner":      owner,
				"lease_expires_at": leaseUntil,
				"next_poll_at":     nextPoll,
				"updated_at":       now,
			}).Error; err != nil {
			return err
		}
		for i := range rows {
			rows[i].LeaseOwner = owner
			rows[i].LeaseExpiresAt = &leaseUntil
			rows[i].NextPollAt = &nextPoll
			rows[i].UpdatedAt = now
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return tasksToDTO(rows), nil
}

// ListExpiredDraftContents 列出到期仍保留正文的草稿。
func (store *Store) ListExpiredDraftContents(now time.Time, limit int) ([]generationdto.Task, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []generationmodel.Task
	err := store.DB().Where("execution_kind = ? AND content_purged_at IS NULL AND content_expires_at IS NOT NULL AND content_expires_at <= ?",
		generationdto.ExecutionKindAgentDraft, now).
		Order("content_expires_at asc, id asc").Limit(limit).Find(&rows).Error
	return tasksToDTO(rows), err
}

// ListPurgeableHiddenTasks 列出可清正文的已隐藏终态任务。
func (store *Store) ListPurgeableHiddenTasks(limit int) ([]generationdto.Task, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []generationmodel.Task
	err := store.DB().Where("user_hidden_at IS NOT NULL AND content_purged_at IS NULL AND execution_kind <> ?", generationdto.ExecutionKindAgentDraft).
		Where("status IN ?", []taskstate.TaskStatus{taskstate.TaskStatusSucceeded, taskstate.TaskStatusFailed, taskstate.TaskStatusCancelled}).
		Where("(media_recovery_json = '' OR media_recovery_json IS NULL)").
		Order("user_hidden_at asc, id asc").Limit(limit).Find(&rows).Error
	return tasksToDTO(rows), err
}

// PurgeTaskContent 清除正文与临时结果，保留防重最小回执。
func (store *Store) PurgeTaskContent(taskID string, now time.Time) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return errors.New("缺少任务")
	}
	return store.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&generationmodel.Task{}).Where("id = ? AND content_purged_at IS NULL", taskID).Updates(map[string]any{
			"prompt": "", "input_json": "", "result_json": "", "text_draft": "", "error": "",
			"workflow_plan_json": "", "protocol_binding_json": "", "media_recovery_json": "",
			"content_purged_at": now, "updated_at": now, "storage_bytes": 0,
		}).Error; err != nil {
			return err
		}
		if err := tx.Where("task_id = ?", taskID).Delete(&generationmodel.TaskTextDelta{}).Error; err != nil {
			return err
		}
		return database.DeleteResourceReferencesByOwnerTx(tx, storagedto.ResourceReferenceOwnerTask, taskID)
	})
}

// SaveTaskCleanupDiagnostic 在清正文前写入资源回收候选，供失败后重试。
func (store *Store) SaveTaskCleanupDiagnostic(taskID, diagnosticJSON string) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return errors.New("缺少任务")
	}
	return store.DB().Model(&generationmodel.Task{}).Where("id = ?", taskID).Updates(map[string]any{
		"execution_diagnostic_json": diagnosticJSON, "updated_at": time.Now(),
	}).Error
}

// ListPendingTaskResourceCleanup 列出正文已清、仍待回收媒体资源的任务。
func (store *Store) ListPendingTaskResourceCleanup(limit int) ([]generationdto.Task, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []generationmodel.Task
	err := store.DB().Where("content_purged_at IS NOT NULL AND execution_diagnostic_json LIKE ?", `%"taskContentCleanup"%`).
		Order("content_purged_at asc, id asc").Limit(limit).Find(&rows).Error
	return tasksToDTO(rows), err
}

// VisibleHistoryReferencesResource 通过结构化 resource_references 索引表结合可见任务条件检查
// 仍对用户可见的作品历史是否引用该资源；使用 SELECT 1 ... LIMIT 1 真短路且零大文本 %LIKE% 扫描，查询失败必须向上返回。
func (store *Store) VisibleHistoryReferencesResource(resourceID string) (bool, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return false, nil
	}
	visibleTask := "(l.task_id = '' OR l.task_id IS NULL OR EXISTS (SELECT 1 FROM tasks t WHERE t.id = l.task_id AND t.user_hidden_at IS NULL AND t.execution_kind <> ?))"
	for _, item := range []struct {
		ownerType string
		table     string
	}{
		{ownerType: storagedto.ResourceReferenceOwnerImageLog, table: "image_generation_logs"},
		{ownerType: storagedto.ResourceReferenceOwnerVideoLog, table: "video_generation_logs"},
	} {
		var one int
		err := store.DB().Table("resource_references AS r").
			Select("1").
			Joins("JOIN "+item.table+" AS l ON l.id = r.owner_id").
			Where("r.owner_type = ? AND r.resource_id = ?", item.ownerType, resourceID).
			Where("l.deleted_at = ''").
			Where(visibleTask, generationdto.ExecutionKindAgentDraft).
			Limit(1).
			Take(&one).Error
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return false, err
		}
	}
	return false, nil
}

// CompleteAgentDraftCAS 以状态 CAS 写入草稿终态，杜绝覆盖已终态草稿：
// 仅 status IN (queued,running) 时生效；leaseOwner 非空时要求仍持有该租约（执行方收尾），
// 为空时要求租约已过期（清理 worker 接管）。未命中返回 ErrTaskStateConflict。
func (store *Store) CompleteAgentDraftCAS(taskID, leaseOwner string, now time.Time, fields map[string]any) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return errors.New("缺少任务")
	}
	fields["updated_at"] = now
	db := store.DB()
	query := db.Model(&generationmodel.Task{}).
		Where("id = ? AND execution_kind = ? AND status IN ?", taskID, generationdto.ExecutionKindAgentDraft,
			[]taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning})
	if owner := strings.TrimSpace(leaseOwner); owner != "" {
		query = query.Where("lease_owner = ?", owner)
	} else {
		query = query.Where("(lease_expires_at IS NULL OR lease_expires_at <= ?)", now)
	}
	result := query.Updates(fields)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskStateConflict
	}
	if taskFieldsTouchResourceRefs(fields) {
		return syncTaskResourceReferencesByIDTx(db, taskID)
	}
	return nil
}

// ListStaleAgentDrafts 查找失联的内部草稿执行记录。
func (store *Store) ListStaleAgentDrafts(now time.Time, limit int) ([]generationdto.Task, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var rows []generationmodel.Task
	err := store.DB().Where("execution_kind = ? AND status IN ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)",
		generationdto.ExecutionKindAgentDraft,
		[]taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}, now).
		Order("created_at asc").Limit(limit).Find(&rows).Error
	return tasksToDTO(rows), err
}
