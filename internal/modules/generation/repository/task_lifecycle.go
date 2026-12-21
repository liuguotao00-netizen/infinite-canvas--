package repository

import (
	"errors"
	"strings"
	"time"

	generationdto "mfncanvas/internal/modules/generation/dto"
	taskstate "mfncanvas/internal/shared/taskstate"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	database "mfncanvas/internal/platform/database"
)

func visibleUserTaskQuery(db *gorm.DB, userID string) *gorm.DB {
	return db.Where("user_id = ? AND user_hidden_at IS NULL AND execution_kind <> ?", strings.TrimSpace(userID), generationdto.ExecutionKindAgentDraft)
}

// LockUserTaskAdmission 在创建事务内按账号串行化配额准入。
// PostgreSQL 使用事务级 advisory lock；SQLite 依赖连接串 _txlock=immediate，写事务本身互斥。
func (store *Store) LockUserTaskAdmission(userID string) error {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil
	}
	db := store.DB()
	if database.IsPostgres(db) {
		return db.Exec("SELECT pg_advisory_xact_lock(hashtext(?))", "generation-task-admit:"+userID).Error
	}
	return nil
}

// GetVisibleTaskForUser 读取用户可见任务：隐藏与内部草稿对公开入口视为不存在。
func (store *Store) GetVisibleTaskForUser(userID, id string) (*generationdto.Task, bool, error) {
	var task generationdto.Task
	err := visibleUserTaskQuery(store.DB(), userID).Where("id = ?", strings.TrimSpace(id)).First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &task, true, nil
}

// GetTaskByIdempotency 按账号与操作键读取回执，含隐藏与内部草稿。
func (store *Store) GetTaskByIdempotency(userID, key string) (*generationdto.Task, bool, error) {
	userID = strings.TrimSpace(userID)
	key = strings.TrimSpace(key)
	if userID == "" || key == "" {
		return nil, false, nil
	}
	var task generationdto.Task
	err := store.DB().Where("user_id = ? AND idempotency_key = ?", userID, key).First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &task, true, nil
}

// GetTaskByClientTaskID 按账号与前端占位 ID 定位任务。
func (store *Store) GetTaskByClientTaskID(userID, clientTaskID string) (*generationdto.Task, bool, error) {
	userID = strings.TrimSpace(userID)
	clientTaskID = strings.TrimSpace(clientTaskID)
	if userID == "" || clientTaskID == "" {
		return nil, false, nil
	}
	var task generationdto.Task
	err := store.DB().Where("user_id = ? AND client_task_id = ?", userID, clientTaskID).Order("created_at desc").First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &task, true, nil
}

func IsUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "unique constraint") || strings.Contains(message, "duplicate key") || strings.Contains(message, "unique constraint failed")
}

// PersistProviderSubmitKey 在向上游发送前写入稳定提交键与 sending 阶段。
func (store *Store) PersistProviderSubmitKey(taskID, submitKey string) error {
	taskID = strings.TrimSpace(taskID)
	submitKey = strings.TrimSpace(submitKey)
	if taskID == "" || submitKey == "" {
		return errors.New("缺少提交键")
	}
	return store.DB().Model(&generationdto.Task{}).Where("id = ?", taskID).Updates(map[string]any{
		"provider_submit_key":     submitKey,
		"provider_dispatch_state": generationdto.ProviderDispatchSending,
		"updated_at":              time.Now(),
	}).Error
}

func (store *Store) MarkProviderDispatchAccepted(taskID, providerRequestID string) error {
	updates := map[string]any{
		"provider_dispatch_state": generationdto.ProviderDispatchAccepted,
		"updated_at":              time.Now(),
	}
	if strings.TrimSpace(providerRequestID) != "" {
		updates["provider_request_id"] = strings.TrimSpace(providerRequestID)
	}
	return store.DB().Model(&generationdto.Task{}).Where("id = ?", strings.TrimSpace(taskID)).Updates(updates).Error
}

