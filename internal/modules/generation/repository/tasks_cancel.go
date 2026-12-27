package repository

import (
	"errors"
	database "mfncanvas/internal/platform/database"

	generationdto "mfncanvas/internal/modules/generation/dto"
	generationmodel "mfncanvas/internal/modules/generation/model"

	taskstate "mfncanvas/internal/shared/taskstate"
	"strings"
	"time"

	"gorm.io/gorm"
)

// taskListOmittedJSONColumns 返回任务列表与批量轮询公开摘要不消费的内部大 JSON 列。
func taskListOmittedJSONColumns() []string {
	return []string{"protocol_binding_json", "workflow_plan_json", "settlement_evidence_json"}
}

// ListUserTasksFiltered 是任务列表的统一查询入口：类型、来源、状态、projectId 过滤与分页都在 SQL 完成，
// 配合 idx_tasks_user_created / idx_tasks_user_project_created / idx_tasks_user_status_created 索引避免全表扫描。
func (store *Store) ListUserTasksFiltered(userID string, types []string, sources []string, statuses []string, projectID string, offset int, limit int) ([]generationdto.Task, error) {
	db := store.DB()
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	query := visibleUserTaskQuery(db, userID).Omit(taskListOmittedJSONColumns()...)
	if len(types) > 0 {
		query = query.Where("type IN ?", types)
	}
	if projectID = strings.TrimSpace(projectID); projectID != "" {
		query = query.Where("project_id = ?", projectID)
	}
	if len(sources) > 0 {
		query = query.Where("source IN ?", sources)
	}
	if len(statuses) > 0 {
		query = query.Where("status IN ?", statuses)
	}
	var rows []generationmodel.Task
	query = query.Order("created_at desc, id desc")
	if offset > 0 {
		query = query.Offset(offset)
	}
	err := query.Limit(limit).Find(&rows).Error
	return tasksToDTO(rows), err
}

func (store *Store) ListUserTasksByTypes(userID string, types []string, limit int) ([]generationdto.Task, error) {
	db := store.DB()
	var err error
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	userID = strings.TrimSpace(userID)
	query := visibleUserTaskQuery(db, userID).Omit(taskListOmittedJSONColumns()...)
	if len(types) > 0 {
		query = query.Where("type IN ?", types)
	}
	var rows []generationmodel.Task
	err = query.Order("created_at desc").Limit(limit).Find(&rows).Error
	return tasksToDTO(rows), err
}

func (store *Store) BatchUserTasks(userID string, ids []string) ([]generationdto.Task, error) {
	db := store.DB()
	var err error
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
	var rows []generationmodel.Task
	// cleaned 为批量接口传入 ID 集合，范围由调用方上限控制。
	err = visibleUserTaskQuery(db, userID).Omit(taskListOmittedJSONColumns()...).Where("id IN ?", cleaned).Limit(200).Find(&rows).Error
	return tasksToDTO(rows), err
}

