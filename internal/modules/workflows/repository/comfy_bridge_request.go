package repository

import (
	"context"
	workflowsdto "mfncanvas/internal/modules/workflows/dto"

	"encoding/json"
	"errors"
	"fmt"
	taskstate "mfncanvas/internal/shared/taskstate"
	"strings"

	workflowsmodel "mfncanvas/internal/modules/workflows/model"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ComfyBridgeDispatchUpstreamFailed          = "upstream_failed"
	ComfyBridgeDispatchResultPersistenceFailed = "result_persistence_failed"
)

// ComfyBridgeCheckpointResultPersistenceFailed 判断持久检查点是否记录了“上游成功但结果保存/解析/回传超限失败”，
// 必须按人工核对（uncertain）收敛，严禁静默退款。
func ComfyBridgeCheckpointResultPersistenceFailed(checkpointJSON string) bool {
	return comfyBridgeCheckpointDispatch(parseComfyBridgeCheckpoint(checkpointJSON)) == ComfyBridgeDispatchResultPersistenceFailed
}

// ComfyBridgeCheckpointUpstreamFailed 判断持久检查点是否明确记录了上游 ComfyUI 执行失败（dispatch=upstream_failed）。
func ComfyBridgeCheckpointUpstreamFailed(checkpointJSON string) bool {
	return comfyBridgeCheckpointDispatch(parseComfyBridgeCheckpoint(checkpointJSON)) == ComfyBridgeDispatchUpstreamFailed
}

// ComfyBridgeCheckpointSubmitted 判断持久检查点是否已记录 ComfyUI 受理的 promptId 或 submitted 状态。
func ComfyBridgeCheckpointSubmitted(checkpointJSON string) bool {
	checkpoint := parseComfyBridgeCheckpoint(checkpointJSON)
	if checkpoint == nil {
		return false
	}
	if state, _ := checkpoint["state"].(string); strings.TrimSpace(state) == "submitted" {
		return true
	}
	for _, key := range []string{"promptId", "prompt_id"} {
		if value, ok := checkpoint[key].(string); ok && strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}

// ComfyBridgeCheckpointSubmissionUnknown 解析持久检查点是否表示“提交/执行结果未知，不得自动退款”：
//   - 显式 dispatch=unknown → 未知；
//   - 显式 dispatch=rejected/pending/upstream_failed/result_persistence_failed → 已归属明确分支，不是未知；
//   - dispatch 为空且停在 submitting 或已存在 prompt_id/submitted → 无法确认上游安全失败，按未知处理。
//
// Bridge 结果收敛、用户查询与管理员查单共用同一判定入口，避免把未知提交或提交后异常当确认失败退款。
func ComfyBridgeCheckpointSubmissionUnknown(checkpointJSON string) bool {
	checkpoint := parseComfyBridgeCheckpoint(checkpointJSON)
	if checkpoint == nil {
		return false
	}
	switch comfyBridgeCheckpointDispatch(checkpoint) {
	case taskstate.DispatchUnknown:
		return true
	case taskstate.DispatchPending, "rejected", ComfyBridgeDispatchUpstreamFailed, ComfyBridgeDispatchResultPersistenceFailed:
		return false
	}
	state, _ := checkpoint["state"].(string)
	if strings.TrimSpace(state) == "submitting" {
		return true
	}
	return ComfyBridgeCheckpointSubmitted(checkpointJSON)
}

func parseComfyBridgeCheckpoint(checkpointJSON string) map[string]any {
	raw := strings.TrimSpace(checkpointJSON)
	if raw == "" {
		return nil
	}
	var checkpoint map[string]any
	if json.Unmarshal([]byte(raw), &checkpoint) != nil {
		return nil
	}
	return checkpoint
}

func comfyBridgeCheckpointDispatch(checkpoint map[string]any) string {
	if checkpoint == nil {
		return ""
	}
	dispatch, _ := checkpoint["dispatch"].(string)
	return strings.TrimSpace(dispatch)
}

// ComfyBridgeCheckpointRejected 判断持久检查点是否标记上游明确未受理（dispatch=rejected/pending），
// 供刷新与查单与 unknown 区分并走确认拒绝的退款/重试路径。
func ComfyBridgeCheckpointRejected(checkpointJSON string) bool {
	switch comfyBridgeCheckpointDispatch(parseComfyBridgeCheckpoint(checkpointJSON)) {
	case "rejected", taskstate.DispatchPending:
		return true
	default:
		return false
	}
}

// comfyBridgeCheckpointWithDispatch 保留已有检查点字段并写入派发结果标记（unknown/rejected）。
func comfyBridgeCheckpointWithDispatch(raw, dispatch string) string {
	checkpoint := parseComfyBridgeCheckpoint(raw)
	if checkpoint == nil {
		checkpoint = map[string]any{}
	}
	checkpoint["dispatch"] = strings.TrimSpace(dispatch)
	encoded, err := json.Marshal(checkpoint)
	if err != nil {
		return raw
	}
	return string(encoded)
}

func (store *Store) SaveComfyBridgeRequest(request workflowsmodel.ComfyBridgeRequest, lockTaskStatus func(*gorm.DB, string) (string, error)) error {
	db := store.DB()
	return db.Transaction(func(tx *gorm.DB) error {
		if request.TaskID != "" {
			status, err := lockTaskStatus(tx, request.TaskID)
			if err != nil {
				return err
			}
			if status == string(taskstate.TaskStatusCancelled) {
				current := time.Now()
				request.Status, request.Error = "failed", "用户停止"
				request.CompletedAt, request.CleanupReadyAt = &current, &current
			}
		}
		var bridge workflowsmodel.ComfyBridge
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND owner_scope = ? AND owner_id = ? AND enabled = ?", request.BridgeID, request.OwnerScope, request.OwnerID, true).First(&bridge).Error; err != nil {
			return errors.New("Bridge 不存在或无权使用")
		}
		return tx.Create(&request).Error
	})
}