// ListAgentDrafts 列出账号下处理中或未过期成功草稿摘要。
func (store *Store) ListAgentDrafts(userID string, now time.Time, offset, limit int) ([]generationdto.Task, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	var rows []generationdto.Task
	err := store.DB().Where("user_id = ? AND execution_kind = ?", strings.TrimSpace(userID), generationdto.ExecutionKindAgentDraft).
		Where("(status IN ? OR (status = ? AND (content_expires_at IS NULL OR content_expires_at > ?) AND content_purged_at IS NULL))",
			[]taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}, taskstate.TaskStatusSucceeded, now).
		Order("created_at desc, id desc").Offset(offset).Limit(limit).Find(&rows).Error
	return rows, err
}

func (store *Store) GetAgentDraftForUser(userID, id string) (*generationdto.Task, bool, error) {
	var task generationdto.Task
	err := store.DB().Where("id = ? AND user_id = ? AND execution_kind = ?", strings.TrimSpace(id), strings.TrimSpace(userID), generationdto.ExecutionKindAgentDraft).First(&task).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &task, true, nil
}

// ClaimAgentDraftExecution 以 CAS 领取同步草稿执行权，避免同键并发二次调用上游。
func (store *Store) ClaimAgentDraftExecution(taskID, owner string, lease time.Duration) (bool, error) {
	now := time.Now()
	if lease <= 0 {
		lease = TaskLease
	}
	result := store.DB().Model(&generationdto.Task{}).
		Where("id = ? AND execution_kind = ? AND status IN ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)",
			strings.TrimSpace(taskID), generationdto.ExecutionKindAgentDraft,
			[]taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}, now).
		Updates(map[string]any{
			"status": taskstate.TaskStatusRunning, "lease_owner": owner, "lease_expires_at": now.Add(lease),
			"started_at": gorm.Expr("COALESCE(started_at, ?)", now), "updated_at": now,
		})
	return result.RowsAffected == 1, result.Error
}

// ListDueWorkflowTasks 扫描已提交、待后台收敛的工作流任务。
func (store *Store) ListDueWorkflowTasks(now time.Time, limit int) ([]generationdto.Task, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []generationdto.Task
	query := store.DB().Where("execution_kind = ? AND status IN ?", generationdto.ExecutionKindWorkflow,
		[]taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}).
		Where("(next_poll_at IS NULL OR next_poll_at <= ?) AND (lease_expires_at IS NULL OR lease_expires_at <= ?)", now, now).
		Order("created_at asc, id asc").Limit(limit)
	if database.IsPostgres(store.DB()) {
		query = query.Clauses(clause.Locking{Strength: "UPDATE", Options: "SKIP LOCKED"})
	}
	err := query.Find(&rows).Error
	return rows, err
}

// ListExpiredDraftContents 列出到期仍保留正文的草稿。
func (store *Store) ListExpiredDraftContents(now time.Time, limit int) ([]generationdto.Task, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []generationdto.Task
	err := store.DB().Where("execution_kind = ? AND content_purged_at IS NULL AND content_expires_at IS NOT NULL AND content_expires_at <= ?",
		generationdto.ExecutionKindAgentDraft, now).
		Order("content_expires_at asc, id asc").Limit(limit).Find(&rows).Error
	return rows, err
}

// ListPurgeableHiddenTasks 列出可清正文的已隐藏终态任务。
func (store *Store) ListPurgeableHiddenTasks(limit int) ([]generationdto.Task, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []generationdto.Task
	err := store.DB().Where("user_hidden_at IS NOT NULL AND content_purged_at IS NULL AND execution_kind <> ?", generationdto.ExecutionKindAgentDraft).
		Where("status IN ?", []taskstate.TaskStatus{taskstate.TaskStatusSucceeded, taskstate.TaskStatusFailed, taskstate.TaskStatusCancelled}).
		Where("(media_recovery_json = '' OR media_recovery_json IS NULL)").
		Order("user_hidden_at asc, id asc").Limit(limit).Find(&rows).Error
	return rows, err
}