// HideTaskForUser 将任务从用户历史移除：只写 user_hidden_at，不取消、不退款、不删行。
// 同一账号重复隐藏幂等成功；内部草稿不可走该入口。
func (store *Store) HideTaskForUser(userID, id string) error {
	db := store.DB()
	userID = strings.TrimSpace(userID)
	id = strings.TrimSpace(id)
	var task generationmodel.Task
	if err := db.Where("id = ? AND user_id = ?", id, userID).First(&task).Error; err != nil {
		return err
	}
	if task.ExecutionKind == generationdto.ExecutionKindAgentDraft {
		return gorm.ErrRecordNotFound
	}
	if task.UserHiddenAt != nil {
		return nil
	}
	now := time.Now()
	result := db.Model(&generationmodel.Task{}).
		Where("id = ? AND user_id = ? AND user_hidden_at IS NULL AND execution_kind <> ?", id, userID, generationdto.ExecutionKindAgentDraft).
		Updates(map[string]any{"user_hidden_at": now, "updated_at": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		var latest generationmodel.Task
		if err := db.Where("id = ? AND user_id = ?", id, userID).First(&latest).Error; err != nil {
			return err
		}
		if latest.UserHiddenAt != nil {
			return nil
		}
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (store *Store) DeleteTaskForUser(userID, id string) error {
	return store.HideTaskForUser(userID, id)
}

func (store *Store) CreateRouteAttempt(attempt *generationmodel.RouteAttempt) error {
	db := store.DB()
	if attempt == nil {
		return errors.New("缺少路由尝试")
	}
	if attempt.StartedAt.IsZero() {
		attempt.StartedAt = time.Now()
	}
	return db.Create(attempt).Error
}

func taskLeaseWriter(db *gorm.DB, owner string) *gorm.DB {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return db.Where("(lease_owner = '' OR lease_owner IS NULL)")
	}
	return db.Where("lease_owner = ? AND lease_expires_at > ?", owner, time.Now())
}

// UpdateTaskTerminalDiagnostic 在租约仍有效时写入终态和执行诊断。
func (store *Store) UpdateTaskTerminalDiagnostic(task *generationdto.Task, completedAt time.Time) (bool, error) {
	if task == nil || strings.TrimSpace(task.ID) == "" {
		return false, errors.New("缺少任务")
	}
	db := store.DB()
	result := taskLeaseWriter(db.Model(&generationmodel.Task{}), task.LeaseOwner).
		Where("id = ? AND status = ?", task.ID, taskstate.TaskStatusRunning).
		Updates(map[string]any{
			"status": task.Status, "stage": task.Stage, "error": task.Error, "progress": 100,
			"completed_at": &completedAt, "execution_diagnostic_json": task.ExecutionDiagnosticJSON,
			"settlement_evidence_json": task.SettlementEvidenceJSON,
			"cancellation_source":      task.CancellationSource, "cancellation_actor_id": task.CancellationActorID,
			"cancellation_requested_at": task.CancellationRequestedAt,
			"lease_owner":               "", "lease_expires_at": nil, "next_poll_at": nil, "updated_at": completedAt,
		})
	if result.Error != nil {
		return false, result.Error
	}
	if result.RowsAffected != 1 {
		return false, nil
	}
	if err := recomputeTaskStorageBytes(db, task.ID); err != nil {
		return false, err
	}
	return true, nil
}

// ClaimTaskProviderCancellation 让并发取消只有一方取得向上游发送取消的权利。
func (store *Store) ClaimTaskProviderCancellation(userID, id string, now time.Time) error {
	db := store.DB()
	result := db.Model(&generationmodel.Task{}).
		Where("id = ? AND user_id = ? AND status = ? AND provider_cancel_status = ''", strings.TrimSpace(id), strings.TrimSpace(userID), taskstate.TaskStatusCancelled).
		Updates(map[string]any{
			"provider_cancel_status":        taskstate.ProviderCancelStatusRequested,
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

// UpdateTaskProviderCancellation 在租约 owner 与预期取消状态匹配时推进上游取消对账状态：
// leaseOwner 为空时仅允许未持租约（首次同步取消入口）更新；非空时要求 lease_owner 匹配且租约未过期，
// 防止失租旧代次误写终态、证据或覆盖新 worker 的租约。
func (store *Store) UpdateTaskProviderCancellation(id, leaseOwner string, expected, status taskstate.ProviderCancelStatus, errorText string, nextCheckAt, cancelledAt *time.Time) error {
	db := store.DB()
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
	result := taskLeaseWriter(db.Model(&generationmodel.Task{}), leaseOwner).
		Where("id = ? AND status = ? AND provider_cancel_status = ?", strings.TrimSpace(id), taskstate.TaskStatusCancelled, expected).
		Updates(updates)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return ErrTaskProviderCancellationConflict
	}
	return nil
}

// ClaimNextTaskProviderCancellation 领取下一条待对账的上游取消。postgres 使用 SKIP LOCKED。
func (store *Store) ClaimNextTaskProviderCancellation(owner string, leaseDuration time.Duration) (*generationdto.Task, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil, errors.New("缺少租约 owner")
	}
	if leaseDuration <= 0 {
		leaseDuration = time.Minute
	}
	db := store.DB()
	var err error
	var task generationmodel.Task
	now := time.Now()
	err = db.Transaction(func(tx *gorm.DB) error {
		query := tx.Where(
			"status = ? AND provider_cancel_status = ? AND (provider_cancel_next_check_at IS NULL OR provider_cancel_next_check_at <= ?) AND (lease_expires_at IS NULL OR lease_expires_at <= ?)",
			taskstate.TaskStatusCancelled, taskstate.ProviderCancelStatusRequested, now, now,
		).Order("provider_cancel_requested_at asc").Limit(1).
			Clauses(database.SkipLockedClause(tx))
		// 已显式 Limit(1)，领取单条待对账取消任务。
		result := query.Find(&task)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			task = generationmodel.Task{}
			return nil
		}
		claim := tx.Model(&generationmodel.Task{}).Where(
			"id = ? AND status = ? AND provider_cancel_status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)",
			task.ID, taskstate.TaskStatusCancelled, taskstate.ProviderCancelStatusRequested, now,
		)
		updated := claim.Updates(map[string]any{
			"lease_owner":              owner,
			"lease_expires_at":         now.Add(leaseDuration),
			"provider_cancel_attempts": gorm.Expr("provider_cancel_attempts + 1"),
			"updated_at":               now,
		})
		if updated.Error != nil {
			task = generationmodel.Task{}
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

// UpdateTaskProviderRequestID 持久化失败任务的上游任务 ID，避免人工恢复后重启丢失查询凭据。
func (store *Store) UpdateTaskProviderRequestID(taskID, providerRequestID string) error {
	db := store.DB()
	taskID = strings.TrimSpace(taskID)
	providerRequestID = strings.TrimSpace(providerRequestID)
	if taskID == "" || providerRequestID == "" {
		return nil
	}
	return db.Model(&generationmodel.Task{}).Where("id = ?", taskID).
		Updates(map[string]any{"provider_request_id": providerRequestID, "updated_at": time.Now()}).Error
}