func (store *Store) GetComfyBridgeRequest(id string) (workflowsmodel.ComfyBridgeRequest, error) {
	db := store.DB()
	var err error
	var request workflowsmodel.ComfyBridgeRequest
	err = db.First(&request, "id = ?", id).Error
	return request, err
}

func (store *Store) DeleteComfyBridgeInspectRequest(id string) error {
	db := store.DB()
	return db.Where("id = ? AND kind = ?", id, "inspect_workflow").
		Delete(&workflowsmodel.ComfyBridgeRequest{}).Error
}

func (store *Store) GetComfyBridgeRequestByTaskID(taskID string) (workflowsmodel.ComfyBridgeRequest, bool, error) {
	db := store.DB()
	var err error
	var request workflowsmodel.ComfyBridgeRequest
	err = db.Where("task_id = ?", taskID).First(&request).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return workflowsmodel.ComfyBridgeRequest{}, false, nil
	}
	return request, err == nil, err
}

func (store *Store) ClaimComfyBridgeRequest(bridgeID, queue, leaseToken string, leaseExpiresAt time.Time) (*workflowsmodel.ComfyBridgeRequest, error) {
	db := store.DB()
	var err error
	var claimed *workflowsmodel.ComfyBridgeRequest
	err = db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var request workflowsmodel.ComfyBridgeRequest
		query := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(
			"bridge_id = ? AND expires_at > ? AND (status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)))",
			bridgeID,
			now,
			"pending",
			"claimed",
			now,
		)
		if queue == "inspect" {
			query = query.Where("kind = ?", "inspect_workflow")
		} else {
			query = query.Where("kind <> ?", "inspect_workflow")
		}
		if err := query.Order("created_at ASC").First(&request).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		update := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).Where(
			"id = ? AND expires_at > ? AND (status = ? OR (status = ? AND (lease_expires_at IS NULL OR lease_expires_at <= ?)))",
			request.ID,
			now,
			"pending",
			"claimed",
			now,
		)
		if queue == "inspect" {
			update = update.Where("kind = ?", "inspect_workflow")
		} else {
			update = update.Where("kind <> ?", "inspect_workflow")
		}
		update = update.Updates(map[string]any{
			"status":           "claimed",
			"claimed_at":       now,
			"lease_token":      leaseToken,
			"lease_expires_at": leaseExpiresAt,
			"updated_at":       now,
		})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected == 1 {
			request.Status = "claimed"
			request.ClaimedAt = &now
			request.LeaseToken = leaseToken
			request.LeaseExpiresAt = &leaseExpiresAt
			claimed = &request
		}
		return nil
	})
	return claimed, err
}

func (store *Store) UpdateComfyBridgeLease(id, bridgeID, leaseToken string, leaseExpiresAt time.Time, checkpointJSON *string) (bool, error) {
	db := store.DB()
	now := time.Now()
	values := map[string]any{"lease_expires_at": leaseExpiresAt, "updated_at": now}
	if checkpointJSON != nil {
		values["checkpoint_json"] = *checkpointJSON
	}
	update := db.Model(&workflowsmodel.ComfyBridgeRequest{}).Where(
		"id = ? AND bridge_id = ? AND status = ? AND lease_token = ? AND expires_at > ?",
		id,
		bridgeID,
		"claimed",
		leaseToken,
		now,
	).Updates(values)
	return update.RowsAffected == 1, update.Error
}