// PurgeTaskContent 清除正文与临时结果，保留防重最小回执。
func (store *Store) PurgeTaskContent(taskID string, now time.Time) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return errors.New("缺少任务")
	}
	return store.DB().Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&generationdto.Task{}).Where("id = ? AND content_purged_at IS NULL", taskID).Updates(map[string]any{
			"prompt": "", "input_json": "", "result_json": "", "text_draft": "", "error": "",
			"workflow_plan_json": "", "protocol_binding_json": "", "media_recovery_json": "",
			"content_purged_at": now, "updated_at": now, "storage_bytes": 0,
		}).Error; err != nil {
			return err
		}
		return tx.Where("task_id = ?", taskID).Delete(&generationdto.TaskTextDelta{}).Error
	})
}

// SaveTaskCleanupDiagnostic 在清正文前写入资源回收候选，供失败后重试。
func (store *Store) SaveTaskCleanupDiagnostic(taskID, diagnosticJSON string) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return errors.New("缺少任务")
	}
	return store.DB().Model(&generationdto.Task{}).Where("id = ?", taskID).Updates(map[string]any{
		"execution_diagnostic_json": diagnosticJSON, "updated_at": time.Now(),
	}).Error
}

// ListPendingTaskResourceCleanup 列出正文已清、仍待回收媒体资源的任务。
func (store *Store) ListPendingTaskResourceCleanup(limit int) ([]generationdto.Task, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rows []generationdto.Task
	err := store.DB().Where("content_purged_at IS NOT NULL AND execution_diagnostic_json LIKE ?", `%"taskContentCleanup"%`).
		Order("content_purged_at asc, id asc").Limit(limit).Find(&rows).Error
	return rows, err
}

// VisibleHistoryReferencesResource 检查仍对用户可见的作品历史是否引用该资源。查询失败必须向上返回。
func (store *Store) VisibleHistoryReferencesResource(resourceID string) (bool, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return false, nil
	}
	key := "resource:" + resourceID
	likeKey := "%" + key + "%"
	likeURL := "%/api/resources/" + resourceID + "/%"
	visibleTask := "(task_id = '' OR task_id IS NULL OR EXISTS (SELECT 1 FROM tasks t WHERE t.id = %s.task_id AND t.user_hidden_at IS NULL AND t.execution_kind <> ?))"
	for _, item := range []struct {
		table string
		idCol string
	}{
		{table: "image_generation_logs", idCol: "image_id"},
		{table: "video_generation_logs", idCol: "video_id"},
	} {
		var count int64
		err := store.DB().Table(item.table).
			Where("deleted_at = ?", "").
			Where("payload_json LIKE ? OR payload_json LIKE ? OR "+item.idCol+" = ? OR "+item.idCol+" = ?", likeKey, likeURL, resourceID, key).
			Where(strings.ReplaceAll(visibleTask, "%s", item.table), generationdto.ExecutionKindAgentDraft).
			Limit(1).Count(&count).Error
		if err != nil {
			return false, err
		}
		if count > 0 {
			return true, nil
		}
	}
	return false, nil
}

func (store *Store) UpdateTaskFields(taskID string, fields map[string]any) error {
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return errors.New("缺少任务")
	}
	if fields == nil {
		fields = map[string]any{}
	}
	fields["updated_at"] = time.Now()
	return store.DB().Model(&generationdto.Task{}).Where("id = ?", taskID).Updates(fields).Error
}

// ListStaleAgentDrafts 查找失联的内部草稿执行记录。
func (store *Store) ListStaleAgentDrafts(now time.Time, limit int) ([]generationdto.Task, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var rows []generationdto.Task
	err := store.DB().Where("execution_kind = ? AND status IN ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)",
		generationdto.ExecutionKindAgentDraft,
		[]taskstate.TaskStatus{taskstate.TaskStatusQueued, taskstate.TaskStatusRunning}, now).
		Order("created_at asc").Limit(limit).Find(&rows).Error
	return rows, err
}