// CompleteComfyBridgeRequest 持久化 Bridge 结果。dispatchState 非空（unknown/rejected）时
// 在检查点保留等价持久标记；重放要求结果、错误与派发标记一致，防止未知结果被覆盖成确认失败。
func (store *Store) CompleteComfyBridgeRequest(id, bridgeID, leaseToken, status, result, failure, dispatchState string) (bool, error) {
	db := store.DB()
	var err error
	completed := false
	err = db.Transaction(func(tx *gorm.DB) error {
		var request workflowsmodel.ComfyBridgeRequest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND bridge_id = ?", id, bridgeID).First(&request).Error; err != nil {
			return err
		}
		if request.LeaseToken == "" || request.LeaseToken != leaseToken {
			return workflowsdto.ErrComfyBridgeLeaseLost
		}
		dispatchState = strings.TrimSpace(dispatchState)
		switch request.Status {
		case "claimed":
			now := time.Now()
			if !request.ExpiresAt.After(now) {
				return fmt.Errorf("%w：请求已超时", workflowsdto.ErrComfyBridgeLeaseLost)
			}
			updates := map[string]any{
				"status":       status,
				"result_json":  result,
				"error":        failure,
				"completed_at": now,
				"updated_at":   now,
			}
			if dispatchState != "" {
				updates["checkpoint_json"] = comfyBridgeCheckpointWithDispatch(request.CheckpointJSON, dispatchState)
			}
			if request.Kind == "inspect_workflow" {
				updates["cleanup_ready_at"] = now
			}
			update := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).Where(
				"id = ? AND bridge_id = ? AND status = ? AND lease_token = ? AND expires_at > ?",
				id,
				bridgeID,
				"claimed",
				leaseToken,
				now,
			).Updates(updates)
			if update.Error != nil {
				return update.Error
			}
			if update.RowsAffected != 1 {
				return workflowsdto.ErrComfyBridgeLeaseLost
			}
		case status:
			if request.ResultJSON != result || request.Error != failure || comfyBridgeCheckpointDispatch(parseComfyBridgeCheckpoint(request.CheckpointJSON)) != dispatchState {
				return fmt.Errorf("%w：重复回传的结果不一致", workflowsdto.ErrComfyBridgeLeaseLost)
			}
		default:
			return fmt.Errorf("%w：请求状态不允许回传", workflowsdto.ErrComfyBridgeLeaseLost)
		}
		completed = true
		return nil
	})
	return completed, err
}

func (store *Store) ConfirmComfyBridgeRequestCleanup(
	id, bridgeID, leaseToken string,
) (bool, error) {
	db := store.DB()
	var err error
	confirmed := false
	err = db.Transaction(func(tx *gorm.DB) error {
		var request workflowsmodel.ComfyBridgeRequest
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ? AND bridge_id = ?", id, bridgeID).
			First(&request).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			confirmed = true
			return nil
		}
		if err != nil {
			return err
		}
		if request.LeaseToken == "" || request.LeaseToken != leaseToken {
			return workflowsdto.ErrComfyBridgeLeaseLost
		}
		if request.Status != "succeeded" && request.Status != "failed" {
			return fmt.Errorf("%w：请求尚未完成", workflowsdto.ErrComfyBridgeLeaseLost)
		}
		if request.CleanupReadyAt == nil {
			now := time.Now()
			update := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).
				Where(
					"id = ? AND bridge_id = ? AND lease_token = ? AND status IN ?",
					id,
					bridgeID,
					leaseToken,
					[]string{"succeeded", "failed"},
				).
				Updates(map[string]any{
					"cleanup_ready_at": now,
					"updated_at":       now,
				})
			if update.Error != nil {
				return update.Error
			}
			if update.RowsAffected != 1 {
				return workflowsdto.ErrComfyBridgeLeaseLost
			}
		}
		confirmed = true
		return nil
	})
	return confirmed, err
}

func (store *Store) MarkComfyBridgeRequestCleanupReadyByTaskID(
	taskID string,
) (bool, error) {
	db := store.DB()
	now := time.Now()
	update := db.Model(&workflowsmodel.ComfyBridgeRequest{}).
		Where(
			"task_id = ? AND status IN ? AND cleanup_ready_at IS NULL",
			taskID,
			[]string{"succeeded", "failed"},
		).
		Updates(map[string]any{
			"cleanup_ready_at": now,
			"updated_at":       now,
		})
	return update.RowsAffected > 0, update.Error
}

// ComfyBridgeRequestTaskIDs 返回已登记 Bridge 请求的 task_id 只读子查询，供 generation 预建补偿在同一连接上 NOT EXISTS 组合。
func ComfyBridgeRequestTaskIDs(db *gorm.DB) *gorm.DB {
	return db.Model(&workflowsmodel.ComfyBridgeRequest{}).Select("task_id").Where("task_id <> ''")
}

const comfyBridgeDeleteBatchSize = 1000

// CleanupComfyBridgeRequests 按每批 1000 行循环清理到期可回收的 Bridge 请求，避免整表长锁并响应上下文取消。
func (store *Store) CleanupComfyBridgeRequests(before, inspectBefore time.Time) error {
	db := store.DB()
	var ctx context.Context
	if db.Statement != nil {
		ctx = db.Statement.Context
	}
	for {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		res := db.Exec(
			`DELETE FROM comfy_bridge_requests
			WHERE ctid IN (
				SELECT ctid FROM comfy_bridge_requests
				WHERE status IN (?, ?)
				  AND cleanup_ready_at IS NOT NULL
				  AND ((kind = ? AND cleanup_ready_at <= ?) OR (kind <> ? AND cleanup_ready_at <= ?))
				LIMIT ?
			)`,
			"succeeded",
			"failed",
			"inspect_workflow",
			inspectBefore,
			"inspect_workflow",
			before,
			comfyBridgeDeleteBatchSize,
		)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected < comfyBridgeDeleteBatchSize {
			return nil
		}
	}
}

func (store *Store) ExpireComfyBridgeRequests(bridgeID string) ([]string, bool, error) {
	db := store.DB()
	var err error
	var taskIDs []string
	hasActive := false
	err = db.Transaction(func(tx *gorm.DB) error {
		now := time.Now()
		var requests []workflowsmodel.ComfyBridgeRequest
		expired := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where(
			"status IN ? AND expires_at <= ?",
			[]string{"pending", "claimed"},
			now,
		)
		if bridgeID != "" {
			expired = expired.Where("bridge_id = ?", bridgeID)
		}
		if err := expired.Limit(200).Find(&requests).Error; err != nil {
			return err
		}
		if len(requests) > 0 {
			plainIDs := make([]string, 0, len(requests))
			inspectIDs := make([]string, 0)
			for _, request := range requests {
				taskIDs = append(taskIDs, request.TaskID)
				if request.TaskID == "" {
					inspectIDs = append(inspectIDs, request.ID)
				}
				// 已取得 promptID（或停在 submitting/unknown）或已被认领（claimed，任务已进入 sending）的请求超时关单时，
				// 同事务向 checkpoint_json 持久化写入 dispatch=unknown 标记，确保后续刷新/查单绝不静默退款。
				if !ComfyBridgeCheckpointResultPersistenceFailed(request.CheckpointJSON) &&
					(request.Status == "claimed" || ComfyBridgeCheckpointSubmitted(request.CheckpointJSON) || ComfyBridgeCheckpointSubmissionUnknown(request.CheckpointJSON)) {
					if err := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).
						Where("id = ? AND status IN ?", request.ID, []string{"pending", "claimed"}).
						Updates(map[string]any{
							"status":          "failed",
							"error":           "Bridge 请求超时",
							"checkpoint_json": comfyBridgeCheckpointWithDispatch(request.CheckpointJSON, taskstate.DispatchUnknown),
							"completed_at":    now,
							"updated_at":      now,
						}).Error; err != nil {
						return err
					}
					continue
				}
				plainIDs = append(plainIDs, request.ID)
			}
			if len(plainIDs) > 0 {
				if err := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).
					Where("id IN ? AND status IN ?", plainIDs, []string{"pending", "claimed"}).
					Updates(map[string]any{"status": "failed", "error": "Bridge 请求超时", "completed_at": now, "updated_at": now}).Error; err != nil {
					return err
				}
			}
			if len(inspectIDs) > 0 {
				if err := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).
					Where("id IN ?", inspectIDs).
					Updates(map[string]any{
						"cleanup_ready_at": now,
						"updated_at":       now,
					}).Error; err != nil {
					return err
				}
			}
		}
		active := tx.Model(&workflowsmodel.ComfyBridgeRequest{}).Where(
			"status IN ?",
			[]string{"pending", "claimed"},
		)
		if bridgeID != "" {
			active = active.Where("bridge_id = ?", bridgeID)
		}
		var count int64
		if err := active.Count(&count).Error; err != nil {
			return err
		}
		hasActive = count > 0
		return nil
	})
	return taskIDs, hasActive, err
}
